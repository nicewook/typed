package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/nicewook/typed/internal/audio"
	"github.com/nicewook/typed/internal/deepgram"
	"github.com/nicewook/typed/internal/display"
)

func main() {
	// Validate API key
	if os.Getenv("DEEPGRAM_API_KEY") == "" {
		fmt.Fprintln(os.Stderr, "error: DEEPGRAM_API_KEY environment variable is not set")
		os.Exit(1)
	}

	// Context with cancellation for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Ctrl+C / SIGTERM handling
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	// 1. Display
	renderer := display.NewConsoleRenderer()

	// 2. Deepgram client
	handler := deepgram.NewHandler(renderer)
	dgClient, err := deepgram.NewClient(ctx, handler)
	if err != nil {
		fmt.Fprintf(os.Stderr, "deepgram client error: %v\n", err)
		os.Exit(1)
	}
	if !dgClient.Connect() {
		fmt.Fprintln(os.Stderr, "failed to connect to Deepgram")
		os.Exit(1)
	}
	defer dgClient.Stop()

	// 3. Audio capture
	mic, err := audio.NewCapture()
	if err != nil {
		fmt.Fprintf(os.Stderr, "audio capture error: %v\n", err)
		os.Exit(1)
	}
	defer mic.Close()

	// Stream mic → Deepgram in a goroutine
	errCh := make(chan error, 1)
	go func() {
		errCh <- mic.StreamTo(ctx, dgClient)
	}()

	// Wait for signal or error
	select {
	case sig := <-sigCh:
		fmt.Printf("\n[shutdown] Received %v, stopping...\n", sig)
	case err := <-errCh:
		if err != nil {
			fmt.Fprintf(os.Stderr, "audio stream error: %v\n", err)
		}
	}

	cancel()
}
