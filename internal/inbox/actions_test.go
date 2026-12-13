package inbox

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func actionFixture(t *testing.T) *model {
	t.Helper()
	m := fixture(t)
	key(m, "enter")
	history(m)
	m.active.messages[1] = session.Message{ID: 11, Channel: 1, Author: "alice", Verified: true, Text: "first"}
	typeKeys(m, "draft")
	key(m, "esc")
	return m
}

func TestEditSeparateFromDraft(t *testing.T) {
	m := actionFixture(t)
	key(m, "e")
	typeKeys(m, "/second")
	if m.action.value != "first/second" {
		t.Fatal(m.action)
	}
	key(m, "ctrl+u")
	m.Update(tea.PasteMsg{Content: "corrected\ntext"})
	if key(m, "enter") == nil || !m.action.pending || m.active.current().Text != "first" {
		t.Fatal("optimistic edit")
	}
	old := m.action
	m.receive(session.Event{Type: "error", Refusal: session.Refusal{RequestID: old.requestID, EditMessage: old.target.ID}})
	if m.action.pending || m.action.value != "corrected\ntext" {
		t.Fatal("refusal lost edit")
	}
	key(m, "enter")
	m.Update(actionTimeout{old})
	if m.action == nil || !m.action.pending {
		t.Fatal("old timer interrupted retry")
	}
	msg := m.active.current()
	msg.Text = "corrected\ntext"
	msg.Edited = 123
	m.receive(session.Event{Type: "message-edited", Message: msg})
	if m.action != nil || !strings.Contains(m.render(), "(edited)") || m.active.draft != "draft" || m.active.current().Text != msg.Text {
		t.Fatal(m.render())
	}
	key(m, "e")
	msg.Text = "from another device"
	m.receive(session.Event{Type: "message-edited", Message: msg})
	if m.action != nil || m.active.current().Text != msg.Text {
		t.Fatal("stale edit survived")
	}
}

func TestDeleteNeedsConfirmationAndOwnership(t *testing.T) {
	m := actionFixture(t)
	key(m, "j")
	for _, k := range []string{"e", "x"} {
		key(m, k)
		if m.action != nil {
			t.Fatal("foreign message actionable")
		}
	}
	key(m, "k")
	key(m, "x")
	if cmd := key(m, "enter"); cmd != nil {
		t.Fatal("enter confirmed delete")
	}
	if _, cmd := m.Update(tea.PasteMsg{Content: "y"}); cmd != nil || m.action.pending {
		t.Fatal("paste confirmed delete")
	}
	key(m, "n")
	if m.action != nil {
		t.Fatal("cancel failed")
	}
	key(m, "x")
	if key(m, "y") == nil || !m.action.pending || len(m.active.messages) != 3 {
		t.Fatal("premature deletion")
	}
	m.receive(session.Event{Type: "message-deleted", ID: 11, Channel: 1})
	if m.action != nil || len(m.active.messages) != 2 || m.active.draft != "draft" {
		t.Fatal("delete did not reconcile")
	}
}

func TestReactionToggleAndHistory(t *testing.T) {
	m := actionFixture(t)
	key(m, "+")
	if !strings.Contains(m.render(), "Add 👍") || key(m, "enter") == nil || !m.action.add {
		t.Fatal("missing picker")
	}
	rs := []session.Reaction{{Emoji: "👍", Users: []string{"bob", "alice"}}}
	m.receive(session.Event{Type: "reactions", Channel: 1, ID: 11, Reactions: rs})
	if m.action != nil || !strings.Contains(m.render(), "👍 2") {
		t.Fatal(m.render())
	}
	key(m, "+")
	if !strings.Contains(m.render(), "Remove 👍") || key(m, "enter") == nil || m.action.add {
		t.Fatal("missing removal")
	}
	m.receive(session.Event{Type: "reactions", Channel: 1, ID: 11})
	if m.action != nil || strings.Contains(m.render(), "👍 2") {
		t.Fatal("stale count")
	}
	key(m, "+")
	m.key("", ":party:")
	if m.action.reaction() != ":party:" {
		t.Fatal("custom emoji")
	}
	m.receive(session.Event{Type: "messages-deleted", Channel: 1, IDs: []int64{11}})
	if m.action != nil {
		t.Fatal("target deleted")
	}
	r := m.active
	r.loading = true
	m.receive(session.Event{Type: "reactions", Channel: 1, ID: 3, Reactions: rs})
	m.receive(session.Event{Type: "history", Channel: 1, Messages: []session.Message{{ID: 3, Channel: 1}}})
	if len(r.messages[0].Reactions) != 1 || r.reactionChanges != nil {
		t.Fatal("late history overwrote reaction")
	}
}

func TestFindKeyboardRouting(t *testing.T) {
	m := actionFixture(t)
	key(m, "ctrl+f")
	typeKeys(m, "/path/to/file")
	if m.find.query != "/path/to/file" || key(m, "enter") == nil {
		t.Fatal(m.find)
	}
	m.Update(incoming{m.chat, session.Event{Type: "search-results", Text: m.find.query, Messages: []session.Message{m.active.messages[0]}}})
	key(m, "enter")
	if m.find.open || m.active.current().ID != 10 || m.active.draft != "draft" {
		t.Fatal("did not jump safely")
	}
	key(m, "ctrl+f")
	typeKeys(m, "/quit")
	if _, ok := key(m, "enter")().(tea.QuitMsg); !ok {
		t.Fatal("quit unavailable")
	}
}
