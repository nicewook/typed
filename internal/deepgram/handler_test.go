package deepgram

import (
	"bytes"
	"sync"
	"testing"

	msginterfaces "github.com/deepgram/deepgram-go-sdk/v3/pkg/api/listen/v1/websocket/interfaces"
)

// mockRenderer records calls to RenderInterim and RenderFinal.
type mockRenderer struct {
	interimCalls []string
	finalCalls   []string
	mu           sync.Mutex
}

func (m *mockRenderer) RenderInterim(text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.interimCalls = append(m.interimCalls, text)
}

func (m *mockRenderer) RenderFinal(text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.finalCalls = append(m.finalCalls, text)
}

// newMessageResponse creates a MessageResponse for testing.
func newMessageResponse(transcript string, isFinal bool) *msginterfaces.MessageResponse {
	return &msginterfaces.MessageResponse{
		IsFinal: isFinal,
		Channel: msginterfaces.Channel{
			Alternatives: []msginterfaces.Alternative{{Transcript: transcript}},
		},
	}
}

// Compile-time interface check.
var _ msginterfaces.LiveMessageCallback = (*Handler)(nil)

func TestHandler_SatisfiesLiveMessageCallback(t *testing.T) {
	// The compile-time check above is the real test.
	// This test exists to document the requirement.
	var _ msginterfaces.LiveMessageCallback = (*Handler)(nil)
}

func TestHandler_Message_Interim(t *testing.T) {
	m := &mockRenderer{}
	errBuf := &bytes.Buffer{}
	h := NewHandler(m, errBuf)

	err := h.Message(newMessageResponse("hello", false))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.interimCalls) != 1 || m.interimCalls[0] != "hello" {
		t.Errorf("expected RenderInterim(\"hello\"), got interimCalls=%v", m.interimCalls)
	}
	if len(m.finalCalls) != 0 {
		t.Errorf("expected no RenderFinal calls, got %v", m.finalCalls)
	}
}

func TestHandler_Message_Final(t *testing.T) {
	m := &mockRenderer{}
	errBuf := &bytes.Buffer{}
	h := NewHandler(m, errBuf)

	err := h.Message(newMessageResponse("done", true))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.finalCalls) != 1 || m.finalCalls[0] != "done" {
		t.Errorf("expected RenderFinal(\"done\"), got finalCalls=%v", m.finalCalls)
	}
	if len(m.interimCalls) != 0 {
		t.Errorf("expected no RenderInterim calls, got %v", m.interimCalls)
	}
}

func TestHandler_Message_DebugLogsRawEvent(t *testing.T) {
	t.Setenv("TYPED_DEBUG_DEEPGRAM", "1")

	m := &mockRenderer{}
	errBuf := &bytes.Buffer{}
	h := NewHandler(m, errBuf)

	err := h.Message(&msginterfaces.MessageResponse{
		IsFinal:     true,
		SpeechFinal: true,
		Channel: msginterfaces.Channel{
			Alternatives: []msginterfaces.Alternative{{Transcript: "hello"}},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := errBuf.String()
	if !bytes.Contains([]byte(output), []byte("[debug] deepgram message")) {
		t.Fatalf("expected debug message log, got: %s", output)
	}
	if !bytes.Contains([]byte(output), []byte("is_final=true")) {
		t.Fatalf("expected is_final field in log, got: %s", output)
	}
	if !bytes.Contains([]byte(output), []byte("speech_final=true")) {
		t.Fatalf("expected speech_final field in log, got: %s", output)
	}
	if !bytes.Contains([]byte(output), []byte(`transcript="hello"`)) {
		t.Fatalf("expected transcript in log, got: %s", output)
	}
}

func TestHandler_Message_EmptyTranscript(t *testing.T) {
	m := &mockRenderer{}
	errBuf := &bytes.Buffer{}
	h := NewHandler(m, errBuf)

	err := h.Message(newMessageResponse("", false))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.interimCalls) != 0 {
		t.Errorf("expected no RenderInterim calls, got %v", m.interimCalls)
	}
	if len(m.finalCalls) != 0 {
		t.Errorf("expected no RenderFinal calls, got %v", m.finalCalls)
	}
}

func TestHandler_Message_WhitespaceOnly(t *testing.T) {
	m := &mockRenderer{}
	errBuf := &bytes.Buffer{}
	h := NewHandler(m, errBuf)

	err := h.Message(newMessageResponse("   \t\n  ", false))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.interimCalls) != 0 {
		t.Errorf("expected no RenderInterim calls, got %v", m.interimCalls)
	}
	if len(m.finalCalls) != 0 {
		t.Errorf("expected no RenderFinal calls, got %v", m.finalCalls)
	}
}

func TestHandler_Message_NoAlternatives(t *testing.T) {
	m := &mockRenderer{}
	errBuf := &bytes.Buffer{}
	h := NewHandler(m, errBuf)

	mr := &msginterfaces.MessageResponse{
		IsFinal: false,
		Channel: msginterfaces.Channel{
			Alternatives: []msginterfaces.Alternative{},
		},
	}

	err := h.Message(mr)
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
}

func TestHandler_Message_NilChannel(t *testing.T) {
	m := &mockRenderer{}
	errBuf := &bytes.Buffer{}
	h := NewHandler(m, errBuf)

	// Channel is a value type (zero value), Alternatives will be nil slice
	mr := &msginterfaces.MessageResponse{
		IsFinal: false,
	}

	err := h.Message(mr)
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
}

func TestHandler_Error_LogsToWriter(t *testing.T) {
	m := &mockRenderer{}
	errBuf := &bytes.Buffer{}
	h := NewHandler(m, errBuf)

	er := &msginterfaces.ErrorResponse{
		ErrMsg: "test error",
	}

	err := h.Error(er)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := errBuf.String()
	if output == "" {
		t.Fatal("expected error message written to errWriter, got empty")
	}
	if !bytes.Contains([]byte(output), []byte("test error")) {
		t.Errorf("expected output to contain 'test error', got: %s", output)
	}
}

func TestHandler_Close_LogsToWriter(t *testing.T) {
	m := &mockRenderer{}
	errBuf := &bytes.Buffer{}
	h := NewHandler(m, errBuf)

	cr := &msginterfaces.CloseResponse{}

	err := h.Close(cr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := errBuf.String()
	if output == "" {
		t.Fatal("expected close message written to errWriter, got empty")
	}
}

func TestHandler_Close_SignalsDone(t *testing.T) {
	m := &mockRenderer{}
	errBuf := &bytes.Buffer{}
	h := NewHandler(m, errBuf)

	cr := &msginterfaces.CloseResponse{}

	err := h.Close(cr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// done channel should be closed after Close callback
	select {
	case <-h.Done():
		// success — channel is closed
	default:
		t.Fatal("expected done channel to be closed after Close callback")
	}
}

func TestHandler_UtteranceEnd_DebugLogsEvent(t *testing.T) {
	t.Setenv("TYPED_DEBUG_DEEPGRAM", "1")

	m := &mockRenderer{}
	errBuf := &bytes.Buffer{}
	h := NewHandler(m, errBuf)

	err := h.UtteranceEnd(&msginterfaces.UtteranceEndResponse{
		Channel:     []int{0, 1},
		LastWordEnd: 1.25,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := errBuf.String()
	if !bytes.Contains([]byte(output), []byte("[debug] deepgram utterance_end")) {
		t.Fatalf("expected utterance_end debug log, got: %s", output)
	}
	if !bytes.Contains([]byte(output), []byte("last_word_end=1.250")) {
		t.Fatalf("expected last_word_end in log, got: %s", output)
	}
}

func TestBaseHandler_AllMethodsReturnNil(t *testing.T) {
	b := BaseHandler{}

	if err := b.Open(nil); err != nil {
		t.Errorf("Open returned non-nil: %v", err)
	}
	if err := b.Metadata(nil); err != nil {
		t.Errorf("Metadata returned non-nil: %v", err)
	}
	if err := b.SpeechStarted(nil); err != nil {
		t.Errorf("SpeechStarted returned non-nil: %v", err)
	}
	if err := b.UtteranceEnd(nil); err != nil {
		t.Errorf("UtteranceEnd returned non-nil: %v", err)
	}
	if err := b.UnhandledEvent(nil); err != nil {
		t.Errorf("UnhandledEvent returned non-nil: %v", err)
	}
}

// boundaryRenderer also records phrase boundaries.
type boundaryRenderer struct {
	mockRenderer
	boundaries int
}

func (b *boundaryRenderer) RenderBoundary() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.boundaries++
}

func TestHandler_SpeechFinalSignalsBoundaryAfterFinal(t *testing.T) {
	r := &boundaryRenderer{}
	h := NewHandler(r, &bytes.Buffer{})

	mr := newMessageResponse("안녕하세요", true)
	mr.SpeechFinal = true
	if err := h.Message(mr); err != nil {
		t.Fatal(err)
	}
	notSpeechFinal := newMessageResponse("계속", true)
	if err := h.Message(notSpeechFinal); err != nil {
		t.Fatal(err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.finalCalls) != 2 || r.boundaries != 1 {
		t.Fatalf("expected 2 finals and 1 boundary, got finals=%v boundaries=%d", r.finalCalls, r.boundaries)
	}
}

func TestHandler_UtteranceEndSignalsBoundary(t *testing.T) {
	r := &boundaryRenderer{}
	h := NewHandler(r, &bytes.Buffer{})
	if err := h.UtteranceEnd(&msginterfaces.UtteranceEndResponse{}); err != nil {
		t.Fatal(err)
	}
	if r.boundaries != 1 {
		t.Fatalf("expected boundary on utterance end, got %d", r.boundaries)
	}
}

func TestHandler_FromFinalizeMarksFlushDoneEvenWhenEmpty(t *testing.T) {
	r := &boundaryRenderer{}
	h := NewHandler(r, &bytes.Buffer{})

	select {
	case <-h.FlushDone():
		t.Fatal("flush must not be done before finalize response")
	default:
	}

	mr := newMessageResponse("", true)
	mr.FromFinalize = true
	if err := h.Message(mr); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.FlushDone():
	default:
		t.Fatal("expected flush done after from_finalize result")
	}
	if r.boundaries != 1 {
		t.Fatalf("expected finalize result to commit the phrase, got %d boundaries", r.boundaries)
	}
	select {
	case <-h.Done():
		t.Fatal("finalize must not be reported as socket close")
	default:
	}
}

func TestHandler_CloseAlsoMarksFlushDone(t *testing.T) {
	h := NewHandler(&mockRenderer{}, &bytes.Buffer{})
	_ = h.Close(&msginterfaces.CloseResponse{})
	select {
	case <-h.FlushDone():
	default:
		t.Fatal("expected flush done after close")
	}
}
