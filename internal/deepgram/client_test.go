package deepgram

import (
	"testing"
)

func TestBuildClientOptions_KeepAlive(t *testing.T) {
	opts := BuildClientOptions()
	if !opts.EnableKeepAlive {
		t.Error("expected EnableKeepAlive to be true")
	}
}

func TestBuildTranscriptionOptions_Defaults(t *testing.T) {
	opts := BuildTranscriptionOptions()
	if opts.Model != "nova-3" {
		t.Errorf("expected Model=nova-3, got %s", opts.Model)
	}
	if opts.Language != "ko" {
		t.Errorf("expected Language=ko, got %s", opts.Language)
	}
	if opts.Encoding != "linear16" {
		t.Errorf("expected Encoding=linear16, got %s", opts.Encoding)
	}
	if opts.SampleRate != 16000 {
		t.Errorf("expected SampleRate=16000, got %d", opts.SampleRate)
	}
	if opts.Channels != 1 {
		t.Errorf("expected Channels=1, got %d", opts.Channels)
	}
	if !opts.InterimResults {
		t.Error("expected InterimResults=true")
	}
	if !opts.SmartFormat {
		t.Error("expected SmartFormat=true")
	}
	if !opts.VadEvents {
		t.Error("expected VadEvents=true")
	}
	if opts.Punctuate {
		t.Error("expected Punctuate to not be set (false)")
	}
}

func TestBuildTranscriptionOptions_UtteranceEnd_Default(t *testing.T) {
	opts := BuildTranscriptionOptions()
	if opts.UtteranceEndMs != "1000" {
		t.Errorf("expected UtteranceEndMs=1000, got %s", opts.UtteranceEndMs)
	}
}

func TestBuildTranscriptionOptions_UtteranceEnd_EnvOverride(t *testing.T) {
	t.Setenv("TYPED_UTTERANCE_END_MS", "1500")
	opts := BuildTranscriptionOptions()
	if opts.UtteranceEndMs != "1500" {
		t.Errorf("expected UtteranceEndMs=1500, got %s", opts.UtteranceEndMs)
	}
}

func TestBuildTranscriptionOptions_UtteranceEnd_InvalidEnv(t *testing.T) {
	t.Setenv("TYPED_UTTERANCE_END_MS", "abc")
	opts := BuildTranscriptionOptions()
	if opts.UtteranceEndMs != "1000" {
		t.Errorf("expected UtteranceEndMs=1000 (fallback), got %s", opts.UtteranceEndMs)
	}
}

func TestBuildTranscriptionOptions_VadEvents(t *testing.T) {
	opts := BuildTranscriptionOptions()
	if !opts.VadEvents {
		t.Error("expected VadEvents=true")
	}
}
