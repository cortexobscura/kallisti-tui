package inbox

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestRefreshPurgesHistoryAndRejectsStaleEvents(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	history(m)
	m.key("", "private draft")
	m.rooms[2].draft = "retained"
	m.rooms[3].draft = "private dm"
	old := m.chat
	write := m.write(func(c *session.Chat, _ context.Context) error {
		if c != old {
			t.Fatal("queued write changed sockets")
		}
		return session.ErrDisconnected
	})
	_, retry := m.Update(failure{old, session.ErrRefresh})
	if retry == nil || m.active != nil || len(m.rooms) != 0 || strings.Contains(m.render(), "private") {
		t.Fatal("old state exposed during reconnect")
	}
	next := &session.Chat{Channels: []session.Channel{{ID: 2, Name: "chat"}}, Initial: session.Event{Directs: []session.Direct{{Channel: 3, Peer: session.Peer{ID: 44, Name: "new"}}}, Reads: map[int64]int64{2: 44}}}
	m.Update(connected{chat: next})
	m.Update(write())
	m.Update(incoming{old, session.Event{Type: "dm", Channel: 1, Peer: session.Peer{Name: "private"}}})
	m.Update(incoming{old, session.Event{Type: "read", Channel: 2, ReadID: 99}})
	if m.chat != next || m.rooms[1] != nil || m.rooms[2].read != 44 || m.rooms[2].draft != "retained" || m.rooms[3].draft != "" || len(m.recovery.drafts) != 0 {
		t.Fatal("stale session data survived refresh")
	}
}

func TestInterruptedReplyRequiresExplicitRetry(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	history(m)
	key(m, "esc")
	key(m, "r")
	m.key("", "reply")
	key(m, "enter")
	nonce := m.active.pending
	old := m.chat
	m.Update(failure{old, session.ErrDisconnected})
	next := fixture(t).chat
	m.Update(connected{chat: next})
	r := m.active
	if m.mode != browse || !r.loading || r.loaded || len(r.messages) != 0 || !r.uncertain || key(m, "R") != nil {
		t.Fatal("retry enabled before history")
	}
	history(m)
	m.Update(incoming{old, session.Event{Type: "message", Nonce: nonce, Message: session.Message{ID: 13, Channel: 1}}})
	if r.draft != "reply" || r.reply != 11 || !r.uncertain || r.pending != nonce {
		t.Fatal("late ack mutated draft")
	}
	if key(m, "R") == nil || r.pending != nonce || nonce == "" || key(m, "R") != nil {
		t.Fatal("retry must retain nonce and run once")
	}
	m.receive(session.Event{Type: "message", Nonce: nonce, Message: session.Message{ID: 13, Channel: 1, Author: "alice"}})
	if r.draft != "" || r.pending != "" || r.uncertain {
		t.Fatal("matching acknowledgement did not resolve send")
	}
}

func TestRetryLimitsAndRevocation(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	history(m)
	r := m.active
	key(m, "esc")
	r.uncertain = true
	r.draft = "old"
	r.pending = "nonce"
	r.sentAt = time.Now().Add(-24 * time.Hour)
	if key(m, "R") != nil {
		t.Fatal("retry outside deduplication window")
	}
	r.sentAt = time.Now()
	r.reply = 432
	if key(m, "R") != nil {
		t.Fatal("retry with missing parent")
	}
	key(m, "D")
	if r.draft != "" || r.pending != "" {
		t.Fatal("discard failed")
	}
	m.interrupt(session.ErrDisconnected)
	for range maxAttempts {
		m.restore(connected{err: session.ErrDisconnected})
	}
	if !m.recovery.paused || key(m, "R") == nil || m.recovery.attempt != 1 {
		t.Fatal("retry cap or manual restart failed")
	}
	m.restore(connected{err: session.ErrRevoked})
	if m.failed != session.ErrRevoked || m.chat != nil || m.recovery.attempt != 0 {
		t.Fatal("revocation should end session")
	}
}

func TestHistoryCannotResurrectDeletedOrEditedText(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	edited := session.Message{ID: 10, Channel: 1, Text: "updated"}
	m.receive(session.Event{Type: "message-edited", Message: edited})
	m.receive(session.Event{Type: "message-deleted", Channel: 1, ID: 11})
	m.receive(session.Event{Type: "message-edited", Message: session.Message{ID: 11, Channel: 1, Text: "deleted"}})
	m.receive(session.Event{Type: "history", Channel: 1, Messages: []session.Message{
		{ID: 10, Text: "stale"}, {ID: 11, Text: "deleted"},
		{ID: 12, Reply: &session.Quote{ID: 11, Text: "deleted"}},
		{ID: 13, Reply: &session.Quote{ID: 10, Text: "stale"}},
	}})
	got := m.active.messages
	if len(got) != 3 || got[0].Text != "updated" || got[1].Reply != nil || got[2].Reply.Text != "updated" || m.active.changes != nil {
		t.Fatal("stale history won")
	}
}
