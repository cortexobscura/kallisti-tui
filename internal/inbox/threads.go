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
	name := "↳ " + concealed(t.Name) + " · " + parent.name
	if t.Archived {
		name += " (archived)"
	}
	r := m.add(t.ID, name, false)
	r.thread = &t
	r.setSlowMode(parent.slowMode)
	m.starts[t.Start] = r
	return r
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
