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

func TestDemoSuggestsNames(t *testing.T) {
	d := NewDemo()
	for _, step := range []struct{ data, want string }{
		{"hi @", "› @kai"},
		{"\x1b[B", "› @mina"},
		{"\r", "hi @mina"},
		{"@s", "Enter insert"},
		{"\x1b", "hi @mina @s"},
		{"\r", "Got it"},
	} {
		if frame := d.Frame(step.data, 100, 25, ""); !strings.Contains(frame, step.want) {
			t.Fatalf("after %q: %s", step.data, frame)
		}
	}
	if last := d.m.active.messages[len(d.m.active.messages)-2]; last.Text != "hi @mina @s" {
		t.Fatalf("sent %q", last.Text)
	}
}
