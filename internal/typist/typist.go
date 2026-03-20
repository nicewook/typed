package typist

import (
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
	typeText       TypeFunc
	sendBackspaces BackspaceFunc
}

// New creates a Typist with the given typing functions.
func New(typeText TypeFunc, sendBackspaces BackspaceFunc) *Typist {
	return &Typist{
		typeText:       typeText,
		sendBackspaces: sendBackspaces,
	}
}

// RenderInterim replaces the previous interim text with the new one.
func (t *Typist) RenderInterim(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.lastInterimLen > 0 {
		_ = t.sendBackspaces(t.lastInterimLen)
	}

	runeCount := utf8.RuneCountInString(text)
	if runeCount > 0 {
		_ = t.typeText(text)
	}
	t.lastInterimLen = runeCount
}

// RenderFinal replaces the previous interim text with the final text
// and resets the interim length counter.
func (t *Typist) RenderFinal(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.lastInterimLen > 0 {
		_ = t.sendBackspaces(t.lastInterimLen)
	}

	if utf8.RuneCountInString(text) > 0 {
		_ = t.typeText(text)
	}
	t.lastInterimLen = 0
}
