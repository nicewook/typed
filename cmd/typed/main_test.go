package main

import (
	"errors"
	"testing"

	"github.com/nicewook/typed/internal/overlay"
	"github.com/nicewook/typed/internal/session"
)

func TestValidateAPIKey_MissingKey(t *testing.T) {
	t.Setenv("DEEPGRAM_API_KEY", "")

	err := validateAPIKey()
	if err == nil {
		t.Fatal("expected error when DEEPGRAM_API_KEY is empty, got nil")
	}
	if !errors.Is(err, errMissingAPIKey) {
		t.Errorf("expected errMissingAPIKey, got: %v", err)
	}
}

func TestValidateAPIKey_Present(t *testing.T) {
	t.Setenv("DEEPGRAM_API_KEY", "test-key")

	err := validateAPIKey()
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
}

type fakeOverlay struct {
	showCalls  int
	hideCalls  int
	closeCalls int
	closeErr   error
	levels     []float64
}

func (f *fakeOverlay) Show() {
	f.showCalls++
}

func (f *fakeOverlay) Hide() {
	f.hideCalls++
}

func (f *fakeOverlay) SetLevel(level float64) {
	f.levels = append(f.levels, level)
}

func (f *fakeOverlay) Close() error {
	f.closeCalls++
	return f.closeErr
}

func installRuntimeTestSeams(t *testing.T, overlayCtrl overlay.Controller, overlayErr error) (startSounds, stopSounds, trayRecording, trayStopping, trayIdle *int) {
	t.Helper()

	originalNewOverlayController := newOverlayController
	originalPlayStartSound := playStartSound
	originalPlayStopSound := playStopSound
	originalSetTrayRecording := setTrayRecording
	originalSetTrayStopping := setTrayStopping
	originalSetTrayIdle := setTrayIdle

	startSounds = new(int)
	stopSounds = new(int)
	trayRecording = new(int)
	trayStopping = new(int)
	trayIdle = new(int)

	newOverlayController = func() (overlay.Controller, error) {
		return overlayCtrl, overlayErr
	}
	playStartSound = func() {
		(*startSounds)++
	}
	playStopSound = func() {
		(*stopSounds)++
	}
	setTrayRecording = func() {
		(*trayRecording)++
	}
	setTrayStopping = func() {
		(*trayStopping)++
	}
	setTrayIdle = func() {
		(*trayIdle)++
	}

	t.Cleanup(func() {
		newOverlayController = originalNewOverlayController
		playStartSound = originalPlayStartSound
		playStopSound = originalPlayStopSound
		setTrayRecording = originalSetTrayRecording
		setTrayStopping = originalSetTrayStopping
		setTrayIdle = originalSetTrayIdle
	})

	return startSounds, stopSounds, trayRecording, trayStopping, trayIdle
}

func TestNewAppRuntime_RecordingOnlyMarksTrayUntilMicIsReady(t *testing.T) {
	overlayCtrl := &fakeOverlay{}
	startSounds, stopSounds, trayRecording, trayStopping, trayIdle := installRuntimeTestSeams(t, overlayCtrl, nil)

	runtime := newAppRuntime(nil, nil)
	runtime.onStateChange(session.Recording)

	if runtime.manager == nil {
		t.Fatal("expected runtime manager")
	}
	if overlayCtrl.showCalls != 0 || *startSounds != 0 {
		t.Fatalf("overlay and start sound must wait for the mic (show=%d start=%d)", overlayCtrl.showCalls, *startSounds)
	}
	if *stopSounds != 0 {
		t.Fatalf("expected stop sound to stay unused, got %d", *stopSounds)
	}
	if *trayRecording != 1 || *trayStopping != 0 || *trayIdle != 0 {
		t.Fatalf("unexpected tray states recording=%d stopping=%d idle=%d", *trayRecording, *trayStopping, *trayIdle)
	}
}

func TestNewAppRuntime_ReadyShowsOverlayAndPlaysStartSound(t *testing.T) {
	overlayCtrl := &fakeOverlay{}
	startSounds, _, _, _, _ := installRuntimeTestSeams(t, overlayCtrl, nil)

	runtime := newAppRuntime(nil, nil)
	runtime.onStateChange(session.Recording)
	runtime.onReady()

	if overlayCtrl.showCalls != 1 {
		t.Fatalf("expected overlay show once, got %d", overlayCtrl.showCalls)
	}
	if *startSounds != 1 {
		t.Fatalf("expected start sound once, got %d", *startSounds)
	}
}

func TestNewAppRuntime_StoppingHidesOverlayAndPlaysStopSound(t *testing.T) {
	overlayCtrl := &fakeOverlay{}
	startSounds, stopSounds, trayRecording, trayStopping, trayIdle := installRuntimeTestSeams(t, overlayCtrl, nil)

	runtime := newAppRuntime(nil, nil)
	runtime.onStateChange(session.Recording)
	runtime.onReady()
	runtime.onStateChange(session.Stopping)

	if overlayCtrl.showCalls != 1 {
		t.Fatalf("expected overlay show to remain at one call, got %d", overlayCtrl.showCalls)
	}
	if overlayCtrl.hideCalls != 1 {
		t.Fatalf("expected overlay hide once on stopping, got %d", overlayCtrl.hideCalls)
	}
	if *startSounds != 1 {
		t.Fatalf("expected only the recording start sound, got %d", *startSounds)
	}
	if *stopSounds != 1 {
		t.Fatalf("expected stop sound once on stopping, got %d", *stopSounds)
	}
	if *trayRecording != 1 || *trayStopping != 1 || *trayIdle != 0 {
		t.Fatalf("unexpected tray states recording=%d stopping=%d idle=%d", *trayRecording, *trayStopping, *trayIdle)
	}
}

func TestNewAppRuntime_IdleKeepsOverlayHiddenAndDoesNotReplayStopSound(t *testing.T) {
	overlayCtrl := &fakeOverlay{}
	startSounds, stopSounds, trayRecording, trayStopping, trayIdle := installRuntimeTestSeams(t, overlayCtrl, nil)

	runtime := newAppRuntime(nil, nil)
	runtime.onStateChange(session.Recording)
	runtime.onReady()
	runtime.onStateChange(session.Stopping)
	runtime.onStateChange(session.Idle)

	if overlayCtrl.hideCalls < 1 {
		t.Fatalf("expected overlay hidden, got %d hide calls", overlayCtrl.hideCalls)
	}
	if *startSounds != 1 {
		t.Fatalf("expected start sound once, got %d", *startSounds)
	}
	if *stopSounds != 1 {
		t.Fatalf("expected stop sound not to replay on idle, got %d", *stopSounds)
	}
	if *trayRecording != 1 || *trayStopping != 1 || *trayIdle != 1 {
		t.Fatalf("unexpected tray states recording=%d stopping=%d idle=%d", *trayRecording, *trayStopping, *trayIdle)
	}
}

func TestNewAppRuntime_FailureFromRecordingStraightToIdleHidesOverlay(t *testing.T) {
	overlayCtrl := &fakeOverlay{}
	_, stopSounds, _, _, trayIdle := installRuntimeTestSeams(t, overlayCtrl, nil)

	runtime := newAppRuntime(nil, nil)
	runtime.onStateChange(session.Recording)
	runtime.onReady()
	runtime.onStateChange(session.Idle) // e.g. Deepgram error mid-recording

	if overlayCtrl.hideCalls != 1 {
		t.Fatalf("expected overlay hidden on error exit, got %d hide calls", overlayCtrl.hideCalls)
	}
	if *stopSounds != 0 {
		t.Fatalf("error exit must not play the stop sound, got %d", *stopSounds)
	}
	if *trayIdle != 1 {
		t.Fatalf("expected tray idle, got %d", *trayIdle)
	}
}

func TestNewAppRuntime_OverlayInitFailureDoesNotBreakSetupBehavior(t *testing.T) {
	startSounds, stopSounds, trayRecording, trayStopping, trayIdle := installRuntimeTestSeams(t, nil, errors.New("overlay boom"))

	runtime := newAppRuntime(nil, nil)
	if runtime.manager == nil {
		t.Fatal("expected runtime manager")
	}

	runtime.onStateChange(session.Recording)
	runtime.onReady()
	runtime.onStateChange(session.Stopping)
	runtime.onStateChange(session.Idle)
	runtime.cleanup()

	if *startSounds != 1 {
		t.Fatalf("expected start sound once, got %d", *startSounds)
	}
	if *stopSounds != 1 {
		t.Fatalf("expected stop sound once on stopping, got %d", *stopSounds)
	}
	if *trayRecording != 1 || *trayStopping != 1 || *trayIdle != 1 {
		t.Fatalf("unexpected tray states recording=%d stopping=%d idle=%d", *trayRecording, *trayStopping, *trayIdle)
	}
}

func TestNewAppRuntime_CleanupDetachesOverlayBeforeClose(t *testing.T) {
	overlayCtrl := &fakeOverlay{}
	installRuntimeTestSeams(t, overlayCtrl, nil)

	runtime := newAppRuntime(nil, nil)
	runtime.cleanup()
	runtime.onStateChange(session.Recording)
	runtime.onStateChange(session.Idle)

	if overlayCtrl.closeCalls != 1 {
		t.Fatalf("expected overlay close once, got %d", overlayCtrl.closeCalls)
	}
	if overlayCtrl.showCalls != 0 {
		t.Fatalf("expected no overlay show after cleanup, got %d", overlayCtrl.showCalls)
	}
	if overlayCtrl.hideCalls != 0 {
		t.Fatalf("expected no overlay hide after cleanup, got %d", overlayCtrl.hideCalls)
	}
}
