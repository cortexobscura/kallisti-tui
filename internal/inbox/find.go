package inbox

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

type messageFinder struct {
	attempt       *searchTimeout
	open, pending bool
	query, status string
	results       []session.Message
	index, offset int
	jump          int64
	changes       []session.Event
}

func (m *model) startFind() {
	m.command = ""
	m.waiting = nil
	m.find = messageFinder{open: true}
}

func (m *model) findKey(key, text string) tea.Cmd {
	f := &m.find
	switch key {
	case "ctrl+y":
		if len(f.results) > 0 {
			m.toggleSpoilers(f.results[f.index].ID)
			f.offset = 0
		}
	case "esc", "ctrl+f":
		m.find = messageFinder{}
	case "enter":
		if f.pending || f.jump != 0 {
			return nil
		}
		if len(f.results) > 0 {
			return m.findJump(true)
		}
		query := f.query
		if strings.TrimSpace(query) == "" {
			f.status = "Enter search terms"
			return nil
		}
		f.pending = true
		f.status = "Searching…"
		f.attempt = &searchTimeout{query: query}
		return tea.Batch(m.write(func(c *session.Chat, ctx context.Context) error { return c.Search(ctx, query) }), deadline(f.attempt))
	case "up", "down", "ctrl+n", "ctrl+p":
		if len(f.results) == 0 {
			return nil
		}
		step := 1
		if key == "up" || key == "ctrl+p" {
			step = -1
		}
		f.index = max(0, min(f.index+step, len(f.results)-1))
		f.offset, f.jump, f.status = 0, 0, ""
	case "pgup", "pgdown":
		if len(f.results) == 0 {
			return nil
		}
		_, step := f.layout(m.contentHeight(m.height))
		if key == "pgup" {
			f.offset = max(0, f.offset-step)
		} else {
			lines := m.messageLines(f.results[f.index], max(1, m.width-2))
			f.offset = min(f.offset+step, max(0, len(lines)-step))
		}
	default:
		q := f.query
		switch key {
		case "ctrl+u":
			q = ""
		case "backspace":
			q = q[:left(q)]
		default:
			q += oneLine(text)
		}
		if utf8.RuneCountInString(q) > 200 {
			f.status = "200 character limit · input skipped"
			return nil
		}
		if q != f.query {
			*f = messageFinder{open: true, query: q}
		}
	}
	return nil
}

// never splice a lone hit into the timeline: that would skip the intervening
// history on the next page request. load at most one page per explicit enter.
func (m *model) findJump(fetch bool) tea.Cmd {
	f := &m.find
	hit := f.results[f.index]
	r := m.rooms[hit.Channel]
	f.jump = 0
	if r == nil {
		f.status = "Preview only · conversation unavailable"
		return nil
	}
	for i, msg := range r.messages {
		if msg.ID == hit.ID && r.loaded {
			r.selected, r.offset = i, 0
			m.find = messageFinder{}
			return m.open(r, browse)
		}
	}
	var before int64
	if r.loaded {
		if !r.more || len(r.messages) == 0 || hit.ID >= r.messages[0].ID {
			f.status = "Message no longer available"
			return nil
		}
		before = r.messages[0].ID
	}
	if !fetch {
		f.status = "Older match · Enter loads another page"
		return nil
	}
	f.jump = hit.ID
	f.status = "Loading history…"
	if r.loading {
		return nil
	}
	return m.loadHistory(r, before)
}

func (m *model) findEvent(e session.Event) tea.Cmd {
	f := &m.find
	if !f.open {
		return nil
	}
	switch e.Type {
	case "search-results":
		if !f.pending || e.Text != f.query {
			return nil
		}
		for _, t := range e.Threads {
			if m.rooms[t.ID] == nil {
				m.addThread(t)
			}
		}
		f.pending = false
		f.results = nil
		for _, hit := range e.Messages {
			if m.rooms[hit.Channel] != nil {
				f.results = append(f.results, hit)
				if len(f.results) == 25 {
					break
				}
			}
		}
		f.status = ""
		for _, change := range f.changes {
			f.apply(change)
		}
		f.changes = nil
		if len(f.results) == 0 {
			f.status = "No matches"
		}
	case "history":
		if f.jump != 0 && f.results[f.index].Channel == e.Channel {
			return m.findJump(false)
		}
	case "message-edited", "reactions", "message-deleted", "messages-deleted":
		if f.pending {
			// a server snapshot can race a broadcast. retain only a bounded set
			// of deltas and request a fresh search on overflow.
			if len(f.changes) >= 64 {
				f.pending = false
				f.changes = nil
				f.status = "Search changed · Enter retries"
			} else {
				f.changes = append(f.changes, e)
			}
			return nil
		}
		f.apply(e)
	}
	return nil
}

func (f *messageFinder) apply(e session.Event) {
	if len(f.results) == 0 {
		return
	}
	selected := f.results[f.index].ID
	f.results = slices.DeleteFunc(f.results, func(hit session.Message) bool {
		return (e.Type == "message-deleted" || e.Type == "messages-deleted") && hit.Channel == e.Channel && (hit.ID == e.ID || slices.Contains(e.IDs, hit.ID))
	})
	f.index = max(0, min(f.index, len(f.results)-1))
	for i := range f.results {
		hit := &f.results[i]
		if hit.ID == selected {
			f.index = i
		}
		if e.Type == "message-edited" && hit.Channel == e.Message.Channel {
			if hit.ID == e.Message.ID {
				*hit = e.Message
			}
			if hit.Reply != nil && hit.Reply.ID == e.Message.ID {
				hit.Reply.Text = e.Message.Text
			}
		} else if hit.Channel == e.Channel {
			if e.Type == "reactions" {
				if hit.ID == e.ID {
					hit.Reactions = e.Reactions
				}
			} else if hit.Reply != nil && (hit.Reply.ID == e.ID || slices.Contains(e.IDs, hit.Reply.ID)) {
				hit.Reply = nil
			}
		}
	}
	if len(f.results) == 0 || f.results[f.index].ID != selected {
		f.jump, f.offset, f.status = 0, 0, "Match deleted"
	}
}

func (f *messageFinder) layout(h int) (int, int) {
	body := max(2, h-4)
	rows := min(len(f.results), body/2)
	return rows, body - rows
}

func (m *model) findView(w, h int) string {
	f := &m.find
	q := ansi.TruncateLeft(f.query, max(0, ansi.StringWidth(f.query)-w+12), "…")
	lines := []string{m.paint(fit("Messages  "+q+"▏", w), accent), fit(m.voice.status(), w)}
	if m.voice.engine != nil {
		lines = append(lines, fit(m.voice.audioLine(w), w))
	}
	status, hint := f.status, "Enter search · Esc cancel"
	if len(f.results) > 0 {
		rows, preview := f.layout(m.contentHeight(h))
		start := max(0, min(f.index-rows/2, len(f.results)-rows))
		for i := start; i < start+rows; i++ {
			hit := f.results[i]
			label := fmt.Sprintf("Chat %d", hit.Channel)
			if r := m.rooms[hit.Channel]; r != nil {
				label = oneLine(r.name)
			}
			snippet := oneLine(concealedPreview(hit.Text))
			if m.blocked(hit.Author) {
				snippet = hiddenMessage
			}
			label = authorTag(hit) + label + " · " + time.UnixMilli(hit.At).Local().Format("02 Jan 06") + " · " + oneLine(hit.Author) + "  " + snippet
			line := "  " + label
			if i == f.index {
				line = m.paint(fit("› "+label, w), highlight)
			}
			lines = append(lines, fit(line, w))
		}
		body := m.messageLines(f.results[f.index], w-2)
		offset := min(f.offset, max(0, len(body)-preview))
		for _, line := range body[offset:min(offset+preview, len(body))] {
			lines = append(lines, fit("│ "+line, w))
		}
		if status == "" {
			status = fmt.Sprintf("%d/%d matches · PgUp/PgDn preview", f.index+1, len(f.results))
		}
		hint = "↑↓ select · Enter open · Ctrl+Y spoilers · Ctrl+U clear · Esc back"
	} else if status == "" {
		status = "Search across accessible chats and DMs"
	}
	for len(lines) < h-2 {
		lines = append(lines, fit("", w))
	}
	lines = append(lines, fit(status, w), m.paint(fit(hint, w), accent))
	return strings.Join(lines, "\n")
}
