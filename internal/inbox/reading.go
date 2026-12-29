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
// frame showed the end of it. callers pass only keys that show active reading.
func (m *model) markSeen() tea.Cmd {
	r := m.active
	if m.seen == 0 || len(r.messages) == 0 || r.messages[len(r.messages)-1].ID != m.seen {
		return nil
	}
	return m.markRead(r, m.seen)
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
