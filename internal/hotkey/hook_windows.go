package hotkey

import (
	"context"
	"runtime"
	"sync"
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
	whKeyboardLL = 13
	wmKeydown    = 0x0100
	wmKeyup      = 0x0101
	wmQuit       = 0x0012
	vkRControl   = 0xA3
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

// hookCallback is the LowLevelKeyboardProc callback.
// lParam is a kernel-provided pointer to KBDLLHOOKSTRUCT, valid for the callback duration.
func hookCallback(nCode int32, wParam uintptr, lParam uintptr) uintptr {
	if nCode >= 0 {
		// lParam→unsafe.Pointer is safe: OS guarantees validity for callback lifetime.
		kb := (*kbdllHookStruct)(unsafe.Pointer(lParam))
		if shouldToggleEvent(uint32(wParam), kb.vkCode) {
			if deb.allow() {
				select {
				case toggleCh <- struct{}{}:
				default:
				}
			}
		}
	}
	ret, _, _ := pCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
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
