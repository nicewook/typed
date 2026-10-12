package input

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32     = windows.NewLazySystemDLL("user32.dll")
	pSendInput = user32.NewProc("SendInput")
)

const (
	inputKeyboard    = 1
	keyeventfUnicode = 0x0004
	keyeventfKeyup   = 0x0002
	vkBack           = 0x08
)

// input is the Windows INPUT structure.
// We only target amd64. Layout: type(4) + pad(4) + union(32) = 40 bytes.
// The union is modeled as a [4]uintptr (4×8=32 bytes on amd64).
// The padding field uses uintptr to force pointer-size alignment of the union.
type input struct {
	inputType uint32
	_pad      uint32     // alignment padding (amd64)
	data      [4]uintptr // union: KEYBDINPUT/MOUSEINPUT/HARDWAREINPUT (32 bytes on amd64)
}

// expectedInputSize validates the struct matches Windows ABI.
const expectedInputSize = 40

// keybdInput is the Windows KEYBDINPUT structure.
type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

func newKeyDown(scan uint16, flags uint32) input {
	var inp input
	inp.inputType = inputKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&inp.data))
	ki.wScan = scan
	ki.dwFlags = flags
	return inp
}

func newKeyUp(scan uint16, flags uint32) input {
	var inp input
	inp.inputType = inputKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&inp.data))
	ki.wScan = scan
	ki.dwFlags = flags | keyeventfKeyup
	return inp
}

func newVKDown(vk uint16) input {
	var inp input
	inp.inputType = inputKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&inp.data))
	ki.wVk = vk
	return inp
}

func newVKUp(vk uint16) input {
	var inp input
	inp.inputType = inputKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&inp.data))
	ki.wVk = vk
	ki.dwFlags = keyeventfKeyup
	return inp
}

// buildKeyInputs converts a string into a slice of INPUT structs using KEYEVENTF_UNICODE.
// BMP characters produce 1 down+up pair; surrogate pairs produce 2 down+up pairs.
func buildKeyInputs(text string) []input {
	runes := []rune(text)
	inputs := make([]input, 0, len(runes)*2)
	for _, r := range runes {
		if r <= 0xFFFF {
			// BMP character
			inputs = append(inputs,
				newKeyDown(uint16(r), keyeventfUnicode),
				newKeyUp(uint16(r), keyeventfUnicode),
			)
		} else {
			// Supplementary character → UTF-16 surrogate pair
			r -= 0x10000
			high := uint16(0xD800 + (r>>10)&0x3FF)
			low := uint16(0xDC00 + r&0x3FF)
			inputs = append(inputs,
				newKeyDown(high, keyeventfUnicode),
				newKeyUp(high, keyeventfUnicode),
				newKeyDown(low, keyeventfUnicode),
				newKeyUp(low, keyeventfUnicode),
			)
		}
	}
	return inputs
}

// buildBackspaceInputs creates n VK_BACK key down+up pairs.
func buildBackspaceInputs(n int) []input {
	inputs := make([]input, 0, n*2)
	for i := 0; i < n; i++ {
		inputs = append(inputs,
			newVKDown(vkBack),
			newVKUp(vkBack),
		)
	}
	return inputs
}

type sendInputFunc func([]input) (uintptr, error)

func sendInputs(inputs []input) error {
	return sendInputsWithCall(inputs, callSendInput)
}

func sendInputsWithCall(inputs []input, call sendInputFunc) error {
	if len(inputs) == 0 {
		return nil
	}

	ret, err := call(inputs)
	if ret == uintptr(len(inputs)) {
		return nil
	}
	if ret == 0 {
		if err != nil {
			return fmt.Errorf("SendInput failed: %w", err)
		}
		return fmt.Errorf("SendInput failed")
	}
	if err != nil {
		return fmt.Errorf("SendInput partial send: sent %d of %d: %w", ret, len(inputs), err)
	}
	return fmt.Errorf("SendInput partial send: sent %d of %d", ret, len(inputs))
}

func callSendInput(inputs []input) (uintptr, error) {
	ret, _, err := pSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		uintptr(unsafe.Sizeof(inputs[0])),
	)
	return ret, err
}

// TypeText types the given Unicode string at the currently focused cursor position.
func TypeText(text string) error {
	return sendInputs(buildKeyInputs(text))
}

// SendBackspaces sends n backspace key events.
func SendBackspaces(n int) error {
	return sendInputs(buildBackspaceInputs(n))
}

const vkReturn = 0x0D

// PressEnter sends one Enter key press.
func PressEnter() error {
	return sendInputs([]input{newVKDown(vkReturn), newVKUp(vkReturn)})
}
