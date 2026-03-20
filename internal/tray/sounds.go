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

// PlayStartSound plays the Windows "SystemAsterisk" sound asynchronously.
func PlayStartSound() {
	name, _ := windows.UTF16PtrFromString("SystemAsterisk")
	pPlaySound.Call(uintptr(unsafe.Pointer(name)), 0, sndAlias|sndAsync)
}

// PlayStopSound plays the Windows "SystemExclamation" sound asynchronously.
func PlayStopSound() {
	name, _ := windows.UTF16PtrFromString("SystemExclamation")
	pPlaySound.Call(uintptr(unsafe.Pointer(name)), 0, sndAlias|sndAsync)
}
