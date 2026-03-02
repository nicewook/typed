package audio

import (
	"context"
	"fmt"
	"io"

	"github.com/gen2brain/malgo"
)

const (
	sampleRate = 16000
	channels   = 1
)

// Capture manages microphone audio capture via malgo (MiniAudio).
type Capture struct {
	ctx *malgo.AllocatedContext
}

// NewCapture initializes a malgo context.
func NewCapture() (*Capture, error) {
	mctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, fmt.Errorf("malgo init: %w", err)
	}
	return &Capture{ctx: mctx}, nil
}

// StreamTo captures audio from the default microphone and writes PCM data
// directly to the provided io.Writer. It blocks until ctx is cancelled.
func (c *Capture) StreamTo(ctx context.Context, w io.Writer) error {
	deviceConfig := malgo.DefaultDeviceConfig(malgo.Duplex)
	deviceConfig.Capture.Format = malgo.FormatS16
	deviceConfig.Capture.Channels = channels
	deviceConfig.SampleRate = sampleRate
	deviceConfig.Playback.Format = malgo.FormatS16
	deviceConfig.Playback.Channels = channels
	deviceConfig.PeriodSizeInFrames = 160 // 10ms at 16kHz

	onRecvFrames := func(_, pSample []byte, framecount uint32) {
		if len(pSample) > 0 {
			w.Write(pSample)
		}
	}

	deviceCallbacks := malgo.DeviceCallbacks{
		Data: onRecvFrames,
	}

	device, err := malgo.InitDevice(c.ctx.Context, deviceConfig, deviceCallbacks)
	if err != nil {
		return fmt.Errorf("malgo device init: %w", err)
	}
	defer device.Uninit()

	if err := device.Start(); err != nil {
		return fmt.Errorf("malgo device start: %w", err)
	}
	defer device.Stop()

	fmt.Println("[mic] Capturing audio... (Ctrl+C to stop)")

	<-ctx.Done()
	return nil
}

// Close frees the malgo context.
func (c *Capture) Close() {
	_ = c.ctx.Uninit()
	c.ctx.Free()
}
