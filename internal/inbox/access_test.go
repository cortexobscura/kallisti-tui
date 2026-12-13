package inbox

import (
	"strings"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestLiveAccess(t *testing.T) {
	m := fixture(t)
	history(m)
	c, r, dm := m.chat, m.rooms[1], m.rooms[3]
	m.open(r, compose)
	r.draft = "keep"
	thread := m.addThread(session.Thread{ID: 42, Channel: 1, Start: 10, Name: "topic", Archived: true})
	engine := &testSound{}
	m.voice.engine = engine
	stopped := false
	prompt := &filePrompt{cancel: func() { stopped = true }}
	m.file = prompt
	for range 3 {
		for _, e := range []session.Event{
			{Type: "channels", Channels: []session.Channel{{ID: 1, Name: "renamed", Mumble: 9}, {ID: 4, Name: "new"}}},
			{Type: "private"}, {Type: "roles"}, {Type: "read-only", ReadOnly: []session.Restriction{{Channel: 9}}},
		} {
			m.Update(incoming{c, e})
		}
	}
	if m.chat != c || m.active != r || r.draft != "keep" || r.current().ID != 11 || m.file != prompt || stopped || engine.closed || m.mode != compose {
		t.Fatal("unrelated work interrupted")
	}
	if m.rooms[2] != nil || m.rooms[3] != dm || m.rooms[4] == nil || m.rooms[42] != thread || !strings.Contains(thread.name, "#renamed") {
		t.Fatal("stale room list")
	}
	if m.send(r) != nil || r.pending != "" || !m.readOnly(thread) || m.readOnly(dm) {
		t.Fatal("incorrect posting restriction")
	}
	m.receive(session.Event{Type: "read-only"})
	if m.readOnly(thread) || m.send(r) == nil {
		t.Fatal("posting not restored")
	}
}

func TestRevokeDuringThread(t *testing.T) {
	m := fixture(t)
	thread := session.Thread{ID: 42, Channel: 1, Start: 10, Name: "secret"}
	r := m.addThread(thread)
	m.follows[42] = true
	m.open(r, browse)
	stopped := false
	m.file = &filePrompt{cancel: func() { stopped = true }}
	m.action = &messageAction{}
	hit := session.Message{ID: 99, Channel: 42, Text: "secret"}
	m.find = messageFinder{open: true, results: []session.Message{hit}}
	m.receive(session.Event{Type: "channels", Channels: []session.Channel{{ID: 2, Name: "chat"}}})
	if !stopped || m.file != nil || m.action != nil || m.active != nil || m.mode != list || m.find.open || m.rooms[1] != nil || m.rooms[42] != nil || m.starts[10] != nil || m.follows[42] {
		t.Fatal("revoked content retained")
	}
	m.receive(session.Event{Type: "history", Channel: 42, Messages: []session.Message{hit}})
	m.receive(session.Event{Type: "thread", Thread: thread})
	m.find = messageFinder{open: true, pending: true, query: "word"}
	m.findEvent(session.Event{Type: "search-results", Text: "word", Threads: []session.Thread{thread}, Messages: []session.Message{hit, {ID: 101, Channel: 2}}})
	if len(m.find.results) != 1 || m.find.results[0].ID != 101 || m.rooms[42] != nil {
		t.Fatal("late results exposed revoked thread")
	}
}

func TestEmptyChannelSnapshotKeepsSessionAndDM(t *testing.T) {
	m := fixture(t)
	c, dm := m.chat, m.rooms[3]
	m.open(m.rooms[1], compose)
	m.Update(incoming{c, session.Event{Type: "channels", Threads: []session.Thread{}}})
	if m.chat != c || m.active != nil || m.rooms[1] != nil || m.rooms[2] != nil || m.rooms[3] != dm {
		t.Fatal("empty snapshot should remove text rooms and preserve the session and dm")
	}
}
