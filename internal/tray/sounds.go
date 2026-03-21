package tray

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winmm      = windows.NewLazySystemDLL("winmm.dll")
	pPlaySound = winmm.NewProc("PlaySoundW")
)

const (
	sndAsync = 0x0001
	sndAlias = 0x00010000
)

// Pre-allocated UTF16 sound alias pointers (avoid per-call allocation).
var (
	soundStart, _ = windows.UTF16PtrFromString("SystemAsterisk")
	soundStop, _  = windows.UTF16PtrFromString("SystemExclamation")
)

// PlayStartSound plays the Windows "SystemAsterisk" sound asynchronously.
func PlayStartSound() {
	pPlaySound.Call(uintptr(unsafe.Pointer(soundStart)), 0, sndAlias|sndAsync)
}

// PlayStopSound plays the Windows "SystemExclamation" sound asynchronously.
func PlayStopSound() {
	pPlaySound.Call(uintptr(unsafe.Pointer(soundStop)), 0, sndAlias|sndAsync)
}
