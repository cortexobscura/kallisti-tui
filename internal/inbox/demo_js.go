package inbox

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// the demo drives the inbox synchronously. native commands are never executed.
type Demo struct {
	m       *model
	id      int64
	unmuted bool
	photo   []byte
}

func NewDemo() *Demo {
	c := &session.Chat{Channels: []session.Channel{{ID: 1, Name: "general"}, {ID: 2, Name: "music"}, {ID: 3, Name: "photography"}, {ID: 4, Name: "trail-notes"}}, Initial: session.Event{
		Reads:   map[int64]int64{1: 4},
		Summary: []session.Summary{{Channel: 1, Latest: 5, Mentions: 1}, {Channel: 2, Latest: 6}, {Channel: 3, Latest: 7}, {Channel: 4, Latest: 8}},
	}}
	m := newModel(context.Background(), c, "demo.local", "you")
	m.voice.state = session.VoiceState{Self: 1, Rooms: map[uint32]string{1: "Campfire", 2: "Lookout"}, Users: map[uint32]session.VoiceUser{2: {Room: 1, Name: "mina"}, 3: {Room: 1, Name: "sol", Muted: true}, 4: {Room: 2, Name: "kai"}}}
	var photo bytes.Buffer
	if err := png.Encode(&photo, ridge()); err != nil {
		panic(err)
	}
	now := time.Now().UnixMilli()
	for _, msg := range []session.Message{
		{Channel: 1, ID: 1, Author: "mina", Text: "Clear skies tonight. Who’s hiking?"},
		{Channel: 1, ID: 2, Author: "kai", Text: "North trail? The ridge has a great view."},
		{Channel: 1, ID: 3, Author: "sol", Text: "I’ll bring the telescope and tea."},
		{Channel: 1, ID: 4, Author: "kai", Text: "Meet by the footbridge at eight."},
		{Channel: 1, ID: 5, Author: "mina", Text: "@you coming along? Here's the view from last time.", Uploads: []session.Upload{{Name: "ridge.png", Size: int64(photo.Len()), Type: "image/png", Description: "Sunset at North Ridge"}}},
		{Channel: 2, ID: 6, Author: "sol", Text: "What should we put on the drive home playlist?"},
		{Channel: 3, ID: 7, Author: "kai", Text: "The moon sets early. Perfect for long exposures."},
		{Channel: 4, ID: 8, Author: "mina", Text: "Stick to the blue markers after the bridge."},
	} {
		msg.Verified = true
		msg.At = now - (9-msg.ID)*60000
		m.receive(session.Event{Type: "history", Channel: msg.Channel, Messages: []session.Message{msg}})
	}
	m.open(m.rooms[1], compose)
	m.active.selected = 4
	return &Demo{m: m, id: 8, photo: photo.Bytes()}
}

func (d *Demo) scenario(action string) {
	if action == "reset" {
		*d = *NewDemo()
		return
	}
	m := d.m
	m.closeFile()
	m.voice.panel = false
	m.voice.confirming = false
	m.query, m.notice, m.index = "", "", 0
	switch action {
	case "chat":
		m.open(m.rooms[1], compose)
	case "explore":
		m.mode = list
	case "search":
		m.mode = search
	case "voice":
		m.voice.panel = true
	case "media":
		m.open(m.rooms[1], browse)
		m.active.selected = 4
		m.key("o", "")
		d.input("\r")
	}
}

var demoKeys = map[string]string{
	"\r": "enter", "\x7f": "backspace", "\x1b": "esc", "\x1b[A": "up", "\x1b[B": "down", "\x1b[C": "right", "\x1b[D": "left",
	"\x0b": "ctrl+k", "\x16": "ctrl+v", "\x12": "ctrl+r", "\x15": "ctrl+u", "\n": "ctrl+j",
}

func (d *Demo) input(data string) {
	m := d.m
	key := demoKeys[data]
	if key == "" {
		if !m.voice.panel && m.file == nil && (m.mode == compose || m.mode == search) {
			m.Update(tea.PasteMsg{Content: data})
			return
		}
		if len(data) != 1 {
			return
		}
		key = data
	}
	switch {
	case m.voice.panel:
		d.voiceKey(key)
	case m.file != nil:
		if key == "esc" || key == "enter" {
			m.fileKey(key, "")
			if p := m.file; p != nil && p.cancel != nil {
				p.cancel()
				img, err := decodePicture(d.photo)
				if err != nil {
					m.Update(mediaResult{viewer: p.viewer, status: err.Error()})
					return
				}
				m.Update(mediaResult{viewer: p.viewer, picture: img})
			}
		}
	case key == "ctrl+v":
		d.scenario("voice")
	case key == "ctrl+k" || key == "/":
		d.scenario("search")
	case m.mode == compose || m.mode == search || len(key) > 1 || strings.Contains("ijkrog", key):
		if key == "enter" && m.mode == compose && len(m.openNames()) == 0 && len(m.active.messages) >= 100 {
			m.notice = "End of demo history · reset to send more"
			return
		}
		m.key(key, "")
		if m.mode == compose && m.active.pending != "" {
			d.send(m.active)
		}
	}
}

func (d *Demo) send(r *room) {
	d.id++
	msg := session.Message{Channel: r.id, ID: d.id, Verified: true, Author: "you", Text: r.draft, At: time.Now().UnixMilli()}
	for _, q := range r.messages {
		if q.ID == r.reply {
			msg.Reply = &session.Quote{ID: q.ID, Author: q.Author, Text: q.Text}
			break
		}
	}
	d.m.receive(session.Event{Type: "message", Nonce: r.pending, Message: msg})
	d.id++
	d.m.receive(session.Event{Type: "message", Message: session.Message{Channel: r.id, ID: d.id, Verified: true, Author: "mina", Text: "Got it! See you under the stars.", At: msg.At}})
	r.selected = len(r.messages) - 1
}

func (d *Demo) voiceKey(key string) {
	v := &d.m.voice
	switch {
	case v.confirming && key == "y":
		v.confirming = false
		v.room = v.target
		d.unmuted = false
	case key == "esc" || key == "ctrl+v" || (v.confirming && key == "n") || key == "enter" || key == "up" || key == "down" || key == "j" || key == "k" || key == "+" || key == "-":
		d.m.voiceKey(key)
	case !v.confirming && key == "m" && v.room != 0:
		d.unmuted = !d.unmuted
	case !v.confirming && key == "l":
		v.room = 0
		d.unmuted = false
	}
}

func (d *Demo) Frame(data string, cols, rows int, action string) string {
	if action != "" {
		d.scenario(action)
	} else if len(data) > 0 && len(data) <= 8192 {
		d.input(data)
	}
	m := d.m
	// no server confirms read marks here.
	if r := m.active; r != nil && r.readAttempt != nil {
		m.receive(session.Event{Type: "read", Channel: r.id, ReadID: r.readAttempt.id})
	}
	m.Update(tea.WindowSizeMsg{Width: min(max(cols, 16), 240), Height: min(max(rows, 7), 100)})
	lines := strings.Split(m.View().Content, "\n")
	status := "Voice · simulated"
	v := &m.voice
	if v.room != 0 {
		state := "Joined muted"
		if d.unmuted {
			state = "Unmuted"
		}
		status += " · " + state + " · " + v.state.Rooms[v.room]
	}
	if v.panel {
		lines[0] = m.paint(fit(" "+status, m.width), accent)
		lines[1] = fit(" No microphone or audio access", m.width)
		lines[2] = fit("", m.width)
		if m.height >= 8 {
			lines[3] = fit("", m.width)
		}
		if !v.confirming {
			lines[len(lines)-2] = fit("Enter join · m mute/unmute · l leave", m.width)
		}
		return strings.Join(lines, "\n")
	}
	lines[1] = m.paint(fit(" "+status+" · Ctrl+V", m.width), accent)
	hint := "↑↓ choose   Enter open   / search"
	switch {
	case m.file != nil:
		hint = "Enter open   Esc back"
	case m.mode == search:
		hint = "Enter open   ↑↓ choose   Esc back"
	case m.mode == browse:
		hint = "i write   r reply   o open   ↑↓ move   Esc inbox"
	case m.mode == compose:
		hint = "Enter send   Esc browse   Ctrl+K chats   Ctrl+R unreply"
		if len(m.openNames()) > 0 {
			hint = "↑↓ choose   Enter insert   Esc close list"
		}
		if m.notice != "" {
			hint = m.notice
		}
	}
	lines[len(lines)-1] = m.paint(fit(hint, m.width), accent)
	return strings.Join(lines, "\n")
}

// fixed palette and stepped silhouettes keep the landscape readable at low resolution.
func ridge() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 88, 40))
	sky := []color.RGBA{{15, 20, 60, 255}, {31, 36, 90, 255}, {65, 46, 112, 255}, {117, 61, 133, 255}, {188, 82, 126, 255}, {241, 119, 113, 255}, {255, 171, 107, 255}}
	for y := range 40 {
		for x := range 88 {
			c := sky[min(y/4, len(sky)-1)]
			if y < 12 && (x*17+y*y*3)%47 == 2 {
				c = color.RGBA{220, 255, 252, 255}
			}
			if (x-54)*(x-54)+(y-21)*(y-21) <= 49 {
				c = color.RGBA{255, 224, 144, 255}
			}
			if y >= 26-min(x%30, 30-x%30)/2 {
				c = color.RGBA{114, 62, 121, 255}
			}
			if y >= 33-min((x+3)%46, 46-(x+3)%46)*2/3 {
				c = color.RGBA{41, 40, 86, 255}
			}
			if y >= 37-min((x+18)%50, 50-(x+18)%50)/2 {
				c = color.RGBA{15, 25, 53, 255}
			}
			if y >= 39-min(x, 87-x)/10-(x*7%5) {
				c = color.RGBA{7, 15, 33, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func (d *Demo) Scene() string {
	m := d.m
	switch {
	case m.voice.panel:
		return "voice"
	case m.file != nil:
		return "media"
	case m.mode == list:
		return "explore"
	case m.mode == search:
		return "search"
	case m.mode == browse:
		return "browse"
	default:
		return "chat"
	}
}

func (m *model) loadBlocks() error { return nil }
