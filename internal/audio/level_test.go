package audio

import (
	"math"
	"testing"
)

func TestLevelFromPCM16_SilenceReturnsZero(t *testing.T) {
	level := LevelFromPCM16([]byte{0x00, 0x00, 0x00, 0x00})
	if level != 0 {
		t.Fatalf("expected silence to return 0, got %v", level)
	}
}

func TestLevelFromPCM16_SpeechLikeSamplesReturnsPositiveLevel(t *testing.T) {
	level := LevelFromPCM16([]byte{
		0x00, 0x00,
		0x10, 0x27,
		0x20, 0x4E,
		0x30, 0x75,
	})
	const want = 0.570949032070977
	if math.Abs(level-want) > 1e-12 {
		t.Fatalf("expected normalized level %.15f, got %.15f", want, level)
	}
}

func TestLevelFromPCM16_OddLengthBufferReturnsZero(t *testing.T) {
	level := LevelFromPCM16([]byte{0x01, 0x00, 0x7F})
	if level != 0 {
		t.Fatalf("expected odd-length buffer to return 0, got %v", level)
	}
}

func TestLevelFromPCM16_ClampsToUnitRange(t *testing.T) {
	level := LevelFromPCM16([]byte{
		0x00, 0x80,
		0x00, 0x80,
	})
	if level != 1 {
		t.Fatalf("expected extreme PCM16 input to clamp to 1, got %v", level)
	}
}
