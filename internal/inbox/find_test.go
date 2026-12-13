package inbox

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func findResults(t *testing.T, m *model, hits ...session.Message) {
	t.Helper()
	m.startFind()
	m.findKey("", "needle")
	if m.findKey("enter", "") == nil || !m.find.pending {
		t.Fatal("no request")
	}
	m.findEvent(session.Event{Type: "search-results", Text: "needle", Messages: hits})
}

func TestMessageFinderNavigation(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	history(m)
	m.key("", "keep my draft")
	findResults(t, m, session.Message{ID: 10, Channel: 1, Text: "needle"}, session.Message{ID: 22, Channel: 3, Text: "needle in dm"})
	m.findKey("down", "")
	if m.findKey("enter", "") == nil || !m.rooms[3].loading {
		t.Fatal("did not request dm history")
	}
	page := session.Event{Type: "history", Channel: 3, Messages: []session.Message{{ID: 22, Channel: 3, Text: "needle in dm"}, {ID: 23, Channel: 3, Text: "latest"}}}
	m.receive(page)
	m.findEvent(page)
	if m.active != m.rooms[3] || m.find.open || m.mode != browse || m.active.current().ID != 22 || m.rooms[1].draft != "keep my draft" || m.active.read != 0 {
		t.Fatal("jump changed read position, lost draft, or missed hit")
	}
	findResults(t, m, session.Message{ID: 1, Channel: 1, Text: "old"})
	if m.findKey("enter", "") == nil {
		t.Fatal("missing older page")
	}
	page = session.Event{Type: "history", Channel: 1, Messages: []session.Message{{ID: 7, Channel: 1}}, More: true}
	m.receive(page)
	if m.findEvent(page) != nil || !m.find.open || m.rooms[1].loading || m.rooms[1].messages[0].ID != 7 {
		t.Fatal("injected hit or launched unbounded paging")
	}
	if m.findKey("enter", "") == nil {
		t.Fatal("manual continuation failed")
	}
	m.findKey("esc", "")
	page = session.Event{Type: "history", Channel: 1, Messages: []session.Message{{ID: 1, Channel: 1}}}
	m.receive(page)
	m.findEvent(page)
	if m.active != m.rooms[3] {
		t.Fatal("late history jump")
	}
}

func TestMessageFinderStaleAndLive(t *testing.T) {
	m := fixture(t)
	m.startFind()
	m.findKey("", strings.Repeat("字", 201))
	if m.find.query != "" {
		t.Fatal("oversized query")
	}
	m.findKey("", "foo")
	m.findKey("enter", "")
	m.findKey("", "bar")
	m.findKey("enter", "")
	m.findEvent(session.Event{Type: "search-results", Text: "foo", Messages: []session.Message{{ID: 1}}})
	if !m.find.pending || len(m.find.results) > 0 {
		t.Fatal("stale results accepted")
	}
	m.findEvent(session.Event{Type: "search-results", Text: "foobar", Messages: []session.Message{{ID: 10, Channel: 1}, {ID: 11, Channel: 1, Text: "old"}}})
	m.findKey("down", "")
	m.findEvent(session.Event{Type: "message-edited", Message: session.Message{ID: 11, Channel: 1, Text: "new"}})
	m.findEvent(session.Event{Type: "reactions", ID: 11, Channel: 1, Reactions: []session.Reaction{{Emoji: "👍"}}})
	m.findEvent(session.Event{Type: "message-deleted", Channel: 1, ID: 10})
	if m.find.index != 0 || m.find.results[0].Text != "new" || len(m.find.results[0].Reactions) != 1 {
		t.Fatal("live change moved selection or left stale hit")
	}
	m.findEvent(session.Event{Type: "messages-deleted", Channel: 1, IDs: []int64{11}})
	if len(m.find.results) > 0 || strings.Contains(m.findView(80, 24), "new") {
		t.Fatal("deleted match still visible")
	}
}

func TestMessageFinderPreview(t *testing.T) {
	m := fixture(t)
	m.width, m.height = 16, 7
	findResults(t, m, session.Message{ID: 13, Channel: 999, Text: "\x1b[2J\n" + strings.Repeat("界", 120) + "\nEND"})
	m.findKey("enter", "")
	if !m.find.open || m.rooms[999] != nil {
		t.Fatal("unexpected thread opened")
	}
	for range 40 {
		m.findKey("pgdown", "")
	}
	view := m.findView(16, 7)
	if strings.Contains(view, "\x1b") || !strings.Contains(view, "END") {
		t.Fatal(view)
	}
	lines := strings.Split(view, "\n")
	if len(lines) != 7 {
		t.Fatal(view)
	}
	for _, line := range lines {
		if ansi.StringWidth(line) != 16 {
			t.Fatal(line)
		}
	}
}

func TestFinderDeletionDuringSearch(t *testing.T) {
	m := fixture(t)
	m.startFind()
	m.findKey("", "test")
	m.findKey("enter", "")
	m.findEvent(session.Event{Type: "message-deleted", ID: 5, Channel: 1})
	m.findEvent(session.Event{Type: "search-results", Text: "test", Messages: []session.Message{{ID: 5, Channel: 1}}})
	if len(m.find.results) != 0 {
		t.Fatal("stale response resurrected deleted message")
	}
}
