package inbox

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func fixture(t *testing.T) *model {
	c := &session.Chat{Channels: []session.Channel{{ID: 1, Name: "work"}, {ID: 2, Name: "chat"}}, Initial: session.Event{
		Reads:   map[int64]int64{1: 10},
		Summary: []session.Summary{{Channel: 1, Latest: 12, Mentions: 1}, {Channel: 2, Latest: 7}},
		Members: []session.Peer{{ID: 4, Name: "bob"}, {ID: 5, Name: "alice"}},
		Directs: []session.Direct{{Channel: 3, Peer: session.Peer{ID: 6, Name: "mia"}}},
	}}
	m := newModel(t.Context(), c, "https://example.org", "alice")
	m.plain = true
	return m
}

func key(m *model, k string) tea.Cmd { return m.key(k, "") }

func history(m *model) {
	m.receive(session.Event{Type: "history", Channel: 1, More: true, Messages: []session.Message{
		{ID: 10, Channel: 1, Author: "bob", Text: "earlier"},
		{ID: 11, Channel: 1, Author: "bob", Text: "@alice hello"},
		{ID: 12, Channel: 1, Author: "mia", Text: "more"},
	}})
}

func TestKeyboardReplyAndDraft(t *testing.T) {
	m := fixture(t)
	if key(m, "enter") == nil || m.active.id != 1 {
		t.Fatal("expected mention first")
	}
	history(m)
	r := m.active
	if r.read != 10 || r.current().ID != 11 {
		t.Fatal("opening changed read state or missed first unread")
	}
	key(m, "esc")
	key(m, "r")
	_, cmd := m.Update(tea.PasteMsg{Content: "one\r\ntwo\x1b\x07"})
	if cmd != nil || r.draft != "one\ntwo" || r.reply != 11 || !strings.Contains(m.render(), "one↵ two") {
		t.Fatal("paste sent, hidden or corrupted")
	}
	key(m, "ctrl+k")
	m.key("", "chat")
	key(m, "enter")
	if m.active.id != 2 || m.active.draft != "" {
		t.Fatal("draft crossed channels")
	}
	key(m, "esc")
	key(m, "esc")
	key(m, "enter")
	if r.reply != 11 || m.active != r {
		t.Fatal("lost reply target")
	}
	if key(m, "enter") == nil || r.pending == "" || r.draft == "" {
		t.Fatal("lost unconfirmed draft")
	}
	m.receive(session.Event{Type: "error", Nonce: r.pending})
	if r.pending != "" || r.draft == "" {
		t.Fatal("rejected draft lost")
	}
	key(m, "enter")
	m.receive(session.Event{Type: "message", Nonce: r.pending, Message: session.Message{ID: 13, Channel: 1, Author: "alice"}})
	if r.draft != "" || r.reply != 0 || r.pending != "" || r.current().ID != 13 {
		t.Fatal("send not confirmed")
	}
}

func TestReadAndPagination(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	history(m)
	r := m.active
	key(m, "esc")
	if key(m, "m") == nil || r.read != 10 {
		t.Fatal("mark must wait for server")
	}
	m.receive(session.Event{Type: "read", Channel: 1, ReadID: 12})
	if r.mentions != 0 || r.read != 12 {
		t.Fatal("read sync")
	}
	m.receive(session.Event{Type: "read", Channel: 1, ReadID: 10, Back: true})
	if r.mentions != 1 {
		t.Fatal("mark unread")
	}
	key(m, "home")
	if key(m, "up") == nil || key(m, "up") != nil {
		t.Fatal("duplicate pagination")
	}
	m.receive(session.Event{Type: "history", Channel: 1, Messages: []session.Message{{ID: 9}, {ID: 10}}})
	if len(r.messages) != 4 || r.current().ID != 10 {
		t.Fatal("scroll anchor moved")
	}
	live := session.Event{Type: "message", Message: session.Message{Channel: 1, ID: 13, Author: "bob", Text: "@alice!"}}
	m.receive(live)
	m.receive(live)
	if r.current().ID != 10 || r.mentions != 2 || len(r.messages) != 5 {
		t.Fatal("duplicate or lost anchor")
	}
	m.receive(session.Event{Type: "messages-deleted", Channel: 1, IDs: []int64{9, 13}})
	if r.mentions != 1 || r.current().ID != 10 || r.latest != 12 {
		t.Fatal("deleted messages remain")
	}
}

func TestDirectSelection(t *testing.T) {
	m := fixture(t)
	key(m, "ctrl+k")
	m.key("", "bo")
	if key(m, "enter") == nil || m.waiting == nil {
		t.Fatal("missing dm request")
	}
	m.receive(session.Event{Type: "dm", Channel: 3, Peer: session.Peer{ID: 6, Name: "mia"}})
	if m.active != nil {
		t.Fatal("unrelated dm stole focus")
	}
	m.receive(session.Event{Type: "dm", Channel: 7, Peer: session.Peer{ID: 4, Name: "bob"}})
	if m.active == nil || m.active.name != "@bob" || m.mode != compose {
		t.Fatal("wrong peer")
	}
	m.receive(session.Event{Type: "message", Message: session.Message{Channel: 3, ID: 20, Author: "mia"}})
	if m.rooms[3].mentions != 1 || m.active.id != 7 {
		t.Fatal("missed dm or focus changed")
	}
}

func TestTerminalSafetyAndWidth(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	history(m)
	m.active.name = "#\x1b[2J\n界"
	m.active.messages[1].Text = "\x1b]52;c;data\x07\u202e" + strings.Repeat("界👨‍👩‍👦", 25)
	m.key("", "e\u0301👨‍👩‍👦")
	key(m, "backspace")
	if m.active.draft != "e\u0301" {
		t.Fatal("split grapheme")
	}
	for _, w := range []int{16, 24, 47, 81, 82, 110} {
		m.width = w
		m.height = 12
		for _, state := range []mode{compose, browse, list, search} {
			m.mode = state
			view := m.View()
			if !view.AltScreen || strings.ContainsAny(withoutCaret(view.Content), "\x1b\x07\u202e") {
				t.Fatal("unsafe output")
			}
			lines := strings.Split(view.Content, "\n")
			if len(lines) != 12 {
				t.Fatal("wrong height")
			}
			for _, line := range lines {
				if ansi.StringWidth(line) > w {
					t.Fatalf("width %d overflow %q", w, line)
				}
			}
		}
	}
}

func TestIncomingDMDoesNotRetargetEnter(t *testing.T) {
	m := fixture(t)
	key(m, "down")
	selected := m.entries()[m.index].room
	m.Update(incoming{m.chat, session.Event{Type: "message", Message: session.Message{ID: 77, Channel: 3, Author: "mia"}}})
	key(m, "enter")
	if m.active != selected {
		t.Fatal("incoming DM retargeted enter")
	}
}

func TestOpenStartsTypingAndEscapeBrowses(t *testing.T) {
	m := fixture(t)
	key(m, "/")
	m.key("w", "w")
	key(m, "enter")
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.mode != compose || m.active.draft != "j" || key(m, "enter") != nil {
		t.Fatal("lost early input or sent before history")
	}
	history(m)
	if key(m, "enter") == nil {
		t.Fatal("send unavailable")
	}
	m.receive(session.Event{Type: "message", Nonce: m.active.pending, Message: session.Message{ID: 13, Channel: 1, Author: "alice"}})
	m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	if m.active.draft != "k" {
		t.Fatal("composer lost focus after send")
	}
	key(m, "esc")
	key(m, "k")
	if m.mode != browse || m.active.current().ID != 12 {
		t.Fatal("history navigation unavailable")
	}
	key(m, "esc")
	key(m, "j")
	if m.mode != list || m.index != 1 {
		t.Fatal("inbox navigation unavailable")
	}
}
