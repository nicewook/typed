package display

import (
	"bytes"
	"strings"
	"sync"
	"testing"
)

func TestRenderInterim_WritesWithCarriageReturn(t *testing.T) {
	var buf bytes.Buffer
	r := NewConsoleRenderer(&buf)
	r.RenderInterim("안녕")
	got := buf.String()
	if !strings.Contains(got, "\r안녕") {
		t.Errorf("expected buffer to contain \\r안녕, got %q", got)
	}
}

func TestRenderInterim_ClearsPreviousLongerText(t *testing.T) {
	var buf bytes.Buffer
	r := NewConsoleRenderer(&buf)
	r.RenderInterim("Hello World") // width 11
	buf.Reset()
	r.RenderInterim("Hi") // width 2
	got := buf.String()
	// Should contain padding spaces to clear the previous longer text
	// After \rHi there should be spaces to fill width 11-2=9
	if !strings.HasPrefix(got, "\rHi") {
		t.Errorf("expected buffer to start with \\rHi, got %q", got)
	}
	// Count trailing spaces after "Hi"
	afterText := got[len("\rHi"):]
	spaceCount := len(afterText)
	if spaceCount < 9 {
		t.Errorf("expected at least 9 padding spaces, got %d in %q", spaceCount, got)
	}
}

func TestRenderInterim_CJKWidthPadding(t *testing.T) {
	var buf bytes.Buffer
	r := NewConsoleRenderer(&buf)
	r.RenderInterim("안녕하세요") // CJK width = 10
	buf.Reset()
	r.RenderInterim("Hi") // width = 2
	got := buf.String()
	// Need 10-2=8 spaces padding
	afterText := got[len("\rHi"):]
	spaceCount := len(afterText)
	if spaceCount != 8 {
		t.Errorf("expected 8 padding spaces for CJK width diff, got %d in %q", spaceCount, got)
	}
}

func TestRenderInterim_MixedASCIIAndCJK(t *testing.T) {
	var buf bytes.Buffer
	r := NewConsoleRenderer(&buf)
	r.RenderInterim("Hello안녕") // "Hello"=5 + "안녕"=4 = width 9
	buf.Reset()
	r.RenderInterim("AB") // width = 2
	got := buf.String()
	// Need 9-2=7 spaces padding
	afterText := got[len("\rAB"):]
	spaceCount := len(afterText)
	if spaceCount != 7 {
		t.Errorf("expected 7 padding spaces for mixed width diff, got %d in %q", spaceCount, got)
	}
}

func TestRenderInterim_EmptyString(t *testing.T) {
	var buf bytes.Buffer
	r := NewConsoleRenderer(&buf)
	// Should not panic
	r.RenderInterim("")
}

func TestRenderFinal_WritesWithNewline(t *testing.T) {
	var buf bytes.Buffer
	r := NewConsoleRenderer(&buf)
	r.RenderFinal("완성")
	got := buf.String()
	if !strings.Contains(got, "완성\n") {
		t.Errorf("expected buffer to contain 완성\\n, got %q", got)
	}
}

func TestRenderInterimThenFinal_Sequence(t *testing.T) {
	var buf bytes.Buffer
	r := NewConsoleRenderer(&buf)
	r.RenderInterim("중간1")
	r.RenderInterim("중간2")
	r.RenderFinal("최종 결과")
	got := buf.String()
	// Final output should end with the final text + newline
	if !strings.HasSuffix(got, "최종 결과\n") {
		t.Errorf("expected buffer to end with '최종 결과\\n', got %q", got)
	}
}

func TestConsoleRenderer_ConcurrentSafety(t *testing.T) {
	var buf bytes.Buffer
	r := NewConsoleRenderer(&buf)
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.RenderInterim("concurrent test")
			r.RenderFinal("done")
		}()
	}
	wg.Wait()
}
