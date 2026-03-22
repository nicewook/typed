package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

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

func (m *Manager) defaultStartSession(ctx context.Context) error {
	captureCtx, stopCapture := context.WithCancel(ctx)
	sessionCtx, abortTransport := context.WithCancel(ctx)

	var stopOnce sync.Once
	stopCaptureGracefully := func() {
		stopOnce.Do(stopCapture)
	}
	var abortOnce sync.Once
	abortSession := func() {
		stopCaptureGracefully()
		abortOnce.Do(abortTransport)
	}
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
	defer dgSession.Finish()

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

	g := new(errgroup.Group)

	g.Go(func() error {
		defer close(audioCh)
		return mic.StreamTo(captureCtx, audioCh)
	})

	g.Go(func() error {
		err := drainToWriter(audioCh, dgSession)
		if err != nil && !errors.Is(err, context.Canceled) {
			abortSession()
		}
		return err
	})

	waitErr := g.Wait()
	if waitErr != nil && !errors.Is(waitErr, context.Canceled) {
		recordSessionError(waitErr)
	}

	if dropped := mic.DroppedFrames(); dropped > 0 {
		fmt.Fprintf(os.Stderr, "[warning] dropped %d audio frames\n", dropped)
	}

	if sessionCtx.Err() == nil {
		finalizeWithTimeout(dgSession, dgSession.Done(), 2*time.Second)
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
	return &deepgramLiveSession{client: client, done: handler.Done()}, nil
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
