package inbox

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

type voiceChatRequest struct{ room uint32 }

func (v *voice) joined() bool {
	self, ok := v.state.Users[v.state.Self]
	_, visible := v.state.Rooms[v.room]
	return v.engine != nil && ok && visible && self.Room == v.room && v.room != session.TextOnly && (!v.state.Lobby || v.room != 0) && (v.pending == nil || !v.pending.join && !v.pending.leave)
}

func (m *model) requestVoiceChat() tea.Cmd {
	v := &m.voice
	if !m.chat.Initial.VoiceChats || !v.joined() {
		v.message = "No stored chat for this session"
		return nil
	}
	if m.file != nil || m.action != nil || m.find.open || m.waiting != nil {
		v.message = "Finish the current action first"
		return nil
	}
	if v.lookup != nil {
		return nil
	}
	req := &voiceChatRequest{v.room}
	v.lookup = req
	v.message = "Opening room chat…"
	return tea.Batch(m.write(func(c *session.Chat, ctx context.Context) error { return c.VoiceChat(ctx, req.room) }), deadline(req))
}

func (m *model) openVoiceChat(e session.Event) tea.Cmd {
	v := &m.voice
	if !v.panel || v.lookup == nil || v.lookup.room != e.Voice || v.room != e.Voice || !v.joined() {
		return nil
	}
	v.lookup = nil
	if existing := m.rooms[e.Channel]; e.Channel <= 0 || existing != nil && existing != v.stored || v.stored != nil && v.stored.id != e.Channel {
		v.message = "Invalid room chat mapping"
		return nil
	}
	v.stored = m.add(e.Channel, "Voice · "+v.state.Rooms[v.room], false)
	v.stored.mirror = v.room
	v.panel = false
	v.message = ""
	return m.open(v.stored, browse)
}

// hidden voice channels are absent from ordinary text channel snapshots.
func (m *model) dropVoiceChat() {
	v := &m.voice
	if v.lookup != nil {
		v.lookup = nil
		v.message = "Room chat unavailable"
	}
	r := v.stored
	if r == nil {
		return
	}
	v.stored = nil
	delete(m.rooms, r.id)
	for _, hit := range m.find.results {
		if hit.Channel == r.id {
			m.find = messageFinder{}
			break
		}
	}
	if m.active == r {
		m.closeFile()
		m.active = nil
		m.action = nil
		m.mode = list
		m.index = 0
		m.command, m.query = "", ""
		m.notice = "Room chat closed"
	}
}

func (m *model) closeVoice() {
	m.dropVoiceChat()
	m.voice.close()
}
