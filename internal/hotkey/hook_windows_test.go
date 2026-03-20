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
