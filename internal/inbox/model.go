package inbox

import (
	"cmp"
	"context"
	"crypto/rand"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

type room struct {
	slowMode              int64
	retryAt               time.Time
	sendNotice            string
	mirror                uint32
	historyAttempt        *historyTimeout
	sendAttempt           *sendTimeout
	files                 []session.Upload
	thread                *session.Thread
	reactionChanges       map[int64][]session.Reaction
	id                    int64
	name                  string
	direct                bool
	read, latest          int64
	line                  int64 // the unread line stays after this message while the chat is open.
	readAttempt           *readTimeout
	shown                 int64   // unread messages were on screen without a gap through this one.
	partial               partial // the message after it, as far as it was on screen.
	missed                []int64 // messages that arrived while no history was loaded or requested.
	mentions              int
	messages              []session.Message
	selected, offset      int
	loaded, loading, more bool
	draft                 string
	cursor, scroll        int
	reply                 int64
	pending               string
	sentAt                time.Time
	uncertain             bool
	peerID                uint32
	changes               map[int64]*session.Message
}

type entry struct {
	room *room
	peer session.Peer
}

func (e entry) label() string {
	if e.room != nil {
		return e.room.name
	}
	return "@" + e.peer.Name
}

type mode int

const (
	list mode = iota
	browse
	compose
	search
)

type model struct {
	blocks               map[string]bool
	saveBlock            func(string, bool) (map[string]bool, error)
	revealed             int64
	seen                 int64 // the newest message, if the last frame showed its end.
	moved                bool  // the last key may bring the newest message into view.
	roles                session.Roles
	restrictions         []session.Restriction
	file                 *filePrompt
	media                *mediaFolder
	starts               map[int64]*room
	follows              map[int64]bool
	early                map[int64][]session.Event
	find                 messageFinder
	action               *messageAction
	command              string
	reader               *reader
	voice                voice
	ctx                  context.Context
	chat                 *session.Chat
	server, me           string
	mention              *regexp.Regexp
	rooms                map[int64]*room
	members              map[uint32]session.Peer
	active               *room
	waiting              *uint32
	mode                 mode
	names                nameList
	query, notice        string
	index, width, height int
	help, plain          bool
	failed               error
	recovery             recovery
	reopen               func(context.Context) (*session.Chat, error)
	detach               func() bool
}

func newModel(ctx context.Context, c *session.Chat, server, me string) *model {
	m := &model{blocks: map[string]bool{}, ctx: ctx, media: &mediaFolder{}, chat: c, server: server, me: me, rooms: map[int64]*room{}, members: map[uint32]session.Peer{}, width: 80, height: 24}
	m.voice.outputPath = &playback{}
	m.voice.state = c.Voice()
	m.mention = regexp.MustCompile(`(?i)(?:^|[\s\p{Z}({\[,:])@` + regexp.QuoteMeta(me) + `(?:$|[^\p{L}\p{N}_@.-]|[@.](?:$|[^\p{L}\p{N}]))`)
	e := c.Initial
	m.voice.recording = e.Recording
	m.roles, m.restrictions = e.Roles, e.ReadOnly
	for _, ch := range c.Channels {
		m.setChannel(ch)
	}
	for _, dm := range e.Directs {
		m.add(dm.Channel, "@"+dm.Peer.Name, true).peerID = dm.Peer.ID
	}
	m.starts = make(map[int64]*room)
	m.setFollows(e.Follows)
	for _, t := range e.Threads {
		m.addThread(t)
	}
	for _, p := range e.Members {
		m.members[p.ID] = p
	}
	for id, r := range m.rooms {
		r.read = e.Reads[id]
	}
	for _, s := range e.Summary {
		if r := m.rooms[s.Channel]; r != nil {
			r.latest = s.Latest
			r.mentions = s.Mentions
		}
	}
	return m
}

func (r *room) unread() bool { return r.mentions > 0 || r.latest > r.read }

func (m *model) add(id int64, name string, direct bool) *room {
	r := m.rooms[id]
	if r == nil {
		r = &room{id: id, direct: direct}
		m.rooms[id] = r
	}
	r.name = name
	return r
}

func (r *room) priority() int {
	switch {
	case r.mentions > 0 || (r.direct && r.latest > r.read):
		return 0
	case r.latest > r.read:
		return 1
	case r.direct:
		return 2
	default:
		return 3
	}
}

func (m *model) entries() []entry {
	var items []entry
	known := map[string]bool{}
	match := func(name string) bool { return strings.Contains(strings.ToLower(name), strings.ToLower(m.query)) }
	for _, r := range m.rooms {
		if r.thread != nil && m.mode != search && !m.follows[r.id] && !r.hasDraft() && r.reply == 0 {
			continue
		}
		known[r.name] = true
		if match(r.name) {
			items = append(items, entry{room: r})
		}
	}
	if m.mode == search {
		for _, p := range m.members {
			if !known["@"+p.Name] && !strings.EqualFold(p.Name, m.me) && match("@"+p.Name) {
				items = append(items, entry{peer: p})
			}
		}
	}
	slices.SortFunc(items, func(a, b entry) int {
		rank := func(e entry) int {
			if e.room == nil {
				return 4
			}
			return e.room.priority()
		}
		if diff := rank(a) - rank(b); diff != 0 {
			return diff
		}
		if diff := strings.Compare(a.label(), b.label()); diff != 0 {
			return diff
		}
		if a.room != nil && b.room != nil {
			return cmp.Compare(a.room.id, b.room.id)
		}
		return 0
	})
	return items
}

func (r *room) current() session.Message {
	if len(r.messages) == 0 {
		return session.Message{}
	}
	return r.messages[r.selected]
}

func (r *room) merge(batch []session.Message) {
	anchor := r.current().ID
	byID := make(map[int64]session.Message, len(r.messages)+len(batch))
	for _, msg := range batch {
		byID[msg.ID] = msg
	}
	for _, msg := range r.messages {
		byID[msg.ID] = msg
	}
	r.messages = r.messages[:0]
	for _, msg := range byID {
		r.messages = append(r.messages, msg)
	}
	slices.SortFunc(r.messages, func(a, b session.Message) int { return cmp.Compare(a.ID, b.ID) })
	for i, msg := range r.messages {
		if msg.ID == anchor {
			r.selected = i
		}
		r.latest = max(r.latest, msg.ID)
	}
}

func (m *model) pinged(r *room, msg session.Message) bool {
	return !m.blocked(msg.Author) && !m.owns(msg) && (r.direct || msg.MentionAll == "everyone" || msg.MentionAll == "here" || m.mention.MatchString(msg.Text) || m.answersMe(r, msg))
}

func (r *room) completeUnread() bool {
	return r.loaded && (!r.more || (len(r.messages) > 0 && r.read >= r.messages[0].ID))
}
func (m *model) recount(r *room) {
	if r.completeUnread() {
		r.mentions = 0
		for _, msg := range r.messages {
			if msg.ID > r.read && m.pinged(r, msg) {
				r.mentions++
			}
		}
	}
}

func (m *model) receive(e session.Event) tea.Cmd {
	m.actionEvent(e)
	if cmd := m.fileEvent(e); cmd != nil {
		return cmd
	}
	r := m.rooms[e.Channel]
	switch e.Type {
	case "voice-chat":
		return m.openVoiceChat(e)
	case "private":
		m.dropVoiceChat()
	case "recording":
		m.voice.recording = e.Recording
	case "channels":
		return m.updateChannels(e)
	case "roles":
		m.roles = e.Roles
	case "read-only":
		m.restrictions = e.ReadOnly
	case "follows":
		m.setFollows(e.Follows)
	case "thread":
		thread := m.addThread(e.Thread)
		m.replayEarly(thread)
		if a := m.action; thread != nil && a != nil && a.key == "t" && a.target.ID == e.Thread.Start && a.target.Channel == e.Thread.Channel {
			m.action = nil
			if a.pending {
				return m.open(thread, compose)
			}
			m.notice = "Thread started · t to open"
		}
	case "thread-deleted":
		return m.removeThread(e.Channel, e.ID)
	case "reactions":
		if r != nil {
			r.setReactions(e.ID, e.Reactions)
		}
	case "dm":
		r = m.add(e.Channel, "@"+e.Peer.Name, true)
		r.peerID = e.Peer.ID
		if m.waiting != nil && *m.waiting == e.Peer.ID {
			m.waiting = nil
			return m.open(r, compose)
		}
	case "member":
		if e.Gone {
			delete(m.members, e.Peer.ID)
		} else {
			m.members[e.Peer.ID] = e.Peer
		}
	case "history":
		if r == nil {
			return nil
		}
		first := !r.loaded
		r.mergeHistory(e.Messages)
		for _, msg := range e.Messages {
			if t := msg.Thread; t != nil && t.Channel == r.id && t.Start == msg.ID && m.starts[msg.ID] == nil {
				m.addThread(*t)
			}
		}
		r.loading = false
		r.loaded = true
		r.more = e.More
		if first {
			r.line = r.read
			// the newest message may have been deleted before the history was loaded.
			newest := r.read
			if len(r.messages) > 0 {
				newest = r.messages[len(r.messages)-1].ID
			}
			// a page from an expired request can predate messages that still exist.
			late := int64(0)
			for _, id := range r.missed {
				late = max(late, id)
			}
			r.missed = nil
			if max(newest, late) < r.latest {
				r.latest = max(newest, late)
				if late <= newest {
					m.recount(r)
				}
			}
			r.offset = 0
			r.selected = max(0, len(r.messages)-1)
			for i, msg := range r.messages {
				if msg.ID > r.read {
					r.selected = i
					break
				}
			}
			if late > newest {
				return m.loadHistory(r, 0)
			}
		}
	case "read":
		m.rememberRead(e)
		if r != nil && r.readAttempt != nil && e.ReadID >= r.readAttempt.id {
			r.readAttempt = nil
		}
		if r == nil || (!e.Back && e.ReadID < r.read) {
			return nil
		}
		r.read = e.ReadID
		if e.Back {
			r.line = min(r.line, r.read)
			r.shown = min(r.shown, r.read)
			r.partial = partial{}
		}
		if r.read >= r.latest {
			r.mentions = 0
		} else {
			m.recount(r)
		}
	case "message":
		msg := e.Message
		r = m.rooms[msg.Channel]
		if r == nil {
			m.holdEarly(e)
			return nil
		}
		if msg.ID > r.latest {
			if m.pinged(r, msg) && msg.ID > r.read {
				r.mentions++
			}
			if m.owns(msg) && r.latest <= r.read {
				// an own message never starts the unread part. sending one here ends it.
				if r.line >= r.latest || e.Nonce != "" && e.Nonce == r.pending {
					r.line = msg.ID
				}
				r.read = msg.ID
			}
			r.latest = msg.ID
		}
		if r.loaded || r.loading {
			if len(r.messages) == 0 || msg.ID > r.messages[len(r.messages)-1].ID {
				r.messages = append(r.messages, msg)
			} else {
				r.merge([]session.Message{msg})
			}
		} else {
			r.missed = append(r.missed, msg.ID)
		}
		if e.Nonce != "" && e.Nonce == r.pending {
			r.uncertain = false
			r.pending = ""
			r.files = nil
			r.draft = ""
			r.cursor = 0
			r.reply = 0
			if r == m.active {
				m.names = nameList{}
				m.notice = "Sent"
				r.selected = max(len(r.messages)-1, 0)
				r.offset = 0
			}
		}
	case "message-edited":
		if m.revealed == e.Message.ID {
			m.revealed = 0
		}
		if r = m.rooms[e.Message.Channel]; r != nil {
			if r.partial.id == e.Message.ID {
				r.partial = partial{}
			}
			if r.loading {
				delete(r.reactionChanges, e.Message.ID)
				r.remember(e.Message.ID, &e.Message)
			}
			for i, msg := range r.messages {
				if msg.ID == e.Message.ID {
					r.messages[i] = e.Message
				}
				if msg.Reply != nil && msg.Reply.ID == e.Message.ID {
					r.messages[i].Reply.Text = e.Message.Text
				}
			}
			m.recount(r)
		}
	case "message-deleted", "messages-deleted":
		if r == nil {
			return nil
		}
		ids := map[int64]bool{e.ID: true}
		for _, id := range e.IDs {
			ids[id] = true
		}
		if r.loading {
			for id := range ids {
				if id != 0 {
					r.remember(id, nil)
				}
			}
		}
		r.missed = slices.DeleteFunc(r.missed, func(id int64) bool { return ids[id] })
		anchor := r.current().ID
		r.messages = slices.DeleteFunc(r.messages, func(msg session.Message) bool { return ids[msg.ID] })
		r.selected = min(r.selected, max(0, len(r.messages)-1))
		for i, msg := range r.messages {
			if msg.ID == anchor {
				r.selected = i
			}
			if msg.Reply != nil && ids[msg.Reply.ID] {
				r.messages[i].Reply = nil
			}
		}
		if ids[r.latest] && r.loaded {
			r.latest = r.read
			if len(r.messages) > 0 {
				r.latest = r.messages[len(r.messages)-1].ID
			}
		}
		m.recount(r)
		if ids[r.reply] && r.reply != 0 && r.pending == "" {
			r.reply = 0
			m.notice = "Reply target deleted"
			if m.active == r {
				m.mode = browse
			}
		}
	case "error":
		if e.Refusal.AccessDenied && (e.Channel == 0 || r != nil && r == m.voice.stored) || e.Refusal.Request == "voice-chat" {
			m.dropVoiceChat()
		}
		return m.refused(e)
	case "ready":
		return m.interrupt(session.ErrRefresh)
	}
	return nil
}

type tick struct{}

func timer() tea.Cmd           { return tea.Tick(10*time.Second, func(time.Time) tea.Msg { return tick{} }) }
func (m *model) Init() tea.Cmd { return tea.Batch(m.read(), timer()) }
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case mediaResult:
		if m.file != nil && m.file.viewer == v.viewer {
			m.file.cancel = nil
			m.file.viewer = &mediaViewer{picture: v.picture, text: v.text, status: v.status}
			if v.opened != nil {
				return m, openerExit(m.ctx, m.file.viewer, v.opened)
			}
		}
	case fileMatches:
		return m, m.fileFound(v)
	case fileResult:
		m.finishFile(v)
	case slowTick:
		if r := m.rooms[v.channel]; r != nil && r.retryAt.Equal(v.until) {
			return m, v.next()
		}
	case *voiceChatRequest:
		if m.voice.lookup == v {
			m.voice.lookup = nil
			m.voice.message = "Room chat timed out · c retries"
		}
	case *readTimeout:
		if r := m.rooms[v.channel]; r != nil && r.readAttempt == v {
			r.readAttempt = nil
		}
	case *historyTimeout:
		m.historyExpired(v)
	case *sendTimeout:
		if r := m.rooms[v.channel]; r != nil && r.sendAttempt == v && r.pending == v.nonce {
			r.uncertain = true
			if m.active == r && m.mode == compose {
				m.mode = browse
			}
		}
	case dmTimeout:
		if v.peer == m.waiting {
			m.waiting = nil
			m.notice = "DM request timed out · try again"
		}
	case *searchTimeout:
		if f := &m.find; f.pending && f.attempt == v && f.query == v.query {
			f.pending = false
			f.changes = nil
			f.status = "Search timed out · Enter retries"
		}
	case tokenTimeout:
		if m.file == v.prompt && v.prompt.waiting {
			m.closeFile()
			m.notice = "Upload token timed out · try again"
		}
	case actionTimeout:
		if m.action == v.action && v.action.pending {
			m.action = nil
			m.notice = "No confirmation · check the message before retrying"
		}
	case speakerTick:
		if v.engine != nil && v.engine == m.voice.engine {
			if reason := v.engine.DeviceLoss(); reason != "" {
				m.closeVoice()
				m.voice.deviceLoss = reason
				m.voice.message = "Check devices · Enter to rejoin muted"
				return m, m.write(func(c *session.Chat, ctx context.Context) error { return c.SetVoice(ctx, true, true) })
			}
			return m, speakerTimer(v.engine)
		}
	case voiceTimeout:
		if v.request == m.voice.pending {
			m.closeVoice()
			m.voice.message = "Voice timeout · audio off"
			return m, m.write(func(c *session.Chat, ctx context.Context) error { return c.SetVoice(ctx, true, true) })
		}
	case micStopped:
		if m.voice.mic == v.mic {
			m.voice.message = "Capture interrupted · muted"
			return m, m.requestVoice(&voiceRequest{muted: true})
		}
	case connected:
		return m, m.restore(v)
	case failure:
		if v.source != m.chat {
			return m, nil
		}
		return m, m.interrupt(v.err)
	case tick:
		if m.chat == nil {
			return m, timer()
		}
		return m, tea.Batch(timer(), m.write((*session.Chat).Ping))
	case incoming:
		if v.source != m.chat {
			return m, nil
		}
		if v.event.VoiceChanged || v.event.VoiceDenied {
			cmd := m.syncVoice(m.chat.Voice(), v.event.VoiceDenied)
			m.reader.applied <- struct{}{}
			return m, tea.Batch(cmd, m.read())
		}
		// keep enter pointed at the highlighted conversation when badges reorder.
		var focus entry
		if m.mode == list || m.mode == search {
			items := m.entries()
			if m.index < len(items) {
				focus = items[m.index]
			}
		}
		cmd := m.receive(v.event)
		cmd = tea.Batch(cmd, m.findEvent(v.event))
		if focus != (entry{}) && (m.mode == list || m.mode == search) {
			items := m.entries()
			m.index = max(0, min(m.index, len(items)-1))
			if i := slices.Index(items, focus); i >= 0 {
				m.index = i
			}
		}
		if m.chat == nil {
			return m, cmd
		}
		return m, tea.Batch(cmd, m.read())
	case tea.WindowSizeMsg:
		m.width = v.Width
		m.height = v.Height
	case tea.PasteMsg:
		return m, m.key("", v.Content)
	case tea.KeyPressMsg:
		return m, m.key(v.String(), v.Text)
	}
	return m, nil
}

func (m *model) open(r *room, focus mode) tea.Cmd {
	m.closeFile()
	m.revealed = 0
	m.command = ""
	// a jump inside the open conversation keeps its unread line.
	if m.active != r || m.mode == list || m.mode == search {
		r.line = r.read
	}
	m.active = r
	m.mode = focus
	m.names = nameList{}
	if r.pending != "" {
		m.mode = browse
	}
	m.query = ""
	m.notice = ""
	m.index = 0
	if r.loaded || r.loading {
		return nil
	}
	return m.loadHistory(r, 0)
}

func (m *model) send(r *room) tea.Cmd {
	if !r.loaded {
		m.notice = "Wait for history before sending"
		return nil
	}
	if !r.hasTarget() {
		m.notice = "Load the reply target or Ctrl+R to detach"
		return nil
	}
	if (strings.TrimSpace(r.draft) == "" && len(r.files) == 0) || r.pending != "" {
		return nil
	}
	return m.transmit(r)
}

func (m *model) transmit(r *room) tea.Cmd {
	if m.readOnly(r) {
		m.notice = "Read-only channel · draft kept"
		return nil
	}
	if time.Now().Before(r.retryAt) {
		return nil
	}
	r.sendNotice = ""
	if r.pending == "" {
		r.pending = rand.Text()
		r.sentAt = time.Now()
	}
	nonce, text, reply, files := r.pending, r.draft, r.reply, slices.Clone(r.files)
	r.uncertain = false
	m.notice = ""
	r.sendAttempt = &sendTimeout{r.id, nonce}
	return tea.Batch(m.write(func(c *session.Chat, ctx context.Context) error {
		return c.SendFiles(ctx, r.id, reply, text, nonce, files)
	}), deadline(r.sendAttempt))
}
