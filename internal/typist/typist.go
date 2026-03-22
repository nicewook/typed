package typist

import (
	"log"
	"sync"
	"unicode/utf8"
)

// TypeFunc types text at the current cursor position.
type TypeFunc func(text string) error

// BackspaceFunc sends n backspace key events.
type BackspaceFunc func(n int) error

// Typist implements deepgram.TranscriptRenderer by typing text
// at the currently focused cursor position via injected functions.
type Typist struct {
	mu             sync.Mutex
	lastInterimLen int // rune count of the last interim text
	desynced       bool
	typeText       TypeFunc
	sendBackspaces BackspaceFunc
	onDesync       func(error)
}

// New creates a Typist with the given typing functions.
func New(typeText TypeFunc, sendBackspaces BackspaceFunc, onDesync func(error)) *Typist {
	return &Typist{
		typeText:       typeText,
		sendBackspaces: sendBackspaces,
		onDesync:       onDesync,
	}
}

func (t *Typist) enterDesync(err error) {
	log.Printf("[typist] entering safe mode: %v", err)
	if !t.desynced && t.onDesync != nil {
		t.onDesync(err)
	}
	t.desynced = true
	t.lastInterimLen = 0
}

// RenderInterim replaces the previous interim text with the new one.
func (t *Typist) RenderInterim(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.desynced {
		return
	}

	if t.lastInterimLen > 0 {
		if err := t.sendBackspaces(t.lastInterimLen); err != nil {
			t.enterDesync(err)
			return
		}
	}

	runeCount := utf8.RuneCountInString(text)
	if runeCount > 0 {
		if err := t.typeText(text); err != nil {
			t.enterDesync(err)
			return
		}
	}
	t.lastInterimLen = runeCount
}

// RenderFinal replaces the previous interim text with the final text
// and resets the interim length counter.
func (t *Typist) RenderFinal(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.desynced {
		if utf8.RuneCountInString(text) > 0 {
			if err := t.typeText(text); err != nil {
				log.Printf("[typist] final append error while desynced: %v", err)
				return
			}
		}
		t.desynced = false
		t.lastInterimLen = 0
		return
	}

	if t.lastInterimLen > 0 {
		if err := t.sendBackspaces(t.lastInterimLen); err != nil {
			t.enterDesync(err)
			return
		}
	}

	if utf8.RuneCountInString(text) > 0 {
		if err := t.typeText(text); err != nil {
			t.enterDesync(err)
			return
		}
	}
	t.lastInterimLen = 0
}
