package deepgram

import (
	"fmt"
	"strings"

	api "github.com/deepgram/deepgram-go-sdk/v3/pkg/api/listen/v1/websocket/interfaces"

	"github.com/nicewook/typed/internal/display"
)

// Handler implements the Deepgram LiveMessageCallback interface.
type Handler struct {
	renderer *display.ConsoleRenderer
}

// NewHandler creates a Handler that routes transcription results to the renderer.
func NewHandler(renderer *display.ConsoleRenderer) *Handler {
	return &Handler{renderer: renderer}
}

func (h *Handler) Open(_ *api.OpenResponse) error {
	fmt.Println("[connected] Deepgram WebSocket opened")
	return nil
}

func (h *Handler) Message(mr *api.MessageResponse) error {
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

func (h *Handler) Metadata(_ *api.MetadataResponse) error          { return nil }
func (h *Handler) SpeechStarted(_ *api.SpeechStartedResponse) error { return nil }
func (h *Handler) UtteranceEnd(_ *api.UtteranceEndResponse) error   { return nil }

func (h *Handler) Close(_ *api.CloseResponse) error {
	fmt.Println("\n[disconnected] Deepgram WebSocket closed")
	return nil
}

func (h *Handler) Error(er *api.ErrorResponse) error {
	fmt.Printf("\n[error] Deepgram: %s\n", er.ErrMsg)
	return nil
}

func (h *Handler) UnhandledEvent(byData []byte) error { return nil }
