package session

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nicewook/typed/internal/deepgram"
)

type assertErr string

func (e assertErr) Error() string { return string(e) }

func TestNewManager_InitialState(t *testing.T) {
	var stateChanges []State
	var mu sync.Mutex

	m := NewManager(nil, func(s State) {
		mu.Lock()
		stateChanges = append(stateChanges, s)
		mu.Unlock()
	}, nil)

	if m.State() != Idle {
		t.Errorf("expected initial state Idle, got %v", m.State())
	}
}

func TestState_String(t *testing.T) {
	tests := []struct {
		state State
		want  string
	}{
		{Idle, "Idle"},
		{Recording, "Recording"},
		{Stopping, "Stopping"},
	}
	for _, tt := range tests {
		if got := tt.state.String(); got != tt.want {
			t.Errorf("State(%d).String() = %q, want %q", tt.state, got, tt.want)
		}
	}
}

func TestManager_Toggle_IdleToRecording(t *testing.T) {
	var stateChanges []State
	var mu sync.Mutex

	var startCalled atomic.Bool
	m := NewManager(nil, func(s State) {
		mu.Lock()
		stateChanges = append(stateChanges, s)
		mu.Unlock()
	}, nil)

	// Inject a mock start function
	m.startSession = func(ctx context.Context) error {
		startCalled.Store(true)
		// Simulate a running session by blocking until context is done
		<-ctx.Done()
		return nil
	}

	ctx := context.Background()
	err := m.Toggle(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Give goroutine time to start
	time.Sleep(50 * time.Millisecond)

	if !startCalled.Load() {
		t.Error("expected startSession to be called")
	}
	if m.State() != Recording {
		t.Errorf("expected Recording state, got %v", m.State())
	}
}

func TestManager_Toggle_RecordingToIdle(t *testing.T) {
	var stateChanges []State
	var mu sync.Mutex

	m := NewManager(nil, func(s State) {
		mu.Lock()
		stateChanges = append(stateChanges, s)
		mu.Unlock()
	}, nil)

	stopped := make(chan struct{})
	m.startSession = func(ctx context.Context) error {
		<-stopped
		return nil
	}
	stopRequested := make(chan struct{}, 1)
	m.stopSession = func() {
		stopRequested <- struct{}{}
		close(stopped)
	}

	// Start recording
	ctx := context.Background()
	_ = m.Toggle(ctx)
	time.Sleep(50 * time.Millisecond)

	// Stop recording
	err := m.Toggle(ctx)
	if err != nil {
		t.Fatalf("unexpected error stopping: %v", err)
	}

	select {
	case <-stopRequested:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected graceful stop to be requested")
	}

	time.Sleep(100 * time.Millisecond)

	if m.State() != Idle {
		t.Errorf("expected Idle state after stop, got %v", m.State())
	}
}

func TestManager_Toggle_WhileStopping(t *testing.T) {
	m := NewManager(nil, func(s State) {}, nil)
	m.setState(Stopping)

	err := m.Toggle(context.Background())
	if err != ErrBusy {
		t.Errorf("expected ErrBusy, got %v", err)
	}
}

func TestManager_Shutdown_WaitsForSessionDone(t *testing.T) {
	m := NewManager(nil, nil, nil)
	sessionFinished := make(chan struct{})
	stopRequested := make(chan struct{}, 1)

	m.startSession = func(ctx context.Context) error {
		<-sessionFinished
		return nil
	}
	m.stopSession = func() {
		stopRequested <- struct{}{}
	}

	if err := m.Toggle(context.Background()); err != nil {
		t.Fatalf("start toggle failed: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		errCh <- m.Shutdown(ctx)
	}()

	select {
	case <-stopRequested:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected graceful stop request")
	}

	select {
	case err := <-errCh:
		t.Fatalf("shutdown returned early: %v", err)
	default:
	}

	close(sessionFinished)

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("expected nil shutdown error, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown did not return after session completion")
	}
}

func TestManager_Shutdown_TimeoutAbortsSession(t *testing.T) {
	m := NewManager(nil, nil, nil)
	m.state = Recording
	m.sessionDone = make(chan struct{})
	stopRequested := 0
	aborted := 0
	m.stopSession = func() { stopRequested++ }
	m.abortSession = func() { aborted++ }

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := m.Shutdown(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
	if stopRequested != 1 {
		t.Fatalf("expected 1 graceful stop request, got %d", stopRequested)
	}
	if aborted != 1 {
		t.Fatalf("expected 1 abort request, got %d", aborted)
	}
}

// --- drainToWriter tests (moved from cmd/typed/main_test.go) ---

type mockWriter struct {
	mu       sync.Mutex
	chunks   [][]byte
	writeErr error
}

func (m *mockWriter) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.writeErr != nil {
		return 0, m.writeErr
	}
	cp := make([]byte, len(p))
	copy(cp, p)
	m.chunks = append(m.chunks, cp)
	return len(p), nil
}

type fakeCapture struct {
	streamFn func(ctx context.Context, audioCh chan<- []byte) error
}

func (f *fakeCapture) StreamTo(ctx context.Context, audioCh chan<- []byte) error {
	return f.streamFn(ctx, audioCh)
}

func (f *fakeCapture) DroppedFrames() int64 { return 0 }
func (f *fakeCapture) Close()               {}

type fakeLevelCapture struct {
	fakeCapture
	levelCallback func(float64)
}

func (f *fakeLevelCapture) SetLevelCallback(onLevel func(float64)) {
	f.levelCallback = onLevel
}

type fakeLiveSession struct {
	connectOK  bool
	writeFn    func([]byte) (int, error)
	finalizeFn func() error
	finishFn   func()
	done       chan struct{}
}

func (f *fakeLiveSession) Connect() bool {
	return f.connectOK
}

func (f *fakeLiveSession) Write(p []byte) (int, error) {
	if f.writeFn != nil {
		return f.writeFn(p)
	}
	return len(p), nil
}

func (f *fakeLiveSession) Finalize() error {
	if f.finalizeFn != nil {
		return f.finalizeFn()
	}
	return nil
}

func (f *fakeLiveSession) Finish() {
	if f.finishFn != nil {
		f.finishFn()
	}
}

func (f *fakeLiveSession) Done() <-chan struct{} {
	if f.done == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return f.done
}

func TestDrainToWriter_WritesAllChunks(t *testing.T) {
	w := &mockWriter{}
	ch := make(chan []byte, 3)
	ch <- []byte("chunk1")
	ch <- []byte("chunk2")
	ch <- []byte("chunk3")
	close(ch)

	err := drainToWriter(ch, w)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.chunks) != 3 {
		t.Fatalf("expected 3 chunks, got %d", len(w.chunks))
	}
}

func TestDefaultStartSession_WriteFailureUnwindsCapture(t *testing.T) {
	m := NewManager(nil, nil, nil)
	writeErr := errors.New("write failed")

	m.newCapture = func() (captureDevice, error) {
		return &fakeCapture{
			streamFn: func(ctx context.Context, audioCh chan<- []byte) error {
				select {
				case audioCh <- []byte("chunk"):
				case <-ctx.Done():
					return ctx.Err()
				}
				<-ctx.Done()
				return ctx.Err()
			},
		}, nil
	}

	m.newLiveSession = func(ctx context.Context, renderer deepgram.TranscriptRenderer, errWriter io.Writer, onError func(error)) (liveSession, error) {
		return &fakeLiveSession{
			connectOK: true,
			writeFn: func([]byte) (int, error) {
				return 0, writeErr
			},
		}, nil
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- m.defaultStartSession(context.Background())
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, writeErr) {
			t.Fatalf("expected write error, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("defaultStartSession did not return after websocket write failure")
	}
}

func TestDefaultStartSession_InstallsLevelCallbackWhenCaptureSupportsIt(t *testing.T) {
	m := NewManager(nil, nil, nil)
	levelCalls := 0
	capture := &fakeLevelCapture{}
	capture.streamFn = func(ctx context.Context, audioCh chan<- []byte) error {
		if capture.levelCallback == nil {
			return assertErr("expected level callback before stream start")
		}
		capture.levelCallback(0.42)
		return nil
	}

	m.SetLevelCallback(func(level float64) {
		levelCalls++
	})
	m.newCapture = func() (captureDevice, error) {
		return capture, nil
	}
	m.newLiveSession = func(ctx context.Context, renderer deepgram.TranscriptRenderer, errWriter io.Writer, onError func(error)) (liveSession, error) {
		done := make(chan struct{})
		close(done)
		return &fakeLiveSession{
			connectOK: true,
			done:      done,
		}, nil
	}

	if err := m.defaultStartSession(context.Background()); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if levelCalls != 1 {
		t.Fatalf("expected installed level callback to be used once, got %d", levelCalls)
	}
}

func TestManager_ImmediateStop_StillFinalizesGracefully(t *testing.T) {
	m := NewManager(nil, nil, nil)
	startGate := make(chan struct{})
	finalizeCalled := make(chan struct{}, 1)

	m.newCapture = func() (captureDevice, error) {
		return &fakeCapture{
			streamFn: func(ctx context.Context, audioCh chan<- []byte) error {
				<-ctx.Done()
				return ctx.Err()
			},
		}, nil
	}

	m.newLiveSession = func(ctx context.Context, renderer deepgram.TranscriptRenderer, errWriter io.Writer, onError func(error)) (liveSession, error) {
		done := make(chan struct{})
		close(done)
		return &fakeLiveSession{
			connectOK: true,
			finalizeFn: func() error {
				finalizeCalled <- struct{}{}
				return nil
			},
			done: done,
		}, nil
	}

	defaultStart := m.defaultStartSession
	m.startSession = func(ctx context.Context) error {
		<-startGate
		return defaultStart(ctx)
	}

	if err := m.Toggle(context.Background()); err != nil {
		t.Fatalf("start toggle failed: %v", err)
	}
	if err := m.Toggle(context.Background()); err != nil {
		t.Fatalf("stop toggle failed: %v", err)
	}

	close(startGate)

	select {
	case <-finalizeCalled:
	case <-time.After(time.Second):
		t.Fatal("expected immediate stop to retain graceful finalize")
	}
}

// --- finalizeWithTimeout tests (moved from cmd/typed/main_test.go) ---

type mockFinalizer struct {
	finalizeCalled bool
	finalizeDelay  time.Duration
}

func (m *mockFinalizer) Finalize() error {
	if m.finalizeDelay > 0 {
		time.Sleep(m.finalizeDelay)
	}
	m.finalizeCalled = true
	return nil
}

func TestFinalizeWithTimeout_Completes(t *testing.T) {
	f := &mockFinalizer{}
	done := make(chan struct{})
	close(done)

	start := time.Now()
	finalizeWithTimeout(f, done, 2*time.Second)
	if time.Since(start) > 500*time.Millisecond {
		t.Error("expected fast return")
	}
}

func TestFinalizeWithTimeout_TimesOut(t *testing.T) {
	f := &mockFinalizer{finalizeDelay: 10 * time.Second}
	done := make(chan struct{})

	timeout := 100 * time.Millisecond
	start := time.Now()
	finalizeWithTimeout(f, done, timeout)
	elapsed := time.Since(start)
	if elapsed < timeout || elapsed > 2*time.Second {
		t.Errorf("expected timeout around %v, got %v", timeout, elapsed)
	}
}
