package inbox

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
	"github.com/rivo/uniseg"
)

func clean(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"))
}

func left(s string) int {
	g := uniseg.NewGraphemes(s)
	pos := 0
	for g.Next() {
		pos, _ = g.Positions()
	}
	return pos
}

func (m *model) key(key, text string) tea.Cmd {
	if key == "ctrl+c" {
		return tea.Quit
	}
	keepReveal := key == "pgup" || key == "pgdown" ||
		(m.find.open && key == "ctrl+y") ||
		(!m.find.open && m.mode == browse && (key == "v" || key == "e"))
	if !keepReveal {
		m.revealed = 0
	}
	if m.command != "" || key == "/" {
		if handled, cmd := m.slash(key); handled {
			return cmd
		}
	}
	if m.chat == nil {
		if key == "q" {
			return tea.Quit
		}
		if key == "R" && m.recovery.paused {
			m.recovery.attempt = 0
			return m.reconnect()
		}
		return nil
	}
	if key == "ctrl+g" && m.voice.pending != nil && !m.voice.pending.muted {
		m.voice.cancelUnmute = true
		return nil
	}
	if key == "ctrl+g" && m.voice.mic != nil {
		return m.requestVoice(&voiceRequest{muted: true})
	}
	if m.voice.panel {
		return m.voiceKey(key)
	}
	if key == "ctrl+v" {
		m.voice.panel = true
		m.help = false
		return nil
	}
	if m.file != nil {
		return m.fileKey(key, text)
	}
	if m.action != nil {
		return m.actionKey(key, text)
	}
	if m.find.open {
		return m.findKey(key, text)
	}
	if key == "ctrl+f" {
		m.help = false
		m.startFind()
		return nil
	}
	if m.help {
		if key != "" {
			m.help = false
		}
		return nil
	}
	if key == "ctrl+k" {
		m.mode = search
		m.index = 0
		m.query = ""
		m.waiting = nil
		return nil
	}
	if m.mode == compose {
		if m.nameKey(key) {
			return nil
		}
		if !typing(key, text) {
			return m.edit(key, text)
		}
		mark := m.markSeen()
		cmd := m.edit(key, text)
		m.followNames()
		return tea.Batch(cmd, mark)
	}
	if key == "esc" {
		m.query = ""
		m.index = 0
		m.waiting = nil
		if m.mode == browse && m.active.thread != nil {
			return m.open(m.rooms[m.active.thread.Channel], browse)
		}
		if m.mode == search && m.active != nil {
			m.mode = browse
		} else {
			m.mode = list
		}
		return nil
	}
	if m.mode == search || m.mode == list {
		return m.choose(key, text)
	}
	r := m.active
	m.notice = ""
	if m.blocked(r.current().Author) {
		switch key {
		case "o", "s", "v", "g", "t", "e", "x", "+", "r":
			m.notice = "Blocked locally · b to unblock"
			return nil
		}
	}
	var mark tea.Cmd
	switch key {
	case "j", "down", "k", "up", "pgdown", "pgup", "home", "end":
		mark = m.markSeen()
		m.moved = m.seen == 0 || key == "end"
	}
	switch key {
	case "b":
		m.toggleBlock(r.current())
		r.offset = 0
	case "?":
		m.help = true
	case "q":
		return tea.Quit
	case "v":
		m.toggleSpoilers(r.current().ID)
		r.offset = 0
	case "o", "s":
		m.startFile(false)
		if key == "o" && m.file != nil {
			m.file.viewer = &mediaViewer{}
		}
	case "g":
		q := r.current().Reply
		if q == nil || q.ID <= 0 || q.Author == "" {
			m.notice = "No quoted message available"
			return nil
		}
		for i, msg := range r.messages {
			if msg.ID == q.ID {
				r.selected, r.offset = i, 0
				return nil
			}
		}
		if r.more && q.ID < r.messages[0].ID {
			m.notice = "Loading earlier history · g again to jump"
			return m.older(r)
		}
		m.notice = "Quoted message unavailable"
	case "t":
		if r.direct || r.thread != nil || r == m.voice.stored {
			m.notice = "Start threads in a text channel"
			return nil
		}
		if thread := m.starts[r.current().ID]; thread != nil {
			return m.open(thread, compose)
		}
		m.startAction(key)
	case "e", "x", "+":
		m.startAction(key)
	case "R":
		if r.retryable() {
			return m.transmit(r)
		}
	case "D":
		if r.uncertain {
			r.files = nil
			r.draft = ""
			r.reply = 0
			r.pending = ""
			r.uncertain = false
			r.cursor = 0
			m.notice = "Local draft discarded"
		}
	case "j", "down":
		m.moved = m.moved || r.selected == len(r.messages)-2
		r.selected = min(r.selected+1, max(0, len(r.messages)-1))
		r.offset = 0
	case "k", "up":
		r.offset = 0
		if r.selected > 0 {
			r.selected--
		} else {
			return tea.Batch(m.older(r), mark)
		}
	case "pgdown":
		r.offset += max(1, m.contentHeight(m.height)-8)
	case "pgup":
		r.offset = max(0, r.offset-max(1, m.contentHeight(m.height)-8))
	case "home":
		r.selected = 0
		r.offset = 0
	case "end":
		r.selected = max(0, len(r.messages)-1)
		r.offset = 0
	case "i", "r", "enter":
		if !r.loaded || r.pending != "" {
			return nil
		}
		if key == "r" {
			if r.current().ID == 0 {
				return nil
			}
			r.reply = r.current().ID
		}
		m.mode = compose
		m.names = nameList{}
	case "m":
		return m.markRead(r, r.current().ID)
	}
	return mark
}

func (m *model) choose(key, text string) tea.Cmd {
	items := m.entries()
	switch key {
	case "up", "ctrl+p":
		m.index--
	case "down", "ctrl+n":
		m.index++
	case "enter":
		if len(items) == 0 {
			return nil
		}
		e := items[min(m.index, len(items)-1)]
		if e.room != nil {
			m.waiting = nil
			return m.open(e.room, compose)
		}
		id := e.peer.ID
		m.waiting = &id
		m.notice = "Opening DM…"
		return tea.Batch(m.write(func(c *session.Chat, ctx context.Context) error { return c.Direct(ctx, id) }), deadline(dmTimeout{&id}))
	default:
		if m.mode == search {
			if key == "backspace" {
				m.query = m.query[:left(m.query)]
			} else if len(m.query)+len(text) <= 256 {
				m.query += oneLine(text)
			}
			m.index = 0
		} else {
			switch key {
			case "q":
				return tea.Quit
			case "?":
				m.help = true
			case "j":
				m.index++
			case "k":
				m.index--
			case "/":
				m.mode = search
				m.index = 0
			}
		}
	}
	m.index = max(0, min(m.index, len(items)-1))
	return nil
}

func (m *model) edit(key, text string) tea.Cmd {
	r := m.active
	if r.pending != "" {
		if key == "esc" {
			m.mode = browse
		}
		return nil
	}
	m.notice = ""
	r.sendNotice = ""
	switch key {
	case "esc":
		m.mode = browse
	case "enter":
		return m.send(r)
	case "ctrl+a":
		m.startFile(true)
		if m.file != nil {
			return m.file.suggest(m.ctx)
		}
	case "ctrl+x":
		if n := len(r.files); n > 0 {
			m.notice = "Detached from draft · " + oneLine(r.files[n-1].Name)
			r.files = r.files[:n-1]
		} else {
			m.notice = "No files attached to this draft"
		}
	case "ctrl+r":
		r.reply = 0
	case "ctrl+u":
		r.draft = ""
		r.cursor = 0
		r.reply = 0
	default:
		var ok bool
		r.draft, r.cursor, ok = editText(r.draft, r.cursor, key, text)
		if !ok {
			m.notice = "2000 character limit · input skipped"
		}
	}
	return nil
}

func editText(value string, cursor int, key, text string) (string, int, bool) {
	prefix, tail := value[:cursor], value[cursor:]
	switch key {
	case "ctrl+u":
		return "", 0, true
	case "left":
		cursor = left(prefix)
	case "right":
		g := uniseg.NewGraphemes(tail)
		if g.Next() {
			cursor += len(g.Str())
		}
	case "home":
		cursor = 0
	case "end":
		cursor = len(value)
	case "backspace":
		cursor = left(prefix)
		value = prefix[:cursor] + tail
	default:
		if key == "ctrl+j" || key == "alt+enter" {
			text = "\n"
		}
		text = clean(text)
		if utf8.RuneCountInString(text)+utf8.RuneCountInString(value) > 2000 {
			return value, cursor, false
		}
		value = prefix + text + tail
		cursor += len(text)
	}
	return value, cursor, true
}

func (m *model) older(r *room) tea.Cmd {
	if !r.more || r.loading || len(r.messages) == 0 {
		return nil
	}
	before := r.messages[0].ID
	return m.loadHistory(r, before)
}
