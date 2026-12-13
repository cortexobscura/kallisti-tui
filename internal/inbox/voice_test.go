package inbox

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/audio"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

type testSound struct {
	loss                                string
	capture                             audio.CaptureOptions
	sending                             bool
	last                                uint64
	ends                                int
	starts, stops, plays, gain, flushes int
	closed, fail                        bool
}

func (s *testSound) DeviceLoss() string { return s.loss }
func (s *testSound) Transmitting() bool { return s.sending }
func (s *testSound) Capture(options audio.CaptureOptions) (<-chan audio.Frame, error) {
	s.capture = options
	s.starts++
	if s.fail {
		return nil, errors.New("no input")
	}
	return make(chan audio.Frame), nil
}
func (s *testSound) StopCapture() { s.stops++ }
func (s *testSound) Play(_ uint32, sequence uint64, _ []byte, gain int) {
	s.plays++
	s.gain = gain
	s.last = sequence
}
func (s *testSound) End(uint32) { s.ends++ }
func (s *testSound) Stats() audio.Stats {
	return audio.Stats{JitterMS: 5, DepthMS: 80, Underruns: 1, Drops: 2}
}
func (s *testSound) Silence() { s.flushes++ }
func (s *testSound) Close()   { s.closed = true }

func voiceFixture(t *testing.T) (*model, *testSound) {
	t.Helper()
	m := fixture(t)
	m.voice.state = session.VoiceState{Self: 10, Lobby: true, Rooms: map[uint32]string{0: "Lobby", 1: "General"}, Users: map[uint32]session.VoiceUser{
		10: {Name: "alice", Room: session.TextOnly, Muted: true, Deaf: true},
		11: {Name: "bob\x1b\n", Room: 1},
	}}
	key(m, "ctrl+v")
	return m, &testSound{}
}

func ack(m *model, room uint32, muted, deaf bool) {
	s := m.voice.state
	s.Users[s.Self] = session.VoiceUser{Name: "alice", Room: room, Muted: muted, Deaf: deaf}
	m.syncVoice(s, false)
}

func TestVoiceConfirmationKeepsDraft(t *testing.T) {
	m, _ := voiceFixture(t)
	key(m, "esc")
	key(m, "enter")
	m.key("x", "x")
	key(m, "ctrl+v")
	key(m, "enter")
	if !m.voice.confirming || m.voice.target != 1 || !strings.Contains(m.render(), "take voice") || strings.Contains(m.render(), "\x1b") {
		t.Fatal(m.render())
	}
	m.key("", "y")
	if !m.voice.confirming {
		t.Fatal("paste accepted handoff")
	}
	for _, w := range []int{16, 42, 100} {
		m.width, m.height = w, 7
		rows := strings.Split(m.render(), "\n")
		if len(rows) != 7 {
			t.Fatal(rows)
		}
		for _, row := range rows {
			if ansi.StringWidth(row) > w {
				t.Fatal(row)
			}
		}
	}
	key(m, "n")
	key(m, "esc")
	if m.mode != compose || m.active.draft != "x" || m.voice.panel || m.voice.pending != nil {
		t.Fatal("lost composer state")
	}
	if cycleDevice([]string{"a", "b"}, "a") != "b" || cycleDevice([]string{"a", "b"}, "b") != "" || cycleDevice(nil, "a") != "" {
		t.Fatal("device selection")
	}
}

func TestVoiceControls(t *testing.T) {
	m, s := voiceFixture(t)
	m.joinVoice(s, 1)
	ack(m, session.TextOnly, true, false)
	if m.voice.pending == nil {
		t.Fatal("accepted incomplete join")
	}
	ack(m, 1, true, false)
	key(m, "j")
	key(m, "-")
	packet := &session.AudioPacket{Sender: 11, Opus: []byte{1}}
	m.voice.outputPath.play(packet)
	if s.starts != 0 || s.gain != 90 || !strings.Contains(m.render(), "●") {
		t.Fatal(m.render())
	}
	m.voice.outputPath.speakers[11] = speech{last: time.Now().Add(-time.Second)}

	if strings.Contains(m.render(), "●") {
		t.Fatal("stale speaker")
	}
	key(m, "m")
	if s.starts != 0 {
		t.Fatal("captured before ack")
	}
	ack(m, 1, false, false)
	key(m, "esc")
	if s.starts != 1 || !strings.Contains(m.render(), "MIC LIVE") {
		t.Fatal(m.render())
	}
	key(m, "ctrl+g")
	if s.stops != 1 {
		t.Fatal("mute waited for network")
	}
	ack(m, 1, true, false)
	key(m, "ctrl+v")
	key(m, "d")
	m.voice.outputPath.play(packet)
	if s.plays != 1 || s.flushes == 0 {
		t.Fatal("played after deafen")
	}
	ack(m, 1, true, true)
	key(m, "d")
	ack(m, 1, true, false)
	if s.starts != 1 {
		t.Fatal("undeafen resumed mic")
	}
	key(m, "l")
	if !s.closed {
		t.Fatal("leave waited for network")
	}
	ack(m, 0, true, true)
	if m.voice.pending != nil {
		t.Fatal("stuck leaving lobby")
	}
}

func TestCaptureStops(t *testing.T) {
	for _, cause := range []string{"disconnect", "handoff", "moved", "moderation", "deafen", "leave"} {
		t.Run(cause, func(t *testing.T) {
			m, s := voiceFixture(t)
			m.joinVoice(s, 1)
			ack(m, 1, true, false)
			key(m, "m")
			ack(m, 1, false, false)
			switch cause {
			case "disconnect":
				m.interrupt(session.ErrDisconnected)
			case "handoff":
				ack(m, session.TextOnly, false, false)
			case "moved":
				ack(m, 2, false, false)
			case "moderation":
				m.voice.state.Users[10] = session.VoiceUser{Room: 1, ServerMuted: true}
				m.syncVoice(m.voice.state, false)
			case "deafen":
				key(m, "d")
			case "leave":
				key(m, "l")
			}
			if s.starts != 1 || s.stops != 1 || m.voice.mic != nil {
				t.Fatal("capture survived", cause)
			}
			if cause != "deafen" && cause != "moderation" && !s.closed {
				t.Fatal("playback survived", cause)
			}
		})
	}
}

func TestVoiceFailsClosed(t *testing.T) {
	for _, cause := range []string{"timeout", "denied", "cancel", "no mic"} {
		t.Run(cause, func(t *testing.T) {
			m, s := voiceFixture(t)
			m.joinVoice(s, 1)
			ack(m, 1, true, false)
			key(m, "m")
			switch cause {
			case "timeout":
				m.Update(voiceTimeout{m.voice.pending})
			case "denied":
				m.syncVoice(m.voice.state, true)
			case "cancel":
				key(m, "ctrl+g")
			case "no mic":
				s.fail = true
			}
			ack(m, 1, false, false)
			if m.voice.mic != nil || (cause != "no mic" && s.starts != 0) {
				t.Fatal("unexpected capture")
			}
			if !s.closed && (m.voice.pending == nil || !m.voice.pending.muted) {
				t.Fatal("did not restore mute")
			}
			key(m, "esc")
			key(m, "enter")
			if m.mode != compose {
				t.Fatal("text disabled")
			}
		})
	}
}

func TestCaptureControls(t *testing.T) {
	m, s := voiceFixture(t)
	if !strings.Contains(m.render(), "VAD -45 dB") {
		t.Fatal(m.render())
	}
	key(m, "[")
	if m.voice.threshold() != -50 {
		t.Fatal("threshold")
	}
	for range 15 {
		key(m, "]")
	}
	if m.voice.threshold() != -20 {
		t.Fatal("threshold limit")
	}
	key(m, "a")
	m.joinVoice(s, 1)
	ack(m, 1, true, false)
	key(m, "m")
	key(m, "a")
	ack(m, 1, false, false)
	if !s.capture.Continuous || s.capture.ThresholdDB != -20 {
		t.Fatal(s.capture)
	}
	key(m, "n")
	key(m, "a")
	if m.voice.capture != s.capture || !strings.Contains(m.render(), "Mute first") {
		t.Fatal("changed live settings")
	}
	s.sending = true
	key(m, "esc")
	if !strings.Contains(m.render(), "MIC LIVE · sending") {
		t.Fatal(m.render())
	}
	key(m, "ctrl+g")
	if strings.Contains(m.render(), "MIC LIVE") {
		t.Fatal("still live")
	}
}

func TestDeviceLossRequiresRejoin(t *testing.T) {
	for _, reason := range []string{"Input lost", "Output lost"} {
		t.Run(reason, func(t *testing.T) {
			m, old := voiceFixture(t)
			m.joinVoice(old, 1)
			ack(m, 1, true, false)
			key(m, "m")
			ack(m, 1, false, false)
			key(m, "esc")
			old.loss = reason
			_, cmd := m.Update(speakerTick{old})
			if cmd == nil || !old.closed || old.stops != 1 || m.voice.mic != nil || m.voice.engine != nil || !strings.Contains(m.render(), reason) || strings.Contains(m.render(), "MIC LIVE") {
				t.Fatal(m.render())
			}
			ack(m, 1, false, false)
			if old.starts != 1 || m.voice.mic != nil {
				t.Fatal("late unmute resumed capture")
			}
			fresh := &testSound{}
			m.joinVoice(fresh, 1)
			ack(m, 1, true, false)
			m.Update(speakerTick{old})
			if fresh.closed || fresh.starts != 0 || strings.Contains(m.render(), reason) {
				t.Fatal("stale device event affected new join")
			}
			key(m, "ctrl+v")
			key(m, "m")
			ack(m, 1, false, false)
			if fresh.starts != 1 {
				t.Fatal("explicit recovery failed")
			}
			m.voice.close()
		})
	}
}
