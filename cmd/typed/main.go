package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"github.com/nicewook/typed/internal/deepgram"
	"github.com/nicewook/typed/internal/display"
	"github.com/nicewook/typed/internal/hotkey"
	"github.com/nicewook/typed/internal/input"
	"github.com/nicewook/typed/internal/session"
	"github.com/nicewook/typed/internal/tray"
	"github.com/nicewook/typed/internal/typist"
)

var errMissingAPIKey = errors.New("DEEPGRAM_API_KEY environment variable is not set")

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

func validateAPIKey() error {
	if os.Getenv("DEEPGRAM_API_KEY") == "" {
		return errMissingAPIKey
	}
	return nil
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

func main() {
	debug := flag.Bool("debug", false, "enable debug mode (console output)")
	flag.Parse()

	// Logging
	if !*debug {
		logFile, err := setupLogging()
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to setup logging: %v\n", err)
			os.Exit(1)
		}
		defer logFile.Close()
		// In GUI mode (-H windowsgui), os.Stderr is invalid.
		// Redirect it to the log file so Deepgram SDK and session errors don't panic.
		os.Stderr = logFile
	}

	// API key validation
	if err := validateAPIKey(); err != nil {
		log.Printf("error: %v", err)
		title, _ := windows.UTF16PtrFromString("typed - 설정 오류")
		msg, _ := windows.UTF16PtrFromString("DEEPGRAM_API_KEY 환경변수가 설정되지 않았습니다.\n\n" +
			"1. https://console.deepgram.com 에서 계정을 생성하세요\n" +
			"2. API 키를 발급받으세요\n" +
			"3. 시스템 환경변수에 DEEPGRAM_API_KEY를 추가한 뒤 다시 실행해주세요")
		windows.MessageBox(0, msg, title, windows.MB_OK|windows.MB_ICONERROR)
		if *debug {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
		}
		os.Exit(1)
	}

	// Renderer: Typist for cursor-position typing, optionally with ConsoleRenderer in debug mode
	var renderer deepgram.TranscriptRenderer
	typ := typist.New(input.TypeText, input.SendBackspaces)
	if *debug {
		console := display.NewConsoleRenderer(os.Stdout)
		renderer = &multiRenderer{primary: typ, secondary: console}
	} else {
		renderer = typ
	}

	// Session Manager with sound + notification feedback
	mgr := session.NewManager(renderer, func(s session.State) {
		log.Printf("[state] %v", s)
		switch s {
		case session.Recording:
			tray.SetRecording()
			tray.PlayStartSound()
		case session.Idle:
			tray.SetIdle()
			tray.PlayStopSound()
		}
	}, func(err error) {
		tray.ShowNotification("typed 오류", err.Error())
	})

	// Global context for shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Hotkey (RCtrl toggle)
	toggleCh, err := hotkey.Start(ctx)
	if err != nil {
		log.Printf("hotkey error: %v", err)
		tray.ShowNotification("typed", "핫키 등록 실패: "+err.Error())
	}

	// Listen for toggle events
	if toggleCh != nil {
		go func() {
			for range toggleCh {
				log.Println("[hotkey] RCtrl toggle")
				if err := mgr.Toggle(ctx); err != nil {
					log.Printf("[toggle error] %v", err)
					tray.ShowNotification("typed", "녹음 전환 실패: "+err.Error())
				}
			}
		}()
	}

	// System tray (blocks)
	tray.Run(tray.Config{
		OnToggle: func() {
			log.Println("[tray] toggle clicked")
			if err := mgr.Toggle(ctx); err != nil {
				log.Printf("[toggle error] %v", err)
				tray.ShowNotification("typed", "녹음 전환 실패: "+err.Error())
			}
		},
		OnQuit: func() {
			log.Println("[tray] quit clicked")
			mgr.Shutdown()
			cancel()
		},
		OnReady: func() {
			tray.ShowNotification("typed 실행 중", "오른쪽 Ctrl을 눌러 음성 인식을 시작하세요.")
		},
	})
}
