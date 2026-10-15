package audio

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestWAVWriter_PatchesSizesOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.wav")
	w, err := CreateWAV(path)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(make([]byte, 640))
	w.Write(make([]byte, 320))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if len(data) != 44+960 {
		t.Fatalf("unexpected file size %d", len(data))
	}
	if got := binary.LittleEndian.Uint32(data[40:]); got != 960 {
		t.Fatalf("data size = %d, want 960", got)
	}
	if got := binary.LittleEndian.Uint32(data[24:]); got != 16000 {
		t.Fatalf("sample rate = %d", got)
	}
}
