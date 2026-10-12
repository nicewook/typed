package session

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/nicewook/typed/internal/deepgram"
)

// sessionRenderer records the per-recording hooks.
type sessionRenderer struct {
	mu     sync.Mutex
	events []string
}

func (r *sessionRenderer) RenderInterim(string) {}
func (r *sessionRenderer) RenderFinal(text string) {
	r.mu.Lock()
	r.events = append(r.events, "final:"+text)
	r.mu.Unlock()
}
func (r *sessionRenderer) BeginSession() {
	r.mu.Lock()
	r.events = append(r.events, "begin")
	r.mu.Unlock()
}
func (r *sessionRenderer) EndSession() {
	r.mu.Lock()
	r.events = append(r.events, "end")
	r.mu.Unlock()
}

func streamUntilStopped(ctx context.Context, audioCh chan<- []byte) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case audioCh <- []byte("pcm"):
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestDefaultStartSession_StalledWriteStillEndsWithinDeadline(t *testing.T) {
	old := stopDeadline
	stopDeadline = 150 * time.Millisecond
	t.Cleanup(func() { stopDeadline = old })

	m := NewManager(nil, nil, nil)
	stuck := make(chan struct{})
	t.Cleanup(func() { close(stuck) })
	m.newCapture = func() (captureDevice, error) {
		return &fakeCapture{streamFn: streamUntilStopped}, nil
	}
	m.newLiveSession = func(ctx context.Context, _ deepgram.TranscriptRenderer, _ io.Writer, _ func(error)) (liveSession, error) {
		return &fakeLiveSession{
			connectOK: true,
			writeFn: func(p []byte) (int, error) {
				<-stuck // the network never accepts the write
				return len(p), nil
			},
			finishFn: func() { <-stuck }, // Stop needs the same lock as Write
		}, nil
	}

	if err := m.Toggle(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	start := time.Now()
	if err := m.Toggle(context.Background()); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(stopDeadline + finalizeTimeout + finishTimeout + time.Second)
	for m.State() != Idle {
		select {
		case <-deadline:
			t.Fatalf("session still %v after %v; stalled write blocked stop", m.State(), time.Since(start))
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestDefaultStartSession_ReadyFiresAfterConnectAndCapture(t *testing.T) {
	m := NewManager(nil, nil, nil)
	var order []string
	var mu sync.Mutex
	note := func(s string) { mu.Lock(); order = append(order, s); mu.Unlock() }

	m.SetReadyCallback(func() { note("ready") })
	m.newLiveSession = func(ctx context.Context, _ deepgram.TranscriptRenderer, _ io.Writer, _ func(error)) (liveSession, error) {
		return &fakeLiveSession{connectOK: true}, nil
	}
	m.newCapture = func() (captureDevice, error) {
		note("capture")
		return &fakeCapture{streamFn: func(ctx context.Context, audioCh chan<- []byte) error { return nil }}, nil
	}

	if err := m.defaultStartSession(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(order) != 2 || order[0] != "capture" || order[1] != "ready" {
		t.Fatalf("expected ready after capture setup, got %v", order)
	}
}

func TestDefaultStartSession_NoReadyWhenConnectFails(t *testing.T) {
	m := NewManager(nil, nil, nil)
	ready := false
	m.SetReadyCallback(func() { ready = true })
	m.newLiveSession = func(ctx context.Context, _ deepgram.TranscriptRenderer, _ io.Writer, _ func(error)) (liveSession, error) {
		return &fakeLiveSession{connectOK: false}, nil
	}
	if err := m.defaultStartSession(context.Background()); err == nil {
		t.Fatal("expected connect error")
	}
	if ready {
		t.Fatal("ready must not fire when Deepgram never connected")
	}
}

func TestDefaultStartSession_EndSessionRunsAfterFinalTranscripts(t *testing.T) {
	r := &sessionRenderer{}
	m := NewManager(r, nil, nil)
	m.newCapture = func() (captureDevice, error) {
		return &fakeCapture{streamFn: func(ctx context.Context, audioCh chan<- []byte) error { return nil }}, nil
	}
	m.newLiveSession = func(ctx context.Context, renderer deepgram.TranscriptRenderer, _ io.Writer, _ func(error)) (liveSession, error) {
		flushed := make(chan struct{})
		return &fakeLiveSession{
			connectOK: true,
			finalizeFn: func() error {
				renderer.RenderFinal("마지막")
				close(flushed)
				return nil
			},
			done: flushed,
		}, nil
	}

	if err := m.defaultStartSession(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	want := []string{"begin", "final:마지막", "end"}
	if len(r.events) != len(want) {
		t.Fatalf("expected %v, got %v", want, r.events)
	}
	for i := range want {
		if r.events[i] != want[i] {
			t.Fatalf("expected %v, got %v", want, r.events)
		}
	}
}

func TestDefaultStartSession_EndSessionAlsoRunsOnConnectFailure(t *testing.T) {
	r := &sessionRenderer{}
	m := NewManager(r, nil, nil)
	m.newLiveSession = func(ctx context.Context, _ deepgram.TranscriptRenderer, _ io.Writer, _ func(error)) (liveSession, error) {
		return &fakeLiveSession{connectOK: false}, nil
	}
	_ = m.defaultStartSession(context.Background())
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.events) != 2 || r.events[0] != "begin" || r.events[1] != "end" {
		t.Fatalf("expected begin/end even on failure, got %v", r.events)
	}
}

// startedCapture reports when the device really started, like audio.Capture.
type startedCapture struct {
	fakeCapture
	onStarted func()
}

func (s *startedCapture) SetStartedCallback(f func()) { s.onStarted = f }

func TestDefaultStartSession_MicFailureSkipsReadyAndFinalize(t *testing.T) {
	m := NewManager(nil, nil, nil)
	ready, finalized := false, false
	m.SetReadyCallback(func() { ready = true })
	m.newLiveSession = func(ctx context.Context, _ deepgram.TranscriptRenderer, _ io.Writer, _ func(error)) (liveSession, error) {
		return &fakeLiveSession{connectOK: true, finalizeFn: func() error { finalized = true; return nil }}, nil
	}
	m.newCapture = func() (captureDevice, error) {
		return &startedCapture{fakeCapture: fakeCapture{streamFn: func(context.Context, chan<- []byte) error {
			return errMicTest // device init fails before start
		}}}, nil
	}

	err := m.defaultStartSession(context.Background())
	if err != errMicTest {
		t.Fatalf("expected mic error, got %v", err)
	}
	if ready {
		t.Fatal("ready (start sound) must not fire when the mic never started")
	}
	if finalized {
		t.Fatal("finalize must be skipped when no audio was sent")
	}
}

func TestDefaultStartSession_ReadyFiresWhenDeviceStarts(t *testing.T) {
	m := NewManager(nil, nil, nil)
	ready := make(chan struct{}, 1)
	m.SetReadyCallback(func() { ready <- struct{}{} })
	m.newLiveSession = func(ctx context.Context, _ deepgram.TranscriptRenderer, _ io.Writer, _ func(error)) (liveSession, error) {
		return &fakeLiveSession{connectOK: true}, nil
	}
	sc := &startedCapture{}
	sc.streamFn = func(ctx context.Context, audioCh chan<- []byte) error {
		select {
		case <-ready:
			t.Error("ready fired before the device started")
		default:
		}
		sc.onStarted()
		return nil
	}
	m.newCapture = func() (captureDevice, error) { return sc, nil }

	if err := m.defaultStartSession(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ready:
	default:
		t.Fatal("expected ready once the device started")
	}
}

var errMicTest = assertErr("mic init failed")
