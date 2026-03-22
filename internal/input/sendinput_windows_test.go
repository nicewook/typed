package input

import (
	"testing"
	"unsafe"
)

func TestInputStructSize(t *testing.T) {
	// Windows INPUT struct: 40 bytes on amd64, 28 bytes on x86
	got := unsafe.Sizeof(input{})
	if got != expectedInputSize {
		t.Fatalf("sizeof(input) = %d, want %d", got, expectedInputSize)
	}
}

func TestBuildKeyInputs_ASCII(t *testing.T) {
	inputs := buildKeyInputs("A")
	// 'A' = 1 rune → 1 down + 1 up = 2 inputs
	if len(inputs) != 2 {
		t.Fatalf("expected 2 inputs for 'A', got %d", len(inputs))
	}
	// down event
	ki := (*keybdInput)(unsafe.Pointer(&inputs[0].data))
	if ki.wScan != 'A' {
		t.Errorf("expected wScan='A' (0x41), got 0x%X", ki.wScan)
	}
	if ki.dwFlags != keyeventfUnicode {
		t.Errorf("expected dwFlags=KEYEVENTF_UNICODE, got 0x%X", ki.dwFlags)
	}
	// up event
	kiUp := (*keybdInput)(unsafe.Pointer(&inputs[1].data))
	if kiUp.dwFlags != keyeventfUnicode|keyeventfKeyup {
		t.Errorf("expected dwFlags=KEYEVENTF_UNICODE|KEYEVENTF_KEYUP, got 0x%X", kiUp.dwFlags)
	}
}

func TestBuildKeyInputs_Korean(t *testing.T) {
	inputs := buildKeyInputs("한")
	// '한' = U+D55C, BMP → 1 rune → 2 inputs (down+up)
	if len(inputs) != 2 {
		t.Fatalf("expected 2 inputs for '한', got %d", len(inputs))
	}
	ki := (*keybdInput)(unsafe.Pointer(&inputs[0].data))
	if ki.wScan != 0xD55C {
		t.Errorf("expected wScan=0xD55C, got 0x%X", ki.wScan)
	}
}

func TestBuildKeyInputs_MultiRune(t *testing.T) {
	inputs := buildKeyInputs("AB")
	// 2 runes → 4 inputs (2 down+up pairs)
	if len(inputs) != 4 {
		t.Fatalf("expected 4 inputs for 'AB', got %d", len(inputs))
	}
}

func TestBuildKeyInputs_Surrogate(t *testing.T) {
	// U+1F600 (😀) is outside BMP → UTF-16 surrogate pair → 4 inputs
	inputs := buildKeyInputs("😀")
	if len(inputs) != 4 {
		t.Fatalf("expected 4 inputs for emoji (surrogate pair), got %d", len(inputs))
	}
}

func TestBuildKeyInputs_Empty(t *testing.T) {
	inputs := buildKeyInputs("")
	if len(inputs) != 0 {
		t.Fatalf("expected 0 inputs for empty string, got %d", len(inputs))
	}
}

func TestBuildBackspaceInputs(t *testing.T) {
	inputs := buildBackspaceInputs(3)
	// 3 backspaces → 6 inputs (3 down+up pairs)
	if len(inputs) != 6 {
		t.Fatalf("expected 6 inputs for 3 backspaces, got %d", len(inputs))
	}
	ki := (*keybdInput)(unsafe.Pointer(&inputs[0].data))
	if ki.wVk != vkBack {
		t.Errorf("expected wVk=VK_BACK (0x08), got 0x%X", ki.wVk)
	}
}

func TestBuildBackspaceInputs_Zero(t *testing.T) {
	inputs := buildBackspaceInputs(0)
	if len(inputs) != 0 {
		t.Fatalf("expected 0 inputs for 0 backspaces, got %d", len(inputs))
	}
}

func TestSendInputsWithCall_PartialSendFails(t *testing.T) {
	err := sendInputsWithCall(make([]input, 2), func(inputs []input) (uintptr, error) {
		return 1, nil
	})
	if err == nil {
		t.Fatal("expected error for partial SendInput result")
	}
}

func TestSendInputsWithCall_FullSendSucceeds(t *testing.T) {
	err := sendInputsWithCall(make([]input, 2), func(inputs []input) (uintptr, error) {
		return uintptr(len(inputs)), nil
	})
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
}
