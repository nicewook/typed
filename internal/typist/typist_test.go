package typist

import (
	"testing"

	"github.com/nicewook/typed/internal/deepgram"
)

// Compile-time interface check.
var _ deepgram.TranscriptRenderer = (*Typist)(nil)

// recorder records all typing operations for test verification.
type recorder struct {
	ops []op
}

type op struct {
	kind string // "type" or "backspace"
	text string // for "type"
	n    int    // for "backspace"
}

func (r *recorder) typeText(text string) error {
	r.ops = append(r.ops, op{kind: "type", text: text})
	return nil
}

func (r *recorder) sendBackspaces(n int) error {
	r.ops = append(r.ops, op{kind: "backspace", n: n})
	return nil
}

func TestTypist_RenderInterim_FirstCall(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderInterim("안녕")

	if len(rec.ops) != 1 {
		t.Fatalf("expected 1 op, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "type" || rec.ops[0].text != "안녕" {
		t.Errorf("expected type '안녕', got %+v", rec.ops[0])
	}
}

func TestTypist_RenderInterim_ReplacePrevious(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderInterim("안녕") // 2 runes
	rec.ops = nil             // reset for second call

	typ.RenderInterim("안녕하세요") // replace: 2 backspaces + type "안녕하세요"

	if len(rec.ops) != 2 {
		t.Fatalf("expected 2 ops, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "backspace" || rec.ops[0].n != 2 {
		t.Errorf("expected 2 backspaces, got %+v", rec.ops[0])
	}
	if rec.ops[1].kind != "type" || rec.ops[1].text != "안녕하세요" {
		t.Errorf("expected type '안녕하세요', got %+v", rec.ops[1])
	}
}

func TestTypist_RenderFinal_AfterInterim(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderInterim("안녕") // 2 runes
	rec.ops = nil

	typ.RenderFinal("안녕하세요") // replace: 2 backspaces + type "안녕하세요"

	if len(rec.ops) != 2 {
		t.Fatalf("expected 2 ops, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "backspace" || rec.ops[0].n != 2 {
		t.Errorf("expected 2 backspaces, got %+v", rec.ops[0])
	}
	if rec.ops[1].kind != "type" || rec.ops[1].text != "안녕하세요" {
		t.Errorf("expected type '안녕하세요', got %+v", rec.ops[1])
	}
}

func TestTypist_RenderFinal_ResetsInterimLen(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderInterim("abc")
	typ.RenderFinal("abcdef")
	rec.ops = nil

	// Next interim should NOT send backspaces (lastInterimLen was reset)
	typ.RenderInterim("new")
	if len(rec.ops) != 1 {
		t.Fatalf("expected 1 op after final reset, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "type" {
		t.Errorf("expected type op, got %+v", rec.ops[0])
	}
}

func TestTypist_RenderFinal_NoInterimBefore(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderFinal("직접 확정")

	// No backspaces needed, just type
	if len(rec.ops) != 1 {
		t.Fatalf("expected 1 op, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "type" || rec.ops[0].text != "직접 확정" {
		t.Errorf("expected type '직접 확정', got %+v", rec.ops[0])
	}
}

func TestTypist_RenderInterim_EmptyText(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderInterim("abc") // 3 runes
	rec.ops = nil

	typ.RenderInterim("") // empty → 3 backspaces, no type
	if len(rec.ops) != 1 {
		t.Fatalf("expected 1 op, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "backspace" || rec.ops[0].n != 3 {
		t.Errorf("expected 3 backspaces, got %+v", rec.ops[0])
	}
}
