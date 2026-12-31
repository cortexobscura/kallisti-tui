package inbox

import (
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxNames = 8

// nameList is the list of names for the "@word" before the cursor. only a key
// in the draft opens it, so a draft that is opened again starts without one.
type nameList struct {
	picked string // the highlighted name. empty while there is no list.
	closed int    // start of the word that esc closed the list for, plus one.
}

// a space as the web client and the server count it for mentions.
func mentionSpace(r rune) bool {
	return r >= '\t' && r <= '\r' || r == '\ufeff' || unicode.Is(unicode.Z, r)
}

// typedName finds the "@word" that ends at the cursor. like a mention it starts
// the text or follows a space or an opening mark, and it is not in a link.
func typedName(text string, cursor int) (start int, query string, ok bool) {
	text = text[:cursor]
	start = strings.LastIndexByte(text, '@')
	if start < 0 || strings.ContainsFunc(text[start:], mentionSpace) {
		return 0, "", false
	}
	before := text[:start]
	if r, _ := utf8.DecodeLastRuneInString(before); before != "" && !mentionSpace(r) && !strings.ContainsRune("([{,:", r) {
		return 0, "", false
	}
	if strings.Contains(before[strings.LastIndexFunc(before, mentionSpace)+1:], "://") {
		return 0, "", false
	}
	return start, text[start+1:], true
}

// putName replaces the typed word. a space that is already there is kept.
func putName(text string, start, cursor int, name string) (string, int) {
	head, rest := text[:start]+"@"+name, text[cursor:]
	if r, n := utf8.DecodeRuneInString(rest); n > 0 && mentionSpace(r) {
		return head + rest, len(head) + n
	}
	return head + " " + rest, len(head) + 1
}

// a mention needs the exact name, so a name that the draft cannot hold is not
// offered, also not in a cleaned form.
func mentionable(name string) bool {
	return name != "" && utf8.ValidString(name) && oneLine(name) == name &&
		strings.TrimFunc(name, mentionSpace) == name && !strings.ContainsAny(name, "\u2028\u2029")
}

// mentionNames returns the matches for a query, names that start with it first.
func (m *model) mentionNames(query string) []string {
	query = strings.ToLower(query)
	me := strings.ToLower(m.me)
	found := map[string]string{}
	add := func(name string) {
		if low := strings.ToLower(name); strings.Contains(low, query) {
			found[low] = name
		}
	}
	person := func(name string) {
		switch low := strings.ToLower(name); low {
		case me, "everyone", "here":
		default:
			if !m.blocks[low] && mentionable(name) {
				add(name)
			}
		}
	}
	// the last spelling wins, so go through each map in a fixed order.
	for _, id := range slices.Sorted(maps.Keys(m.voice.state.Users)) {
		person(m.voice.state.Users[id].Name)
	}
	for _, msg := range m.active.messages {
		person(msg.Author)
	}
	for _, id := range slices.Sorted(maps.Keys(m.members)) {
		person(m.members[id].Name)
	}
	if m.mayMentionAll() {
		add("everyone")
		add("here")
	}
	names := make([]string, 0, len(found))
	for _, name := range found {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int {
		a, b = strings.ToLower(a), strings.ToLower(b)
		if first := strings.HasPrefix(a, query); first != strings.HasPrefix(b, query) {
			if first {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	return names[:min(len(names), maxNames)]
}

// the built-in server marks a message for everyone only from those who may
// manage its text channels, and never in a direct chat.
func (m *model) mayMentionAll() bool {
	return m.chat.Initial.VoiceChats && m.voice.state.Manage && !m.active.direct
}

// tiny terminals show no conversation at all.
func (m *model) tiny() bool { return m.width < 16 || m.height < 7 }

// openNames returns the list on screen, or nothing when there is none.
func (m *model) openNames() []string {
	if m.names.picked == "" || m.mode != compose || m.file != nil || m.active.pending != "" || m.tiny() {
		return nil
	}
	_, query, ok := typedName(m.active.draft, m.active.cursor)
	if !ok {
		return nil
	}
	return m.mentionNames(query)
}

// followNames updates the list after a key changed the draft or the cursor.
func (m *model) followNames() {
	start, query, ok := typedName(m.active.draft, m.active.cursor)
	if ok && m.names.closed == start+1 {
		return
	}
	m.names = nameList{}
	if ok {
		if names := m.mentionNames(query); len(names) > 0 {
			m.names.picked = names[0]
		}
	}
}

// nameKey reports whether a key was for the list.
func (m *model) nameKey(key string) bool {
	if m.names.picked == "" || m.tiny() {
		return false
	}
	step := 0
	switch key {
	case "up":
		step = -1
	case "down":
		step = 1
	case "tab", "enter", "esc":
	default:
		return false
	}
	names := m.openNames()
	r := m.active
	if len(names) == 0 {
		// the last match left after the last key, so this enter was for the list.
		lost := key == "enter" && r.pending == ""
		m.names = nameList{}
		if lost {
			m.notice = "Name no longer available · Enter sends"
		}
		return lost
	}
	m.notice, r.sendNotice = "", ""
	start, _, _ := typedName(r.draft, r.cursor)
	if key == "esc" {
		m.names = nameList{closed: start + 1}
		return true
	}
	i := slices.Index(names, m.names.picked)
	switch {
	case i < 0 && step >= 0:
		// the highlighted name left. show another one before any key takes it.
		m.names.picked = names[0]
	case step != 0:
		m.names.picked = names[(max(i, 0)+step+len(names))%len(names)]
	default:
		draft, cursor := putName(r.draft, start, r.cursor, names[i])
		if utf8.RuneCountInString(draft) > 2000 {
			m.notice = "2000 character limit · name skipped"
			return true
		}
		r.draft, r.cursor = draft, cursor
		m.names = nameList{}
	}
	return true
}

// nameLines draws the list in at most half of the rows above the input.
func (m *model) nameLines(w, h int) []string {
	names := m.openNames()
	n := min(len(names), max(1, h/2))
	picked := slices.Index(names, m.names.picked)
	start := max(0, min(picked-n/2, len(names)-n))
	rows := make([]string, n)
	for i := range rows {
		name := names[start+i]
		if start+i == picked {
			rows[i] = m.paint(fit(" › @"+name, w), highlight)
		} else {
			rows[i] = fit("   @"+name, w)
		}
	}
	return rows
}

// above fills h rows with the timeline and puts the list under them.
func above(rows, names []string, h int) []string {
	if len(names) == 0 {
		return rows
	}
	rows = append(rows[:min(len(rows), h)], make([]string, max(0, h-len(rows)))...)
	return append(rows, names...)
}
