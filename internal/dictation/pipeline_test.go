package dictation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeOutput applies keystrokes to an in-memory text box.
type fakeOutput struct {
	mu  sync.Mutex
	box []rune
	ops []string
}

func (f *fakeOutput) TypeText(text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.box = append(f.box, []rune(text)...)
	f.ops = append(f.ops, "type:"+text)
	return nil
}

func (f *fakeOutput) PressEnter() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.box = append(f.box, '\n')
	f.ops = append(f.ops, "enter")
	return nil
}

func (f *fakeOutput) Backspace(n int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n > len(f.box) {
		n = len(f.box)
	}
	f.box = f.box[:len(f.box)-n]
	f.ops = append(f.ops, fmt.Sprintf("backspace:%d", n))
	return nil
}

func (f *fakeOutput) text() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return string(f.box)
}

// fakeGuard counts user activity; a mark is valid until the next activity.
type fakeGuard struct {
	mu       sync.Mutex
	activity int
}

func (g *fakeGuard) Mark() any {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.activity
}

func (g *fakeGuard) Valid(m any) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	v, ok := m.(int)
	return ok && v == g.activity
}

func (g *fakeGuard) userTouched() {
	g.mu.Lock()
	g.activity++
	g.mu.Unlock()
}

type correctorFunc func(context.Context, CorrectionRequest) (Correction, error)

func (f correctorFunc) Correct(ctx context.Context, r CorrectionRequest) (Correction, error) {
	return f(ctx, r)
}

func newTestPipeline(t *testing.T, mutate func(*Config)) (*Pipeline, *fakeOutput, *fakeGuard) {
	t.Helper()
	out, guard := &fakeOutput{}, &fakeGuard{}
	cfg := Config{Output: out, Guard: guard}
	if mutate != nil {
		mutate(&cfg)
	}
	p := New(cfg)
	p.BeginSession()
	return p, out, guard
}

// say delivers finals followed by a pause, then waits for the typing.
func say(t *testing.T, p *Pipeline, finals ...string) {
	t.Helper()
	for _, f := range finals {
		p.RenderFinal(f)
	}
	p.RenderBoundary()
	if !p.waitIdle(time.Second) {
		t.Fatal("pipeline did not finish typing")
	}
}

func TestPipeline_InterimIsNeverTyped(t *testing.T) {
	p, out, _ := newTestPipeline(t, nil)
	p.RenderInterim("오늘은")
	p.RenderInterim("오늘은 날씨가")
	p.waitIdle(time.Second)
	if got := out.text(); got != "" {
		t.Fatalf("expected nothing typed before a pause, got %q", got)
	}
}

func TestPipeline_FinalsJoinWithSpacesAndTypeOncePerPause(t *testing.T) {
	p, out, _ := newTestPipeline(t, nil)
	say(t, p, "오늘은", "좋아요.")
	say(t, p, "내일도", "좋겠죠")
	if got := out.text(); got != "오늘은 좋아요. 내일도 좋겠죠" {
		t.Fatalf("unexpected text %q", got)
	}
	if len(out.ops) != 2 {
		t.Fatalf("expected exactly one keystroke burst per pause, got %v", out.ops)
	}
}

func TestPipeline_NoSpaceBeforePunctuation(t *testing.T) {
	p, out, _ := newTestPipeline(t, nil)
	say(t, p, "정말", "?")
	if got := out.text(); got != "정말?" {
		t.Fatalf("unexpected text %q", got)
	}
}

func TestPipeline_DeleteLastErasesExactlyThePreviousPhrase(t *testing.T) {
	p, out, _ := newTestPipeline(t, nil)
	say(t, p, "첫 문장")
	say(t, p, "둘째 문장")
	say(t, p, "지워 줘.")
	if got := out.text(); got != "첫 문장" {
		t.Fatalf("unexpected text after delete %q", got)
	}
	say(t, p, "삭제")
	if got := out.text(); got != "" {
		t.Fatalf("expected second delete to erase the first phrase, got %q", got)
	}
	say(t, p, "취소")
	if got := out.text(); got != "" {
		t.Fatalf("delete with nothing typed must not send backspaces, got %q (ops %v)", got, out.ops)
	}
}

func TestPipeline_DeleteRefusedAfterUserActivity(t *testing.T) {
	p, out, guard := newTestPipeline(t, nil)
	out.box = []rune("사용자가 쓴 글 ")
	say(t, p, "받아쓴 문장")
	guard.userTouched() // user clicked elsewhere or typed
	say(t, p, "지워줘")
	if got := out.text(); got != "사용자가 쓴 글 받아쓴 문장" {
		t.Fatalf("expected no erase after user activity, got %q", got)
	}
	for _, op := range out.ops {
		if strings.HasPrefix(op, "backspace") {
			t.Fatalf("expected no backspace, got ops %v", out.ops)
		}
	}
}

func TestPipeline_DeleteAllStopsAtUserActivity(t *testing.T) {
	p, out, guard := newTestPipeline(t, nil)
	say(t, p, "하나")
	guard.userTouched()
	say(t, p, "둘")
	say(t, p, "셋")
	say(t, p, "다 지워")
	if got := out.text(); got != "하나" {
		t.Fatalf("expected delete-all to stop at the last user activity, got %q", got)
	}
}

func TestPipeline_TrailingOverTypesThenSends(t *testing.T) {
	p, out, _ := newTestPipeline(t, nil)
	say(t, p, "안녕하세요", "오버.")
	if got := out.text(); got != "안녕하세요\n" {
		t.Fatalf("unexpected text %q", got)
	}
	say(t, p, "지워줘")
	if got := out.text(); got != "안녕하세요\n" {
		t.Fatalf("text already sent must not be erased, got %q", got)
	}
}

func TestPipeline_StopCommandCallsOnStop(t *testing.T) {
	stopped := make(chan struct{}, 1)
	p, out, _ := newTestPipeline(t, func(c *Config) { c.OnStop = func() { stopped <- struct{}{} } })
	say(t, p, "그만")
	select {
	case <-stopped:
	default:
		t.Fatal("expected OnStop")
	}
	if out.text() != "" {
		t.Fatalf("command must not be typed, got %q", out.text())
	}
}

func TestPipeline_NewSessionCannotEraseEarlierRecording(t *testing.T) {
	p, out, _ := newTestPipeline(t, nil)
	say(t, p, "이전 녹음")
	p.EndSession()
	p.BeginSession()
	say(t, p, "지워줘")
	if got := out.text(); got != "이전 녹음" {
		t.Fatalf("expected earlier recording to stay, got %q", got)
	}
}

func TestPipeline_EndSessionCommitsPendingWithoutPause(t *testing.T) {
	p, out, _ := newTestPipeline(t, nil)
	p.RenderFinal("마지막")
	p.RenderFinal("말")
	p.EndSession()
	if got := out.text(); got != "마지막 말" {
		t.Fatalf("expected pending phrase typed at end, got %q", got)
	}
}

func TestPipeline_LongSpeechIsCommittedInPieces(t *testing.T) {
	p, out, _ := newTestPipeline(t, func(c *Config) { c.MaxPhraseRunes = 10 })
	p.RenderFinal("가나다라마")
	p.RenderFinal("바사아자차")
	p.waitIdle(time.Second)
	if got := out.text(); got != "가나다라마 바사아자차" {
		t.Fatalf("expected forced commit for long speech, got %q", got)
	}
}

func TestPipeline_CorrectorAppendsCleanedText(t *testing.T) {
	p, out, _ := newTestPipeline(t, func(c *Config) {
		c.Corrector = correctorFunc(func(_ context.Context, r CorrectionRequest) (Correction, error) {
			return Correction{Action: ActionAppend, Text: "내일 네 시에 회의"}, nil
		})
	})
	say(t, p, "음 내일 세 시, 아니 네 시에 회의")
	if got := out.text(); got != "내일 네 시에 회의" {
		t.Fatalf("unexpected text %q", got)
	}
}

func TestPipeline_CorrectorReplacesPreviousPhraseWhenOwned(t *testing.T) {
	var seenPrev string
	p, out, _ := newTestPipeline(t, func(c *Config) {
		c.Corrector = correctorFunc(func(_ context.Context, r CorrectionRequest) (Correction, error) {
			if strings.HasPrefix(r.Text, "아니") {
				seenPrev = r.Previous
				return Correction{Action: ActionReplacePrevious, Text: "회의는 금요일입니다"}, nil
			}
			return Correction{Action: ActionAppend, Text: r.Text}, nil
		})
	})
	say(t, p, "시작합니다.")
	say(t, p, "회의는 목요일입니다")
	say(t, p, "아니 그게 아니고 금요일")
	if seenPrev != "회의는 목요일입니다" {
		t.Fatalf("expected previous phrase in request, got %q", seenPrev)
	}
	if got := out.text(); got != "시작합니다. 회의는 금요일입니다" {
		t.Fatalf("unexpected text %q", got)
	}
}

func TestPipeline_ReplaceFallsBackToAppendWhenNotOwned(t *testing.T) {
	p, out, guard := newTestPipeline(t, func(c *Config) {
		c.Corrector = correctorFunc(func(_ context.Context, r CorrectionRequest) (Correction, error) {
			return Correction{Action: ActionReplacePrevious, Text: "바뀐 문장"}, nil
		})
	})
	out.box = []rune("기존 ")
	guard.userTouched()
	say(t, p, "새 문장")
	if got := out.text(); got != "기존 새 문장" {
		t.Fatalf("expected raw append when previous phrase is not owned, got %q", got)
	}
}

func TestPipeline_CorrectorFailureOrTimeoutTypesRaw(t *testing.T) {
	for name, c := range map[string]Corrector{
		"error": correctorFunc(func(context.Context, CorrectionRequest) (Correction, error) {
			return Correction{}, errors.New("429")
		}),
		"timeout": correctorFunc(func(ctx context.Context, _ CorrectionRequest) (Correction, error) {
			<-ctx.Done()
			return Correction{}, ctx.Err()
		}),
		"drops speech": correctorFunc(func(context.Context, CorrectionRequest) (Correction, error) {
			return Correction{Action: ActionAppend, Text: ""}, nil
		}),
	} {
		t.Run(name, func(t *testing.T) {
			p, out, _ := newTestPipeline(t, func(cfg *Config) {
				cfg.Corrector = c
				cfg.CorrectTimeout = 50 * time.Millisecond
			})
			say(t, p, "교정이 실패해도 원문은 입력돼야 합니다")
			if got := out.text(); got != "교정이 실패해도 원문은 입력돼야 합니다" {
				t.Fatalf("expected raw text, got %q", got)
			}
		})
	}
}

func TestParseCommand(t *testing.T) {
	cases := []struct {
		in   string
		cmd  Command
		rest string
	}{
		{"오버", CmdSend, ""},
		{"Over.", CmdSend, ""},
		{"보고서 보내 오버", CmdSend, "보고서 보내"},
		{"지워 줘", CmdDeleteLast, ""},
		{"삭제.", CmdDeleteLast, ""},
		{"다 지워 줘", CmdDeleteAll, ""},
		{"그만!", CmdStop, ""},
		{"파일을 삭제했어", CmdNone, "파일을 삭제했어"},
		{"이제 그만 하자", CmdNone, "이제 그만 하자"},
		{"게임오버", CmdNone, "게임오버"},
	}
	for _, c := range cases {
		cmd, rest := ParseCommand(c.in)
		if cmd != c.cmd || rest != c.rest {
			t.Errorf("ParseCommand(%q) = (%v, %q), want (%v, %q)", c.in, cmd, rest, c.cmd, c.rest)
		}
	}
}

type failingOutput struct{ fakeOutput }

func (f *failingOutput) TypeText(string) error { return errors.New("SendInput failed: Access is denied.") }

func TestPipeline_TypingFailureIsReported(t *testing.T) {
	var got error
	out := &failingOutput{}
	p := New(Config{Output: out, Guard: &fakeGuard{}, OnError: func(err error) { got = err }})
	p.BeginSession()
	say(t, p, "관리자 창")
	if got == nil {
		t.Fatal("expected typing failure to be reported")
	}
}
