package inbox

import (
	"strings"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestThreadKeyboard(t *testing.T) {
	m := actionFixture(t)
	parent := m.active
	key(m, "t")
	m.key("", strings.Repeat("a", 101))
	if m.action.value != "" || key(m, "enter") != nil {
		t.Fatal("accepted invalid title")
	}
	typeKeys(m, "plans")
	if key(m, "enter") == nil || !m.action.pending {
		t.Fatal("missing creation request")
	}
	thread := session.Thread{ID: 40, Channel: 1, Start: 11, Name: "plans", Quote: &session.Quote{Author: "alice", Text: "first"}}
	m.receive(session.Event{Type: "thread", Thread: session.Thread{ID: 41, Channel: 1, Start: 12, Name: "other"}})
	if m.active != parent || m.action == nil {
		t.Fatal("unrelated thread stole focus")
	}
	m.receive(session.Event{Type: "thread", Thread: thread})
	if m.active.id != 40 || m.mode != compose || m.action != nil || !strings.Contains(m.render(), "alice · first") {
		t.Fatal(m.render())
	}
	m.receive(session.Event{Type: "history", Channel: 40, Messages: []session.Message{{ID: 50, Channel: 40, Text: "question", Author: "bob"}}})
	key(m, "esc")
	key(m, "t")
	if m.action != nil {
		t.Fatal("nested thread")
	}
	key(m, "r")
	typeKeys(m, "answer")
	key(m, "esc")
	key(m, "esc")
	if m.active != parent || parent.current().ID != 11 || parent.draft != "draft" || !strings.Contains(m.render(), "plans") {
		t.Fatal(m.render())
	}
	key(m, "t")
	if m.active.reply != 50 || m.active.draft != "answer" || m.mode != compose {
		t.Fatal("lost thread reply")
	}
	m.receive(session.Event{Type: "thread-deleted", ID: 40, Channel: 1})
	if m.active != parent || m.mode != browse || m.rooms[40] != nil || m.starts[11] != nil {
		t.Fatal("deleted thread retained")
	}
}

func TestThreadDiscovery(t *testing.T) {
	m := fixture(t)
	n := len(m.entries())
	thread := session.Thread{ID: 40, Channel: 1, Start: 11, Name: "design"}
	m.receive(session.Event{Type: "thread", Thread: thread})
	if len(m.entries()) != n {
		t.Fatal("unfollowed thread in inbox")
	}
	key(m, "ctrl+k")
	typeKeys(m, "design")
	if len(m.entries()) != 1 {
		t.Fatal("thread not searchable")
	}
	key(m, "esc")
	m.receive(session.Event{Type: "follows", Follows: []int64{40}})
	if len(m.entries()) != n+1 {
		t.Fatal("follow missing")
	}
	m.startFind()
	m.find.pending = true
	thread.ID, thread.Start, thread.Archived = 42, 14, true
	m.findEvent(session.Event{Type: "search-results", Threads: []session.Thread{thread}, Messages: []session.Message{{ID: 51, Channel: 42}}})
	if key(m, "enter") == nil || !m.rooms[42].loading {
		t.Fatal("archived result did not open")
	}
}

func TestJumpToQuotedMessage(t *testing.T) {
	m := actionFixture(t)
	r := m.active
	r.messages[1].Reply = &session.Quote{ID: 4, Author: "bob"}
	if key(m, "g") == nil || key(m, "g") != nil {
		t.Fatal("expected one history request")
	}
	m.receive(session.Event{Type: "history", Channel: 1, Messages: []session.Message{{ID: 4, Channel: 1, Author: "bob"}}})
	key(m, "g")
	if r.current().ID != 4 || r.read != 10 || r.draft != "draft" {
		t.Fatal("quote jump changed draft or read position")
	}
}

func TestReopenedThreadIsUnread(t *testing.T) {
	m := fixture(t)
	m.chat.Initial.Reads[40] = 15
	m.receive(session.Event{Type: "follows", Follows: []int64{40}})
	// the server sends the message before the thread it reopens.
	live := post(20, 40, "bob")
	live.Message.Text = "@alice hello"
	m.receive(live)
	m.receive(session.Event{Type: "thread", Thread: session.Thread{ID: 40, Channel: 1, Start: 11, Name: "plans"}})
	expectMark(t, m, "↳ plans · #work", "@1")
	if m.rooms[40].read != 15 {
		t.Fatal("lost read mark")
	}
	m.receive(session.Event{Type: "thread", Thread: session.Thread{ID: 40, Channel: 1, Start: 11, Name: "plans", Replies: 2}})
	expectMark(t, m, "↳ plans · #work", "@1")
}

var reopened = session.Event{Type: "thread", Thread: session.Thread{ID: 40, Channel: 1, Start: 11, Name: "plans"}}

// archivedThread follows a thread that is missing from the initial list and
// has two unread mentions.
func archivedThread(t *testing.T) *model {
	m := fixture(t)
	m.chat.Initial.Reads[40] = 15
	m.chat.Initial.Summary = append(m.chat.Initial.Summary, session.Summary{Channel: 40, Latest: 18, Mentions: 2})
	m.receive(session.Event{Type: "follows", Follows: []int64{40}})
	return m
}

func TestReopenedThreadKeepsOlderMentions(t *testing.T) {
	for _, author := range []string{"bob", "alice"} {
		m := archivedThread(t)
		m.receive(post(20, 40, author))
		m.receive(reopened)
		expectMark(t, m, "↳ plans · #work", "@2")
		// later thread updates must not bring back what was read.
		m.receive(session.Event{Type: "read", Channel: 40, ReadID: 20})
		m.receive(reopened)
		expectMark(t, m, "↳ plans · #work", "")
		// nor may they drop what arrived since.
		m.receive(post(21, 40, "bob"))
		m.receive(reopened)
		expectMark(t, m, "↳ plans · #work", "•")
	}
}

func TestReopenedThreadReadElsewhere(t *testing.T) {
	m := archivedThread(t)
	m.receive(session.Event{Type: "read", Channel: 40, ReadID: 18})
	m.receive(session.Event{Type: "read", Channel: 40, ReadID: 16})
	m.receive(post(20, 40, "alice"))
	m.receive(reopened)
	expectMark(t, m, "↳ plans · #work", "")

	m = archivedThread(t)
	m.receive(session.Event{Type: "read", Channel: 40, ReadID: 18})
	m.receive(session.Event{Type: "read", Channel: 40, ReadID: 15, Back: true})
	m.receive(post(20, 40, "alice"))
	m.receive(reopened)
	expectMark(t, m, "↳ plans · #work", "@2")
}

func TestHeldMessagesAreBounded(t *testing.T) {
	m := archivedThread(t)
	m.receive(post(20, 41, "bob"))
	if len(m.early) != 0 {
		t.Fatal("held a message of an unfollowed thread")
	}
	for id := int64(20); id < 100; id++ {
		m.receive(post(id, 40, "bob"))
	}
	if len(m.early[40]) != 64 {
		t.Fatalf("held %d messages", len(m.early[40]))
	}
	m.receive(reopened)
	if len(m.early) != 0 {
		t.Fatal("kept messages after replay")
	}

	m = archivedThread(t)
	m.receive(post(20, 40, "bob"))
	m.interrupt(session.ErrDisconnected)
	m.restore(connected{chat: fixture(t).chat})
	if len(m.early) != 0 {
		t.Fatal("kept messages across a reconnect")
	}
}
