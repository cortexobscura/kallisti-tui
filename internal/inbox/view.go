package inbox

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func Run(ctx context.Context, c *session.Chat, server string, account *session.Session) error {
	return runProgram(ctx, c, server, account)
}

func runProgram(ctx context.Context, c *session.Chat, server string, account *session.Session, options ...tea.ProgramOption) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := newModel(ctx, c, server, account.Name)
	snapshot := *account
	m.reopen = snapshot.Open
	defer func() {
		m.closeFile()
		m.media.close()
		m.voice.close()
		if m.chat != nil {
			_ = m.chat.Close()
		}
	}()
	if err := m.loadBlocks(); err != nil {
		return fmt.Errorf("load local blocks: %w", err)
	}
	sweepMedia()
	_, m.plain = os.LookupEnv("NO_COLOR")
	_, err := tea.NewProgram(m, append(options, tea.WithContext(ctx))...).Run()
	if err != nil {
		return err
	}
	return m.failed
}

func oneLine(s string) string { return strings.ReplaceAll(clean(s), "\n", " ") }

// truncate can return a cell too many for clusters such as keycap emoji, so
// measure its result and cut again.
func shorten(s string, width int) string {
	for limit := width; limit > 0; limit-- {
		if short := ansi.Truncate(s, limit, "…"); ansi.StringWidth(short) <= width {
			return short
		}
	}
	return ""
}

// wrap breaks clean text into rows of at most width cells. ansi.Hardwrap counts
// only the first character of clusters such as keycap emoji and returns rows
// too wide, so measure whole clusters as fit does.
func wrap(s string, width int) []string {
	var rows []string
	for _, line := range strings.Split(s, "\n") {
		// a stray emoji selector would widen the margin drawn before the row.
		line = strings.TrimLeft(line, "\ufe0f")
		start, end, used := 0, 0, 0
		for end < len(line) {
			g, n := ansi.FirstGraphemeCluster(line[end:], ansi.GraphemeWidth)
			if used > 0 && used+n > width {
				rows = append(rows, line[start:end])
				start, used = end, 0
			}
			end += len(g)
			used += n
		}
		rows = append(rows, line[start:])
	}
	return rows
}

func fit(s string, width int) string {
	if width < 1 {
		return ""
	}
	s = shorten(s, width)
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}

func (m *model) paint(s, style string) string {
	if m.plain {
		return s
	}
	return "\x1b[" + style + "m" + s + "\x1b[0m"
}

const (
	accent    = "1;36"
	muted     = "90"
	highlight = "1;7"
)

func countUnread(items []entry) int {
	n := 0
	for _, e := range items {
		if e.room != nil && e.room.unread() {
			n++
		}
	}
	return n
}

// blocked authors are unknown until the unread history is loaded.
func (m *model) estimated(r *room) bool {
	return r.mentions > 0 && len(m.blocks) > 0 && !r.completeUnread()
}

// elsewhere counts what a hidden list would mark, except the open conversation.
// it returns a full form and a short one.
func (m *model) elsewhere() []string {
	items := slices.DeleteFunc(m.entries(), func(e entry) bool { return e.room == m.active })
	unread := countUnread(items)
	if unread == 0 {
		return nil
	}
	mentions, guess := 0, ""
	for _, e := range items {
		r := e.room
		if r == nil || !r.unread() {
			continue
		}
		mentions += r.mentions
		// the list shows a direct chat by its name, even with a plain mark.
		if r.direct && r.mentions == 0 && !m.blocked(strings.TrimPrefix(r.name, "@")) {
			mentions++
		}
		if m.estimated(r) {
			guess = "?"
		}
	}
	full, short := fmt.Sprintf("%d unread", unread), fmt.Sprintf("•%d", unread)
	if mentions > 0 {
		mark := fmt.Sprintf("@%d%s", mentions, guess)
		full, short = full+" · "+mark, short+" "+mark
	}
	return []string{full, short}
}

// addCount puts the first count that leaves the name whole after the title. the
// last one may cut a long name, but not what precedes it or its first cells.
func (m *model) addCount(title, prefix, name string, counts []string) string {
	for i, count := range counts {
		keep := prefix + name
		if i == len(counts)-1 {
			keep = prefix + strings.TrimSuffix(shorten(name, 9), "…")
		}
		short := shorten(title, m.width-ansi.StringWidth(count)-3)
		if !strings.HasPrefix(short, keep) {
			continue
		}
		if strings.Contains(count, "@") && !m.plain {
			count = m.paint(count, highlight) + "\x1b[" + accent + "m"
		}
		return short + "  " + count
	}
	return title
}

func (m *model) sidebar(w, h int) []string {
	items := m.entries()
	pos := min(m.index, len(items)-1)
	if m.mode == browse || m.mode == compose {
		for i, e := range items {
			if e.room == m.active {
				pos = i
			}
		}
	}
	lines := make([]string, h)
	start := max(0, min(pos-h/2, len(items)-h))
	for i := range lines {
		idx := i + start
		if idx >= len(items) {
			lines[i] = fit("", w)
			continue
		}
		e := items[idx]
		badge := ""
		if r := e.room; r != nil {
			if r.mentions > 0 {
				badge = fmt.Sprintf(" @%d", r.mentions)
				if m.estimated(r) {
					badge += "?"
				}
			} else if r.latest > r.read {
				badge = " •"
			}
			if r.hasDraft() {
				badge += " ~"
			}
		} else {
			badge = " new DM"
		}
		prefix := "  "
		if pos == idx {
			prefix = "› "
		}
		// keep marks beside the name. the far edge of a wide inbox is easy to miss.
		label := shorten(prefix+oneLine(e.label()), w-ansi.StringWidth(badge))
		line := fit(label+badge, w)
		if pos == idx {
			line = m.paint(line, highlight)
		} else if e.room != nil && e.room.unread() {
			line = m.paint(line, accent)
		}
		lines[i] = line
	}
	if len(items) == 0 && h > 0 {
		lines[0] = fit("  No matches", w)
	}
	// shorter lists could lose the selected row to a hint.
	if h >= 3 {
		if start > 0 && countUnread(items[:start]) > 0 {
			lines[0] = m.paint(fit(fmt.Sprintf("  ↑ %d unread", countUnread(items[:start+1])), w), accent)
		}
		if end := start + h; end < len(items) && countUnread(items[end:]) > 0 {
			lines[h-1] = m.paint(fit(fmt.Sprintf("  ↓ %d unread", countUnread(items[end-1:])), w), accent)
		}
	}
	return lines
}

func (m *model) messageLines(msg session.Message, w int) []string {
	label := authorTag(msg) + time.UnixMilli(msg.At).Local().Format("15:04") + "  " + oneLine(msg.Author)
	if m.blocked(msg.Author) {
		return []string{fit(label, w), fit(hiddenMessage, w)}
	}
	if msg.Edited != 0 {
		label += " (edited)"
	}

	lines := []string{fit(label, w)}
	if q := msg.Reply; q != nil {
		if m.quoteBlocked(m.rooms[msg.Channel], q) {
			lines = append(lines, fit("↳ "+hiddenMessage, w))
		} else if q.Author == "" {
			lines = append(lines, fit("↳ Deleted message", w))
		} else {
			lines = append(lines, fit("↳ "+m.rooms[msg.Channel].quoteLabel(q)+"  "+oneLine(concealedPreview(q.Text)), w))
		}
	}
	shown := m.revealed != 0 && m.revealed == msg.ID
	text := msg.Text
	if !shown && m.find.open {
		text = concealedPreview(text)
	} else if !shown {
		text = concealed(text)
	}
	text = clean(text)
	if text == "" && len(msg.Uploads) == 0 {
		text = "[non-text message]"
	}
	if text != "" {
		lines = append(lines, wrap(text, w)...)
	}
	for _, file := range msg.Uploads {
		if !shown && spoilerFile(file) {
			lines = append(lines, fit("▸ [spoiler file]", w))
			continue
		}
		lines = append(lines, wrap("▸ "+fileLabel(file), w)...)
		if file.Description != "" {
			lines = append(lines, fit("  "+oneLine(file.Description), w))
		}
	}
	if t := msg.Thread; t != nil {
		lines = append(lines, fit(fmt.Sprintf("↳ %s · %d replies · t open", oneLine(concealed(t.Name)), t.Replies), w))
	}
	if len(msg.Reactions) > 0 {
		var counts []string
		for _, r := range msg.Reactions {
			counts = append(counts, fmt.Sprintf("%s %d", oneLine(r.Emoji), len(r.Users)))
		}
		lines = append(lines, wrap(strings.Join(counts, "   "), w)...)
	}
	return lines
}

func (m *model) timeline(w, h int) []string {
	r := m.active
	if len(r.messages) == 0 {
		status := "No messages yet · i to write"
		if r.loading {
			status = "Loading history…"
		}
		return []string{fit("  "+status, w)}
	}
	var lines []string
	var spans []span
	start, end := 0, 0
	// at least two rows per message. skip messages far outside the viewport.
	base := max(0, r.selected-h)
	for i := base; i < min(len(r.messages), r.selected+h); i++ {
		msg := r.messages[i]
		msg.Thread = nil
		if thread := m.starts[msg.ID]; thread != nil {
			msg.Thread = thread.thread
		}
		if msg.ID > r.line && (i == 0 || r.messages[i-1].ID <= r.line) {
			lines = append(lines, m.paint(fit("  ── Unread ", w), accent))
		}
		if i == r.selected {
			start = len(lines)
		}
		from := len(lines)
		for j, s := range m.messageLines(msg, w-3) {
			prefix := "   "
			if i == r.selected {
				prefix = " │ "
				if j == 0 {
					prefix = " › "
				}
			}
			row := prefix + fit(s, w-3)
			if j == 0 {
				if i == r.selected {
					row = m.paint(row, highlight)
				} else {
					row = m.paint(row, accent)
				}
			}
			lines = append(lines, row)
		}
		spans = append(spans, span{from, len(lines)})
		if i == r.selected {
			end = len(lines)
		}
	}
	top := max(0, min(start-h/3, len(lines)-h))
	if end-top > h {
		top = max(start, end-h)
		if end-start > h {
			top = start + min(r.offset, end-start-h)
		}
	}
	m.recordShown(spans, base, w, top, top+h)
	return lines[top:min(len(lines), top+h)]
}

func (m *model) View() tea.View {
	view := tea.NewView(m.render())
	view.AltScreen = true
	return view
}

func (m *model) render() string {
	screen := m.screen()
	if m.command == "" || m.width < 16 || m.height < 7 {
		return screen
	}
	hint := m.command + caret(" ") + "  Esc cancel"
	if m.command == quitCommand {
		hint = "/quit · Enter quit · Esc cancel"
	}
	if !m.help && !m.voice.panel && !m.find.open && m.mode == search && m.command != quitCommand {
		return screen
	}
	return screen[:strings.LastIndexByte(screen, '\n')+1] + m.paint(fit(hint, m.width), accent)
}

func (m *model) contentHeight(h int) int {
	if m.voice.engine != nil {
		return h - 1
	}
	return h
}

func (m *model) screen() string {
	w, h := m.width, m.height
	m.seen = 0
	defer func() { m.moved = false }()
	if w < 16 || h < 7 {
		if m.voice.recorded() {
			return fit(m.voice.status(), w)
		}
		if m.voice.mic != nil {
			return fit("MIC LIVE Ctrl+G", w)
		}
		return fit("Resize terminal", w)
	}
	if m.chat == nil {
		state := fmt.Sprintf("Reconnecting · attempt %d/%d", m.recovery.attempt, maxAttempts)
		if m.recovery.paused {
			state = "Offline · R retry"
		}
		return fit(state, w) + "\n" + fit("q quit", w)
	}
	if m.voice.panel {
		return m.voicePanel(w, h)
	}
	if m.find.open {
		return m.findView(w, h)
	}
	title := "Inbox"
	hint := "↑↓ choose   Enter open   Ctrl+K chats   Ctrl+F messages   ? help   q quit"
	status := m.notice
	var away []string
	prefix, name := " ", ""
	var rows []string
	body := m.contentHeight(h) - 4
	if m.help {
		title = "Keyboard"
		rows = []string{" b           Block / unblock author locally", " Ctrl+A / Ctrl+X  Attach / detach last draft file", " Tab / Enter Insert a name from the @ list", " v           Reveal / hide selected spoilers", " Ctrl+Y      Reveal / hide selected file", " o / s       Open / save attachment", " t           Open / start thread", " Ctrl+F      Search messages", " +           Toggle reaction", " e / x       Edit / delete own message", " Ctrl+V      Voice / devices", " Ctrl+G      Mute live mic", " ↑↓ or j/k   Move", " Ctrl+K      Find chat / start DM", " Esc         Back / keep draft", " i / r / g   Write / reply / go to quote", " Ctrl+R / U  Remove reply / clear draft", " Ctrl+J      New line", " Enter       Open / send", " m           Read through selection", " Home / End  First / latest loaded", " ↑ at top    Load earlier history", " PgUp/Dn     Within long messages", " /quit Enter Quit from any view"}
		hint = "Any key to return"
	} else if m.mode == list || m.mode == search {
		if m.mode == search {
			title, _ = field("Find  ", m.query, len(m.query), 0, w-1)
			hint = "↑↓ choose   Enter open   Esc cancel"
		}
		rows = m.sidebar(w, body)
		if status == "" {
			status = " @ mentions   • unread   ~ draft"
		}
	} else {
		r := m.active
		name = oneLine(r.name)
		title = name
		if n := len(r.messages) - r.selected - 1; n > 0 {
			title += fmt.Sprintf("  ↓%d", n)
		}
		if status == "" {
			status = r.sendFeedback(time.Now())
		}
		hint = "v spoilers  i write  r reply  t thread  + react  e edit  x delete  m read  Ctrl+F find  ? keys"
		if m.mode != compose && status == "" && r.more {
			status = "↑ at top for earlier history"
		}
		if m.mode != compose && r.hasDraft() && status == "" {
			status = "Draft saved · i to resume"
		}
		if r.pending != "" {
			status = "Sending · awaiting confirmation"
			if r.uncertain {
				status = "Unconfirmed: " + oneLine(r.draft)
				hint = "D discard · retry expired"
				if !r.loaded {
					hint = "Refreshing history…"
				} else if !r.hasTarget() {
					hint = "Load reply target · D discard"
				}
				if r.retryable() {
					hint = "R retry same send · D discard"
				}
			}
		}
		if m.mode == compose {
			prefix = " To "
			title = "To " + name
			if r.reply != 0 {
				for _, msg := range r.messages {
					if msg.ID == r.reply {
						if m.blocked(msg.Author) {
							title += "  ↳ " + hiddenMessage
							break
						}
						prefix = " " + authorTag(msg) + "To "
						title = authorTag(msg) + title + "  ↳ " + oneLine(msg.Author) + ": " + oneLine(concealed(msg.Text))
						break
					}
				}
			}
			hint = "Enter send   Esc browse   Ctrl+A attach   Ctrl+J newline   Ctrl+R unreply"
			if status != "" {
				hint = status
			}
			status, r.scroll = field("> ", r.draft, r.cursor, r.scroll, w)
		}
		if m.readOnly(r) {
			prefix = " Read-only ·" + prefix
			title = "Read-only · " + title
		}
		if m.action != nil {
			status, hint = m.actionFooter(w)
		}
		side := 0
		if w >= 82 {
			side = 24
		}
		timelineHeight := body
		if len(r.files) > 0 {
			timelineHeight--
		}
		people := m.nameLines(w-side, timelineHeight)
		if len(people) > 0 {
			timelineHeight -= len(people)
			if m.notice == "" {
				hint = "↑↓ choose   Tab or Enter insert   Esc close list"
			}
		}
		shown, part, covered := r.shown, r.partial, false
		if r.thread != nil && timelineHeight > 1 {
			context := "Original message deleted"
			if q := r.thread.Quote; q != nil && q.Author != "" {
				if m.quoteBlocked(m.rooms[r.thread.Channel], q) {
					context = hiddenMessage
				} else {
					context = m.rooms[r.thread.Channel].quoteLabel(q) + " · " + oneLine(concealedPreview(q.Text))
				}
			}
			rows = append([]string{m.paint(fit(" ↳ "+context, w-side), accent)}, m.timeline(w-side, timelineHeight-1)...)
			if m.mode == browse && m.action == nil {
				hint = "Esc parent  i write  r reply  + react  e edit  x delete  m read  ? keys"
			}
		} else {
			rows = m.timeline(w-side, timelineHeight)
		}
		rows = above(rows, people, timelineHeight)
		if len(r.files) > 0 {
			names := make([]string, len(r.files))
			for i, file := range r.files {
				names[len(names)-1-i] = oneLine(file.Name)
			}
			rows = append(rows, make([]string, body-len(rows))...)
			label := fmt.Sprintf(" %d attached · %s", len(names), strings.Join(names, ", "))
			if m.mode == compose && r.pending == "" {
				label = fmt.Sprintf(" Draft (%d) · Ctrl+X detaches %s", len(names), names[0])
				if len(names) > 1 {
					label += " · " + strings.Join(names[1:], ", ")
				}
			}
			rows[body-1] = m.paint(fit(label, w-side), accent)
		}
		if m.file != nil {
			status, hint = m.fileFooter(w)
		} else if m.mode == browse && m.action == nil && !m.blocked(r.current().Author) && len(r.current().Uploads) > 0 {
			hint = "o open · s save file · " + hint
		}
		if picks := m.pickerLines(w-side, body); len(picks) > 0 {
			rows = picks
			covered = true
		}
		if m.file != nil && m.file.viewer != nil {
			side = 0
			covered = true
			title, rows, status, hint = m.viewerView(w, body)
			prefix, name = " ", title
		}
		if covered {
			// the timeline was laid out but never drawn.
			m.seen, r.shown, r.partial = 0, shown, part
		}
		if side == 0 {
			away = m.elsewhere()
		} else {
			nav := m.sidebar(side-2, body)
			for i := range body {
				if i >= len(rows) {
					rows = append(rows, "")
				}
				rows[i] = nav[i] + m.paint(" │", muted) + rows[i]
			}
		}
	}
	header := m.addCount(" "+title, prefix, name, away)
	identity := oneLine(m.me) + " · " + oneLine(strings.TrimPrefix(m.server, "https://")) + " "
	if ansi.StringWidth(header)+ansi.StringWidth(identity)+2 <= w {
		header = fit(header, w-ansi.StringWidth(identity)) + identity
	}
	bar := " Ctrl+V voice · " + m.voice.status()
	if m.voice.engine != nil || m.voice.pending != nil || m.voice.recorded() {
		bar = " " + m.voice.status() + " · Ctrl+V"
	}
	lines := []string{m.paint(fit(header, w), accent), m.paint(fit(bar, w), accent)}
	if m.voice.engine != nil {
		lines = append(lines, fit(m.voice.audioLine(w), w))
	}
	for i := range body {
		line := ""
		if i < len(rows) {
			line = rows[i]
		}
		lines = append(lines, fit(line, w))
	}
	lines = append(lines, fit(status, w), m.paint(fit(hint, w), accent))
	return strings.Join(lines, "\n")
}
