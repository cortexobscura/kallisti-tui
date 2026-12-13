package inbox

import (
	"strings"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestRecordingWarning(t *testing.T) {
	m, s := voiceFixture(t)
	m.width, m.height = 16, 7
	m.receive(session.Event{Type: "recording", Recording: []uint32{1}})
	if !strings.Contains(m.render(), "REC · General") {
		t.Fatal(m.render())
	}
	key(m, "enter")
	if !strings.Contains(m.render(), "RECORDING") {
		t.Fatal(m.render())
	}
	key(m, "n")
	m.joinVoice(s, 1)
	ack(m, 1, true, false)
	key(m, "m")
	ack(m, 1, false, false)
	key(m, "esc")
	for _, w := range []int{16, 40, 90} {
		m.width = w
		if !strings.Contains(m.render(), "REC · MIC LIVE") {
			t.Fatal(m.render())
		}
	}
	m.startFind()
	if !strings.Contains(m.render(), "REC · MIC LIVE") {
		t.Fatal(m.render())
	}
	for _, rooms := range [][]uint32{{2}, {1}, {}} {
		m.receive(session.Event{Type: "recording", Recording: rooms})
		if strings.Contains(m.render(), "REC ·") != (len(rooms) > 0 && rooms[0] == 1) {
			t.Fatal(m.render())
		}
	}
	m.voice.close()
}

func TestRecordingPresenceAndReconnect(t *testing.T) {
	m := newModel(t.Context(), &session.Chat{Initial: session.Event{Recording: []uint32{0}}}, "", "")
	m.voice.state = session.VoiceState{Self: 1, Users: map[uint32]session.VoiceUser{1: {Room: 0}}}
	if !m.voice.recorded() {
		t.Fatal("missing root recording")
	}
	ack(m, 2, true, true)
	if m.voice.recorded() {
		t.Fatal("recording followed user")
	}
	m.interrupt(session.ErrDisconnected)
	m.restore(connected{chat: &session.Chat{Initial: session.Event{Recording: []uint32{2}}}})
	m.voice.state = session.VoiceState{Self: 1, Users: map[uint32]session.VoiceUser{}}
	ack(m, 0, true, true)
	if m.voice.recorded() {
		t.Fatal("stale recording")
	}
	ack(m, 2, true, true)
	if !m.voice.recorded() {
		t.Fatal("missing fresh snapshot")
	}
}
