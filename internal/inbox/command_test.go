package inbox

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func typeKeys(m *model, text string) {
	for _, r := range text {
		m.key(string(r), string(r))
	}
}

func TestGlobalQuit(t *testing.T) {
	for _, where := range []string{"inbox", "history", "compose", "search", "help", "voice", "offline"} {
		t.Run(where, func(t *testing.T) {
			m := fixture(t)
			switch where {
			case "history":
				key(m, "enter")
				key(m, "esc")
			case "compose":
				key(m, "enter")
				history(m)
			case "search":
				key(m, "ctrl+k")
			case "help":
				key(m, "?")
			case "voice":
				key(m, "ctrl+v")
			case "offline":
				m.chat = nil
			}
			typeKeys(m, "/quit")
			if !strings.Contains(m.render(), "Enter quit") {
				t.Fatal(m.render())
			}
			cmd := key(m, "enter")
			if cmd == nil {
				t.Fatal("no quit command")
			}
			if _, ok := cmd().(tea.QuitMsg); !ok {
				t.Fatal("did not quit")
			}
			if m.active != nil && (m.active.pending != "" || m.active.draft != "") {
				t.Fatal("quit leaked into message")
			}
		})
	}
}

func TestSlashInput(t *testing.T) {
	m := fixture(t)
	typeKeys(m, "/work")
	if m.query != "work" {
		t.Fatal("lost slash search")
	}
	key(m, "enter")
	history(m)
	typeKeys(m, "/quit")
	key(m, "esc")
	if m.mode != compose || m.active.draft != "" {
		t.Fatal("cancel changed draft")
	}
	typeKeys(m, "/quite different")
	if m.active.draft != "/quite different" {
		t.Fatal(m.active.draft)
	}
	key(m, "ctrl+u")
	typeKeys(m, "//quit")
	if m.active.draft != "/quit" || m.command != "" {
		t.Fatal("literal escape")
	}
	key(m, "ctrl+u")
	m.Update(tea.PasteMsg{Content: "/quit"})
	if m.active.draft != "/quit" || m.command != "" {
		t.Fatal("paste ran command")
	}
	typeKeys(m, " /quit")
	if m.command != "" || m.active.draft != "/quit /quit" {
		t.Fatal("command inside draft")
	}
}

func TestQuitStopsLiveCapture(t *testing.T) {
	m, s := voiceFixture(t)
	m.joinVoice(s, 1)
	ack(m, 1, true, false)
	key(m, "m")
	ack(m, 1, false, false)
	typeKeys(m, "/quit")
	if key(m, "enter") == nil || !s.closed || s.stops != 1 {
		t.Fatal("live capture survived quit")
	}
}
