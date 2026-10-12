package tray

import (
	_ "embed"
	"log"
	"unsafe"

	"github.com/energye/systray"
	"golang.org/x/sys/windows"
)

//go:embed icon_idle.ico
var iconIdle []byte

//go:embed icon_recording.ico
var iconRecording []byte

// current holds the singleton tray instance for state updates.
var current *Tray

// Tray manages the system tray icon and menu.
type Tray struct {
	menuToggle      *systray.MenuItem
	menuQuit        *systray.MenuItem
	onToggle        func()
	onQuit          func()
	hotkeyAvailable bool
}

// Config holds callbacks for tray events.
type Config struct {
	OnToggle func() // called when user clicks toggle menu item
	OnQuit   func() // called when user clicks quit menu item
	OnReady  func() // called after tray is initialized (e.g., first-run notification)
}

// Run starts the system tray. Blocks until quit.
// Call from main goroutine.
func Run(cfg Config) {
	var t Tray
	t.onToggle = cfg.OnToggle
	t.onQuit = cfg.OnQuit
	t.hotkeyAvailable = true
	current = &t

	systray.Run(func() {
		systray.SetIcon(iconIdle)
		systray.SetTitle("typed")
		systray.SetTooltip("typed — 음성인식 (오른쪽 Ctrl로 토글)")

		t.menuToggle = systray.AddMenuItem("녹음 시작", "RCtrl 키로도 토글 가능")
		t.menuQuit = systray.AddMenuItem("종료", "앱을 종료합니다")

		t.menuToggle.Click(func() {
			if t.onToggle != nil {
				t.onToggle()
			}
		})

		t.menuQuit.Click(func() {
			if t.onQuit != nil {
				t.onQuit()
			}
			systray.Quit()
		})

		if cfg.OnReady != nil {
			cfg.OnReady()
		}
	}, func() {
		// onExit — cleanup if needed
	})
}

func idleTooltip() string {
	if current != nil && !current.hotkeyAvailable {
		return "typed — 트레이 메뉴로 사용 (핫키 사용 불가)"
	}
	return "typed — 음성인식 (오른쪽 Ctrl로 토글)"
}

// SetRecording updates the tray icon, tooltip, and menu text for recording state.
func SetRecording() {
	systray.SetIcon(iconRecording)
	systray.SetTooltip("typed — 녹음 중...")
	if current != nil && current.menuToggle != nil {
		current.menuToggle.Enable()
		current.menuToggle.SetTitle("녹음 중지")
	}
}

// SetIdle updates the tray icon, tooltip, and menu text for idle state.
func SetIdle() {
	systray.SetIcon(iconIdle)
	systray.SetTooltip(idleTooltip())
	if current != nil && current.menuToggle != nil {
		current.menuToggle.Enable()
		current.menuToggle.SetTitle("녹음 시작")
		if current.hotkeyAvailable {
			current.menuToggle.SetTooltip("RCtrl 키로도 토글 가능")
		} else {
			current.menuToggle.SetTooltip("핫키 사용 불가 - 트레이 메뉴로 사용")
		}
	}
}

// SetStopping updates the tray UI while the session is draining/finalizing.
func SetStopping() {
	systray.SetIcon(iconRecording)
	systray.SetTooltip("typed — 정리 중...")
	if current != nil && current.menuToggle != nil {
		current.menuToggle.SetTitle("정리 중...")
		current.menuToggle.Disable()
	}
}

// SetHotkeyUnavailable marks the tray as menu-only mode when global hotkey registration fails.
func SetHotkeyUnavailable() {
	if current == nil {
		return
	}
	current.hotkeyAvailable = false
	if current.menuToggle != nil {
		current.menuToggle.SetTooltip("핫키 사용 불가 - 트레이 메뉴로 사용")
	}
	systray.SetTooltip(idleTooltip())
}

// Windows Shell_NotifyIcon structures for balloon notifications.
type notifyIconData struct {
	Size                       uint32
	Wnd                        uintptr
	ID, Flags, CallbackMessage uint32
	Icon                       uintptr
	Tip                        [128]uint16
	State, StateMask           uint32
	Info                       [256]uint16
	TimeoutOrVersion           uint32 // union { uTimeout; uVersion } in NOTIFYICONDATAW
	InfoTitle                  [64]uint16
	InfoFlags                  uint32
	GuidItem                   [16]byte
	BalloonIcon                uintptr
}

var (
	shell32          = windows.NewLazySystemDLL("shell32.dll")
	user32Tray       = windows.NewLazySystemDLL("user32.dll")
	pShellNotifyIcon = shell32.NewProc("Shell_NotifyIconW")
	pFindWindow      = user32Tray.NewProc("FindWindowW")
)

// ShowNotification displays a system tray balloon notification.
func ShowNotification(title, message string) {
	const (
		nimModify = 0x00000001
		nifInfo   = 0x00000010
		niifInfo  = 0x00000001
	)

	className, _ := windows.UTF16PtrFromString("SystrayClass")
	hwnd, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(className)), 0)
	if hwnd == 0 {
		log.Printf("[tray] notification (no hwnd): %s — %s", title, message)
		return
	}

	var nid notifyIconData
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd = hwnd
	nid.ID = 100 // must match energye/systray's internal ID
	nid.Flags = nifInfo
	nid.InfoFlags = niifInfo

	titleUTF16, _ := windows.UTF16FromString(title)
	for i := 0; i < len(titleUTF16) && i < 63; i++ {
		nid.InfoTitle[i] = titleUTF16[i]
	}

	msgUTF16, _ := windows.UTF16FromString(message)
	for i := 0; i < len(msgUTF16) && i < 255; i++ {
		nid.Info[i] = msgUTF16[i]
	}

	ret, _, err := pShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	if ret == 0 {
		log.Printf("[tray] notification failed: %v — %s: %s", err, title, message)
	}
}
