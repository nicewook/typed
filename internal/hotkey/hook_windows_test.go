package hotkey

import (
	"testing"
	"time"
)

func TestDebouncer_FirstCallAllowed(t *testing.T) {
	d := newDebouncer(300 * time.Millisecond)
	if !d.allow() {
		t.Error("expected first call to be allowed")
	}
}

func TestDebouncer_RapidCallBlocked(t *testing.T) {
	d := newDebouncer(300 * time.Millisecond)
	d.allow() // first call
	if d.allow() {
		t.Error("expected rapid second call to be blocked")
	}
}

func TestDebouncer_AfterCooldown(t *testing.T) {
	d := newDebouncer(50 * time.Millisecond)
	d.allow()
	time.Sleep(60 * time.Millisecond)
	if !d.allow() {
		t.Error("expected call after cooldown to be allowed")
	}
}

func TestShouldToggleEvent_RCtrlKeyUp(t *testing.T) {
	if !shouldToggleEvent(wmKeyup, vkRControl) {
		t.Fatal("expected right control keyup to trigger toggle")
	}
}

func TestShouldToggleEvent_KeyDownIgnored(t *testing.T) {
	if shouldToggleEvent(wmKeydown, vkRControl) {
		t.Fatal("expected keydown to be ignored")
	}
}

func TestShouldToggleEvent_OtherKeyIgnored(t *testing.T) {
	if shouldToggleEvent(wmKeyup, 0x41) {
		t.Fatal("expected non-RCtrl keyup to be ignored")
	}
}

func TestCountsAsKeyActivity(t *testing.T) {
	cases := []struct {
		name          string
		msg, vk, flag uint32
		want          bool
	}{
		{"physical letter", wmKeydown, 0x41, 0, true},
		{"physical arrow via syskeydown", wmSysKeydown, 0x25, 0, true},
		{"key up ignored", wmKeyup, 0x41, 0, false},
		{"typed's own injected keystroke", wmKeydown, 0x41, llkhfInjected, false},
		{"RCtrl hotkey ignored", wmKeydown, vkRControl, 0, false},
		{"bare shift ignored", wmKeydown, 0xA0, 0, false},
	}
	for _, c := range cases {
		if got := countsAsKeyActivity(c.msg, c.vk, c.flag); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestCountsAsMouseActivity(t *testing.T) {
	if !countsAsMouseActivity(0x0201, 0) {
		t.Error("left click must count")
	}
	if countsAsMouseActivity(0x0201, llmhfInjected) {
		t.Error("injected click must not count")
	}
	if countsAsMouseActivity(0x0200, 0) {
		t.Error("mouse move must not count")
	}
}
