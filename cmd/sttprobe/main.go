// Command sttprobe streams a 16 kHz mono 16-bit WAV file to Deepgram at
// real-time speed with typed's live options and prints every event with its
// offset from the start of the audio. Use it to check phrase boundaries,
// latency, and recognition quality without speaking.
//
//	go run ./cmd/sttprobe -wav sample.wav
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	msginterfaces "github.com/deepgram/deepgram-go-sdk/v3/pkg/api/listen/v1/websocket/interfaces"

	"github.com/nicewook/typed/internal/deepgram"
	"github.com/nicewook/typed/internal/dictation"
)

var start time.Time

func stamp() string { return fmt.Sprintf("%6.2fs", time.Since(start).Seconds()) }

type probe struct {
	deepgram.BaseHandler
	done chan struct{}
}

func (p *probe) Message(mr *msginterfaces.MessageResponse) error {
	text := ""
	if len(mr.Channel.Alternatives) > 0 {
		text = strings.TrimSpace(mr.Channel.Alternatives[0].Transcript)
	}
	kind := "interim"
	if mr.IsFinal {
		kind = "FINAL"
	}
	flags := ""
	if mr.SpeechFinal {
		flags += " speech_final"
	}
	if mr.FromFinalize {
		flags += " from_finalize"
	}
	fmt.Printf("%s %-7s%s audio=[%.2f..%.2f] %q\n", stamp(), kind, flags, mr.Start, mr.Start+mr.Duration, text)
	return nil
}

func (p *probe) UtteranceEnd(ur *msginterfaces.UtteranceEndResponse) error {
	fmt.Printf("%s UTTERANCE_END last_word_end=%.2f\n", stamp(), ur.LastWordEnd)
	return nil
}

func (p *probe) SpeechStarted(*msginterfaces.SpeechStartedResponse) error {
	fmt.Printf("%s speech_started\n", stamp())
	return nil
}

func (p *probe) Error(er *msginterfaces.ErrorResponse) error {
	fmt.Printf("%s ERROR %s\n", stamp(), er.ErrMsg)
	return nil
}

func (p *probe) Close(*msginterfaces.CloseResponse) error {
	fmt.Printf("%s closed\n", stamp())
	select {
	case <-p.done:
	default:
		close(p.done)
	}
	return nil
}

// printOutput shows what the dictation pipeline would type, with timing.
type printOutput struct{}

func (printOutput) TypeText(text string) error {
	fmt.Printf("%s >>> TYPE %q\n", stamp(), text)
	return nil
}
func (printOutput) PressEnter() error {
	fmt.Printf("%s >>> ENTER\n", stamp())
	return nil
}
func (printOutput) Backspace(n int) error {
	fmt.Printf("%s >>> BACKSPACE %d\n", stamp(), n)
	return nil
}

type alwaysValid struct{}

func (alwaysValid) Mark() any      { return nil }
func (alwaysValid) Valid(any) bool { return true }

func main() {
	wav := flag.String("wav", "", "16 kHz mono 16-bit PCM WAV file")
	pipeline := flag.Bool("pipeline", false, "also run typed's dictation pipeline and show what it would type")
	flag.Parse()
	data, err := os.ReadFile(*wav)
	if err != nil {
		log.Fatal(err)
	}
	if len(data) <= 44 {
		log.Fatal("file too short")
	}
	pcm := data[44:]

	opts := deepgram.BuildTranscriptionOptions()
	fmt.Printf("model=%s language=%s endpointing=%s utterance_end_ms=%s\n", opts.Model, opts.Language, opts.Endpointing, opts.UtteranceEndMs)

	p := &probe{done: make(chan struct{})}
	var callback msginterfaces.LiveMessageCallback = p
	var dict *dictation.Pipeline
	if *pipeline {
		dict = dictation.New(dictation.Config{Output: printOutput{}, Guard: alwaysValid{}})
		dict.BeginSession()
		callback = &tee{probe: p, real: deepgram.NewHandler(dict, os.Stderr)}
	}
	client, err := deepgram.NewClient(context.Background(), callback)
	if err != nil {
		log.Fatal(err)
	}
	if !client.Connect() {
		log.Fatal("connect failed")
	}

	start = time.Now()
	const chunk = 640 // 20 ms at 16 kHz mono s16
	ticker := time.NewTicker(20 * time.Millisecond)
	for off := 0; off < len(pcm); off += chunk {
		<-ticker.C
		end := min(off+chunk, len(pcm))
		if _, err := client.Write(pcm[off:end]); err != nil {
			log.Fatal(err)
		}
	}
	ticker.Stop()
	fmt.Printf("%s audio sent, finalizing\n", stamp())
	_ = client.Finalize()
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
	}
	if dict != nil {
		dict.EndSession()
	}
	client.Finish()
}

// tee prints every event and also feeds it to typed's real handler.
type tee struct {
	probe *probe
	real  *deepgram.Handler
}

func (t *tee) Open(o *msginterfaces.OpenResponse) error         { return nil }
func (t *tee) Metadata(m *msginterfaces.MetadataResponse) error { return nil }
func (t *tee) UnhandledEvent([]byte) error                      { return nil }
func (t *tee) SpeechStarted(s *msginterfaces.SpeechStartedResponse) error {
	return t.probe.SpeechStarted(s)
}
func (t *tee) Message(mr *msginterfaces.MessageResponse) error {
	_ = t.probe.Message(mr)
	return t.real.Message(mr)
}
func (t *tee) UtteranceEnd(ur *msginterfaces.UtteranceEndResponse) error {
	_ = t.probe.UtteranceEnd(ur)
	return t.real.UtteranceEnd(ur)
}
func (t *tee) Error(er *msginterfaces.ErrorResponse) error { return t.probe.Error(er) }
func (t *tee) Close(cr *msginterfaces.CloseResponse) error {
	_ = t.real.Close(cr)
	return t.probe.Close(cr)
}
