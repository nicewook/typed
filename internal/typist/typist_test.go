package typist

import (
	"errors"
	"testing"

	"github.com/nicewook/typed/internal/deepgram"
)

// Compile-time interface check.
var _ deepgram.TranscriptRenderer = (*Typist)(nil)

// recorder records all typing operations for test verification.
type recorder struct {
	ops           []op
	failType      bool
	failBackspace bool
	desyncNotices int
}

type op struct {
	kind string // "type" or "backspace"
	text string // for "type"
	n    int    // for "backspace"
}

func (r *recorder) typeText(text string) error {
	if r.failType {
		r.failType = false
		return errors.New("type failed")
	}
	r.ops = append(r.ops, op{kind: "type", text: text})
	return nil
}

func (r *recorder) sendBackspaces(n int) error {
	if r.failBackspace {
		r.failBackspace = false
		return errors.New("backspace failed")
	}
	r.ops = append(r.ops, op{kind: "backspace", n: n})
	return nil
}

func (r *recorder) onDesync(error) {
	r.desyncNotices++
}

func TestTypist_RenderInterim_FirstCall(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces, rec.onDesync)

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
	typ := New(rec.typeText, rec.sendBackspaces, rec.onDesync)

	typ.RenderInterim("안녕") // 2 runes
	rec.ops = nil           // reset for second call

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
	typ := New(rec.typeText, rec.sendBackspaces, rec.onDesync)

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
	typ := New(rec.typeText, rec.sendBackspaces, rec.onDesync)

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
	typ := New(rec.typeText, rec.sendBackspaces, rec.onDesync)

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
	typ := New(rec.typeText, rec.sendBackspaces, rec.onDesync)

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

func TestTypist_BackspaceFailure_EntersSafeModeUntilFinal(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces, rec.onDesync)

	typ.RenderInterim("abc")
	rec.ops = nil
	rec.failBackspace = true

	typ.RenderInterim("def")
	if !typ.desynced {
		t.Fatal("expected typist to enter desynced mode")
	}
	if rec.desyncNotices != 1 {
		t.Fatalf("expected 1 desync notice, got %d", rec.desyncNotices)
	}
	if len(rec.ops) != 0 {
		t.Fatalf("expected no further ops after failed backspace, got %+v", rec.ops)
	}

	typ.RenderInterim("ignored")
	if len(rec.ops) != 0 {
		t.Fatalf("expected interim to be ignored while desynced, got %+v", rec.ops)
	}

	typ.RenderFinal("final")
	if typ.desynced {
		t.Fatal("expected final render to recover from desync")
	}
	if len(rec.ops) != 1 || rec.ops[0].kind != "type" || rec.ops[0].text != "final" {
		t.Fatalf("expected append-only final type, got %+v", rec.ops)
	}
}

func TestTypist_TypeFailure_EntersSafeModeAndRecoversOnFinal(t *testing.T) {
	rec := &recorder{failType: true}
	typ := New(rec.typeText, rec.sendBackspaces, rec.onDesync)

	typ.RenderInterim("abc")
	if !typ.desynced {
		t.Fatal("expected desynced mode after type failure")
	}
	if rec.desyncNotices != 1 {
		t.Fatalf("expected 1 desync notice, got %d", rec.desyncNotices)
	}

	rec.ops = nil
	typ.RenderFinal("done")
	if typ.desynced {
		t.Fatal("expected final render to clear desynced mode")
	}
	if len(rec.ops) != 1 || rec.ops[0].kind != "type" || rec.ops[0].text != "done" {
		t.Fatalf("expected final append, got %+v", rec.ops)
	}
}
