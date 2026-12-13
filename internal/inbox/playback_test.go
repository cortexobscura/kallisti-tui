package inbox

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestReaderBypassesBusyTerminal(t *testing.T) {
	m, s := voiceFixture(t)
	m.joinVoice(s, 1)
	ack(m, 1, true, false)
	// hold a chat event in the queue without servicing any terminal updates.
	r := &reader{events: make(chan tea.Msg, 3), applied: make(chan struct{}, 1)}
	i := 0
	next := func(context.Context) (session.Event, error) {
		i++
		switch i {
		case 1:
			return session.Event{Type: "message"}, nil
		case 102:
			return session.Event{Audio: &session.AudioPacket{Sender: 11, End: true}}, nil
		case 103:
			return session.Event{VoiceChanged: true}, nil
		case 105:
			return session.Event{}, session.ErrDisconnected
		}
		return session.Event{Audio: &session.AudioPacket{Sender: 11, Sequence: uint64(i * 2), Opus: []byte{1}}}, nil
	}
	go r.run(t.Context(), m.chat, next, m.voice.outputPath)
	if msg := (<-r.events).(incoming); msg.event.Type != "message" {
		t.Fatal("chat out of order")
	}
	if msg := (<-r.events).(incoming); !msg.event.VoiceChanged {
		t.Fatal("unexpected audio in UI")
	}
	if s.plays != 100 || s.last != 202 || s.ends != 1 {
		t.Fatalf("voice stalled: %+v", s)
	}
	if view := m.render(); !strings.Contains(view, "Jitter 5 ms · queue 80 ms · underruns 1 · drops 2") || strings.Contains(view, "●") {
		t.Fatal(view)
	}
	// a handoff must disable the old output before reading subsequent packets.
	ack(m, session.TextOnly, true, true)
	r.applied <- struct{}{}
	if msg := (<-r.events).(failure); msg.source != m.chat || s.plays != 100 || !s.closed {
		t.Fatal("played after handoff")
	}
}

func TestReaderStopsAtControlBarrier(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := &reader{events: make(chan tea.Msg, 1), applied: make(chan struct{}, 1)}
	go r.run(ctx, nil, func(context.Context) (session.Event, error) { return session.Event{VoiceDenied: true}, nil }, nil)
	<-r.events
	cancel()
	if _, ok := <-r.events; ok {
		t.Fatal("reader survived cancellation")
	}
}
