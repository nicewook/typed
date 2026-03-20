package audio

import (
	"context"
	"fmt"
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
		trySend(audioCh, pSample, &c.droppedFrames)
	}

	deviceCallbacks := malgo.DeviceCallbacks{
		Data: onRecvFrames,
	}

	device, err := malgo.InitDevice(c.ctx.Context, deviceConfig, deviceCallbacks)
	if err != nil {
		return fmt.Errorf("malgo device init: %w", err)
	}

	if err := device.Start(); err != nil {
		device.Uninit()
		return fmt.Errorf("malgo device start: %w", err)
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

// Close frees the malgo context.
func (c *Capture) Close() {
	_ = c.ctx.Uninit()
	c.ctx.Free()
}
