package display

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

// ConsoleRenderer handles formatted console output for transcription results.
type ConsoleRenderer struct {
	mu          sync.Mutex
	lastInterim int // length of last interim line (for clearing)
}

// NewConsoleRenderer creates a new ConsoleRenderer.
func NewConsoleRenderer() *ConsoleRenderer {
	return &ConsoleRenderer{}
}

// RenderInterim overwrites the current line with an interim (partial) result.
func (r *ConsoleRenderer) RenderInterim(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Clear previous interim text
	if r.lastInterim > 0 {
		fmt.Fprintf(os.Stdout, "\r%s\r", strings.Repeat(" ", r.lastInterim))
	}

	fmt.Fprintf(os.Stdout, "\r%s", text)
	r.lastInterim = len(text)
}

// RenderFinal prints a finalized transcription line and moves to the next line.
func (r *ConsoleRenderer) RenderFinal(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Clear interim text, then print final with newline
	if r.lastInterim > 0 {
		fmt.Fprintf(os.Stdout, "\r%s\r", strings.Repeat(" ", r.lastInterim))
	}

	fmt.Fprintf(os.Stdout, "%s\n", text)
	r.lastInterim = 0
}
