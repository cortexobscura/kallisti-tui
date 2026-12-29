package inbox

import (
	"cmp"
	"context"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// a sent mark that the server has not confirmed yet. a write error replaces the
// connection and its rooms. a refusal names no room, so it runs into the deadline.
type readTimeout struct{ channel, id int64 }

// markRead moves the mark forward. the local one waits for the server echo.
func (m *model) markRead(r *room, id int64) tea.Cmd {
	if id <= r.read || r.readAttempt != nil && id <= r.readAttempt.id {
		return nil
	}
	r.readAttempt = &readTimeout{r.id, id}
	return tea.Batch(m.write(func(c *session.Chat, ctx context.Context) error { return c.MarkRead(ctx, r.id, id) }), deadline(r.readAttempt))
}

// markSeen marks the open conversation through its newest message if the last
// frame showed the end of it and no unread message was jumped over by itself.
// callers pass only keys that show active reading.
func (m *model) markSeen() tea.Cmd {
	r := m.active
	if m.seen == 0 || len(r.messages) == 0 || r.messages[len(r.messages)-1].ID != m.seen || r.shown < m.seen {
		return nil
	}
	return m.markRead(r, m.seen)
}

// span is the place of a message among the timeline rows.
type span struct{ start, end int }

// partial counts the rows of a message that were on screen, from its first one
// without a gap. another width or length wraps the message anew and voids it.
type partial struct {
	id                 int64
	width, total, rows int
}

// recordShown extends the unread messages that were on screen without a gap.
// jumps to the end by themselves can leave one. only frames that close the
// gap, or the user moving to the newest message, get past it. base is the
// index of the first span.
func (m *model) recordShown(spans []span, base, width, top, bottom int) {
	r := m.active
	if !r.loaded || len(r.messages) == 0 {
		return
	}
	if base+len(spans) == len(r.messages) && spans[len(spans)-1].end <= bottom {
		m.seen = r.messages[len(r.messages)-1].ID
		if m.moved {
			r.shown = m.seen
		}
	}
	next, _ := slices.BinarySearchFunc(r.messages, max(r.read, r.shown)+1, func(msg session.Message, id int64) int { return cmp.Compare(msg.ID, id) })
	for i := next; i < len(r.messages); i++ {
		msg := r.messages[i]
		if m.owns(msg) {
			r.shown = msg.ID
			continue
		}
		if i < base || i >= base+len(spans) {
			return
		}
		s := spans[i-base]
		now := partial{id: msg.ID, width: width, total: s.end - s.start}
		if p := r.partial; p.id == now.id && p.width == now.width && p.total == now.total {
			now.rows = p.rows
		}
		if s.start >= bottom || top-s.start > now.rows {
			return
		}
		now.rows = max(now.rows, min(bottom, s.end)-s.start)
		r.partial = now
		if now.rows < now.total {
			return
		}
		r.shown = msg.ID
	}
}

// typing tells editing keys from those that send, leave or do nothing.
func typing(key, text string) bool {
	switch key {
	case "enter", "esc":
		return false
	case "left", "right", "home", "end", "backspace", "ctrl+u", "ctrl+j", "alt+enter":
		return true
	}
	return text != ""
}
