// Package dictation turns Deepgram results into keystrokes, one phrase at a
// time. Interim results are never typed. Finals are collected until the
// speaker pauses; the phrase is then checked for a voice command, optionally
// corrected, and typed once. Text typed this way is the only text typed may
// later erase, and only while the user has not touched the keyboard, mouse,
// or focus since (see Guard).
package dictation

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Output performs keystrokes at the focused cursor.
type Output interface {
	TypeText(text string) error
	PressEnter() error
	Backspace(n int) error
}

// Guard decides whether text typed earlier may still be erased. Mark is
// taken right after typing; Valid reports whether nothing the user did since
// (key press, click, focus change) could have moved the cursor.
type Guard interface {
	Mark() any
	Valid(mark any) bool
}

// Action is what a correction asks the pipeline to do.
type Action int

const (
	ActionAppend          Action = iota // type Text after what is already there
	ActionReplacePrevious               // replace the previous phrase with Text
)

// CorrectionRequest is one committed phrase plus the previous phrase typed
// by typed, when it can still be replaced.
type CorrectionRequest struct {
	Text     string
	Previous string
}

// Correction is a corrector's answer.
type Correction struct {
	Action Action
	Text   string
}

// Corrector rewrites a phrase (fillers, self-corrections, list formatting).
// Any error or timeout falls back to typing the raw phrase.
type Corrector interface {
	Correct(ctx context.Context, req CorrectionRequest) (Correction, error)
}

// Config wires a Pipeline.
type Config struct {
	Output         Output
	Guard          Guard
	Corrector      Corrector     // optional
	CorrectTimeout time.Duration // default 1.5s
	EndTimeout     time.Duration // how long EndSession waits for typing; default 4s
	MaxPhraseRunes int           // force a commit when a phrase grows this long; default 240
	OnStop         func()        // called for the "그만" command
	OnError        func(error)   // optional: keystrokes were rejected (e.g. an elevated window)
}

type typedPhrase struct {
	text  string // exactly what was typed, including a leading separator
	runes int
	mark  any
}

type jobKind int

const (
	jobPhrase jobKind = iota
	jobReset
	jobBarrier
)

type job struct {
	kind jobKind
	text string
	done chan struct{}
}

// Pipeline implements deepgram.TranscriptRenderer, BoundaryRenderer and
// SessionRenderer. Callbacks only queue work; a single worker goroutine
// does all typing, so Deepgram callbacks never wait on keystrokes or the
// corrector.
type Pipeline struct {
	cfg  Config
	jobs chan job

	mu      sync.Mutex
	pending []string // finals of the phrase being spoken

	// Worker-owned state.
	stack    []typedPhrase // contiguous phrases typed since the last user activity
	lastText string        // last thing typed, for word spacing
	lastMark any
	hasLast  bool
}

// New starts a pipeline worker.
func New(cfg Config) *Pipeline {
	if cfg.CorrectTimeout <= 0 {
		cfg.CorrectTimeout = 1500 * time.Millisecond
	}
	if cfg.EndTimeout <= 0 {
		cfg.EndTimeout = 4 * time.Second
	}
	if cfg.MaxPhraseRunes <= 0 {
		cfg.MaxPhraseRunes = 240
	}
	p := &Pipeline{cfg: cfg, jobs: make(chan job, 256)}
	go p.run()
	return p
}

// RenderInterim is ignored: nothing is typed until the speaker pauses.
func (p *Pipeline) RenderInterim(string) {}

// RenderFinal collects a final result into the current phrase.
func (p *Pipeline) RenderFinal(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pending = append(p.pending, text)
	if utf8.RuneCountInString(joinPhrases(p.pending)) >= p.cfg.MaxPhraseRunes {
		p.flushLocked()
	}
}

// RenderBoundary commits the current phrase.
func (p *Pipeline) RenderBoundary() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.flushLocked()
}

// BeginSession starts a recording: deletions never reach text typed in an
// earlier recording.
func (p *Pipeline) BeginSession() {
	p.mu.Lock()
	p.pending = nil
	p.mu.Unlock()
	p.jobs <- job{kind: jobReset}
}

// EndSession commits whatever is still pending and waits, bounded by
// EndTimeout, until it has been typed.
func (p *Pipeline) EndSession() {
	p.mu.Lock()
	p.flushLocked()
	p.mu.Unlock()
	if !p.waitIdle(p.cfg.EndTimeout) {
		log.Printf("[dictation] end of recording: typing still in progress after %v", p.cfg.EndTimeout)
	}
}

func (p *Pipeline) flushLocked() {
	text := joinPhrases(p.pending)
	p.pending = nil
	if text != "" {
		p.jobs <- job{kind: jobPhrase, text: text}
	}
}

// waitIdle blocks until every queued job has run or the timeout passes.
func (p *Pipeline) waitIdle(timeout time.Duration) bool {
	done := make(chan struct{})
	p.jobs <- job{kind: jobBarrier, done: done}
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (p *Pipeline) run() {
	for j := range p.jobs {
		switch j.kind {
		case jobPhrase:
			p.handlePhrase(j.text)
		case jobReset:
			p.stack = nil
		case jobBarrier:
			close(j.done)
		}
	}
}

func (p *Pipeline) handlePhrase(text string) {
	cmd, rest := ParseCommand(text)
	if cmd != CmdNone {
		log.Printf("[dictation] command %s", cmd)
	}
	switch cmd {
	case CmdNone:
		p.commitText(text)
	case CmdSend:
		if rest != "" {
			p.commitText(rest)
		}
		if err := p.cfg.Output.PressEnter(); err != nil {
			p.reportError("enter", err)
		}
		// The message left the input box; nothing typed before is erasable.
		p.forget()
	case CmdDeleteLast:
		p.deleteLast()
	case CmdDeleteAll:
		p.deleteAll()
	case CmdStop:
		if p.cfg.OnStop != nil {
			p.cfg.OnStop()
		}
	}
}

func (p *Pipeline) commitText(raw string) {
	corr := Correction{Action: ActionAppend, Text: raw}
	if p.cfg.Corrector != nil {
		prev := ""
		if p.topOwned() {
			prev = strings.TrimLeftFunc(p.stack[len(p.stack)-1].text, unicode.IsSpace)
		}
		ctx, cancel := context.WithTimeout(context.Background(), p.cfg.CorrectTimeout)
		c, err := p.cfg.Corrector.Correct(ctx, CorrectionRequest{Text: raw, Previous: prev})
		cancel()
		switch {
		case err != nil:
			log.Printf("[dictation] correction skipped: %v", err)
		case !validCorrection(raw, prev, c):
			log.Printf("[dictation] correction rejected (action=%d, %d runes)", c.Action, utf8.RuneCountInString(c.Text))
		default:
			corr = c
		}
	}

	if corr.Action == ActionReplacePrevious && p.replaceTop(corr.Text) {
		return
	}
	p.appendText(corr.Text)
}

func (p *Pipeline) appendText(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	// Phrases already on the stack stay erasable only if they are contiguous
	// with this one, i.e. the user did nothing in between.
	if len(p.stack) > 0 && !p.topOwned() {
		p.stack = nil
	}
	out := text
	if p.hasLast && p.cfg.Guard.Valid(p.lastMark) && needsSpace(p.lastText, text) {
		out = " " + text
	}
	if err := p.cfg.Output.TypeText(out); err != nil {
		p.reportError("typing", err)
		p.forget()
		return
	}
	mark := p.cfg.Guard.Mark()
	p.stack = append(p.stack, typedPhrase{text: out, runes: utf8.RuneCountInString(out), mark: mark})
	p.lastText, p.lastMark, p.hasLast = out, mark, true
}

func (p *Pipeline) topOwned() bool {
	return len(p.stack) > 0 && p.cfg.Guard.Valid(p.stack[len(p.stack)-1].mark)
}

func (p *Pipeline) deleteLast() {
	if !p.topOwned() {
		log.Printf("[dictation] nothing typed by typed can be erased safely")
		p.stack = nil
		return
	}
	top := p.stack[len(p.stack)-1]
	if err := p.cfg.Output.Backspace(top.runes); err != nil {
		p.reportError("erase", err)
		p.forget()
		return
	}
	p.stack = p.stack[:len(p.stack)-1]
	p.syncLast()
}

func (p *Pipeline) deleteAll() {
	if !p.topOwned() {
		log.Printf("[dictation] nothing typed by typed can be erased safely")
		p.stack = nil
		return
	}
	total := 0
	for _, ph := range p.stack {
		total += ph.runes
	}
	if err := p.cfg.Output.Backspace(total); err != nil {
		p.reportError("erase", err)
	}
	p.forget()
}

// replaceTop swaps the previous phrase for text. It returns false when the
// previous phrase is no longer safely erasable.
func (p *Pipeline) replaceTop(text string) bool {
	if !p.topOwned() {
		return false
	}
	top := p.stack[len(p.stack)-1]
	if err := p.cfg.Output.Backspace(top.runes); err != nil {
		p.reportError("erase", err)
		p.forget()
		return true
	}
	p.stack = p.stack[:len(p.stack)-1]
	text = strings.TrimSpace(text)
	if text == "" {
		p.syncLast()
		return true
	}
	out := text
	if strings.HasPrefix(top.text, " ") {
		out = " " + text
	}
	if err := p.cfg.Output.TypeText(out); err != nil {
		p.reportError("typing", err)
		p.forget()
		return true
	}
	mark := p.cfg.Guard.Mark()
	p.stack = append(p.stack, typedPhrase{text: out, runes: utf8.RuneCountInString(out), mark: mark})
	p.lastText, p.lastMark, p.hasLast = out, mark, true
	return true
}

func (p *Pipeline) syncLast() {
	if len(p.stack) == 0 {
		p.hasLast = false
		return
	}
	top := p.stack[len(p.stack)-1]
	p.lastText, p.lastMark, p.hasLast = top.text, top.mark, true
}

func (p *Pipeline) forget() {
	p.stack = nil
	p.hasLast = false
}

// validCorrection guards against a corrector that invents, truncates, or
// drops speech.
func validCorrection(raw, prev string, c Correction) bool {
	rawN := utf8.RuneCountInString(raw)
	n := utf8.RuneCountInString(c.Text)
	switch c.Action {
	case ActionAppend:
		if n == 0 && rawN > 12 {
			return false // refuse to silently drop a real sentence
		}
		return n <= 2*rawN+40
	case ActionReplacePrevious:
		if prev == "" {
			return false
		}
		return n <= 2*(rawN+utf8.RuneCountInString(prev))+40
	default:
		return false
	}
}

// joinPhrases joins Deepgram finals with single spaces, without a space
// before punctuation.
func joinPhrases(parts []string) string {
	var b strings.Builder
	for _, s := range parts {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if b.Len() > 0 && needsSpace(b.String(), s) {
			b.WriteByte(' ')
		}
		b.WriteString(s)
	}
	return b.String()
}

func needsSpace(before, next string) bool {
	if before == "" || next == "" {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(before)
	first, _ := utf8.DecodeRuneInString(next)
	if unicode.IsSpace(last) || last == '(' || last == '[' || last == '“' || last == '‘' {
		return false
	}
	switch first {
	case '.', ',', '!', '?', ':', ';', ')', ']', '…', '”', '’', '%':
		return false
	}
	return true
}

func (p *Pipeline) reportError(what string, err error) {
	log.Printf("[dictation] %s failed: %v", what, err)
	if p.cfg.OnError != nil {
		p.cfg.OnError(err)
	}
}
