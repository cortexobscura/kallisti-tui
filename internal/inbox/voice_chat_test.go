package inbox

import (
	"strings"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func joinedChat(t *testing.T) *model {
	t.Helper()
	m, sound := voiceFixture(t)
	key(m, "esc")
	key(m, "enter")
	history(m)
	m.key("", "draft")
	key(m, "ctrl+v")
	m.joinVoice(sound, 1)
	ack(m, 1, true, false)
	if key(m, "c") != nil || m.voice.lookup != nil {
		t.Fatal("requested unsupported chat")
	}
	m.chat.Initial.VoiceChats = true
	if key(m, "c") == nil || m.voice.lookup == nil {
		t.Fatal("no lookup")
	}
	return m
}

func TestStoredVoiceChat(t *testing.T) {
	m := joinedChat(t)
	previous := m.active
	m.receive(session.Event{Type: "voice-chat", Voice: 2, Channel: 80})
	if m.active != previous || !m.voice.panel {
		t.Fatal("followed another room")
	}
	if m.receive(session.Event{Type: "voice-chat", Voice: 1, Channel: 77}) == nil || !m.active.loading || m.active.id != 77 || m.voice.panel || previous.draft != "draft" {
		t.Fatal(m.render())
	}
	m.receive(session.Event{Type: "history", Channel: 77, Messages: []session.Message{{ID: 78, Channel: 77, Author: "bob", Text: "link"}}})
	key(m, "r")
	if m.mode != compose || m.active.reply != 78 || !strings.Contains(m.render(), "link") {
		t.Fatal(m.render())
	}
	key(m, "ctrl+v")
	key(m, "l")
	if m.rooms[77] != nil || m.active != nil || previous.draft != "draft" {
		t.Fatal("leave retained room or lost draft")
	}
}

func TestVoiceChatInvalidation(t *testing.T) {
	for _, cause := range []string{"move", "removed", "denied", "private", "leave", "timeout", "cancel", "collision"} {
		t.Run(cause, func(t *testing.T) {
			m := joinedChat(t)
			mapping := session.Event{Type: "voice-chat", Voice: 1, Channel: 77}
			switch cause {
			case "move":
				ack(m, 2, true, false)
			case "leave":
				key(m, "l")
			case "timeout":
				m.Update(m.voice.lookup)
			case "cancel":
				key(m, "esc")
			case "collision":
				m.receive(session.Event{Type: "voice-chat", Voice: 1, Channel: 1})
			case "removed", "denied", "private":
				m.receive(mapping)
				switch cause {
				case "removed":
					delete(m.voice.state.Rooms, 1)
					m.syncVoice(m.voice.state, false)
				case "private":
					m.receive(session.Event{Type: "private"})
				default:
					m.receive(session.Event{Type: "error", Channel: 77, Refusal: session.Refusal{AccessDenied: true}})
				}
			}
			m.receive(mapping)
			if m.rooms[77] != nil || m.voice.lookup != nil || m.voice.stored != nil || m.rooms[1].draft != "draft" || m.rooms[1].name != "#work" {
				t.Fatal(m.render())
			}
		})
	}
}

func TestVoiceChatDoesNotJoin(t *testing.T) {
	m, s := voiceFixture(t)
	m.chat.Initial.VoiceChats = true
	if key(m, "c") != nil || m.voice.pending != nil || m.voice.confirming || m.voice.engine != nil {
		t.Fatal("started voice")
	}
	m.joinVoice(s, 1)
	if key(m, "c") != nil || m.voice.lookup != nil {
		t.Fatal("used unconfirmed room")
	}
}
