package deepgram

import (
	"context"

	interfaces "github.com/deepgram/deepgram-go-sdk/v3/pkg/client/interfaces"
	client "github.com/deepgram/deepgram-go-sdk/v3/pkg/client/listen"
)

// Client wraps the Deepgram SDK's WSCallback and exposes io.Writer.
type Client struct {
	ws *client.WSCallback
}

// NewClient creates a Deepgram live transcription client.
// API key is read from DEEPGRAM_API_KEY environment variable.
func NewClient(ctx context.Context, handler *Handler) (*Client, error) {
	client.Init(client.InitLib{
		LogLevel: client.LogLevelDefault,
	})

	cOptions := &interfaces.ClientOptions{
		EnableKeepAlive: true,
	}

	tOptions := &interfaces.LiveTranscriptionOptions{
		Model:          "nova-2",
		Language:       "ko",
		Encoding:       "linear16",
		SampleRate:     16000,
		Channels:       1,
		InterimResults: true,
		SmartFormat:    true,
		Punctuate:      true,
	}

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

// Stop gracefully closes the WebSocket connection.
func (c *Client) Stop() {
	c.ws.Stop()
}
