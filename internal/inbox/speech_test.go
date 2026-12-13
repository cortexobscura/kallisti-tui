package inbox

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestSpeechScopes(t *testing.T) {
	m, s := voiceFixture(t)
	v := &m.voice
	v.state.Users[12] = session.VoiceUser{Name: "cam", Room: 1}
	v.state.Users[13] = session.VoiceUser{Name: "dan", Room: 2}
	m.joinVoice(s, 1)
	ack(m, 1, true, false)
	p := v.outputPath
	for id, scope := range map[uint32]session.AudioContext{11: session.RoomAudio, 12: session.Shout, 13: session.Whisper} {
		p.play(&session.AudioPacket{Sender: id, Context: scope, Opus: []byte{1}})
	}
	for _, panel := range []bool{true, false} {
		v.panel = panel
		screen := m.render()
		if !strings.Contains(screen, "Mic → room · WHISPER dan · SHOUT cam · Room bob") || strings.Contains(screen, "\x1b") {
			t.Fatal(screen)
		}
	}
	m.width, m.height = 16, 7
	for _, mode := range []string{"inbox", "search", "voice"} {
		v.panel = mode == "voice"
		m.find.open = mode == "search"
		screen := m.render()
		if !strings.Contains(screen, "→room WHISPER") || strings.Count(screen, "\n") != 6 {
			t.Fatal(screen)
		}
		for line := range strings.SplitSeq(screen, "\n") {
			if ansi.StringWidth(line) != 16 {
				t.Fatal(line)
			}
		}
	}
	p.play(&session.AudioPacket{Sender: 13, Context: session.Whisper, End: true})
	if strings.Contains(v.audioLine(80), "dan") || !strings.Contains(v.audioLine(80), "SHOUT cam") {
		t.Fatal(v.audioLine(80))
	}
	p.speakers[12] = speech{scope: session.Shout, last: time.Now().Add(-time.Second)}
	if strings.Contains(v.audioLine(80), "cam") {
		t.Fatal("expired speaker retained")
	}
	p.play(&session.AudioPacket{Sender: 11, Context: session.Whisper, Opus: []byte{1}})
	if !strings.Contains(v.audioLine(80), "WHISPER bob") || v.room != 1 {
		t.Fatal(v.audioLine(80))
	}
	m.interrupt(session.ErrDisconnected)
	if len(p.active()) != 0 || strings.Contains(m.render(), "WHISPER") {
		t.Fatal("speaker survived disconnect")
	}
}
