package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// mockWriter records Write calls and can optionally return an error.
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

// mockFinalizer tracks Finalize calls and can simulate slow finalization.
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

func TestRun_MissingAPIKey(t *testing.T) {
	t.Setenv("DEEPGRAM_API_KEY", "")

	err := run()
	if err == nil {
		t.Fatal("expected error when DEEPGRAM_API_KEY is empty, got nil")
	}
	if !errors.Is(err, errMissingAPIKey) {
		t.Errorf("expected errMissingAPIKey, got: %v", err)
	}
}

func TestDrainToWriter_WritesAllChunks(t *testing.T) {
	w := &mockWriter{}
	ch := make(chan []byte, 3)

	ch <- []byte("chunk1")
	ch <- []byte("chunk2")
	ch <- []byte("chunk3")
	close(ch)

	ctx := context.Background()
	err := drainToWriter(ctx, ch, w)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.chunks) != 3 {
		t.Fatalf("expected 3 Write calls, got %d", len(w.chunks))
	}
	for i, expected := range []string{"chunk1", "chunk2", "chunk3"} {
		if string(w.chunks[i]) != expected {
			t.Errorf("chunk[%d] = %q, want %q", i, w.chunks[i], expected)
		}
	}
}

func TestDrainToWriter_ChannelClose(t *testing.T) {
	w := &mockWriter{}
	ch := make(chan []byte)
	close(ch)

	ctx := context.Background()
	err := drainToWriter(ctx, ch, w)
	if err != nil {
		t.Fatalf("expected nil error on channel close, got: %v", err)
	}
}

func TestDrainToWriter_WriteError(t *testing.T) {
	sentinel := fmt.Errorf("disk full")
	w := &mockWriter{writeErr: sentinel}
	ch := make(chan []byte, 1)
	ch <- []byte("data")

	ctx := context.Background()
	err := drainToWriter(ctx, ch, w)
	if err == nil {
		t.Fatal("expected error from writer, got nil")
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("expected wrapped sentinel error, got: %v", err)
	}
}

func TestDrainToWriter_ContextCancel(t *testing.T) {
	w := &mockWriter{}
	ch := make(chan []byte) // unbuffered, will block

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	err := drainToWriter(ctx, ch, w)
	if err == nil {
		t.Fatal("expected context error, got nil")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got: %v", err)
	}
}

func TestFinalizeWithTimeout_Completes(t *testing.T) {
	f := &mockFinalizer{}
	done := make(chan struct{})
	close(done) // already done

	start := time.Now()
	finalizeWithTimeout(f, done, 2*time.Second)
	elapsed := time.Since(start)

	if elapsed > 500*time.Millisecond {
		t.Errorf("expected fast return, took %v", elapsed)
	}
}

func TestFinalizeWithTimeout_TimesOut(t *testing.T) {
	f := &mockFinalizer{finalizeDelay: 10 * time.Second}
	done := make(chan struct{}) // never closed

	timeout := 100 * time.Millisecond
	start := time.Now()
	finalizeWithTimeout(f, done, timeout)
	elapsed := time.Since(start)

	if elapsed < timeout {
		t.Errorf("expected at least %v delay, got %v", timeout, elapsed)
	}
	if elapsed > 2*time.Second {
		t.Errorf("expected timeout around %v, took %v", timeout, elapsed)
	}
}
