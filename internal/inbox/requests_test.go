package inbox

import (
	"strings"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestUnrelatedRefusalsPreserveRequests(t *testing.T) {
	m := fixture(t)
	a, b := m.rooms[1], m.rooms[2]
	m.open(a, compose)
	m.open(b, compose)
	m.startFind()
	m.findKey("", "word")
	m.findKey("enter", "")
	peer := uint32(4)
	m.waiting = &peer
	m.file = &filePrompt{waiting: true}
	m.action = &messageAction{key: "+", pending: true}
	for _, request := range []string{"mark-read", "history", "", "search", "upload-token", "react"} {
		e := session.Event{Type: "error", Refusal: session.Refusal{About: "rate", Request: request, Reason: "Rate limit reached"}}
		m.receive(e)
		m.findEvent(e)
		if !a.loading || !b.loading || m.file == nil || !m.file.waiting || !m.action.pending || m.waiting == nil || !m.find.pending {
			t.Fatalf("%q released an unidentified attempt", request)
		}
	}
	if !strings.Contains(m.find.status, "Rate limit") || !strings.Contains(m.file.status, "Rate limit") || !strings.Contains(m.action.status, "Rate limit") {
		t.Fatal("missing rate feedback")
	}
	history(m)
	m.findEvent(session.Event{Type: "search-results", Text: "word"})
	if a.loading || !a.loaded || !b.loading || m.find.pending {
		t.Fatal("lost responses")
	}
}

func TestAttemptDeadlines(t *testing.T) {
	m := fixture(t)
	findResults(t, m, session.Message{ID: 21, Channel: 2})
	m.findKey("enter", "")
	r := m.rooms[2]
	old := r.historyAttempt
	m.Update(old)
	if r.loading || m.find.jump != 0 {
		t.Fatal("jump stuck")
	}
	m.findKey("enter", "")
	m.Update(old)
	if !r.loading || m.find.jump != 21 {
		t.Fatal("old timeout canceled retry")
	}
	m.startFind()
	m.findKey("", "word")
	m.findKey("enter", "")
	first := m.find.attempt
	m.Update(first)
	if m.find.pending {
		t.Fatal("search stuck")
	}
	m.findKey("enter", "")
	m.Update(first)
	if !m.find.pending {
		t.Fatal("old timeout canceled search")
	}
	peer := uint32(4)
	m.waiting = &peer
	m.Update(dmTimeout{&peer})
	if m.waiting != nil {
		t.Fatal("dm stuck")
	}
}

func TestSendAttemptRefusalAndTimeout(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	history(m)
	r := m.active
	r.draft = "preserve"
	m.send(r)
	nonce := r.pending
	old := r.sendAttempt
	peer := uint32(4)
	m.waiting = &peer
	m.receive(session.Event{Type: "error", Nonce: nonce, Channel: 2})
	if r.pending != nonce || m.waiting == nil {
		t.Fatal("wrong channel matched")
	}
	m.Update(old)
	if !r.retryable() || m.mode != browse || r.draft != "preserve" {
		t.Fatal("uncertain send lost")
	}
	key(m, "R")
	m.Update(old)
	if r.uncertain || r.pending != nonce {
		t.Fatal("late timer canceled retry")
	}
	m.receive(session.Event{Type: "error", Nonce: nonce, Channel: 1})
	if r.pending != "" || r.draft != "preserve" || m.waiting == nil {
		t.Fatal("refusal not scoped")
	}
}

func TestStaleEditRefusal(t *testing.T) {
	m := actionFixture(t)
	key(m, "e")
	typeKeys(m, "x")
	key(m, "enter")
	a := m.action
	m.receive(session.Event{Type: "error", Refusal: session.Refusal{RequestID: "stale", EditMessage: a.target.ID}})
	if !a.pending {
		t.Fatal("stale edit error canceled active attempt")
	}
	m.receive(session.Event{Type: "error", Refusal: session.Refusal{RequestID: a.requestID, EditMessage: a.target.ID, Reason: "Rate limit reached"}})
	if a.pending || !strings.Contains(m.render(), "Rate limit reached") {
		t.Fatal("matching edit feedback missing")
	}
}
