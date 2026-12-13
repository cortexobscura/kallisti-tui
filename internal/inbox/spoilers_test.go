package inbox

import (
	"strings"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestSpoilerText(t *testing.T) {
	if concealed("a || b") != "a || b" {
		t.Fatal("unpaired operator hidden in full message")
	}
	for input, want := range map[string]string{
		"a ||one\ntwo|| b ||three||": "a [spoiler] b [spoiler]",
		"quote ||cut short|":         "quote [spoiler]",
		"||a|b|| tail":               "[spoiler] tail",
		"a | b ||":                   "a | b ||",
	} {
		if got := concealedPreview(input); got != want {
			t.Errorf("%q: got %q, want %q", input, got, want)
		}
	}
}

func TestSpoilerSurfaces(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	history(m)
	key(m, "esc")
	r := m.active
	msg := &r.messages[r.selected]
	msg.Text = "before ||secret\nsecond|| after"
	msg.Reply = &session.Quote{ID: 10, Author: "bob", Text: "quote ||secret"}
	msg.Uploads = []session.Upload{{Name: "SPOILER_secret.png", Description: "private"}}
	for _, w := range []int{9, 90} {
		lines := strings.Join(m.messageLines(*msg, w), "")
		if strings.Contains(lines, "secret") || strings.Contains(lines, "second") || strings.Contains(lines, "private") {
			t.Fatal(lines)
		}
	}
	key(m, "v")
	if s := m.render(); !strings.Contains(s, "secret") || !strings.Contains(s, "private") || strings.Contains(s, "quote ||secret") {
		t.Fatal(s)
	}
	key(m, "v")
	if strings.Contains(m.render(), "secret") {
		t.Fatal("toggle did not hide")
	}
	key(m, "v")
	changed := *msg
	changed.Text = "||secret edit||"
	m.receive(session.Event{Type: "message-edited", Message: changed})
	if strings.Contains(m.render(), "secret") {
		t.Fatal("edit inherited reveal")
	}
	key(m, "r")
	if strings.Contains(m.render(), "secret") {
		t.Fatal("reply header leaked")
	}
	m.find = messageFinder{open: true, results: []session.Message{changed}}
	if s := m.render(); strings.Contains(s, "secret") || !strings.Contains(s, "[spoiler]") {
		t.Fatal(s)
	}
	key(m, "ctrl+y")
	if !strings.Contains(m.render(), "secret edit") {
		t.Fatal(m.render())
	}
	key(m, "ctrl+y")
	if strings.Contains(m.render(), "secret") {
		t.Fatal("search preview stayed revealed")
	}
	m.find = messageFinder{}
	thread := m.addThread(session.Thread{ID: 40, Channel: 1, Start: 11, Name: "topic ||secret||", Quote: msg.Reply})
	m.open(thread, browse)
	if s := m.render(); strings.Contains(s, "secret") || !strings.Contains(s, "quote [spoiler]") {
		t.Fatal(s)
	}
}

func TestSpoilerFileConsent(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	history(m)
	key(m, "esc")
	r := m.active
	r.messages[r.selected].Uploads = []session.Upload{{Name: "SPOILER_secret.mp4", Type: "video/mp4", Description: "private"}, {Name: "secret.png", Spoiler: true}}
	for _, mode := range []string{"o", "s"} {
		key(m, mode)
		p := m.file
		p.path = "destination"
		if s := m.render(); strings.Contains(s, "secret") || strings.Contains(s, "private") || strings.Contains(s, "video/mp4") || !strings.Contains(s, "Ctrl+Y") {
			t.Fatal(s)
		}
		if key(m, "enter") != nil || p.cancel != nil {
			t.Fatal("hidden file opened")
		}
		if key(m, "ctrl+y") != nil || p.cancel != nil || !strings.Contains(m.render(), "secret") {
			t.Fatal("reveal should only show metadata")
		}
		key(m, "down")
		if strings.Contains(m.render(), "secret") || !p.hidden() {
			t.Fatal("reveal followed selection")
		}
		key(m, "ctrl+y")
		p.path = "destination"
		if key(m, "enter") == nil || p.cancel == nil {
			t.Fatal("explicit open or save failed")
		}
		if mode == "o" {
			old := p.viewer
			key(m, "ctrl+y")
			m.Update(mediaResult{viewer: old, text: "private"})
			if p.cancel != nil || !p.hidden() || p.viewer.text != "" {
				t.Fatal("hide retained pending preview")
			}
		}
		key(m, "esc")
	}
}

func TestSpoilerEditRequiresReveal(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	history(m)
	key(m, "esc")
	r := m.active
	msg := &r.messages[r.selected]
	msg.Author, msg.Verified, msg.Text = "alice", true, "||secret||"
	key(m, "x")
	if strings.Contains(m.render(), "secret") {
		t.Fatal("delete leaked text")
	}
	key(m, "esc")
	key(m, "e")
	if m.action != nil || strings.Contains(m.render(), "secret") {
		t.Fatal("edit leaked text")
	}
	key(m, "v")
	key(m, "e")
	if m.action == nil || m.action.value != msg.Text {
		t.Fatal("editor lost original markup")
	}
}
