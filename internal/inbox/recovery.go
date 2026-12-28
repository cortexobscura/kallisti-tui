package inbox

import (
	"context"
	"errors"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// each command captures the socket it belongs to before leaving the update loop.
type incoming struct {
	source *session.Chat
	event  session.Event
}

type failure struct {
	source *session.Chat
	err    error
}

type connected struct {
	chat   *session.Chat
	err    error
	detach func() bool
}

func (m *model) write(f func(*session.Chat, context.Context) error) tea.Cmd {
	c, parent := m.chat, m.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		defer cancel()
		if err := f(c, ctx); err != nil {
			return failure{c, err}
		}
		return nil
	}
}

const maxAttempts = 5

type recovery struct {
	attempt int
	paused  bool
	active  int64
	drafts  map[int64]draft
}

type draft struct {
	files       []session.Upload
	direct      bool
	peer        uint32
	text, nonce string
	cursor      int
	reply       int64
	sentAt      time.Time
}

func (m *model) interrupt(reason error) tea.Cmd {
	if m.reader != nil {
		m.reader.stop()
		m.reader = nil
	}
	m.closeVoice()
	m.voice = voice{}
	old := m.chat
	if m.detach != nil {
		m.detach()
		m.detach = nil
	}
	m.closeFile()
	m.chat = nil
	m.recovery = recovery{drafts: map[int64]draft{}}
	if m.active != nil && (m.mode == browse || m.mode == compose) {
		m.recovery.active = m.active.id
	}
	for id, r := range m.rooms {
		if r.hasDraft() || r.reply != 0 {
			m.recovery.drafts[id] = draft{files: r.files, direct: r.direct, peer: r.peerID, text: r.draft, nonce: r.pending, cursor: r.cursor, reply: r.reply, sentAt: r.sentAt}
		}
	}
	m.starts = nil
	m.follows = nil
	m.early = nil
	m.rooms = nil
	m.members = nil
	m.active = nil
	m.waiting = nil
	m.mode = list
	m.query = ""
	m.index = 0
	m.action = nil
	m.find = messageFinder{}
	m.command = ""
	m.help = false
	m.notice = ""
	if old != nil {
		_ = old.Close()
	}
	if !errors.Is(reason, session.ErrDisconnected) && !errors.Is(reason, session.ErrRefresh) {
		m.failed = reason
		m.recovery = recovery{}
		return tea.Quit
	}
	return m.reconnect()
}

func (m *model) reconnect() tea.Cmd {
	m.recovery.paused = false
	m.recovery.attempt++
	delay := time.Second << (m.recovery.attempt - 1)
	ctx, open := m.ctx, m.reopen
	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
		c, err := open(ctx)
		result := connected{chat: c, err: err}
		if c != nil {
			// quitting before the update loop accepts the socket must also close it.
			result.detach = context.AfterFunc(ctx, func() { _ = c.Close() })
		}
		return result
	}
}

func (m *model) restore(v connected) tea.Cmd {
	if v.err != nil {
		if !errors.Is(v.err, session.ErrDisconnected) && !errors.Is(v.err, session.ErrRefresh) {
			m.failed = v.err
			m.recovery = recovery{}
			return tea.Quit
		}
		if m.recovery.attempt >= maxAttempts {
			m.recovery.paused = true
			return nil
		}
		return m.reconnect()
	}
	next := newModel(m.ctx, v.chat, m.server, m.me)
	m.roles, m.restrictions = next.roles, next.restrictions
	m.voice = next.voice
	m.chat = v.chat
	m.detach = v.detach
	m.starts, m.follows = next.starts, next.follows
	m.rooms = next.rooms
	m.members = next.members
	for id, d := range m.recovery.drafts {
		r := m.rooms[id]
		if r == nil || r.direct != d.direct || r.peerID != d.peer {
			continue
		}
		r.files = d.files
		r.draft = d.text
		r.cursor = d.cursor
		r.reply = d.reply
		r.pending = d.nonce
		r.sentAt = d.sentAt
		r.uncertain = d.nonce != ""
	}
	active := m.rooms[m.recovery.active]
	m.recovery = recovery{}
	if active != nil {
		return tea.Batch(m.read(), m.open(active, browse))
	}
	m.notice = "Connected · inbox refreshed"
	return m.read()
}

func (r *room) retryable() bool {
	// upstream retains nonce mappings for one day while the message exists.
	return r.loaded && r.uncertain && r.pending != "" && time.Since(r.sentAt) < 23*time.Hour && r.hasTarget()
}

func (r *room) hasTarget() bool {
	return r.reply == 0 || slices.ContainsFunc(r.messages, func(msg session.Message) bool { return msg.ID == r.reply })
}

// retain only changes that can race the outstanding history response.
// a nil value is a deletion, which takes priority over any older snapshot.
func (r *room) remember(id int64, msg *session.Message) {
	if r.changes == nil {
		r.changes = make(map[int64]*session.Message)
	}
	if prior, exists := r.changes[id]; !exists || prior != nil {
		r.changes[id] = msg
	}
}

func (r *room) mergeHistory(batch []session.Message) {
	filtered := batch[:0]
	for _, msg := range batch {
		if newer, ok := r.changes[msg.ID]; ok {
			if newer == nil {
				continue
			}
			msg = *newer
		}
		if msg.Reply != nil {
			if newer, ok := r.changes[msg.Reply.ID]; ok {
				if newer == nil {
					msg.Reply = nil
				} else {
					msg.Reply.Text = newer.Text
				}
			}
		}
		if rs, ok := r.reactionChanges[msg.ID]; ok {
			msg.Reactions = rs
		}
		filtered = append(filtered, msg)
	}
	r.reactionChanges = nil
	r.changes = nil
	r.merge(filtered)
}
