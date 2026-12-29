package inbox

import (
	"strings"
	"testing"
)

func TestDemoMarksRead(t *testing.T) {
	d := NewDemo()
	d.Frame("", 100, 25, "")
	if !d.m.active.unread() {
		t.Fatal("opening marked the chat")
	}
	d.Frame("h", 100, 25, "")
	if d.m.active.unread() {
		t.Fatal("typing did not mark the chat")
	}
}

func TestDemoScenarios(t *testing.T) {
	d := NewDemo()
	for _, step := range []struct{ action, data, want string }{
		{"chat", "", "To #general"},
		{"", "yes!", "yes!"},
		{"", "\x1b", "Draft saved"},
		{"", "o", "Attachment"},
		{"", "\r", "▀"},
		{"", "\x1b", "Draft saved"},
		{"", "r", "↳ mina"},
		{"", "\r", "Got it"},
		{"voice", "", "Voice · simulated"},
		{"", "\r", "Join Campfire"},
		{"", "y", "Joined muted"},
		{"", "m", "Unmuted"},
		{"", "l", "Voice · simulated"},
		{"explore", "", "Inbox"},
		{"search", "", "Find"},
		{"", "music", "#music"},
		{"", "\r", "To #music"},
		{"media", "", "▀"},
		{"chat", "", "yes!"},
		{"reset", "", "ridge.png"},
	} {
		frame := d.Frame(step.data, 100, 25, step.action)
		if !strings.Contains(frame, step.want) {
			t.Fatalf("after %#v: %s", step, frame)
		}
	}
	if d.id != 8 || d.m.active.hasDraft() {
		t.Fatal("previous session persisted")
	}
}
