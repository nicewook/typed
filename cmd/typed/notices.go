package main

import (
	"errors"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nicewook/typed/internal/audio"
	"github.com/nicewook/typed/internal/dictation"
	"github.com/nicewook/typed/internal/gemini"
	"github.com/nicewook/typed/internal/tray"
)

// newCorrector enables Gemini correction when GEMINI_API_KEY is set and
// TYPED_REWRITE is not "off". It returns nil (raw dictation) otherwise.
func newCorrector() (dictation.Corrector, time.Duration) {
	key := os.Getenv("GEMINI_API_KEY")
	if key == "" || strings.EqualFold(os.Getenv("TYPED_REWRITE"), "off") {
		log.Printf("[gemini] correction off")
		return nil, 0
	}
	c := gemini.New(key, os.Getenv("TYPED_GEMINI_MODEL"))
	if v, err := strconv.Atoi(os.Getenv("TYPED_GEMINI_MAX_RPM")); err == nil && v > 0 {
		c.MaxPerMinute = v
	}
	c.OnLimit = func(message string) { tray.ShowNotification("typed 교정", message) }

	timeout := 2 * time.Second
	if v, err := strconv.Atoi(os.Getenv("TYPED_REWRITE_TIMEOUT_MS")); err == nil && v >= 300 && v <= 10000 {
		timeout = time.Duration(v) * time.Millisecond
	}
	log.Printf("[gemini] correction on (model=%s, max %d/min, timeout %v)", c.Model(), c.MaxPerMinute, timeout)
	return c, timeout
}

// sessionErrorMessage turns a session error into a notification a user can
// act on.
func sessionErrorMessage(err error) (title, message string) {
	if errors.Is(err, audio.ErrMicUnavailable) {
		return "typed 마이크 없음", "마이크를 열 수 없습니다. 마이크나 헤드셋이 연결되어 있는지, 원격 데스크톱이면 마이크 전달이 켜져 있는지 확인하세요."
	}
	if strings.Contains(err.Error(), "connect to Deepgram") {
		return "typed 연결 실패", "Deepgram에 연결하지 못했습니다. 인터넷 연결과 DEEPGRAM_API_KEY를 확인하세요."
	}
	return "typed 오류", err.Error()
}

// typingErrorNotifier reports rejected keystrokes at most once every 30s.
func typingErrorNotifier() func(error) {
	var mu sync.Mutex
	var last time.Time
	return func(err error) {
		mu.Lock()
		if time.Since(last) < 30*time.Second {
			mu.Unlock()
			return
		}
		last = time.Now()
		mu.Unlock()

		message := "입력하지 못했습니다: " + err.Error()
		if strings.Contains(err.Error(), "Access is denied") {
			message = "관리자 권한으로 실행된 창에는 입력할 수 없습니다. 그 창에 입력하려면 typed도 관리자 권한으로 실행하세요."
		}
		tray.ShowNotification("typed 입력 실패", message)
	}
}
