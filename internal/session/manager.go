package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nicewook/typed/internal/audio"
	"github.com/nicewook/typed/internal/deepgram"
)

// State represents the session state.
type State int

const (
	Idle State = iota
	Recording
	Stopping
)

func (s State) String() string {
	switch s {
	case Idle:
		return "Idle"
	case Recording:
		return "Recording"
	case Stopping:
		return "Stopping"
	default:
		return fmt.Sprintf("State(%d)", s)
	}
}

// ErrBusy is returned when Toggle is called during a state transition.
var ErrBusy = errors.New("session is busy (stopping)")

// Manager manages recording session lifecycle.
type Manager struct {
	mu            sync.Mutex
	state         State
	renderer      deepgram.TranscriptRenderer
	onStateChange func(State)
	levelCallback func(float64)
	readyCallback func()        // called once audio capture is live
	onError       func(error)   // called when session ends with error (for user notification)
	sessionDone   chan struct{} // closed when the session goroutine exits
	sessionCancel context.CancelFunc
	pendingStop   bool
	pendingAbort  bool
	actualStop    func()
	actualAbort   func()

	// Overridable for testing
	startSession   func(ctx context.Context) error
	stopSession    func()
	abortSession   func()
	newCapture     func() (captureDevice, error)
	newLiveSession func(ctx context.Context, renderer deepgram.TranscriptRenderer, errWriter io.Writer, onError func(error)) (liveSession, error)
}

// NewManager creates a Manager. renderer is used for transcription output.
// onStateChange is called on every state transition.
func NewManager(renderer deepgram.TranscriptRenderer, onStateChange func(State), onError func(error)) *Manager {
	m := &Manager{
		state:         Idle,
		renderer:      renderer,
		onStateChange: onStateChange,
		onError:       onError,
	}
	m.startSession = m.defaultStartSession
	m.newCapture = newAudioCapture
	m.newLiveSession = newDeepgramLiveSession
	return m
}

// State returns the current session state.
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// SetLevelCallback installs an optional best-effort capture level callback.
func (m *Manager) SetLevelCallback(onLevel func(float64)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.levelCallback = onLevel
}

// SetReadyCallback installs a callback fired when the microphone is capturing
// and Deepgram is connected, i.e. when speech will actually be heard. The
// start sound and overlay belong here rather than on the Recording state,
// which is entered before the connection exists.
func (m *Manager) SetReadyCallback(onReady func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.readyCallback = onReady
}

func (m *Manager) currentReadyCallback() func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.readyCallback
}

func (m *Manager) setState(s State) {
	m.state = s
}

func (m *Manager) currentLevelCallback() func(float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.levelCallback
}

func (m *Manager) stateCallback(s State) func() {
	if m.onStateChange == nil {
		return nil
	}
	onStateChange := m.onStateChange
	return func() {
		onStateChange(s)
	}
}

func (m *Manager) requestStop() {
	m.mu.Lock()
	stop := m.actualStop
	if stop == nil {
		m.pendingStop = true
	}
	m.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (m *Manager) requestAbort() {
	m.mu.Lock()
	abort := m.actualAbort
	cancel := m.sessionCancel
	if abort == nil {
		m.pendingAbort = true
	}
	m.mu.Unlock()
	if abort != nil {
		abort()
		return
	}
	if cancel != nil {
		cancel()
	}
}

func (m *Manager) installSessionControls(stop, abort func()) {
	m.mu.Lock()
	m.actualStop = stop
	m.actualAbort = abort
	pendingAbort := m.pendingAbort
	pendingStop := m.pendingStop && !pendingAbort
	m.pendingAbort = false
	m.pendingStop = false
	m.mu.Unlock()

	if pendingAbort {
		abort()
		return
	}
	if pendingStop {
		stop()
	}
}

// Toggle starts or stops recording based on the current state.
func (m *Manager) Toggle(ctx context.Context) error {
	m.mu.Lock()

	switch m.state {
	case Idle:
		// Wait for any previous session goroutine to fully exit before starting a new one.
		if m.sessionDone != nil {
			done := m.sessionDone
			m.mu.Unlock()
			<-done
			m.mu.Lock()
			// Re-check state after re-acquiring lock.
			if m.state != Idle {
				m.mu.Unlock()
				return ErrBusy
			}
		}

		sessionCtx, cancel := context.WithCancel(ctx)
		m.sessionCancel = cancel
		m.pendingStop = false
		m.pendingAbort = false
		m.actualStop = nil
		m.actualAbort = nil
		if m.stopSession == nil {
			m.stopSession = m.requestStop
		}
		if m.abortSession == nil {
			m.abortSession = m.requestAbort
		}
		m.sessionDone = make(chan struct{})
		m.setState(Recording)
		callback := m.stateCallback(Recording)
		m.mu.Unlock()
		if callback != nil {
			callback()
		}

		go func() {
			err := m.startSession(sessionCtx)
			cancel() // release the session context on every exit path

			var idleCallback func()
			onError := m.onError
			m.mu.Lock()
			m.setState(Idle)
			idleCallback = m.stateCallback(Idle)
			done := m.sessionDone
			m.sessionDone = nil
			m.sessionCancel = nil
			m.pendingStop = false
			m.pendingAbort = false
			m.actualStop = nil
			m.actualAbort = nil
			m.stopSession = nil
			m.abortSession = nil
			if done != nil {
				close(done)
			}
			m.mu.Unlock()

			if idleCallback != nil {
				idleCallback()
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("[session error] %v", err)
				if onError != nil {
					onError(err)
				}
			}
		}()

		return nil

	case Recording:
		m.setState(Stopping)
		stopSession := m.stopSession
		callback := m.stateCallback(Stopping)
		m.mu.Unlock()
		if callback != nil {
			callback()
		}
		go func() {
			stopSession()
		}()
		return nil

	case Stopping:
		m.mu.Unlock()
		return ErrBusy

	default:
		m.mu.Unlock()
		return fmt.Errorf("unknown state: %v", m.state)
	}
}

// Shutdown requests a bounded graceful stop and aborts if the deadline expires.
func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	state := m.state
	done := m.sessionDone
	stopSession := m.stopSession
	abortSession := m.abortSession
	var callback func()
	if state == Recording {
		m.setState(Stopping)
		callback = m.stateCallback(Stopping)
	}
	m.mu.Unlock()
	if callback != nil {
		callback()
	}

	switch state {
	case Idle:
		return nil
	case Recording:
		if stopSession != nil {
			stopSession()
		}
	case Stopping:
	}

	if done == nil {
		return nil
	}

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		if abortSession != nil {
			abortSession()
		}
		return ctx.Err()
	}
}

// Timing budget for ending a recording. A user stop must reach Idle within
// roughly stopDeadline + finalizeTimeout + finishTimeout + the renderer's own
// end-of-session wait, even if the network stalls mid-write.
var (
	stopDeadline    = 4 * time.Second         // capture stop → transport abort
	finalizeTimeout = 1500 * time.Millisecond // Finalize → flushed transcript
	finishTimeout   = 1 * time.Second         // closing the socket
)

func (m *Manager) defaultStartSession(ctx context.Context) error {
	if r, ok := m.renderer.(deepgram.SessionRenderer); ok {
		r.BeginSession()
		// Runs last: every transcript of this recording has been delivered.
		defer r.EndSession()
	}

	captureCtx, stopCapture := context.WithCancel(ctx)
	sessionCtx, abortTransport := context.WithCancel(ctx)
	defer abortTransport()

	var abortOnce sync.Once
	var abortSession func()
	var stopOnce sync.Once
	var stopTimer *time.Timer
	var stopTimerMu sync.Mutex
	stopCaptureGracefully := func() {
		stopOnce.Do(func() {
			stopCapture()
			// A stalled websocket write must not keep the session in
			// Stopping forever: abort the transport after the deadline.
			stopTimerMu.Lock()
			stopTimer = time.AfterFunc(stopDeadline, func() {
				log.Printf("[session] stop deadline (%v) exceeded → aborting transport", stopDeadline)
				abortSession()
			})
			stopTimerMu.Unlock()
		})
	}
	abortSession = func() {
		stopCaptureGracefully()
		abortOnce.Do(abortTransport)
	}
	defer func() {
		stopTimerMu.Lock()
		if stopTimer != nil {
			stopTimer.Stop()
		}
		stopTimerMu.Unlock()
	}()
	m.installSessionControls(stopCaptureGracefully, abortSession)

	var sessionErrMu sync.Mutex
	var sessionErr error
	recordSessionError := func(err error) {
		if err == nil {
			return
		}
		sessionErrMu.Lock()
		defer sessionErrMu.Unlock()
		if sessionErr == nil {
			sessionErr = err
		}
	}

	dgSession, err := m.newLiveSession(sessionCtx, m.renderer, os.Stderr, func(err error) {
		log.Println("[session] Deepgram error → aborting session")
		recordSessionError(err)
		abortSession()
	})
	if err != nil {
		return fmt.Errorf("deepgram client: %w", err)
	}
	defer runBounded("deepgram finish", finishTimeout, dgSession.Finish)

	if !dgSession.Connect() {
		return fmt.Errorf("failed to connect to Deepgram")
	}

	audioCh := make(chan []byte, 64)

	mic, err := m.newCapture()
	if err != nil {
		return fmt.Errorf("audio capture: %w", err)
	}
	defer mic.Close()
	if capture, ok := mic.(levelCallbackCapture); ok {
		capture.SetLevelCallback(m.currentLevelCallback())
	}

	// Ready means "speech will be heard". Captures that can report when the
	// device actually started fire it then; others fire it once streaming
	// begins.
	var micStarted atomic.Bool
	var readyOnce sync.Once
	markReady := func() {
		readyOnce.Do(func() {
			micStarted.Store(true)
			if onReady := m.currentReadyCallback(); onReady != nil {
				onReady()
			}
		})
	}
	startedCapture, reportsStart := mic.(startedCallbackCapture)
	if reportsStart {
		startedCapture.SetStartedCallback(markReady)
	}

	captureDone := make(chan error, 1)
	go func() {
		defer close(audioCh)
		captureDone <- mic.StreamTo(captureCtx, audioCh)
	}()

	var sink io.Writer = dgSession
	if rec := openSessionRecording(); rec != nil {
		defer rec.Close()
		sink = &teeWriter{primary: dgSession, copy: rec}
	}

	drainDone := make(chan error, 1)
	go func() {
		err := drainToWriter(audioCh, sink)
		if err != nil && !errors.Is(err, context.Canceled) {
			abortSession()
		}
		drainDone <- err
	}()

	if !reportsStart {
		markReady()
	}

	// Wait for the audio to drain. If the transport is aborted while a write
	// is stuck inside the SDK, stop waiting; that goroutine ends when the
	// socket finally errors out.
	var drainErr error
	select {
	case drainErr = <-drainDone:
	case <-sessionCtx.Done():
		select {
		case drainErr = <-drainDone:
		case <-time.After(200 * time.Millisecond):
			drainErr = context.Canceled
		}
	}
	var captureErr error
	select {
	case captureErr = <-captureDone:
	case <-time.After(time.Second):
		log.Printf("[session] capture did not stop within 1s")
	}
	for _, err := range []error{drainErr, captureErr} {
		if err != nil && !errors.Is(err, context.Canceled) {
			recordSessionError(err)
		}
	}

	if dropped := mic.DroppedFrames(); dropped > 0 {
		fmt.Fprintf(os.Stderr, "[warning] dropped %d audio frames\n", dropped)
	}

	// Nothing was ever sent if the microphone never started, so there is no
	// transcript to flush.
	if sessionCtx.Err() == nil && micStarted.Load() {
		finalizeWithTimeout(dgSession, dgSession.Done(), finalizeTimeout)
	}

	sessionErrMu.Lock()
	defer sessionErrMu.Unlock()
	if sessionErr != nil {
		return sessionErr
	}
	return nil
}

// drainToWriter reads audio chunks from audioCh and writes them to w.
func drainToWriter(audioCh <-chan []byte, w io.Writer) error {
	for chunk := range audioCh {
		if _, err := w.Write(chunk); err != nil {
			return fmt.Errorf("websocket write: %w", err)
		}
	}
	return nil
}

// finalizer is an interface for types that support Finalize.
type finalizer interface {
	Finalize() error
}

type captureDevice interface {
	StreamTo(ctx context.Context, audioCh chan<- []byte) error
	DroppedFrames() int64
	Close()
}

type levelCallbackCapture interface {
	SetLevelCallback(func(float64))
}

type startedCallbackCapture interface {
	SetStartedCallback(func())
}

type liveSession interface {
	io.Writer
	Connect() bool
	Finalize() error
	Finish()
	Done() <-chan struct{}
}

type deepgramLiveSession struct {
	client *deepgram.Client
	done   <-chan struct{}
}

func (s *deepgramLiveSession) Connect() bool               { return s.client.Connect() }
func (s *deepgramLiveSession) Write(p []byte) (int, error) { return s.client.Write(p) }
func (s *deepgramLiveSession) Finalize() error             { return s.client.Finalize() }
func (s *deepgramLiveSession) Finish()                     { s.client.Finish() }
func (s *deepgramLiveSession) Done() <-chan struct{}       { return s.done }
func newAudioCapture() (captureDevice, error)              { return audio.NewCapture() }
func newDeepgramLiveSession(ctx context.Context, renderer deepgram.TranscriptRenderer, errWriter io.Writer, onError func(error)) (liveSession, error) {
	handler := deepgram.NewHandler(renderer, errWriter)
	handler.OnError = onError
	client, err := deepgram.NewClient(ctx, handler)
	if err != nil {
		return nil, err
	}
	return &deepgramLiveSession{client: client, done: handler.FlushDone()}, nil
}

// finalizeWithTimeout calls f.Finalize() and waits for done to close.
func finalizeWithTimeout(f finalizer, done <-chan struct{}, timeout time.Duration) {
	finalized := make(chan error, 1)
	go func() {
		finalized <- f.Finalize()
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case err := <-finalized:
		if err != nil {
			fmt.Fprintf(os.Stderr, "[warning] finalize error: %v\n", err)
			return
		}
	case <-timer.C:
		fmt.Fprintln(os.Stderr, "[warning] finalize timeout, proceeding with shutdown")
		return
	}

	select {
	case <-done:
	case <-timer.C:
		fmt.Fprintln(os.Stderr, "[warning] close timeout, proceeding with shutdown")
	}
}

// runBounded runs fn but stops waiting after timeout. The SDK's Stop takes
// the same lock as a stuck write, so closing must not block shutdown.
func runBounded(name string, timeout time.Duration, fn func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		log.Printf("[session] %s did not finish within %v", name, timeout)
	}
}

// openSessionRecording saves the microphone audio of each recording to
// %APPDATA%\typed\recordings when TYPED_SAVE_AUDIO is set. It is off by
// default; the files let cmd/sttprobe replay real speech to compare
// speech-to-text engines.
func openSessionRecording() io.WriteCloser {
	if os.Getenv("TYPED_SAVE_AUDIO") == "" {
		return nil
	}
	dir := filepath.Join(os.Getenv("APPDATA"), "typed", "recordings")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("[session] recording dir: %v", err)
		return nil
	}
	path := filepath.Join(dir, time.Now().Format("20060102-150405")+".wav")
	w, err := audio.CreateWAV(path)
	if err != nil {
		log.Printf("[session] recording file: %v", err)
		return nil
	}
	log.Printf("[session] saving audio to %s", path)
	return w
}

// teeWriter sends audio to the transport and keeps a best-effort copy.
type teeWriter struct {
	primary io.Writer
	copy    io.Writer
}

func (t *teeWriter) Write(p []byte) (int, error) {
	n, err := t.primary.Write(p)
	if n > 0 {
		_, _ = t.copy.Write(p[:n])
	}
	return n, err
}
