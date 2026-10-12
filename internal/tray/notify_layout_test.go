package tray

import (
	"testing"
	"unsafe"
)

// Offsets from the Windows SDK's NOTIFYICONDATAW on amd64. Shell_NotifyIconW
// validates cbSize, so a wrong layout silently breaks notifications.
func TestNotifyIconData_MatchesWindowsLayout(t *testing.T) {
	var nid notifyIconData
	if got := unsafe.Sizeof(nid); got != 976 {
		t.Errorf("sizeof = %d, want 976", got)
	}
	if got := unsafe.Offsetof(nid.InfoTitle); got != 820 {
		t.Errorf("offsetof(szInfoTitle) = %d, want 820", got)
	}
	if got := unsafe.Offsetof(nid.InfoFlags); got != 948 {
		t.Errorf("offsetof(dwInfoFlags) = %d, want 948", got)
	}
	if got := unsafe.Offsetof(nid.BalloonIcon); got != 968 {
		t.Errorf("offsetof(hBalloonIcon) = %d, want 968", got)
	}
}
