package inbox

import (
	"strings"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

const hiddenMessage = "[blocked]"

func (m *model) blocked(name string) bool { return m.blocks[strings.ToLower(name)] }

func (m *model) toggleBlock(msg session.Message) {
	name := strings.ToLower(msg.Author)
	if name == "" || strings.EqualFold(name, m.me) {
		m.notice = "Select another author"
		return
	}
	hide := !m.blocks[name]
	if m.saveBlock != nil {
		list, err := m.saveBlock(name, hide)
		if err != nil {
			m.notice = "Cannot save local block list"
			return
		}
		m.blocks = list
	} else if hide {
		m.blocks[name] = true
	} else {
		delete(m.blocks, name)
	}
	m.notice = "Unblocked locally"
	if hide {
		m.notice = "Blocked locally · b to unblock"
	}
	for _, r := range m.rooms {
		m.recount(r)
	}
}

func (m *model) quoteBlocked(r *room, q *session.Quote) bool {
	source := r.original(q.ID)
	return m.blocked(q.Author) || source != nil && m.blocked(source.Author)
}
