package deepgram

import (
	"context"
	"os"
	"strconv"
	"sync"

	interfaces "github.com/deepgram/deepgram-go-sdk/v3/pkg/client/interfaces"
	client "github.com/deepgram/deepgram-go-sdk/v3/pkg/client/listen"

	msginterfaces "github.com/deepgram/deepgram-go-sdk/v3/pkg/api/listen/v1/websocket/interfaces"
)

var initOnce sync.Once

// BuildClientOptions returns ClientOptions with keep-alive enabled.
func BuildClientOptions() *interfaces.ClientOptions {
	return &interfaces.ClientOptions{
		EnableKeepAlive: true,
	}
}

// BuildTranscriptionOptions returns LiveTranscriptionOptions configured for
// Korean real-time STT with VAD events.
// The UtteranceEndMs value can be overridden via the TYPED_UTTERANCE_END_MS
// environment variable; non-numeric values fall back to the default "1000".
func BuildTranscriptionOptions() *interfaces.LiveTranscriptionOptions {
	// Deepgram rejects utterance_end_ms below 1000.
	utteranceEndMs := strconv.Itoa(envMillis("TYPED_UTTERANCE_END_MS", 1000, 1000, 5000))
	// Silence that ends a phrase (speech_final). typed commits and types one
	// phrase per pause, so this is the main latency knob.
	endpointingMs := strconv.Itoa(envMillis("TYPED_ENDPOINTING_MS", 600, 100, 3000))

	return &interfaces.LiveTranscriptionOptions{
		Endpointing:    endpointingMs,
		Model:          "nova-3",
		Language:       "ko",
		Encoding:       "linear16",
		SampleRate:     16000,
		Channels:       1,
		InterimResults: true,
		SmartFormat:    true,
		VadEvents:      true,
		UtteranceEndMs: utteranceEndMs,
	}
}

// envMillis reads a millisecond setting, falling back to def when the value
// is missing, not a number, or outside [min, max].
func envMillis(name string, def, min, max int) int {
	v, err := strconv.Atoi(os.Getenv(name))
	if err != nil || v < min || v > max {
		return def
	}
	return v
}

// Client wraps the Deepgram SDK's WSCallback and exposes io.Writer.
type Client struct {
	ws *client.WSCallback
}

// NewClient creates a Deepgram live transcription client.
// API key is read from DEEPGRAM_API_KEY environment variable.
func NewClient(ctx context.Context, handler msginterfaces.LiveMessageCallback) (*Client, error) {
	initOnce.Do(func() {
		client.Init(client.InitLib{
			LogLevel: client.LogLevelDefault,
		})
	})

	cOptions := BuildClientOptions()
	tOptions := BuildTranscriptionOptions()

	ws, err := client.NewWSUsingCallback(ctx, "", cOptions, tOptions, handler)
	if err != nil {
		return nil, err
	}

	return &Client{ws: ws}, nil
}

// Connect establishes the WebSocket connection.
func (c *Client) Connect() bool {
	return c.ws.Connect()
}

// Write sends audio bytes to Deepgram, implementing io.Writer.
func (c *Client) Write(p []byte) (int, error) {
	return c.ws.Write(p)
}

// Finalize sends a finalize message to Deepgram to flush remaining audio.
func (c *Client) Finalize() error {
	return c.ws.Finalize()
}

// Finish gracefully closes the WebSocket connection.
func (c *Client) Finish() {
	c.ws.Stop()
}
