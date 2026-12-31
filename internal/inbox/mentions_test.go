package inbox

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// the rule of the server and the web client for a mention in plain text.
func mentions(text, name string) bool {
	return regexp.MustCompile(`(?i)(?:^|[\s\v\p{Z}\x{FEFF}(\[{,:])@` + regexp.QuoteMeta(name) + `(?:$|[^\p{L}\p{N}_@.-]|[@.](?:$|[^\p{L}\p{N}]))`).MatchString(text)
}

// alice writes in #work. bob is a member and an author, mia an author.
func mentionFixture(t *testing.T, names ...string) *model {
	t.Helper()
	m := fixture(t)
	for i, name := range names {
		m.members[uint32(100+i)] = session.Peer{ID: uint32(100 + i), Name: name}
	}
	key(m, "enter")
	history(m)
	return m
}

func shownNames(m *model) (names []string, picked string) {
	for _, row := range strings.Split(ansi.Strip(m.render()), "\n") {
		if _, side, ok := strings.Cut(row, " │ "); ok && m.width >= 82 {
			row = " " + side
		}
		if name, ok := strings.CutPrefix(row, " › @"); ok {
			picked = strings.TrimSpace(name)
			names = append(names, picked)
		} else if name, ok := strings.CutPrefix(row, "   @"); ok {
			names = append(names, strings.TrimSpace(name))
		}
	}
	return names, picked
}

func wantNames(t *testing.T, m *model, picked string, want ...string) {
	t.Helper()
	if names, got := shownNames(m); !slices.Equal(names, want) || got != picked {
		t.Fatalf("draft %q shows %q with %q, want %q with %q", m.active.draft, names, got, want, picked)
	}
}

func wantDraft(t *testing.T, m *model, draft string, cursor int) {
	t.Helper()
	if r := m.active; r.draft != draft || r.cursor != cursor || r.pending != "" || m.mode != compose {
		t.Fatalf("got %q at %d, pending %q, mode %d. want %q at %d", r.draft, r.cursor, r.pending, m.mode, draft, cursor)
	}
}

func TestTypedName(t *testing.T) {
	for _, tc := range []struct {
		text  string // the cursor is at the bar
		start int
		query string
	}{
		{"hi @la|", 3, "la"}, {"@|", 0, ""}, {"(@b|", 1, "b"}, {"[@b|", 1, "b"}, {"{@b|", 1, "b"}, {"a,@b|", 2, "b"},
		{"cc:@bo|", 3, "bo"}, {"hi @la| x", 3, "la"}, {"@l|a", 0, "l"}, {"one\n@b|", 4, "b"},
		{"ну @ле|", 5, "ле"}, {"全\u3000@名|", 6, "名"}, {"\u00a0@b|", 2, "b"}, {"\ufeff@b|", 3, "b"},
		{"https://x.org @b|", 14, "b"},
		{"", -1, ""}, {"mail@la|", -1, ""}, {"@la x|", -1, ""}, {"|@la", -1, ""}, {"@bob@ho|", -1, ""}, {"@@|", -1, ""},
		{"https://x.org/@b|", -1, ""}, {"https://u:@b|", -1, ""}, {"名@b|", -1, ""}, {".@b|", -1, ""}, {"@a\u3000b|", -1, ""},
	} {
		text, tail, _ := strings.Cut(tc.text, "|")
		start, query, ok := typedName(text+tail, len(text))
		if !ok {
			start = -1
		}
		if start != tc.start || query != tc.query {
			t.Errorf("%q: got %d %q, want %d %q", tc.text, start, query, tc.start, tc.query)
		}
	}
}

func TestPutName(t *testing.T) {
	for _, tc := range []struct{ text, name, want string }{
		{"hi @la| there", "lain", "hi @lain |there"},
		{"@|", "lain soy", "@lain soy |"},
		{"@b|ob", "bob", "@bob |ob"},
		{"@b|\u3000x", "bob", "@bob\u3000|x"},
		{"(@b|)", "bob", "(@bob |)"},
	} {
		text, tail, _ := strings.Cut(tc.text, "|")
		got, cursor := putName(text+tail, strings.IndexByte(text, '@'), len(text), tc.name)
		if got = got[:cursor] + "|" + got[cursor:]; got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestMentionOrderAndLimit(t *testing.T) {
	m := mentionFixture(t, "lain", "Alan", "Larry", "carla", "LAIN")
	m.blocks["larry"] = true
	typeKeys(m, "@LA")
	for range 20 {
		wantNames(t, m, "LAIN", "LAIN", "Alan", "carla")
	}
	for i := range 20 {
		m.members[uint32(200+i)] = session.Peer{Name: fmt.Sprintf("u%02d", i)}
	}
	if got := m.mentionNames("u"); len(got) != 8 || got[0] != "u00" || got[7] != "u07" {
		t.Fatal(got)
	}
}

func TestMentionSources(t *testing.T) {
	m := mentionFixture(t)
	m.voice.state.Users = map[uint32]session.VoiceUser{1: {Name: "alice"}, 2: {Name: "guest"}, 3: {Name: "BOB"}, 4: {}}
	m.active.messages = append(m.active.messages, session.Message{ID: 13, Author: "Alice"}, session.Message{ID: 14, Author: "everyone"}, session.Message{ID: 15})
	typeKeys(m, "@")
	// alice is the user. the spelling of the member list wins.
	wantNames(t, m, "bob", "bob", "guest", "mia")
	m.blocks["guest"] = true
	wantNames(t, m, "bob", "bob", "mia")
}

func TestMentionKeys(t *testing.T) {
	m := mentionFixture(t, "bobby", "rob")
	typeKeys(m, "hi @")
	wantNames(t, m, "bob", "bob", "bobby", "mia", "rob")
	typeKeys(m, "ob")
	wantNames(t, m, "bob", "bob", "bobby", "rob")
	key(m, "up")
	wantNames(t, m, "rob", "bob", "bobby", "rob")
	key(m, "down")
	key(m, "down")
	wantNames(t, m, "bobby", "bob", "bobby", "rob")
	if key(m, "enter") != nil {
		t.Fatal("enter sent a request")
	}
	wantDraft(t, m, "hi @bobby ", 10)
	wantNames(t, m, "")

	key(m, "backspace")
	key(m, "backspace")
	wantNames(t, m, "bobby", "bobby")
	key(m, "tab")
	wantDraft(t, m, "hi @bobby ", 10)

	// esc closes only the list, also for the next letters of the word.
	typeKeys(m, "@b")
	key(m, "esc")
	wantNames(t, m, "")
	typeKeys(m, "o")
	wantNames(t, m, "")
	wantDraft(t, m, "hi @bobby @bo", 13)
	typeKeys(m, " @m")
	wantNames(t, m, "mia", "mia")
	key(m, "esc")
	key(m, "esc")
	if m.mode != browse || m.active.draft != "hi @bobby @bo @m" {
		t.Fatal("second esc did not leave the composer")
	}
}

func TestMentionInTheMiddle(t *testing.T) {
	m := mentionFixture(t, "Лена", "名前👩‍👩‍👧")
	typeKeys(m, "ask  now")
	for range 4 {
		key(m, "left")
	}
	typeKeys(m, "@ле")
	wantNames(t, m, "Лена", "Лена")
	key(m, "enter")
	wantDraft(t, m, "ask @Лена now", len("ask @Лена "))
	typeKeys(m, "@名")
	wantNames(t, m, "名前👩‍👩‍👧", "名前👩‍👩‍👧")
	key(m, "tab")
	wantDraft(t, m, "ask @Лена @名前👩‍👩‍👧 now", len("ask @Лена @名前👩‍👩‍👧 "))
	// the cursor can go back into a word.
	key(m, "home")
	for range len("ask @Л") - 1 {
		key(m, "right")
	}
	wantNames(t, m, "Лена", "Лена")
}

func TestKeysWithoutNameList(t *testing.T) {
	for _, draft := range []string{"hi", "me@bo", "@nobody", "@bob "} {
		m := mentionFixture(t)
		typeKeys(m, draft)
		wantNames(t, m, "")
		for _, k := range []string{"tab", "up", "down"} {
			if key(m, k) != nil {
				t.Fatal(k, "did something")
			}
			wantDraft(t, m, draft, len(draft))
		}
		key(m, "esc")
		if m.mode != browse {
			t.Fatal("esc did not leave the composer")
		}
		key(m, "i")
		if key(m, "enter") == nil || m.active.pending == "" {
			t.Fatalf("enter did not send %q", draft)
		}
	}
}

func TestMentionPaste(t *testing.T) {
	m := mentionFixture(t)
	m.Update(tea.PasteMsg{Content: "mail me@bob.org\nor @bob today"})
	wantNames(t, m, "")
	if key(m, "enter") == nil || m.active.pending == "" {
		t.Fatal("enter did not send the pasted text")
	}

	m = mentionFixture(t)
	_, cmd := m.Update(tea.PasteMsg{Content: "ask @bo\r"})
	wantNames(t, m, "")
	if cmd != nil || m.active.pending != "" {
		t.Fatal("paste sent")
	}
	key(m, "backspace")
	wantNames(t, m, "bob", "bob")
}

func TestReopenedDraftHasNoList(t *testing.T) {
	m := mentionFixture(t)
	r := m.active
	typeKeys(m, "hi @bo")
	wantNames(t, m, "bob", "bob")

	other := func() {
		t.Helper()
		key(m, "ctrl+k")
		typeKeys(m, "chat")
		key(m, "enter")
		wantNames(t, m, "")
		wantDraft(t, m, "", 0)
	}
	other()
	m.open(r, compose)
	wantNames(t, m, "")
	key(m, "left")
	wantNames(t, m, "bob", "bob")
	key(m, "ctrl+k")
	key(m, "esc")
	key(m, "i")
	wantNames(t, m, "")
	key(m, "end")
	wantNames(t, m, "bob", "bob")

	// a new connection restores the draft in history mode.
	m.interrupt(session.ErrDisconnected)
	m.render()
	next := fixture(t).chat
	next.Initial.Members = []session.Peer{{ID: 9, Name: "boris"}}
	m.restore(connected{chat: next})
	m.receive(session.Event{Type: "history", Channel: 1, Messages: []session.Message{{ID: 12, Author: "mia"}}})
	if m.mode != browse || m.active.draft != "hi @bo" {
		t.Fatal("draft not restored")
	}
	wantNames(t, m, "")
	key(m, "i")
	wantNames(t, m, "")
	key(m, "end")
	wantNames(t, m, "boris", "boris")
	key(m, "enter")
	wantDraft(t, m, "hi @boris ", 10)
}

func TestMembersChangeWhileListIsOpen(t *testing.T) {
	gone := func(m *model, id uint32) {
		m.receive(session.Event{Type: "member", Peer: session.Peer{ID: id}, Gone: true})
	}
	m := mentionFixture(t, "Zoe", "Zora")
	typeKeys(m, "@z")
	wantNames(t, m, "Zoe", "Zoe", "Zora")
	// a new first row does not take the highlight.
	m.receive(session.Event{Type: "member", Peer: session.Peer{ID: 50, Name: "Zed"}})
	wantNames(t, m, "Zoe", "Zed", "Zoe", "Zora")
	// enter never takes a name that was not highlighted.
	gone(m, 100)
	wantNames(t, m, "", "Zed", "Zora")
	key(m, "enter")
	wantDraft(t, m, "@z", 2)
	wantNames(t, m, "Zed", "Zed", "Zora")
	gone(m, 50)
	key(m, "up")
	wantNames(t, m, "Zora", "Zora")
	// without any match the waiting enter does not send, the next one does.
	gone(m, 101)
	wantNames(t, m, "")
	if key(m, "enter") != nil || !strings.Contains(m.render(), "Name no longer available") {
		t.Fatal("enter for the list sent the draft")
	}
	wantDraft(t, m, "@z", 2)
	if key(m, "enter") == nil || m.active.pending == "" {
		t.Fatal("next enter did not send")
	}

	// a match that arrives later does not open a list under a waiting enter.
	m = mentionFixture(t)
	typeKeys(m, "@z")
	m.receive(session.Event{Type: "member", Peer: session.Peer{ID: 50, Name: "Zed"}})
	wantNames(t, m, "")
	if key(m, "enter") == nil {
		t.Fatal("enter did not send")
	}
}

func TestConversationGoneWhileListIsOpen(t *testing.T) {
	m := mentionFixture(t)
	typeKeys(m, "@b")
	m.receive(session.Event{Type: "channels", Channels: []session.Channel{{ID: 2, Name: "chat"}}})
	if m.active != nil || m.mode != list {
		t.Fatal("conversation still open")
	}
	m.render()
	key(m, "enter")
	wantNames(t, m, "")
}

func TestUnsafeNamesAreNotOffered(t *testing.T) {
	bad := []string{"x\nbob", "x\rbob", "x\x1b[2Jbob", "x\x07", "x\u202ebob", "x\tbob", "x\u2028bob", "x\u0085b", " xbob", "xbob ", "x\xff", ""}
	m := mentionFixture(t, bad...)
	typeKeys(m, "@x")
	wantNames(t, m, "")
	m.active.draft, m.active.cursor = "", 0
	typeKeys(m, "@")
	wantNames(t, m, "bob", "bob", "mia")
}

func TestOfferedNamesAreMentions(t *testing.T) {
	names := []string{"x", "x.y", "x-", "x.", "x=[]{}()|", "x@chat.example", "x soy", "Xлена", "x名前", "x👩‍👩‍👧", "xe\u0301"}
	for _, name := range names {
		m := mentionFixture(t, name)
		typeKeys(m, "(@x")
		key(m, "enter")
		wantDraft(t, m, "(@"+name+" ", len(name)+3)
		if draft := m.active.draft; !mentions(draft, name) || !mentions(strings.TrimSpace(draft), name) || !mentions(draft+"hi", name) || clean(draft) != draft {
			t.Errorf("%q is no mention of %q", draft, name)
		}
	}
}

func TestMentionAllNeedsTheRight(t *testing.T) {
	for _, tc := range []struct {
		builtin, manage, direct bool
	}{{true, true, false}, {true, false, false}, {false, true, false}, {true, true, true}} {
		m := mentionFixture(t, "everyone", "Here", "eve")
		m.chat.Initial.VoiceChats, m.voice.state.Manage, m.active.direct = tc.builtin, tc.manage, tc.direct
		typeKeys(m, "@e")
		want := []string{"eve"}
		if tc.builtin && tc.manage && !tc.direct {
			want = []string{"eve", "everyone", "here"}
		}
		wantNames(t, m, "eve", want...)
	}
}

func TestMentionWhereMessagesAreWritten(t *testing.T) {
	m := mentionFixture(t)
	m.active.reply = 11
	typeKeys(m, "@b")
	key(m, "enter")
	if m.active.reply != 11 || m.active.draft != "@bob " {
		t.Fatal("reply")
	}
	thread := m.addThread(session.Thread{ID: 20, Channel: 1, Start: 11, Name: "side"})
	for _, r := range []*room{m.rooms[3], thread} {
		m.open(r, compose)
		typeKeys(m, "@b")
		wantNames(t, m, "bob", "bob")
		key(m, "enter")
		wantDraft(t, m, "@bob ", 5)
	}
}

func TestMentionLimit(t *testing.T) {
	m := mentionFixture(t)
	m.active.draft = strings.Repeat("x", 1997) + " "
	m.active.cursor = len(m.active.draft)
	typeKeys(m, "@b")
	before := m.active.draft
	if key(m, "enter") != nil || !strings.Contains(m.render(), "2000 character limit") {
		t.Fatal("no warning")
	}
	wantDraft(t, m, before, len(before))
}

func TestNameListFitsAndKeepsTheInput(t *testing.T) {
	var names []string
	for i := range 9 {
		names = append(names, fmt.Sprintf("界👩‍👩‍👧1️⃣ %d %s", i, strings.Repeat("長", 40)))
	}
	for _, plain := range []bool{true, false} {
		for _, size := range [][2]int{{16, 7}, {17, 8}, {30, 9}, {81, 12}, {82, 12}, {120, 24}} {
			for _, files := range []int{0, 1} {
				for _, thread := range []bool{false, true} {
					m := mentionFixture(t, names...)
					m.plain, m.width, m.height = plain, size[0], size[1]
					if thread {
						m.open(m.addThread(session.Thread{ID: 20, Channel: 1, Start: 11, Name: "side"}), compose)
					}
					m.active.files = make([]session.Upload, files)
					m.voice.engine = &testSound{}
					typeKeys(m, "a @界")
					for range 9 {
						frame := m.render()
						rows := strings.Split(frame, "\n")
						if len(rows) != m.height {
							t.Fatalf("%v: %d rows", size, len(rows))
						}
						for _, row := range rows {
							if ansi.StringWidth(row) > m.width {
								t.Fatalf("%v: too wide %q", size, row)
							}
						}
						if n := strings.Count(ansi.Strip(frame), " › @界"); n != 1 {
							t.Fatalf("%v: %d highlighted names\n%s", size, n, frame)
						}
						if plain && strings.Contains(withoutCaret(frame), "\x1b") {
							t.Fatalf("color without color: %q", frame)
						}
						open := inputRow(m)
						picked := m.names
						m.names = nameList{}
						if closed := inputRow(m); open != closed {
							t.Fatalf("input moved from %q to %q", closed, open)
						}
						m.names = picked
						key(m, "down")
					}
				}
			}
		}
	}
}

func TestTinyTerminalHasNoNameList(t *testing.T) {
	m := mentionFixture(t)
	typeKeys(m, "@bob")
	m.height = 6
	if key(m, "enter") == nil || m.active.pending == "" {
		t.Fatal("a list that is not drawn took enter")
	}
}

func TestMessageBehindTheListIsNotRead(t *testing.T) {
	m := mentionFixture(t, "b1", "b2", "b3", "b4")
	m.height = 14
	m.render()
	typeKeys(m, "@b")
	e := post(13, 1, "mia")
	e.Message.Text = strings.TrimSuffix(strings.Repeat("row\n", 8), "\n")
	m.receive(e)
	m.active.selected = len(m.active.messages) - 1
	m.render()
	if m.seen != 0 || m.active.shown >= 13 {
		t.Fatal("rows behind the list count as shown")
	}
	key(m, "esc")
	m.render()
	if m.seen != 13 || m.active.shown != 13 {
		t.Fatal("whole message does not count as shown")
	}
}

func TestListKeysDoNotMarkRead(t *testing.T) {
	m := mentionFixture(t)
	typeKeys(m, "@b")
	m.receive(session.Event{Type: "message", Message: session.Message{ID: 13, Channel: 1, Author: "mia", Text: "new"}})
	m.active.selected = len(m.active.messages) - 1
	m.render()
	for _, k := range []string{"down", "up", "enter"} {
		if key(m, k) != nil {
			t.Fatal(k, "sent a request")
		}
	}
}

func TestClosedListEndsWithTheMessage(t *testing.T) {
	m := mentionFixture(t)
	r := m.active
	typeKeys(m, "@bob")
	key(m, "esc")
	key(m, "enter")
	// a refused draft stays as it was, with the list closed for its word.
	m.receive(session.Event{Type: "error", Nonce: r.pending})
	wantDraft(t, m, "@bob", 4)
	wantNames(t, m, "")
	key(m, "backspace")
	wantNames(t, m, "")
	wantDraft(t, m, "@bo", 3)

	if key(m, "enter") == nil || r.pending == "" {
		t.Fatal("enter did not send")
	}
	m.receive(session.Event{Type: "message", Nonce: r.pending, Message: session.Message{ID: 13, Channel: 1, Author: "alice"}})
	wantDraft(t, m, "", 0)
	if names := m.openNames(); len(names) != 0 {
		t.Fatal("list opened by itself", names)
	}
	typeKeys(m, "@")
	if names := m.openNames(); !slices.Equal(names, []string{"bob", "mia"}) || m.names.picked != "bob" {
		t.Fatal("list stayed closed for the next message", names)
	}
}

func TestSentElsewhereKeepsTheList(t *testing.T) {
	m := mentionFixture(t)
	first := m.active
	typeKeys(m, "hi")
	key(m, "enter")
	m.open(m.rooms[2], compose)
	echo := session.Event{Type: "message", Nonce: first.pending, Message: session.Message{ID: 13, Channel: 1, Author: "alice"}}
	typeKeys(m, "@b")
	m.receive(echo)
	if first.draft != "" || m.names.picked != "bob" {
		t.Fatal("a send in another conversation changed the list")
	}
}
