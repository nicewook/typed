package deepgram

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	msginterfaces "github.com/deepgram/deepgram-go-sdk/v3/pkg/api/listen/v1/websocket/interfaces"
)

// TranscriptRenderer defines how interim and final transcription results are displayed.
type TranscriptRenderer interface {
	RenderInterim(text string)
	RenderFinal(text string)
}

// BaseHandler provides no-op implementations for Deepgram callback methods
// that Handler does not need to override.
type BaseHandler struct{}

func (b BaseHandler) Open(_ *msginterfaces.OpenResponse) error                   { return nil }
func (b BaseHandler) Metadata(_ *msginterfaces.MetadataResponse) error           { return nil }
func (b BaseHandler) SpeechStarted(_ *msginterfaces.SpeechStartedResponse) error { return nil }
func (b BaseHandler) UtteranceEnd(_ *msginterfaces.UtteranceEndResponse) error   { return nil }
func (b BaseHandler) UnhandledEvent(_ []byte) error                              { return nil }

// Handler implements the Deepgram LiveMessageCallback interface.
// It routes transcription results to a TranscriptRenderer and logs
// errors/close events to an injected io.Writer.
type Handler struct {
	BaseHandler
	renderer  TranscriptRenderer
	errWriter io.Writer
	done      chan struct{}
	closeOnce sync.Once   // prevents double-close panic on done channel
	OnError   func(error) // optional: called on Deepgram error for session cancellation
	debug     bool
}

// NewHandler creates a Handler that routes transcription results to the renderer.
// Errors and close events are written to errWriter.
func NewHandler(renderer TranscriptRenderer, errWriter io.Writer) *Handler {
	return &Handler{
		renderer:  renderer,
		errWriter: errWriter,
		done:      make(chan struct{}),
		debug:     os.Getenv("TYPED_DEBUG_DEEPGRAM") != "",
	}
}

// Message handles a transcription result from Deepgram.
func (h *Handler) Message(mr *msginterfaces.MessageResponse) error {
	if h.debug {
		transcript := ""
		altCount := 0
		if mr != nil {
			altCount = len(mr.Channel.Alternatives)
			if altCount > 0 {
				transcript = strings.TrimSpace(mr.Channel.Alternatives[0].Transcript)
			}
			fmt.Fprintf(
				h.errWriter,
				"[debug] deepgram message is_final=%t speech_final=%t alt_count=%d transcript=%q\n",
				mr.IsFinal,
				mr.SpeechFinal,
				altCount,
				transcript,
			)
		}
	}
	if mr == nil {
		return nil
	}
	if h.renderer == nil {
		return nil
	}
	if len(mr.Channel.Alternatives) == 0 {
		return nil
	}
	text := strings.TrimSpace(mr.Channel.Alternatives[0].Transcript)
	if text == "" {
		return nil
	}

	if mr.IsFinal {
		h.renderer.RenderFinal(text)
	} else {
		h.renderer.RenderInterim(text)
	}
	return nil
}

// UtteranceEnd logs utterance boundaries when debug tracing is enabled.
func (h *Handler) UtteranceEnd(ur *msginterfaces.UtteranceEndResponse) error {
	if h.debug && ur != nil {
		fmt.Fprintf(
			h.errWriter,
			"[debug] deepgram utterance_end channel=%v last_word_end=%.3f\n",
			ur.Channel,
			ur.LastWordEnd,
		)
	}
	return nil
}

// Error handles an error event from Deepgram.
func (h *Handler) Error(er *msginterfaces.ErrorResponse) error {
	fmt.Fprintf(h.errWriter, "[error] Deepgram: %s\n", er.ErrMsg)
	if h.OnError != nil {
		h.OnError(fmt.Errorf("deepgram: %s", er.ErrMsg))
	}
	return nil
}

// Close handles a close event from Deepgram and signals the done channel.
func (h *Handler) Close(_ *msginterfaces.CloseResponse) error {
	fmt.Fprintf(h.errWriter, "[disconnected] Deepgram WebSocket closed\n")
	h.closeOnce.Do(func() { close(h.done) })
	return nil
}

// Done returns a read-only channel that is closed when the Deepgram
// WebSocket connection is closed. Used for shutdown coordination.
func (h *Handler) Done() <-chan struct{} {
	return h.done
}
