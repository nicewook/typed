package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/nicewook/typed/internal/audio"
	"github.com/nicewook/typed/internal/deepgram"
	"github.com/nicewook/typed/internal/display"
)

var errMissingAPIKey = errors.New("DEEPGRAM_API_KEY environment variable is not set")

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	// 1. API key validation
	if os.Getenv("DEEPGRAM_API_KEY") == "" {
		return errMissingAPIKey
	}

	// 2. Signal context for graceful shutdown
	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 3. Display renderer
	renderer := display.NewConsoleRenderer(os.Stdout)

	// 4. Deepgram handler
	handler := deepgram.NewHandler(renderer, os.Stderr)

	// 5. Deepgram client
	dgClient, err := deepgram.NewClient(context.Background(), handler)
	if err != nil {
		return fmt.Errorf("deepgram client: %w", err)
	}
	defer dgClient.Finish()

	// 6. Connect
	if !dgClient.Connect() {
		return fmt.Errorf("failed to connect to Deepgram")
	}

	// 7. Audio channel
	audioCh := make(chan []byte, 64)

	// 8. Microphone capture
	mic, err := audio.NewCapture()
	if err != nil {
		return fmt.Errorf("audio capture: %w", err)
	}
	defer mic.Close()

	// 9. Startup message
	fmt.Fprintln(os.Stdout, "=== typed — 실시간 음성인식 ===")
	fmt.Fprintln(os.Stdout, "마이크가 연결되었습니다. 말씀하세요. (Ctrl+C: 종료)")

	// 10. errgroup goroutine management
	g, egCtx := errgroup.WithContext(sigCtx)

	g.Go(func() error {
		defer close(audioCh)
		return mic.StreamTo(egCtx, audioCh)
	})

	g.Go(func() error {
		return drainToWriter(egCtx, audioCh, dgClient)
	})

	// 11. Wait for both goroutines to finish
	if err := g.Wait(); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "[error] %v\n", err)
	}

	// 12. Log dropped frames if any
	if dropped := mic.DroppedFrames(); dropped > 0 {
		fmt.Fprintf(os.Stderr, "[warning] dropped %d audio frames due to backpressure\n", dropped)
	}

	// 13. Finalize with timeout
	finalizeWithTimeout(dgClient, handler.Done(), 2*time.Second)

	return nil
}

// drainToWriter reads audio chunks from audioCh and writes them to w.
// It returns nil when the channel is closed, or ctx.Err() when the context is cancelled.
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

// finalizeWithTimeout calls f.Finalize() and waits for done to close,
// with a timeout safety net. If the finalize+done sequence doesn't complete
// within the timeout, it logs a warning and proceeds.
func finalizeWithTimeout(f finalizer, done <-chan struct{}, timeout time.Duration) {
	ch := make(chan struct{})
	go func() {
		f.Finalize()
		<-done
		close(ch)
	}()
	select {
	case <-ch:
		// Normal completion
	case <-time.After(timeout):
		fmt.Fprintln(os.Stderr, "[warning] finalize timeout, proceeding with shutdown")
	}
}
