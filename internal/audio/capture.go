package audio

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/gen2brain/malgo"
)

const (
	sampleRate = 16000
	channels   = 1
)

// Capture manages microphone audio capture via malgo (MiniAudio).
type Capture struct {
	ctx           *malgo.AllocatedContext
	droppedFrames atomic.Int64
	levelMu       sync.RWMutex
	onLevel       func(float64)
	onStarted     func()
}

// ErrMicUnavailable means no usable capture device could be opened, e.g. no
// microphone is connected or audio redirection is off in a remote session.
var ErrMicUnavailable = errors.New("microphone unavailable")

// SetStartedCallback registers a callback fired once the device is capturing.
func (c *Capture) SetStartedCallback(onStarted func()) {
	c.onStarted = onStarted
}

// NewCapture initializes a malgo context.
func NewCapture() (*Capture, error) {
	mctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, fmt.Errorf("malgo init: %w", err)
	}
	return &Capture{ctx: mctx}, nil
}

// DroppedFrames returns the number of audio frames dropped due to channel backpressure.
func (c *Capture) DroppedFrames() int64 {
	return c.droppedFrames.Load()
}

// SetLevelCallback registers a best-effort callback for normalized capture levels.
func (c *Capture) SetLevelCallback(onLevel func(float64)) {
	c.levelMu.Lock()
	c.onLevel = onLevel
	c.levelMu.Unlock()
}

// trySend attempts a non-blocking send of a copy of data to ch.
// Returns false if the data is empty or the channel is full.
// Increments counter when the channel is full.
func trySend(ch chan<- []byte, data []byte, counter *atomic.Int64) bool {
	if len(data) == 0 {
		return false
	}

	// Copy data to avoid mutation by caller
	copied := make([]byte, len(data))
	copy(copied, data)

	select {
	case ch <- copied:
		return true
	default:
		counter.Add(1)
		return false
	}
}

// StreamTo captures audio from the default microphone and sends PCM data
// as copied byte slices to audioCh. It blocks until ctx is cancelled.
// After ctx.Done, it calls device.Stop() then device.Uninit() before returning,
// ensuring no further sends to audioCh occur after return.
func (c *Capture) StreamTo(ctx context.Context, audioCh chan<- []byte) error {
	deviceConfig := malgo.DefaultDeviceConfig(malgo.Capture)
	deviceConfig.Capture.Format = malgo.FormatS16
	deviceConfig.Capture.Channels = channels
	deviceConfig.SampleRate = sampleRate
	deviceConfig.PeriodSizeInMilliseconds = 20
	deviceConfig.Periods = 3

	onRecvFrames := func(_, pSample []byte, framecount uint32) {
		c.handleRecvFrames(audioCh, pSample)
	}

	deviceCallbacks := malgo.DeviceCallbacks{
		Data: onRecvFrames,
	}

	device, err := malgo.InitDevice(c.ctx.Context, deviceConfig, deviceCallbacks)
	if err != nil {
		return fmt.Errorf("%w: device init: %v", ErrMicUnavailable, err)
	}

	if err := device.Start(); err != nil {
		device.Uninit()
		return fmt.Errorf("%w: device start: %v", ErrMicUnavailable, err)
	}
	if c.onStarted != nil {
		c.onStarted()
	}

	// Validate sample rate after device start
	if actualRate := device.SampleRate(); actualRate != sampleRate {
		fmt.Printf("[warning] expected sample rate %d, got %d\n", sampleRate, actualRate)
	}

	fmt.Println("[mic] Capturing audio... (Ctrl+C to stop)")

	<-ctx.Done()

	device.Stop()
	device.Uninit()
	return ctx.Err()
}

func (c *Capture) handleRecvFrames(audioCh chan<- []byte, pSample []byte) {
	trySend(audioCh, pSample, &c.droppedFrames)

	// This callback runs synchronously on the capture callback path.
	// Keep it trivial and non-blocking; do not add goroutine fanout here.
	if onLevel := c.levelCallback(); onLevel != nil {
		onLevel(LevelFromPCM16(pSample))
	}
}

func (c *Capture) levelCallback() func(float64) {
	c.levelMu.RLock()
	defer c.levelMu.RUnlock()
	return c.onLevel
}

// Close frees the malgo context.
func (c *Capture) Close() {
	_ = c.ctx.Uninit()
	c.ctx.Free()
}
