package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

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

	startCalled := false
	m := NewManager(nil, func(s State) {
		mu.Lock()
		stateChanges = append(stateChanges, s)
		mu.Unlock()
	}, nil)

	// Inject a mock start function
	m.startSession = func(ctx context.Context) error {
		startCalled = true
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

	if !startCalled {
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

	m.startSession = func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	}
	// Use default stopSession which calls m.cancelSession()

	// Start recording
	ctx := context.Background()
	_ = m.Toggle(ctx)
	time.Sleep(50 * time.Millisecond)

	// Stop recording
	err := m.Toggle(ctx)
	if err != nil {
		t.Fatalf("unexpected error stopping: %v", err)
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

func TestDrainToWriter_WritesAllChunks(t *testing.T) {
	w := &mockWriter{}
	ch := make(chan []byte, 3)
	ch <- []byte("chunk1")
	ch <- []byte("chunk2")
	ch <- []byte("chunk3")
	close(ch)

	err := drainToWriter(context.Background(), ch, w)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.chunks) != 3 {
		t.Fatalf("expected 3 chunks, got %d", len(w.chunks))
	}
}

func TestDrainToWriter_ContextCancel(t *testing.T) {
	w := &mockWriter{}
	ch := make(chan []byte)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := drainToWriter(ctx, ch, w)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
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
