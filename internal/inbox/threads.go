package inbox

import (
	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func (m *model) setFollows(ids []int64) {
	m.follows = make(map[int64]bool, len(ids))
	for _, id := range ids {
		m.follows[id] = true
	}
}

// the server keeps the thread even if its starting message is deleted.
func (m *model) addThread(t session.Thread) *room {
	parent := m.rooms[t.Channel]
	if parent == nil || parent == m.voice.stored || parent.direct || parent.thread != nil || t.ID == 0 || t.Start <= 0 {
		return nil
	}
	if old := m.rooms[t.ID]; old != nil && (old.thread == nil || old.thread.Channel != t.Channel || old.thread.Start != t.Start) {
		return nil
	}
	known := m.rooms[t.ID] != nil
	name := "↳ " + concealed(t.Name) + " · " + parent.name
	if t.Archived {
		name += " (archived)"
	}
	r := m.add(t.ID, name, false)
	r.thread = &t
	if !known {
		r.read = m.chat.Initial.Reads[t.ID]
	}
	r.setSlowMode(parent.slowMode)
	m.starts[t.Start] = r
	return r
}

// a message that reopens an archived thread arrives before the thread itself.
// hold it for followed threads so that the first message counts as unread.
func (m *model) holdEarly(e session.Event) {
	id := e.Message.Channel
	if !m.follows[id] || len(m.early[id]) >= 64 {
		return
	}
	if m.early == nil {
		m.early = make(map[int64][]session.Event)
	}
	m.early[id] = append(m.early[id], e)
}

func (m *model) replayEarly(r *room) {
	if r == nil {
		return
	}
	held := m.early[r.id]
	delete(m.early, r.id)
	for _, e := range held {
		m.receive(e)
	}
}

func (m *model) removeThread(parent, id int64) tea.Cmd {
	r := m.rooms[id]
	if r == nil || r.thread == nil || r.thread.Channel != parent {
		return nil
	}
	delete(m.rooms, id)
	delete(m.starts, r.thread.Start)
	delete(m.follows, id)
	if m.find.open {
		m.find = messageFinder{}
	}
	if m.active != r {
		return nil
	}
	m.closeFile()
	m.action = nil
	m.active = m.rooms[parent]
	if m.mode == list || m.mode == search {
		return nil
	}
	cmd := m.open(m.active, browse)
	m.notice = "Thread deleted"
	return cmd
}
