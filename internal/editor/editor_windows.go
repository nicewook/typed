// Package editor connects the dictation pipeline to Windows: keystrokes go
// through SendInput, and the guard decides whether text typed earlier is
// still under the cursor.
package editor

import (
	"github.com/nicewook/typed/internal/hotkey"
	"github.com/nicewook/typed/internal/input"
	"golang.org/x/sys/windows"
)

var pGetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("GetForegroundWindow")

// Keyboard types at the focused cursor.
type Keyboard struct{}

func (Keyboard) TypeText(text string) error { return input.TypeText(text) }
func (Keyboard) PressEnter() error          { return input.PressEnter() }
func (Keyboard) Backspace(n int) error      { return input.SendBackspaces(n) }

// mark records the state right after typed typed something.
type mark struct {
	activity uint64
	window   uintptr
}

// Guard treats typed text as erasable only while the user has not pressed a
// key, clicked, or switched windows since it was typed.
type Guard struct{}

func (Guard) Mark() any {
	return mark{activity: hotkey.ActivityCount(), window: foregroundWindow()}
}

func (Guard) Valid(m any) bool {
	mk, ok := m.(mark)
	if !ok {
		return false
	}
	return mk.window != 0 &&
		mk.activity == hotkey.ActivityCount() &&
		mk.window == foregroundWindow()
}

func foregroundWindow() uintptr {
	hwnd, _, _ := pGetForegroundWindow.Call()
	return hwnd
}
