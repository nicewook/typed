package main

import (
	"errors"
	"testing"
)

func TestValidateAPIKey_MissingKey(t *testing.T) {
	t.Setenv("DEEPGRAM_API_KEY", "")

	err := validateAPIKey()
	if err == nil {
		t.Fatal("expected error when DEEPGRAM_API_KEY is empty, got nil")
	}
	if !errors.Is(err, errMissingAPIKey) {
		t.Errorf("expected errMissingAPIKey, got: %v", err)
	}
}

func TestValidateAPIKey_Present(t *testing.T) {
	t.Setenv("DEEPGRAM_API_KEY", "test-key")

	err := validateAPIKey()
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
}
