package hotkey

import (
	"context"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	pSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	pCallNextHookEx      = user32.NewProc("CallNextHookEx")
	pUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	pGetMessageW         = user32.NewProc("GetMessageW")
	pPostThreadMessageW  = user32.NewProc("PostThreadMessageW")
)

const (
	whKeyboardLL  = 13
	whMouseLL     = 14
	wmSysKeydown  = 0x0104
	llkhfInjected = 0x10
	llmhfInjected = 0x01
	wmKeydown     = 0x0100
	wmKeyup       = 0x0101
	wmQuit        = 0x0012
	vkRControl    = 0xA3
)

// kbdllHookStruct mirrors the Windows KBDLLHOOKSTRUCT.
type kbdllHookStruct struct {
	vkCode      uint32
	scanCode    uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      [2]int32
}

// debouncer prevents rapid-fire toggle events.
type debouncer struct {
	mu       sync.Mutex
	interval time.Duration
	lastTime time.Time
}

func newDebouncer(interval time.Duration) *debouncer {
	return &debouncer{interval: interval}
}

func (d *debouncer) allow() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	if now.Sub(d.lastTime) < d.interval {
		return false
	}
	d.lastTime = now
	return true
}

// toggleCh and deb are package-level so the callback can access them.
var (
	toggleCh chan struct{}
	deb      *debouncer
)

func shouldToggleEvent(message uint32, vkCode uint32) bool {
	return message == wmKeyup && vkCode == vkRControl
}

// msllHookStruct mirrors the Windows MSLLHOOKSTRUCT.
type msllHookStruct struct {
	pt          [2]int32
	mouseData   uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

// activity counts physical user input that could move the text cursor:
// key presses (other than the RCtrl hotkey and bare modifiers) and mouse
// clicks. Keystrokes typed's own SendInput produces are flagged as injected
// and do not count.
var activity atomic.Uint64

// ActivityCount returns the number of user input events seen so far. If it
// changed between two reads, the user may have moved the cursor.
func ActivityCount() uint64 {
	return activity.Load()
}

func isModifier(vk uint32) bool {
	switch vk {
	case 0x10, 0x11, 0x12, // Shift, Ctrl, Alt
		0xA0, 0xA1, 0xA2, 0xA3, 0xA4, 0xA5, // left/right variants
		0x5B, 0x5C, 0x14: // Win keys, Caps Lock
		return true
	}
	return false
}

// countsAsKeyActivity reports whether a keyboard event is user input that
// could move the cursor or edit text.
func countsAsKeyActivity(message, vkCode, flags uint32) bool {
	if message != wmKeydown && message != wmSysKeydown {
		return false
	}
	if flags&llkhfInjected != 0 {
		return false
	}
	return !isModifier(vkCode)
}

// countsAsMouseActivity reports whether a mouse event is a physical click.
func countsAsMouseActivity(message, flags uint32) bool {
	if flags&llmhfInjected != 0 {
		return false
	}
	switch message {
	case 0x0201, 0x0204, 0x0207, 0x020B: // L/R/M/X button down
		return true
	}
	return false
}

// hookCallback is the LowLevelKeyboardProc callback. The kernel passes a
// pointer to KBDLLHOOKSTRUCT that is valid for the duration of the call.
func hookCallback(nCode int32, wParam uintptr, kb *kbdllHookStruct) uintptr {
	if nCode >= 0 && kb != nil {
		if countsAsKeyActivity(uint32(wParam), kb.vkCode, kb.flags) {
			activity.Add(1)
		}
		if shouldToggleEvent(uint32(wParam), kb.vkCode) {
			if deb.allow() {
				select {
				case toggleCh <- struct{}{}:
				default:
				}
			}
		}
	}
	ret, _, _ := pCallNextHookEx.Call(0, uintptr(nCode), wParam, uintptr(unsafe.Pointer(kb)))
	return ret
}

// mouseHookCallback is the LowLevelMouseProc callback.
func mouseHookCallback(nCode int32, wParam uintptr, ms *msllHookStruct) uintptr {
	if nCode >= 0 && ms != nil && countsAsMouseActivity(uint32(wParam), ms.flags) {
		activity.Add(1)
	}
	ret, _, _ := pCallNextHookEx.Call(0, uintptr(nCode), wParam, uintptr(unsafe.Pointer(ms)))
	return ret
}

// Start installs a global low-level keyboard hook and returns a channel
// that receives an event each time right Ctrl is pressed (with 300ms debounce).
// The hook runs until ctx is cancelled.
func Start(ctx context.Context) (<-chan struct{}, error) {
	toggleCh = make(chan struct{}, 1)
	deb = newDebouncer(300 * time.Millisecond)

	errCh := make(chan error, 1)
	readyCh := make(chan uint32, 1) // receives thread ID when ready

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		cb := windows.NewCallback(hookCallback)
		hook, _, err := pSetWindowsHookExW.Call(
			whKeyboardLL,
			cb,
			0,
			0,
		)
		if hook == 0 {
			errCh <- err
			return
		}

		// The mouse hook only feeds ActivityCount; without it typed still
		// detects key presses and focus changes, so failure is not fatal.
		mouseHook, _, mouseErr := pSetWindowsHookExW.Call(whMouseLL, windows.NewCallback(mouseHookCallback), 0, 0)
		if mouseHook == 0 {
			log.Printf("[hotkey] mouse hook unavailable: %v", mouseErr)
		} else {
			defer pUnhookWindowsHookEx.Call(mouseHook)
		}

		// Get current thread ID for PostThreadMessage later
		tid := windows.GetCurrentThreadId()
		readyCh <- tid
		close(errCh)

		// Message pump
		var m msg
		for {
			ret, _, _ := pGetMessageW.Call(
				uintptr(unsafe.Pointer(&m)),
				0, 0, 0,
			)
			if ret == 0 || int32(ret) == -1 {
				break
			}
		}

		pUnhookWindowsHookEx.Call(hook)
	}()

	// Wait for hook installation
	select {
	case err := <-errCh:
		if err != nil {
			return nil, err
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	tid := <-readyCh

	// Monitor context cancellation → post WM_QUIT to break message pump
	go func() {
		<-ctx.Done()
		pPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	}()

	return toggleCh, nil
}
