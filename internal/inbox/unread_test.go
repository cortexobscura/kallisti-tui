package inbox

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// row finds a conversation in the rendered inbox.
func row(t *testing.T, m *model, name string) string {
	t.Helper()
	for _, line := range strings.Split(m.render(), "\n") {
		if strings.Contains(ansi.Strip(line), name) {
			return line
		}
	}
	t.Fatalf("%s is not listed", name)
	return ""
}

func expectMark(t *testing.T, m *model, name, mark string) {
	t.Helper()
	got := strings.TrimSpace(strings.TrimLeft(ansi.Strip(row(t, m, name)), "› "))
	if want := strings.TrimSpace(name + " " + mark); got != want {
		t.Fatalf("got row %q, expected %q", got, want)
	}
	for _, r := range m.rooms {
		if r.loaded || r.loading {
			t.Fatal("mark required a visit")
		}
	}
}

func post(id, channel int64, author string) session.Event {
	return session.Event{Type: "message", Message: session.Message{ID: id, Channel: channel, Author: author, Verified: true, Text: "hello"}}
}

func TestUnreadMarksAtStart(t *testing.T) {
	m := fixture(t)
	m.width = 160
	expectMark(t, m, "#work", "@1")
	expectMark(t, m, "#chat", "•")
	expectMark(t, m, "@mia", "")
	c := m.chat
	c.Initial.Summary = append(c.Initial.Summary, session.Summary{Channel: 3, Latest: 8, Mentions: 1})
	m = newModel(t.Context(), c, m.server, m.me)
	m.plain = true
	expectMark(t, m, "@mia", "@1")
}

func TestUnreadRowsStandOut(t *testing.T) {
	m := fixture(t)
	m.plain = false
	if !strings.Contains(row(t, m, "#chat"), "\x1b["+accent+"m") {
		t.Fatal("unread row is not styled")
	}
	if strings.Contains(row(t, m, "@mia"), "\x1b[") {
		t.Fatal("read row is styled")
	}
}

func TestUnreadMarksFollowLiveMessages(t *testing.T) {
	m := fixture(t)
	m.receive(session.Event{Type: "read", Channel: 2, ReadID: 7})
	expectMark(t, m, "#chat", "")
	m.receive(post(20, 2, "bob"))
	expectMark(t, m, "#chat", "•")
	m.receive(post(21, 3, "mia"))
	expectMark(t, m, "@mia", "@1")
}

func TestUnreadMarksAfterReconnect(t *testing.T) {
	m := fixture(t)
	next := fixture(t).chat
	next.Initial.Reads = map[int64]int64{1: 12, 2: 7}
	next.Initial.Summary = []session.Summary{{Channel: 1, Latest: 12}, {Channel: 2, Latest: 30}, {Channel: 3, Latest: 31, Mentions: 1}}
	m.interrupt(session.ErrDisconnected)
	m.restore(connected{chat: next})
	expectMark(t, m, "#work", "")
	expectMark(t, m, "#chat", "•")
	expectMark(t, m, "@mia", "@1")
}

func TestUnreadMarksFollowOtherDevices(t *testing.T) {
	m := fixture(t)
	expectMark(t, m, "#work", "@1")
	m.receive(session.Event{Type: "read", Channel: 1, ReadID: 12})
	expectMark(t, m, "#work", "")
	m.receive(session.Event{Type: "read", Channel: 1, ReadID: 11, Back: true})
	expectMark(t, m, "#work", "•")
}

func TestOwnMessagesAreNotUnread(t *testing.T) {
	m := fixture(t)
	m.receive(session.Event{Type: "read", Channel: 2, ReadID: 7})
	m.receive(post(20, 2, "alice"))
	m.receive(post(21, 3, "alice"))
	expectMark(t, m, "#chat", "")
	expectMark(t, m, "@mia", "")
	// an own message does not hide what others wrote after it.
	m.receive(post(22, 2, "bob"))
	expectMark(t, m, "#chat", "•")
}

func TestUnreadOutsideVisibleListIsAnnounced(t *testing.T) {
	c := &session.Chat{Initial: session.Event{Reads: map[int64]int64{}}}
	for id := int64(1); id <= 40; id++ {
		c.Channels = append(c.Channels, session.Channel{ID: id, Name: fmt.Sprintf("room%02d", id)})
		latest := int64(100)
		if id > 20 {
			c.Initial.Reads[id] = latest
		}
		c.Initial.Summary = append(c.Initial.Summary, session.Summary{Channel: id, Latest: latest})
	}
	m := newModel(t.Context(), c, "https://example.org", "alice")
	m.plain = true
	m.width, m.height = 100, 14
	side := func() []string { return m.sidebar(22, 10) }
	if lines := side(); !strings.Contains(lines[0], "› #room01 •") || !strings.Contains(lines[9], "↓ 11 unread") {
		t.Fatalf("missing unread below: %q", lines)
	}
	m.mode, m.active = browse, m.rooms[35]
	lines := side()
	if !strings.Contains(lines[0], "↑ 20 unread") || strings.Contains(lines[9], "unread") {
		t.Fatalf("missing unread above: %q", lines)
	}
	if !strings.Contains(strings.Join(lines, ""), "› #room35") {
		t.Fatal("open conversation hidden")
	}
	for h := 1; h <= 10; h++ {
		if !strings.Contains(strings.Join(m.sidebar(22, h), ""), "› #room35") {
			t.Fatalf("open conversation hidden at height %d", h)
		}
	}
}
