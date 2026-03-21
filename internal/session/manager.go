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
	Idle      State = iota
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
	onError       func(error) // called when session ends with error (for user notification)
	cancelSession context.CancelFunc
	sessionDone   chan struct{} // closed when the session goroutine exits

	// Overridable for testing
	startSession func(ctx context.Context) error
	stopSession  func()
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
	m.stopSession = m.defaultStopSession
	return m
}

// State returns the current session state.
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

func (m *Manager) setState(s State) {
	m.state = s
	if m.onStateChange != nil {
		m.onStateChange(s)
	}
}

// Toggle starts or stops recording based on the current state.
func (m *Manager) Toggle(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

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
				return ErrBusy
			}
		}

		sessionCtx, cancel := context.WithCancel(ctx)
		m.cancelSession = cancel
		m.sessionDone = make(chan struct{})
		m.setState(Recording)

		go func() {
			err := m.startSession(sessionCtx)

			m.mu.Lock()
			m.setState(Idle)
			close(m.sessionDone)
			m.mu.Unlock()

			if err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("[session error] %v", err)
				if m.onError != nil {
					m.onError(err)
				}
			}
		}()

		return nil

	case Recording:
		m.setState(Stopping)
		go func() {
			m.stopSession()
		}()
		return nil

	case Stopping:
		return ErrBusy

	default:
		return fmt.Errorf("unknown state: %v", m.state)
	}
}

// Shutdown stops any active session.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	if m.cancelSession != nil {
		m.cancelSession()
	}
	m.mu.Unlock()
}

func (m *Manager) defaultStartSession(ctx context.Context) error {
	// 1. Create a cancellable context so Deepgram errors can stop the session
	sessionCtx, sessionCancel := context.WithCancel(ctx)
	defer sessionCancel()

	// 2. Deepgram handler with error callback to cancel session
	handler := deepgram.NewHandler(m.renderer, os.Stderr)
	handler.OnError = func() {
		log.Println("[session] Deepgram error → stopping session")
		sessionCancel()
	}

	// 3. Deepgram client — use sessionCtx so cancellation closes the WebSocket
	dgClient, err := deepgram.NewClient(sessionCtx, handler)
	if err != nil {
		return fmt.Errorf("deepgram client: %w", err)
	}
	defer dgClient.Finish()

	// 4. Connect
	if !dgClient.Connect() {
		return fmt.Errorf("failed to connect to Deepgram")
	}

	// 5. Audio channel
	audioCh := make(chan []byte, 64)

	// 6. Microphone capture
	mic, err := audio.NewCapture()
	if err != nil {
		return fmt.Errorf("audio capture: %w", err)
	}
	defer mic.Close()

	// 7. errgroup goroutine management
	g, egCtx := errgroup.WithContext(sessionCtx)

	g.Go(func() error {
		defer close(audioCh)
		return mic.StreamTo(egCtx, audioCh)
	})

	g.Go(func() error {
		return drainToWriter(egCtx, audioCh, dgClient)
	})

	// 8. Wait
	if err := g.Wait(); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "[error] %v\n", err)
	}

	// 9. Log dropped frames
	if dropped := mic.DroppedFrames(); dropped > 0 {
		fmt.Fprintf(os.Stderr, "[warning] dropped %d audio frames\n", dropped)
	}

	// 10. Finalize
	finalizeWithTimeout(dgClient, handler.Done(), 2*time.Second)

	return nil
}

func (m *Manager) defaultStopSession() {
	m.mu.Lock()
	cancel := m.cancelSession
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// drainToWriter reads audio chunks from audioCh and writes them to w.
func drainToWriter(ctx context.Context, audioCh <-chan []byte, w io.Writer) error {
	for {
		select {
		case chunk, ok := <-audioCh:
			if !ok {
				return nil
			}
			if _, err := w.Write(chunk); err != nil {
				return fmt.Errorf("websocket write: %w", err)
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// finalizer is an interface for types that support Finalize.
type finalizer interface {
	Finalize() error
}

// finalizeWithTimeout calls f.Finalize() and waits for done to close.
func finalizeWithTimeout(f finalizer, done <-chan struct{}, timeout time.Duration) {
	ch := make(chan struct{})
	go func() {
		f.Finalize()
		<-done
		close(ch)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		fmt.Fprintln(os.Stderr, "[warning] finalize timeout, proceeding with shutdown")
	}
}
