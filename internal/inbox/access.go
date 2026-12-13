package inbox

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func (m *model) readOnly(r *room) bool {
	if r == nil {
		return true
	}
	if r.thread != nil {
		r = m.rooms[r.thread.Channel]
	}
	for _, rule := range m.restrictions {
		if r.mirror != 0 && rule.Channel == r.mirror {
			return !m.roles.MayPost(m.chat.AccountID(), rule.Speakers)
		}
	}
	return false
}

func (m *model) updateChannels(e session.Event) tea.Cmd {
	visible := make(map[int64]bool, len(e.Channels))
	for _, ch := range e.Channels {
		if old := m.rooms[ch.ID]; old != nil && (old.direct || old.thread != nil || old == m.voice.stored) {
			return m.interrupt(session.ErrRefresh)
		}
		visible[ch.ID] = true
	}
	for _, ch := range e.Channels {
		m.setChannel(ch)
	}
	// the snapshot includes active threads only. archived threads discovered
	// through history and search still inherit their parent's access.
	for id, r := range m.rooms {
		if r.direct || r == m.voice.stored {
			continue
		}
		parent := id
		if r.thread != nil {
			parent = r.thread.Channel
		}
		if visible[parent] {
			if r.thread != nil {
				m.addThread(*r.thread)
			}
			continue
		}
		delete(m.rooms, id)
		if r.thread != nil {
			delete(m.starts, r.thread.Start)
			delete(m.follows, id)
		}
		if m.active == r {
			m.closeFile()
			m.action = nil
			m.active = nil
			m.mode = list
			m.command, m.query = "", ""
			m.notice = "Conversation no longer available"
			m.index = 0
		}
	}
	for _, thread := range e.Threads {
		m.addThread(thread)
	}
	if m.find.open {
		for _, hit := range m.find.results {
			if m.rooms[hit.Channel] == nil {
				m.find = messageFinder{}
				break
			}
		}
		m.find.changes = slices.DeleteFunc(m.find.changes, func(change session.Event) bool {
			return m.rooms[change.Channel] == nil && m.rooms[change.Message.Channel] == nil
		})
	}
	return nil
}
