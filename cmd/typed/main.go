package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/windows"

	"github.com/nicewook/typed/internal/deepgram"
	"github.com/nicewook/typed/internal/dictation"
	"github.com/nicewook/typed/internal/display"
	"github.com/nicewook/typed/internal/editor"
	"github.com/nicewook/typed/internal/hotkey"
	"github.com/nicewook/typed/internal/overlay"
	"github.com/nicewook/typed/internal/session"
	"github.com/nicewook/typed/internal/tray"
)

var errMissingAPIKey = errors.New("DEEPGRAM_API_KEY environment variable is not set")

// version is set at release build time with -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

var (
	newOverlayController = overlay.NewController
	setTrayRecording     = tray.SetRecording
	setTrayStopping      = tray.SetStopping
	setTrayIdle          = tray.SetIdle
	playStartSound       = tray.PlayStartSound
	playStopSound        = tray.PlayStopSound
)

const shutdownTimeout = 2 * time.Second

type appRuntime struct {
	manager       *session.Manager
	onStateChange func(session.State)
	onReady       func()
	cleanup       func()
}

// multiRenderer fans out transcription to two renderers (e.g., Typist + Console in debug mode).
type multiRenderer struct {
	primary   deepgram.TranscriptRenderer
	secondary deepgram.TranscriptRenderer
}

func (m *multiRenderer) RenderInterim(text string) {
	m.primary.RenderInterim(text)
	m.secondary.RenderInterim(text)
}

func (m *multiRenderer) RenderFinal(text string) {
	m.primary.RenderFinal(text)
	m.secondary.RenderFinal(text)
}

// The phrase and session hooks matter only to the primary (typing) renderer.
func (m *multiRenderer) RenderBoundary() {
	if b, ok := m.primary.(deepgram.BoundaryRenderer); ok {
		b.RenderBoundary()
	}
}

func (m *multiRenderer) BeginSession() {
	if s, ok := m.primary.(deepgram.SessionRenderer); ok {
		s.BeginSession()
	}
}

func (m *multiRenderer) EndSession() {
	if s, ok := m.primary.(deepgram.SessionRenderer); ok {
		s.EndSession()
	}
}

func validateAPIKey() error {
	if os.Getenv("DEEPGRAM_API_KEY") == "" {
		return errMissingAPIKey
	}
	return nil
}

func showStartupDialog(title, message string) {
	titlePtr, _ := windows.UTF16PtrFromString(title)
	messagePtr, _ := windows.UTF16PtrFromString(message)
	windows.MessageBox(0, messagePtr, titlePtr, windows.MB_OK|windows.MB_ICONERROR)
}

func setupLogging() (*os.File, error) {
	logDir := filepath.Join(os.Getenv("APPDATA"), "typed")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, err
	}
	logFile, err := os.OpenFile(
		filepath.Join(logDir, "typed.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND,
		0644,
	)
	if err != nil {
		return nil, err
	}
	log.SetOutput(logFile)
	return logFile, nil
}

func newAppRuntime(renderer deepgram.TranscriptRenderer, onError func(error)) appRuntime {
	overlayController, err := newOverlayController()
	if err != nil {
		log.Printf("[overlay] init failed: %v", err)
		overlayController = nil
	}
	var overlayMu sync.RWMutex
	currentOverlay := overlayController

	withOverlay := func(fn func(overlay.Controller)) {
		overlayMu.RLock()
		defer overlayMu.RUnlock()
		if currentOverlay != nil {
			fn(currentOverlay)
		}
	}

	onStateChange := func(s session.State) {
		log.Printf("[state] %v", s)
		switch s {
		case session.Recording:
			setTrayRecording()
		case session.Stopping:
			withOverlay(func(controller overlay.Controller) { controller.Hide() })
			setTrayStopping()
			playStopSound()
		case session.Idle:
			// A recording can end straight from Recording (connect or mic
			// failure), so Idle must also clear the overlay.
			withOverlay(func(controller overlay.Controller) { controller.Hide() })
			setTrayIdle()
		}
	}

	// The microphone is live: only now is it safe to start talking.
	onReady := func() {
		log.Printf("[state] microphone ready")
		withOverlay(func(controller overlay.Controller) { controller.Show() })
		playStartSound()
	}

	mgr := session.NewManager(renderer, onStateChange, onError)
	mgr.SetReadyCallback(onReady)
	if currentOverlay != nil {
		mgr.SetLevelCallback(func(level float64) {
			withOverlay(func(controller overlay.Controller) { controller.SetLevel(level) })
		})
	}

	cleanup := func() {
		mgr.SetLevelCallback(nil)

		overlayMu.Lock()
		current := currentOverlay
		currentOverlay = nil
		overlayMu.Unlock()

		if current == nil {
			return
		}
		if err := current.Close(); err != nil {
			log.Printf("[overlay] close failed: %v", err)
		}
	}

	return appRuntime{
		manager:       mgr,
		onStateChange: onStateChange,
		onReady:       onReady,
		cleanup:       cleanup,
	}
}

func main() {
	debug := flag.Bool("debug", false, "enable debug mode (console output)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("typed", version)
		return
	}

	// Logging
	if !*debug {
		logFile, err := setupLogging()
		if err != nil {
			showStartupDialog("typed - 로그 초기화 실패", "로그 파일을 준비하지 못했습니다.\n\n"+err.Error())
			os.Exit(1)
		}
		defer logFile.Close()
		// In GUI mode (-H windowsgui), os.Stderr is invalid.
		// Redirect it to the log file so Deepgram SDK and session errors don't panic.
		os.Stderr = logFile
	}
	log.Printf("typed %s starting", version)

	// API key validation
	if err := validateAPIKey(); err != nil {
		log.Printf("error: %v", err)
		showStartupDialog("typed - 설정 오류", "DEEPGRAM_API_KEY 환경변수가 설정되지 않았습니다.\n\n"+
			"1. https://console.deepgram.com 에서 계정을 생성하세요\n"+
			"2. API 키를 발급받으세요\n"+
			"3. 시스템 환경변수에 DEEPGRAM_API_KEY를 추가한 뒤 다시 실행해주세요")
		if *debug {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
		}
		os.Exit(1)
	}

	// Renderer: the dictation pipeline types one phrase per pause and runs
	// voice commands; debug mode also mirrors results to the console.
	var stopFromVoice func()
	corrector, correctTimeout := newCorrector()
	dict := dictation.New(dictation.Config{
		Output:         editor.Keyboard{},
		Guard:          editor.Guard{},
		Corrector:      corrector,
		CorrectTimeout: correctTimeout,
		OnStop: func() {
			if stopFromVoice != nil {
				go stopFromVoice()
			}
		},
		OnError: typingErrorNotifier(),
	})
	var renderer deepgram.TranscriptRenderer = dict
	if *debug {
		console := display.NewConsoleRenderer(os.Stdout)
		renderer = &multiRenderer{primary: dict, secondary: console}
	}

	runtime := newAppRuntime(renderer, func(err error) {
		title, message := sessionErrorMessage(err)
		tray.ShowNotification(title, message)
	})
	defer runtime.cleanup()
	mgr := runtime.manager

	// Global context for shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Hotkey (RCtrl toggle)
	var hotkeyErr error
	toggleCh, err := hotkey.Start(ctx)
	if err != nil {
		hotkeyErr = err
		log.Printf("hotkey error: %v", err)
	}

	handleToggleError := func(err error) {
		if err == nil {
			return
		}
		log.Printf("[toggle error] %v", err)
		if errors.Is(err, session.ErrBusy) {
			return
		}
		tray.ShowNotification("typed", "녹음 전환 실패: "+err.Error())
	}

	stopFromVoice = func() {
		if mgr.State() == session.Recording {
			log.Println("[voice] stop command")
			handleToggleError(mgr.Toggle(ctx))
		}
	}

	// Listen for toggle events
	if toggleCh != nil {
		go func() {
			for range toggleCh {
				log.Println("[hotkey] RCtrl toggle")
				handleToggleError(mgr.Toggle(ctx))
			}
		}()
	}

	// System tray (blocks)
	tray.Run(tray.Config{
		OnToggle: func() {
			log.Println("[tray] toggle clicked")
			handleToggleError(mgr.Toggle(ctx))
		},
		OnQuit: func() {
			log.Println("[tray] quit clicked")
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownTimeout)
			defer shutdownCancel()
			if err := mgr.Shutdown(shutdownCtx); err != nil {
				log.Printf("[shutdown error] %v", err)
			}
			cancel()
		},
		OnReady: func() {
			if hotkeyErr != nil {
				tray.SetHotkeyUnavailable()
				tray.ShowNotification("typed", "핫키 등록 실패: 트레이 메뉴만 사용할 수 있습니다.")
				return
			}
			tray.ShowNotification("typed 실행 중", "오른쪽 Ctrl을 눌러 음성 인식을 시작하세요.")
		},
	})
}
