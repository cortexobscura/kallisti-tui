package inbox

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

type messageAction struct {
	requestID, status string
	key               string
	target            session.Message
	value             string
	cursor            int
	choices           []string
	index             int
	pending           bool
	emoji             string
	add               bool
}

type actionTimeout struct{ action *messageAction }

func (r *room) setReactions(id int64, rs []session.Reaction) {
	for i := range r.messages {
		if r.messages[i].ID == id {
			r.messages[i].Reactions = rs
			return
		}
	}
	if r.loading {
		if r.reactionChanges == nil {
			r.reactionChanges = make(map[int64][]session.Reaction)
		}
		r.reactionChanges[id] = rs
	}
}

func (m *model) owns(msg session.Message) bool {
	if !msg.Verified || msg.Bot {
		return false
	}
	if msg.AuthorID != nil {
		id := m.chat.AccountID()
		return id != nil && *id == *msg.AuthorID
	}
	return strings.EqualFold(msg.Author, m.me)
}

var emojiSelectors = strings.NewReplacer("\ufe0e", "", "\ufe0f", "")

func emojiKey(value string) string {
	return emojiSelectors.Replace(value)
}

func (m *model) reacted(rs []session.Reaction, emoji string) bool {
	for _, r := range rs {
		if emojiKey(r.Emoji) != emojiKey(emoji) {
			continue
		}
		if id := m.chat.AccountID(); id != nil && len(r.IDs) > 0 {
			return slices.Contains(r.IDs, *id)
		}
		return slices.ContainsFunc(r.Users, func(name string) bool { return strings.EqualFold(name, m.me) })
	}
	return false
}

func (m *model) startAction(key string) {
	r := m.active
	msg := r.current()
	if !r.loaded || msg.ID == 0 || r.pending != "" {
		return
	}
	if key != "+" && key != "t" && !m.owns(msg) {
		m.notice = "Select one of your own messages"
		return
	}
	a := &messageAction{key: key, target: msg}
	switch key {
	case "e":
		if msg.Poll != nil || msg.Sticker != nil {
			m.notice = "Polls and stickers cannot be edited"
			return
		}
		a.value = clean(msg.Text)
		a.cursor = len(a.value)
	case "+":
		for _, rx := range msg.Reactions {
			a.choices = append(a.choices, rx.Emoji)
		}
		for _, emoji := range []string{"👍", "❤️", "😂", "🎉", "👀", "👎"} {
			if !slices.Contains(a.choices, emoji) {
				a.choices = append(a.choices, emoji)
			}
		}
	}
	m.action = a
	m.notice = ""
}

func (a *messageAction) reaction() string {
	if a.value != "" {
		return strings.TrimSpace(a.value)
	}
	return a.choices[a.index]
}

func (m *model) actionKey(key, text string) tea.Cmd {
	a := m.action
	if key == "esc" {
		m.action = nil
		m.notice = ""
		return nil
	}
	if a.pending {
		return nil
	}
	msg := m.active.current()
	if msg.Channel != a.target.Channel || msg.ID != a.target.ID {
		m.action = nil
		m.notice = "Selection changed · choose again"
		return nil
	}
	m.notice = ""
	if key == "enter" && (a.key == "t" || a.key == "e") && m.readOnly(m.active) {
		m.notice = "Read-only channel"
		return nil
	}
	var write func(*session.Chat, context.Context) error
	switch a.key {
	case "x":
		if key == "n" {
			m.action = nil
			return nil
		}
		if key != "y" {
			return nil
		}
		write = func(c *session.Chat, ctx context.Context) error { return c.Delete(ctx, msg.ID) }
	case "t":
		if key != "enter" {
			value, cursor, ok := editText(a.value, a.cursor, key, oneLine(text))
			if !ok || strings.Contains(value, "\n") || len([]rune(value)) > 100 {
				m.notice = "One line · 100 characters maximum"
				return nil
			}
			a.value, a.cursor = value, cursor
			return nil
		}
		name := strings.TrimSpace(a.value)
		if name == "" {
			m.notice = "Enter a thread name"
			return nil
		}
		write = func(c *session.Chat, ctx context.Context) error { return c.CreateThread(ctx, msg.ID, name) }
	case "e":
		if key != "enter" {
			var ok bool
			a.value, a.cursor, ok = editText(a.value, a.cursor, key, text)
			if !ok {
				m.notice = "2000 character limit · input skipped"
			}
			return nil
		}
		value := a.value
		if strings.TrimSpace(value) == "" {
			m.notice = "Enter text or Esc to cancel"
			return nil
		}
		if value == msg.Text {
			m.action = nil
			return nil
		}
		requestID := rand.Text()
		a.requestID = requestID
		write = func(c *session.Chat, ctx context.Context) error { return c.Edit(ctx, msg.ID, value, requestID) }
	case "+":
		switch key {
		case "left", "up", "right", "down":
			step := 1
			if key == "left" || key == "up" {
				step = -1
			}
			a.index = (a.index + step + len(a.choices)) % len(a.choices)
			a.value = ""
			return nil
		case "backspace":
			a.value = a.value[:left(a.value)]
			return nil
		case "ctrl+u":
			a.value = ""
			return nil
		case "enter":
		default:
			if len(a.value)+len(text) <= 256 {
				a.value += oneLine(text)
			}
			return nil
		}
		emoji := a.reaction()
		if emoji == "" {
			return nil
		}
		add := !m.reacted(msg.Reactions, emoji)
		a.emoji, a.add = emoji, add
		write = func(c *session.Chat, ctx context.Context) error { return c.React(ctx, msg.ID, emoji, add) }
	}
	// use a new identity for each attempt so a previous timeout cannot cancel a retry.
	attempt := *a
	attempt.pending = true
	attempt.status = ""
	m.action = &attempt
	return tea.Batch(m.write(write), tea.Tick(8*time.Second, func(time.Time) tea.Msg { return actionTimeout{&attempt} }))
}

func (m *model) actionEvent(e session.Event) {
	a := m.action
	if a == nil {
		return
	}
	target := a.target
	switch e.Type {
	case "error":
		if a.pending && e.Nonce == "" && a.requestID != "" && e.Refusal.RequestID == a.requestID && e.Refusal.EditMessage == target.ID {
			a.pending = false
		}
	case "message-deleted", "messages-deleted":
		if e.Channel == target.Channel && (e.ID == target.ID || slices.Contains(e.IDs, target.ID)) {
			m.action = nil
			m.notice = "Message deleted"
		}
	case "message-edited":
		if e.Message.Channel == target.Channel && e.Message.ID == target.ID && a.key != "+" && (e.Message.Edited != target.Edited || e.Message.Text != target.Text) {
			m.action = nil
			m.notice = "Message changed · review latest version"
			if a.key == "e" && a.pending && e.Message.Text == strings.TrimSpace(a.value) {
				m.notice = "Edited"
			}
		}
	case "reactions":
		if a.key == "+" && a.pending && e.Channel == target.Channel && e.ID == target.ID && m.reacted(e.Reactions, a.emoji) == a.add {
			m.action = nil
			m.notice = "Reaction updated"
		}
	}
}

func (m *model) actionFooter(w int) (string, string) {
	a := m.action
	if a.pending {
		if a.status != "" {
			return a.status, "Esc dismiss"
		}
		return "Waiting for server…", "Esc dismiss"
	}
	var line, hint string
	switch a.key {
	case "x":
		label := "Delete message"
		if n := len(a.target.Uploads); n > 0 {
			label += fmt.Sprintf(" and %d file(s)", n)
		}
		line = label + "? " + oneLine(a.target.Text)
		hint = "y delete permanently · n/Esc cancel"
	case "t":
		before := a.value[:a.cursor]
		line = "Thread › " + ansi.TruncateLeft(before, max(0, ansi.StringWidth(before)-w+12), "…") + "▏" + a.value[a.cursor:]
		hint = "Enter create thread · Esc cancel"
	case "e":
		before := strings.ReplaceAll(a.value[:a.cursor], "\n", "↵ ")
		after := strings.ReplaceAll(a.value[a.cursor:], "\n", "↵ ")
		line = "Edit › " + ansi.TruncateLeft(before, max(0, ansi.StringWidth(before)-w+11), "…") + "▏" + after
		hint = "Enter save · Ctrl+U clear · Ctrl+J newline · Esc cancel"
	case "+":
		verb := "Add"
		if m.reacted(m.active.current().Reactions, a.reaction()) {
			verb = "Remove"
		}
		line = verb + " " + oneLine(a.reaction())
		if a.value == "" {
			line += fmt.Sprintf("  %d/%d", a.index+1, len(a.choices))
			for _, r := range m.active.current().Reactions {
				if r.Emoji == a.reaction() {
					line += " · " + oneLine(strings.Join(r.Users, ", "))
					break
				}
			}
		}
		hint = "←/→ choose or type emoji · Enter toggle · Esc cancel"
	}
	if m.notice != "" {
		hint = m.notice
	}
	return line, hint
}
