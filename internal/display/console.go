package display

import (
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/mattn/go-runewidth"
)

// ConsoleRenderer handles formatted console output for transcription results.
// It uses CJK-aware terminal width calculation for proper overwrite padding.
type ConsoleRenderer struct {
	w         io.Writer
	mu        sync.Mutex
	lastWidth int // terminal display width of last interim line
}

// NewConsoleRenderer creates a new ConsoleRenderer that writes to w.
func NewConsoleRenderer(w io.Writer) *ConsoleRenderer {
	return &ConsoleRenderer{w: w}
}

// RenderInterim overwrites the current line with an interim (partial) result.
func (r *ConsoleRenderer) RenderInterim(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	currentWidth := runewidth.StringWidth(text)
	padding := 0
	if r.lastWidth > currentWidth {
		padding = r.lastWidth - currentWidth
	}

	fmt.Fprintf(r.w, "\r%s%s", text, strings.Repeat(" ", padding))
	r.lastWidth = currentWidth
}

// RenderFinal prints a finalized transcription line and moves to the next line.
func (r *ConsoleRenderer) RenderFinal(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	currentWidth := runewidth.StringWidth(text)
	padding := 0
	if r.lastWidth > currentWidth {
		padding = r.lastWidth - currentWidth
	}

	fmt.Fprintf(r.w, "\r%s%s\n", text, strings.Repeat(" ", padding))
	r.lastWidth = 0
}
