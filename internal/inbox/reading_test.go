package inbox

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// press draws a frame, as the program does before each key, and returns the
// message a new mark was sent for, or zero.
func press(t *testing.T, m *model, k, text string) int64 {
	t.Helper()
	m.render()
	r := m.active
	if r == nil {
		m.key(k, text)
		return 0
	}
	before, read := r.readAttempt, r.read
	m.ctx = context.Background() // the fake clock cannot wait for the test context.
	complete := true
	synctest.Test(t, func(*testing.T) {
		cmd := m.key(k, text)
		if r.readAttempt != before {
			complete = sent(cmd, r.readAttempt)
		}
	})
	if r.read != read {
		t.Fatal("local mark moved before the echo")
	}
	if !complete {
		t.Fatal("mark recorded but not sent")
	}
	if r.readAttempt == before {
		return 0
	}
	return r.readAttempt.id
}

// sent runs a command and reports if it writes and starts the deadline of the
// mark. the fixture has no socket, so a write panics.
func sent(cmd tea.Cmd, attempt *readTimeout) bool {
	writes, deadlines := 0, 0
	var run func(tea.Cmd)
	run = func(cmd tea.Cmd) {
		defer func() {
			if recover() != nil {
				writes++
			}
		}()
		switch v := cmd().(type) {
		case tea.BatchMsg:
			for _, c := range v {
				run(c)
			}
		case *readTimeout:
			if v == attempt {
				deadlines++
			}
		}
	}
	if cmd != nil {
		run(cmd)
	}
	return writes > 0 && deadlines == 1
}

func expectPress(t *testing.T, m *model, k, text string, want int64) {
	t.Helper()
	if got := press(t, m, k, text); got != want {
		t.Fatalf("key %q %q marked %d, expected %d", k, text, got, want)
	}
}

func echo(m *model, channel, id int64) {
	m.receive(session.Event{Type: "read", Channel: channel, ReadID: id})
}

func opened(t *testing.T) *model {
	t.Helper()
	m := fixture(t)
	expectPress(t, m, "enter", "", 0)
	history(m)
	return m
}

func TestReadingKeysMarkNewestMessage(t *testing.T) {
	for _, k := range []string{"j", "down", "k", "up", "pgup", "pgdown", "home", "end"} {
		m := opened(t)
		expectPress(t, m, "esc", "", 0)
		if m.active.current().ID != 11 {
			t.Fatal("expected the first unread message")
		}
		expectPress(t, m, k, "", 12)
	}
	for _, k := range []string{"left", "right", "home", "end", "backspace", "ctrl+u", "ctrl+j"} {
		expectPress(t, opened(t), k, "", 12)
	}
	expectPress(t, opened(t), "h", "h", 12)
	expectPress(t, opened(t), "", "pasted", 12)
	// loading older history does not swallow the mark.
	m := opened(t)
	key(m, "esc")
	key(m, "home")
	expectPress(t, m, "up", "", 12)
	if !m.active.loading {
		t.Fatal("older history not requested")
	}
}

func TestOtherKeysDoNotMark(t *testing.T) {
	for _, k := range []string{"enter", "esc", "ctrl+k", "ctrl+f", "ctrl+v", "ctrl+a", "ctrl+x", "ctrl+r", "ctrl+g", "tab", "pgup"} {
		expectPress(t, opened(t), k, "", 0)
	}
	for _, k := range []string{"esc", "ctrl+k", "ctrl+f", "ctrl+v", "?", "i", "r", "enter", "v", "g", "t", "e", "x", "+", "o", "s", "b", "/", "q"} {
		m := opened(t)
		key(m, "esc")
		expectPress(t, m, k, k, 0)
	}
	// keys typed into a panel or a filter belong there.
	for _, k := range []string{"ctrl+k", "ctrl+f", "ctrl+v", "?", "+", "/"} {
		m := opened(t)
		key(m, "esc")
		key(m, k)
		expectPress(t, m, "j", "", 0)
		// any key closes the help and ends a mistyped command.
		if k != "?" && k != "/" {
			expectPress(t, m, "down", "", 0)
		}
	}
	m := opened(t)
	m.chat.Initial.UploadMax, m.chat.Initial.MaxUploads = 1024, 1
	key(m, "ctrl+a")
	if m.file == nil {
		t.Fatal("file prompt not open")
	}
	expectPress(t, m, "a", "a", 0)
	m = opened(t)
	key(m, "esc")
	key(m, "esc")
	expectPress(t, m, "down", "", 0)
	expectPress(t, m, "up", "", 0)
	// a started command must not turn the key that leaves into typing.
	m = opened(t)
	expectPress(t, m, "/", "/", 0)
	expectPress(t, m, "ctrl+k", "", 0)
}

func TestOpenChatStaysUnreadUntilAKey(t *testing.T) {
	m := opened(t)
	m.render()
	if m.active.readAttempt != nil || !m.active.unread() {
		t.Fatal("opening marked the chat")
	}
	expectPress(t, m, "h", "h", 12)
	echo(m, 1, 12)
	if m.active.unread() || m.active.readAttempt != nil {
		t.Fatal("echo not applied")
	}
	expectPress(t, m, "i", "i", 0)
	m.receive(post(13, 1, "bob"))
	m.render()
	if m.active.readAttempt != nil || !m.active.unread() {
		t.Fatal("new message marked without a key")
	}
	expectPress(t, m, "!", "!", 13)
}

func TestKeyCountsOnlyAfterTheMessageWasDrawn(t *testing.T) {
	m := opened(t)
	m.key("h", "h")
	if m.active.readAttempt != nil {
		t.Fatal("marked before the first frame")
	}
	m.render()
	m.receive(post(13, 1, "bob"))
	m.key("i", "i")
	if m.active.readAttempt != nil {
		t.Fatal("marked a message that was not drawn")
	}
	// live messages can arrive before the history they belong to.
	m = fixture(t)
	key(m, "enter")
	m.receive(post(13, 1, "bob"))
	expectPress(t, m, "h", "h", 0)
	history(m)
	expectPress(t, m, "i", "i", 13)
}

func TestMarkIsSentOnce(t *testing.T) {
	m := opened(t)
	expectPress(t, m, "a", "a", 12)
	expectPress(t, m, "b", "b", 0)
	key(m, "esc")
	expectPress(t, m, "end", "", 0)
	expectPress(t, m, "m", "", 0)
	m.receive(post(13, 1, "bob"))
	expectPress(t, m, "j", "", 13)
	// the earlier echo leaves the newer mark in flight.
	echo(m, 1, 12)
	expectPress(t, m, "j", "", 0)
	echo(m, 1, 13)
	expectPress(t, m, "j", "", 0)
	echo(m, 1, 12)
	if m.active.read != 13 {
		t.Fatal("mark moved back")
	}
}

func TestMarkRetriesWithoutEcho(t *testing.T) {
	m := opened(t)
	expectPress(t, m, "a", "a", 12)
	first := m.active.readAttempt
	m.receive(session.Event{Type: "error", Refusal: session.Refusal{Request: "mark-read", Reason: "Rate limit reached"}})
	expectPress(t, m, "b", "b", 0)
	if !m.active.unread() {
		t.Fatal("refused mark cleared the chat")
	}
	m.Update(first)
	expectPress(t, m, "c", "c", 12)
	// an old deadline must not release a newer attempt.
	m.Update(first)
	expectPress(t, m, "d", "d", 0)
}

func TestMarkRetriesAfterReconnect(t *testing.T) {
	for _, reason := range []error{session.ErrDisconnected, session.ErrRefresh} {
		m := opened(t)
		expectPress(t, m, "a", "a", 12)
		old := m.chat
		m.Update(failure{old, reason})
		expectPress(t, m, "j", "", 0)
		m.Update(connected{chat: fixture(t).chat})
		// a late echo of the replaced connection does not count.
		m.Update(incoming{old, session.Event{Type: "read", Channel: 1, ReadID: 12}})
		if m.mode != browse || !m.active.unread() {
			t.Fatal("chat did not stay unread")
		}
		expectPress(t, m, "j", "", 0)
		history(m)
		if m.render(); m.active.readAttempt != nil {
			t.Fatal("reconnect marked the chat")
		}
		expectPress(t, m, "j", "", 12)
	}
}

func TestNewestMessageMustBeVisibleToItsEnd(t *testing.T) {
	for _, width := range []int{40, 100} {
		m := opened(t)
		m.width, m.height = width, 14
		key(m, "esc")
		m.active.messages[2].Text = strings.Repeat("line\n", 30) + "finish"
		if strings.Contains(m.render(), "finish") {
			t.Fatal("expected a cut message")
		}
		expectPress(t, m, "k", "", 0)
		expectPress(t, m, "end", "", 0)
		for range 20 {
			visible := strings.Contains(m.render(), "finish")
			got := press(t, m, "pgdown", "")
			if visible {
				if got != 12 {
					t.Fatal("end is visible but the chat was not marked")
				}
				break
			}
			if got != 0 {
				t.Fatal("marked before the end was visible")
			}
		}
		if m.active.readAttempt == nil {
			t.Fatal("never reached the end")
		}
	}
}

// compare the record with the frame itself for every size and selection.
func TestSeenMatchesTheFrame(t *testing.T) {
	for _, attached := range []bool{false, true} {
		m := opened(t)
		key(m, "esc")
		r := m.active
		r.messages[1].Text = strings.Repeat("wide 界 text ", 20)
		r.messages[2].Text = strings.Repeat("filler ", 30) + "\nZZ"
		if attached {
			r.files = []session.Upload{{Name: "notes.txt"}}
		}
		seen := 0
		for _, w := range []int{12, 16, 40, 81, 82, 120} {
			for h := 5; h <= 40; h++ {
				for selected := range r.messages {
					m.width, m.height, r.selected = w, h, selected
					visible := strings.Contains(m.render(), "ZZ")
					if visible != (m.seen == 12) {
						t.Fatalf("%dx%d selection %d: visible %t, seen %d", w, h, selected, visible, m.seen)
					}
					if visible {
						seen++
					}
				}
			}
		}
		if seen == 0 {
			t.Fatal("never visible")
		}
	}
}

func TestNewestMessageOutOfView(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	var batch []session.Message
	for id := int64(1); id <= 60; id++ {
		batch = append(batch, session.Message{ID: id, Channel: 1, Author: "bob", Text: "line"})
	}
	m.receive(session.Event{Type: "history", Channel: 1, Messages: batch})
	key(m, "esc")
	if m.active.current().ID != 11 {
		t.Fatal("expected the first unread message")
	}
	expectPress(t, m, "j", "", 0)
	// the frame before the key decides, so the jump itself does not count.
	expectPress(t, m, "end", "", 0)
	expectPress(t, m, "end", "", 60)
}

func TestReadingInEveryKindOfConversation(t *testing.T) {
	for _, width := range []int{40, 120} {
		for _, id := range []int64{2, 3, 40} {
			m := fixture(t)
			m.width = width
			m.receive(session.Event{Type: "thread", Thread: session.Thread{ID: 40, Channel: 1, Start: 11, Name: "plans", Quote: &session.Quote{Author: "bob", Text: "start"}}})
			m.open(m.rooms[id], compose)
			m.receive(session.Event{Type: "history", Channel: id, Messages: []session.Message{{ID: 50, Channel: id, Author: "bob", Text: "first"}, {ID: 51, Channel: id, Author: "bob", Text: "second"}}})
			expectPress(t, m, "esc", "", 0)
			expectPress(t, m, "j", "", 51)
			echo(m, id, 51)
			if m.rooms[id].unread() {
				t.Fatalf("conversation %d still unread", id)
			}
		}
	}
}

func TestMarkThroughSelection(t *testing.T) {
	m := opened(t)
	key(m, "esc")
	expectPress(t, m, "m", "", 11)
	echo(m, 1, 11)
	if !m.active.unread() {
		t.Fatal("marked past the selection")
	}
	expectPress(t, m, "j", "", 12)
}

func TestReadingBlockedAndHiddenMessages(t *testing.T) {
	m := opened(t)
	m.blocks["mia"] = true
	expectPress(t, m, "a", "a", 12)

	m = opened(t)
	key(m, "esc")
	m.height = 14
	key(m, "end")
	m.active.messages[2].Text = "||" + strings.Repeat("secret\n", 30) + "||"
	if m.render(); m.seen != 12 {
		t.Fatal("hidden spoiler should fit")
	}
	expectPress(t, m, "v", "", 0)
	if m.render(); m.seen != 0 {
		t.Fatal("revealed text runs past the frame")
	}
	expectPress(t, m, "pgdown", "", 0)
}

func TestDeletedNewestMessage(t *testing.T) {
	m := opened(t)
	m.render()
	m.receive(session.Event{Type: "message-deleted", Channel: 1, ID: 12})
	// the last frame still showed the deleted message.
	m.key("a", "a")
	if m.active.readAttempt != nil {
		t.Fatal("marked a deleted message")
	}
	expectPress(t, m, "b", "b", 11)
	echo(m, 1, 11)
	if m.active.unread() {
		t.Fatal("deleted message keeps the chat unread")
	}

	// deleted before the history was loaded.
	m = fixture(t)
	m.receive(session.Event{Type: "message-deleted", Channel: 1, ID: 12})
	key(m, "enter")
	m.receive(session.Event{Type: "history", Channel: 1, Messages: []session.Message{{ID: 11, Channel: 1, Author: "bob", Text: "@alice hello"}}})
	if !m.active.unread() {
		t.Fatal("remaining message lost its mark")
	}
	expectPress(t, m, "a", "a", 11)
	echo(m, 1, 11)
	if m.active.unread() {
		t.Fatal("chat cannot be read")
	}
	m = fixture(t)
	key(m, "enter")
	m.receive(session.Event{Type: "history", Channel: 1})
	if m.active.unread() {
		t.Fatal("empty chat is unread")
	}
	expectPress(t, m, "a", "a", 0)
}

// lineAbove returns the text of the message below the unread line.
func lineAbove(t *testing.T, m *model) string {
	t.Helper()
	rows := m.timeline(60, 40)
	for i, row := range rows {
		if strings.Contains(row, "── Unread") {
			return strings.TrimSpace(strings.TrimLeft(rows[i+2], " │"))
		}
	}
	return ""
}

func TestUnreadLineStaysWhileReading(t *testing.T) {
	m := opened(t)
	expect := func(want string) {
		t.Helper()
		if got := lineAbove(t, m); got != want {
			t.Fatalf("line above %q, expected %q", got, want)
		}
	}
	expect("@alice hello")
	expectPress(t, m, "a", "a", 12)
	echo(m, 1, 12)
	expect("@alice hello")
	m.receive(post(13, 1, "bob"))
	expect("@alice hello")
	// panels and a jump inside the chat do not leave it.
	key(m, "ctrl+k")
	key(m, "esc")
	m.open(m.active, browse)
	expect("@alice hello")
	echo(m, 1, 13)
	key(m, "esc")
	key(m, "enter")
	if m.active.id != 1 {
		m.open(m.rooms[1], browse)
	}
	expect("")
	m.receive(session.Event{Type: "read", Channel: 1, ReadID: 11, Back: true})
	expect("more")
}

func TestOwnMessagesAndTheUnreadLine(t *testing.T) {
	m := opened(t)
	r := m.active
	expectPress(t, m, "a", "a", 12)
	echo(m, 1, 12)
	// a message from another device leaves the line in place.
	own := post(13, 1, "alice")
	m.receive(own)
	if lineAbove(t, m) != "@alice hello" {
		t.Fatal("line moved for a message from elsewhere")
	}
	key(m, "enter")
	own = post(14, 1, "alice")
	own.Nonce = r.pending
	m.receive(own)
	if lineAbove(t, m) != "" {
		t.Fatal("line stayed after an answer")
	}
	m.receive(post(15, 1, "alice"))
	if lineAbove(t, m) != "" {
		t.Fatal("own message counted as unread")
	}
	m.receive(post(16, 1, "bob"))
	if lineAbove(t, m) != "hello" {
		t.Fatal("missing line for a new message")
	}
}

func TestUnreadLineAfterThreadRemoval(t *testing.T) {
	m := opened(t)
	m.receive(session.Event{Type: "thread", Thread: session.Thread{ID: 40, Channel: 1, Start: 11, Name: "plans"}})
	m.open(m.rooms[40], browse)
	echo(m, 1, 12)
	m.receive(session.Event{Type: "thread-deleted", Channel: 1, ID: 40})
	if m.active.id != 1 || lineAbove(t, m) != "" {
		t.Fatal("stale line in the parent")
	}
}

func TestKeyMessagesReachTheMark(t *testing.T) {
	m := opened(t)
	m.View()
	if _, cmd := m.Update(tea.KeyPressMsg{Code: 'h', Text: "h"}); cmd == nil || m.active.readAttempt == nil {
		t.Fatal("key press not counted")
	}
}

// unreadRoom opens a chat with fifty unread messages, more than a frame holds.
func unreadRoom(t *testing.T) *model {
	t.Helper()
	m := fixture(t)
	key(m, "enter")
	var batch []session.Message
	for id := int64(1); id <= 60; id++ {
		batch = append(batch, session.Message{ID: id, Channel: 1, Author: "bob", Verified: true, Text: "line"})
	}
	m.receive(session.Event{Type: "history", Channel: 1, Messages: batch})
	return m
}

// answer sends the draft and confirms it, which jumps to the own message.
func answer(t *testing.T, m *model, id int64) {
	t.Helper()
	expectPress(t, m, "h", "h", 0)
	expectPress(t, m, "enter", "", 0)
	confirm(t, m, id)
}

func confirm(t *testing.T, m *model, id int64) {
	t.Helper()
	own := post(id, m.active.id, "alice")
	own.Nonce = m.active.pending
	m.receive(own)
	if own.Nonce == "" || m.active.current().ID != id {
		t.Fatal("answer not confirmed")
	}
}

func TestAnswerPastUnseenMessagesDoesNotMark(t *testing.T) {
	jumped := func() *model {
		m := unreadRoom(t)
		answer(t, m, 61)
		expectPress(t, m, "a", "a", 0)
		expectPress(t, m, "left", "", 0)
		// leaving and coming back does not show the skipped messages either.
		m.open(m.rooms[2], browse)
		m.open(m.rooms[1], browse)
		for _, k := range []string{"down", "pgdown", "left", "up", "k"} {
			expectPress(t, m, k, "", 0)
		}
		m.active.selected = 60
		if m.render(); m.seen != 61 {
			t.Fatal("expected the own message in view")
		}
		return m
	}
	m := jumped()
	expectPress(t, m, "end", "", 0)
	expectPress(t, m, "down", "", 61)

	// selecting the newest message counts, although it is already in view.
	m = jumped()
	expectPress(t, m, "up", "", 0)
	expectPress(t, m, "down", "", 0)
	expectPress(t, m, "down", "", 61)

	// away from the newest message and back again.
	m = jumped()
	for m.render(); m.seen != 0; m.render() {
		expectPress(t, m, "up", "", 0)
	}
	for m.render(); m.seen == 0; m.render() {
		expectPress(t, m, "down", "", 0)
	}
	expectPress(t, m, "down", "", 61)

	m = jumped()
	expectPress(t, m, "m", "", 61)
	echo(m, 1, 61)
	m.receive(post(62, 1, "bob"))
	expectPress(t, m, "down", "", 62)

	// a partial mark leaves unseen messages behind.
	m = jumped()
	expectPress(t, m, "up", "", 0)
	expectPress(t, m, "m", "", 60)
	echo(m, 1, 60)
	expectPress(t, m, "down", "", 61)
	m = jumped()
	for range 5 {
		expectPress(t, m, "up", "", 0)
	}
	expectPress(t, m, "m", "", 56)
	echo(m, 1, 56)
	expectPress(t, m, "down", "", 61)

	// a second answer does not hide the gap.
	m = jumped()
	key(m, "i")
	answer(t, m, 62)
	expectPress(t, m, "a", "a", 0)
	expectPress(t, m, "ctrl+k", "", 0)
}

func TestAnswerAfterSeeingEverythingMarks(t *testing.T) {
	// both unread messages were on screen.
	m := opened(t)
	key(m, "ctrl+u")
	m.render()
	m.active.draft, m.active.cursor = "hi", 2
	expectPress(t, m, "enter", "", 0)
	own := post(13, 1, "alice")
	own.Nonce = m.active.pending
	m.receive(own)
	expectPress(t, m, "a", "a", 13)

	// read down to a few messages before the end, which the jump then shows.
	m = unreadRoom(t)
	key(m, "esc")
	for range 40 {
		expectPress(t, m, "down", "", 0)
	}
	key(m, "i")
	if m.render(); m.seen != 0 {
		t.Fatal("newest message already in view")
	}
	answer(t, m, 61)
	expectPress(t, m, "a", "a", 61)
}

func TestLateHistoryKeepsNewerMessageUnread(t *testing.T) {
	late := func() *model {
		m := fixture(t)
		key(m, "enter")
		m.Update(m.active.historyAttempt)
		msg := post(13, 1, "bob")
		msg.Message.Text = "@alice urgent"
		m.receive(msg)
		return m
	}
	m := late()
	history(m)
	if m.active.latest != 13 || m.active.mentions != 2 {
		t.Fatalf("got latest %d and %d mentions", m.active.latest, m.active.mentions)
	}
	expectPress(t, m, "a", "a", 12)
	echo(m, 1, 12)
	if !m.active.unread() {
		t.Fatal("lost the unread mark")
	}
	// a fresh page brings the missing message. it is not requested in a loop.
	if !m.active.loading {
		t.Fatal("missing message not requested")
	}
	history(m)
	if m.active.loading {
		t.Fatal("requested the page again")
	}
	m.receive(session.Event{Type: "history", Channel: 1, Messages: []session.Message{post(13, 1, "bob").Message}})
	expectPress(t, m, "b", "b", 13)
	// a message deleted before the page arrived is gone.
	m = late()
	m.receive(session.Event{Type: "message-deleted", Channel: 1, ID: 13})
	history(m)
	if m.active.latest != 12 {
		t.Fatal("deleted message keeps the chat unread")
	}
	m = late()
	m.receive(post(14, 1, "bob"))
	m.receive(session.Event{Type: "message-deleted", Channel: 1, ID: 14})
	history(m)
	if m.active.latest != 13 {
		t.Fatal("lost the message before the deleted one")
	}
}

func TestPagingWhileLoadingKeepsTheStart(t *testing.T) {
	m := fixture(t)
	key(m, "enter")
	key(m, "esc")
	for range 6 {
		expectPress(t, m, "pgdown", "", 0)
	}
	m.receive(session.Event{Type: "history", Channel: 1, Messages: []session.Message{{ID: 10, Channel: 1, Author: "bob", Text: "old"}, {ID: 12, Channel: 1, Author: "bob", Text: "START" + strings.Repeat("\nrow", 80) + "\nFINISH"}}})
	if frame := m.render(); !strings.Contains(frame, "START") || strings.Contains(frame, "FINISH") {
		t.Fatal(frame)
	}
	expectPress(t, m, "pgdown", "", 0)
}

// tallRoom has a read chat with an own message selected, then a long message of
// which only the first rows fit below it.
func tallRoom(t *testing.T, rows int) *model {
	t.Helper()
	m := opened(t)
	echo(m, 1, 12)
	answer(t, m, 13)
	msg := post(14, 1, "bob")
	msg.Message.Text = strings.TrimSuffix(strings.Repeat("row\n", rows), "\n")
	m.receive(msg)
	m.render()
	if m.seen != 0 {
		t.Fatal("long message fits")
	}
	return m
}

func TestTallMessageShownOverSeveralFrames(t *testing.T) {
	m := tallRoom(t, 18)
	answer(t, m, 15)
	expectPress(t, m, "a", "a", 15)

	// rows between the two frames were never drawn.
	m = tallRoom(t, 40)
	answer(t, m, 15)
	expectPress(t, m, "a", "a", 0)

	// other wrapping or another text voids the first frame.
	for _, change := range []func(*model, session.Message){
		func(m *model, _ session.Message) { m.width = 70 },
		func(m *model, msg session.Message) {
			msg.Text = strings.ReplaceAll(msg.Text, "row", "new")
			m.receive(session.Event{Type: "message-edited", Message: msg})
		},
		func(m *model, msg session.Message) {
			msg.Text += "\nrow"
			m.active.messages[len(m.active.messages)-1] = msg
		},
	} {
		m = tallRoom(t, 18)
		expectPress(t, m, "h", "h", 0)
		expectPress(t, m, "enter", "", 0)
		change(m, m.active.messages[len(m.active.messages)-1])
		confirm(t, m, 15)
		expectPress(t, m, "a", "a", 0)
	}

	// paging through the selected message counts, skipping a part does not.
	for _, all := range []bool{true, false} {
		m = tallRoom(t, 60)
		key(m, "esc")
		key(m, "down")
		m.render()
		m.active.shown = 13 // selecting the newest message would settle it.
		if !all {
			m.active.offset = 30
		}
		m.receive(post(15, 1, "bob"))
		for range 6 {
			expectPress(t, m, "pgdown", "", 0)
		}
		m.render()
		if got := m.active.shown >= 14; got != all {
			t.Fatalf("paged all %t, recorded %t", all, got)
		}
	}
}

func TestMarkedUnreadElsewhereForgetsWhatWasShown(t *testing.T) {
	m := fixture(t)
	echo(m, 1, 60)
	key(m, "enter")
	m.open(m.rooms[1], compose)
	var batch []session.Message
	for id := int64(1); id <= 60; id++ {
		batch = append(batch, session.Message{ID: id, Channel: 1, Author: "bob", Text: "line"})
	}
	m.receive(session.Event{Type: "history", Channel: 1, Messages: batch})
	m.render()
	back := session.Event{Type: "read", Channel: 1, ReadID: 10, Back: true}
	m.receive(back)
	expectPress(t, m, "a", "a", 0)
	key(m, "esc")
	key(m, "end")
	expectPress(t, m, "end", "", 60)
	m.render()
	echo(m, 1, 60)
	m.receive(back)
	expectPress(t, m, "k", "", 0)

	// messages that are still in view count again.
	m = opened(t)
	expectPress(t, m, "a", "a", 12)
	echo(m, 1, 12)
	m.receive(back)
	expectPress(t, m, "a", "a", 12)
}

func TestSearchJumpPastUnseenMessages(t *testing.T) {
	m := unreadRoom(t)
	m.render()
	m.startFind()
	m.find.results = []session.Message{m.active.messages[56]}
	expectPress(t, m, "enter", "", 0)
	if m.render(); m.seen != 60 || m.active.current().ID != 57 {
		t.Fatal("expected the newest message in view")
	}
	for range 3 {
		expectPress(t, m, "down", "", 0)
	}
	expectPress(t, m, "down", "", 60)
}

func TestKeyBeforeAnAnswerDoesNotPassTheGap(t *testing.T) {
	m := unreadRoom(t)
	key(m, "esc")
	expectPress(t, m, "down", "", 0)
	key(m, "i")
	answer(t, m, 61)
	expectPress(t, m, "a", "a", 0)
}

func TestOwnMessagesLeaveNoGap(t *testing.T) {
	m := opened(t)
	m.render()
	for id := int64(13); id <= 40; id++ {
		m.receive(post(id, 1, "alice"))
	}
	answer(t, m, 41)
	expectPress(t, m, "a", "a", 41)
}
