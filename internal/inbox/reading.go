package inbox

import (
	"context"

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
type span struct {
	id         int64
	start, end int
}

// recordShown extends the unread messages that were on screen without a gap.
// sending jumps to the end by itself and can leave one. only a frame that
// closes the gap, or the user moving to the newest message, gets past it.
func (m *model) recordShown(spans []span, top, bottom int) {
	r := m.active
	if !r.loaded || len(r.messages) == 0 {
		return
	}
	newest := r.messages[len(r.messages)-1].ID
	if s := spans[len(spans)-1]; s.id == newest && s.end <= bottom {
		m.seen = newest
		if m.moved {
			r.shown = newest
		}
	}
	var first, last int64
	for _, s := range spans {
		// the selected message can be longer than the screen. its start was drawn before paging.
		if first == 0 && s.end > top && (s.start >= top || s.id == r.current().ID) {
			first = s.id
		}
		if s.end <= bottom {
			last = s.id
		}
	}
	next := first
	for _, msg := range r.messages {
		if msg.ID > max(r.read, r.shown) && !m.owns(msg) {
			next = msg.ID
			break
		}
	}
	if first != 0 && first <= next && last >= next {
		r.shown = max(r.shown, last)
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
