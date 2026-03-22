package audio

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTrySend_Available(t *testing.T) {
	ch := make(chan []byte, 1)
	var counter atomic.Int64
	data := []byte{1, 2, 3}

	ok := trySend(ch, data, &counter)
	if !ok {
		t.Fatal("expected trySend to return true when channel has capacity")
	}

	received := <-ch
	if len(received) != 3 || received[0] != 1 || received[1] != 2 || received[2] != 3 {
		t.Errorf("expected [1 2 3], got %v", received)
	}
}

func TestTrySend_Full(t *testing.T) {
	ch := make(chan []byte, 1)
	ch <- []byte{0} // fill the channel
	var counter atomic.Int64
	data := []byte{1, 2, 3}

	ok := trySend(ch, data, &counter)
	if ok {
		t.Fatal("expected trySend to return false when channel is full")
	}
}

func TestTrySend_Full_IncrementsCounter(t *testing.T) {
	ch := make(chan []byte, 1)
	ch <- []byte{0} // fill the channel
	var counter atomic.Int64
	data := []byte{1, 2, 3}

	trySend(ch, data, &counter)
	if counter.Load() != 1 {
		t.Errorf("expected counter to be 1, got %d", counter.Load())
	}
}

func TestTrySend_Empty(t *testing.T) {
	ch := make(chan []byte, 1)
	var counter atomic.Int64

	ok := trySend(ch, nil, &counter)
	if ok {
		t.Fatal("expected trySend to return false for nil data")
	}

	ok = trySend(ch, []byte{}, &counter)
	if ok {
		t.Fatal("expected trySend to return false for empty data")
	}

	if len(ch) != 0 {
		t.Error("expected channel to remain empty for nil/empty data")
	}
}

func TestTrySend_DataIsCopied(t *testing.T) {
	ch := make(chan []byte, 1)
	var counter atomic.Int64
	data := []byte{1, 2, 3}

	trySend(ch, data, &counter)

	// Modify original data
	data[0] = 99

	received := <-ch
	if received[0] != 1 {
		t.Errorf("expected copied data[0]=1, got %d (data was not copied)", received[0])
	}
}

func TestTrySend_OpaquePCMBytesAreCopiedAsIs(t *testing.T) {
	ch := make(chan []byte, 1)
	var counter atomic.Int64
	data := []byte{0x34, 0x12, 0x78}

	if !trySend(ch, data, &counter) {
		t.Fatal("expected trySend to accept raw PCM bytes")
	}

	received := <-ch
	if len(received) != len(data) {
		t.Fatalf("expected copied buffer length %d, got %d", len(data), len(received))
	}
	for i := range data {
		if received[i] != data[i] {
			t.Fatalf("expected copied byte %d to match %d, got %d", i, data[i], received[i])
		}
	}
}

func TestDroppedFrames_Concurrent(t *testing.T) {
	ch := make(chan []byte) // unbuffered = always full for non-blocking send
	var counter atomic.Int64
	const goroutines = 100

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			trySend(ch, []byte{1}, &counter)
		}()
	}
	wg.Wait()

	if counter.Load() != goroutines {
		t.Errorf("expected %d dropped frames, got %d", goroutines, counter.Load())
	}
}

func TestDroppedFrames_Method(t *testing.T) {
	c := &Capture{}
	if c.DroppedFrames() != 0 {
		t.Errorf("expected 0 dropped frames initially, got %d", c.DroppedFrames())
	}
	c.droppedFrames.Add(5)
	if c.DroppedFrames() != 5 {
		t.Errorf("expected 5 dropped frames, got %d", c.DroppedFrames())
	}
}

func TestCaptureLevelCallback_DoesNotBlockAudioSend(t *testing.T) {
	ch := make(chan []byte, 1)
	callbackEntered := make(chan struct{})
	releaseCallback := make(chan struct{})

	c := &Capture{}
	c.SetLevelCallback(func(level float64) {
		if level <= 0 {
			t.Errorf("expected a positive level, got %f", level)
		}
		close(callbackEntered)
		<-releaseCallback
	})

	frame := []byte{0xFF, 0x7F}
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.handleRecvFrames(ch, frame)
	}()

	select {
	case received := <-ch:
		if len(received) != len(frame) {
			t.Fatalf("expected copied frame length %d, got %d", len(frame), len(received))
		}
		for i := range frame {
			if received[i] != frame[i] {
				t.Fatalf("expected frame byte %d to match %d, got %d", i, frame[i], received[i])
			}
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected PCM send to complete before level callback returns")
	}

	select {
	case <-callbackEntered:
	case <-time.After(250 * time.Millisecond):
		t.Fatal("expected level callback to be entered")
	}

	close(releaseCallback)

	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected capture callback helper to finish after releasing level callback")
	}
}
