package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nicewook/typed/internal/dictation"
)

func answer(action, text string) string {
	inner, _ := json.Marshal(map[string]string{"action": action, "text": text})
	outer, _ := json.Marshal(map[string]any{
		"candidates": []any{map[string]any{
			"content":      map[string]any{"parts": []any{map[string]any{"text": string(inner)}}},
			"finishReason": "STOP",
		}},
	})
	return string(outer)
}

func newTestClient(t *testing.T, h http.HandlerFunc) (*Client, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	c := New("test-key", "")
	c.baseURL = srv.URL
	return c, &hits
}

func TestCorrect_SendsKeyModelAndPreviousPhrase(t *testing.T) {
	var gotPath, gotKey, gotBody string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotKey = r.URL.Path, r.Header.Get("x-goog-api-key")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		io.WriteString(w, answer("append", "내일 네 시에 회의"))
	})

	corr, err := c.Correct(context.Background(), dictation.CorrectionRequest{Text: "음 내일 세 시 아니 네 시에 회의", Previous: "안녕하세요."})
	if err != nil {
		t.Fatal(err)
	}
	if corr.Action != dictation.ActionAppend || corr.Text != "내일 네 시에 회의" {
		t.Fatalf("unexpected correction %+v", corr)
	}
	if gotPath != "/models/"+DefaultModel+":generateContent" {
		t.Fatalf("unexpected path %q", gotPath)
	}
	if gotKey != "test-key" {
		t.Fatalf("API key must go in the x-goog-api-key header, got %q", gotKey)
	}
	if !strings.Contains(gotBody, "안녕하세요.") || !strings.Contains(gotBody, "responseSchema") {
		t.Fatalf("request missing previous phrase or schema: %s", gotBody)
	}
}

func TestCorrect_ReplacePreviousAndNewlinesFlattened(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, answer("replace_previous", "회의는\n금요일입니다"))
	})
	corr, err := c.Correct(context.Background(), dictation.CorrectionRequest{Text: "아니 그게 아니고 금요일", Previous: "회의는 목요일입니다"})
	if err != nil {
		t.Fatal(err)
	}
	if corr.Action != dictation.ActionReplacePrevious || corr.Text != "회의는 금요일입니다" {
		t.Fatalf("unexpected correction %+v", corr)
	}
}

func TestCorrect_ShortPhraseSkipsTheAPI(t *testing.T) {
	c, hits := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("short phrase must not call the API")
	})
	corr, err := c.Correct(context.Background(), dictation.CorrectionRequest{Text: "네"})
	if err != nil || corr.Text != "네" || hits.Load() != 0 {
		t.Fatalf("expected passthrough without a call, got %+v err=%v hits=%d", corr, err, hits.Load())
	}
}

func TestCorrect_429PausesCallsAndNotifiesOnce(t *testing.T) {
	c, hits := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":{"status":"RESOURCE_EXHAUSTED","message":"quota","details":[{"retryDelay":"20s"}]}}`)
	})
	var notices []string
	c.OnLimit = func(m string) { notices = append(notices, m) }

	req := dictation.CorrectionRequest{Text: "한도에 걸리는 문장입니다"}
	if _, err := c.Correct(context.Background(), req); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}
	if _, err := c.Correct(context.Background(), req); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited during backoff, got %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("backoff must not call the API again, got %d calls", hits.Load())
	}
	if len(notices) != 1 {
		t.Fatalf("expected one notice, got %v", notices)
	}
	if w := c.blockedUntil.Sub(c.now()); w < 15*time.Second || w > 25*time.Second {
		t.Fatalf("expected ~20s backoff from retryDelay, got %v", w)
	}
}

func TestCorrect_DailyQuotaPausesForAnHour(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":{"message":"Quota exceeded for metric generate_content_free_tier_requests, limit: GenerateRequestsPerDayPerProjectPerModel-FreeTier"}}`)
	})
	_, _ = c.Correct(context.Background(), dictation.CorrectionRequest{Text: "오늘 한도를 다 쓴 문장"})
	if w := c.blockedUntil.Sub(c.now()); w < 50*time.Minute {
		t.Fatalf("expected an hour-long pause for the daily quota, got %v", w)
	}
}

func TestCorrect_LocalRateLimitPerMinute(t *testing.T) {
	c, hits := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, answer("append", "문장입니다"))
	})
	c.MaxPerMinute = 2
	req := dictation.CorrectionRequest{Text: "분당 한도를 시험하는 문장"}
	for i := 0; i < 2; i++ {
		if _, err := c.Correct(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Correct(context.Background(), req); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected local limit, got %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 API calls, got %d", hits.Load())
	}
}

func TestCorrect_BadAnswersAreErrors(t *testing.T) {
	for name, body := range map[string]string{
		"not json":       `{"candidates":[{"content":{"parts":[{"text":"그냥 문장"}]},"finishReason":"STOP"}]}`,
		"unknown action": answer("delete_everything", ""),
		"truncated":      `{"candidates":[{"content":{"parts":[{"text":"{\"action\":\"app"}]},"finishReason":"MAX_TOKENS"}]}`,
		"blocked":        `{"promptFeedback":{"blockReason":"SAFETY"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
			if _, err := c.Correct(context.Background(), dictation.CorrectionRequest{Text: "교정할 충분히 긴 문장"}); err == nil {
				t.Fatal("expected an error so the raw phrase is typed")
			}
		})
	}
}

func TestCorrect_ServerErrorIsReported(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":{"status":"PERMISSION_DENIED","message":"API key not valid"}}`)
	})
	_, err := c.Correct(context.Background(), dictation.CorrectionRequest{Text: "키가 잘못된 경우의 문장"})
	if err == nil || !strings.Contains(err.Error(), "API key not valid") {
		t.Fatalf("expected API error message, got %v", err)
	}
}
