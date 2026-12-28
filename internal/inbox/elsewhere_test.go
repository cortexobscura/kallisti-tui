package inbox

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func header(m *model) string {
	line, _, _ := strings.Cut(m.render(), "\n")
	return ansi.Strip(line)
}

func expectHeader(t *testing.T, m *model, want string) {
	t.Helper()
	got := header(m)
	if !strings.Contains(got, want) {
		t.Fatalf("got header %q, expected %q", got, want)
	}
	if ansi.StringWidth(got) != m.width {
		t.Fatalf("header %q is %d cells wide, expected %d", got, ansi.StringWidth(got), m.width)
	}
}

func expectQuiet(t *testing.T, m *model) {
	t.Helper()
	if got := header(m); strings.Contains(got, "unread") || strings.Contains(got, "•") {
		t.Fatalf("unexpected count in header %q", got)
	}
}

// visit opens a conversation in a terminal too narrow for the list.
func visit(t *testing.T, id int64, width int) *model {
	t.Helper()
	m := fixture(t)
	m.width = width
	m.open(m.rooms[id], browse)
	return m
}

func TestHiddenListCountsUnreadElsewhere(t *testing.T) {
	for _, width := range []int{81, 80, 60, 40, 30} {
		m := visit(t, 2, width)
		expectHeader(t, m, "#chat  1 unread · @1 ")
		m.mode = compose
		expectHeader(t, m, "To #chat  1 unread · @1 ")
		// the open conversation does not count.
		expectHeader(t, visit(t, 1, width), "#work  1 unread ")
	}
	expectHeader(t, visit(t, 2, 80), "alice · example.org ")
}

func TestHiddenListCountFollowsEvents(t *testing.T) {
	m := visit(t, 2, 40)
	m.receive(post(20, 2, "bob"))
	expectHeader(t, m, "1 unread · @1 ")
	m.receive(post(21, 3, "mia"))
	expectHeader(t, m, "2 unread · @2 ")
	m.receive(session.Event{Type: "read", Channel: 1, ReadID: 12})
	expectHeader(t, m, "1 unread · @1 ")
	m.receive(session.Event{Type: "read", Channel: 3, ReadID: 21})
	expectQuiet(t, m)
	m.receive(post(22, 1, "bob"))
	expectHeader(t, m, "1 unread ")
	if strings.Contains(header(m), "@") {
		t.Fatal("ordinary message counted as a mention")
	}
	m.receive(session.Event{Type: "channels", Channels: []session.Channel{{ID: 2, Name: "chat"}}})
	expectQuiet(t, m)
}

func TestHiddenListCountFollowsResize(t *testing.T) {
	m := visit(t, 2, 82)
	for _, width := range []int{82, 81, 82, 16, 200} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		if width >= 82 {
			expectQuiet(t, m)
			row(t, m, "#work @1")
		} else {
			expectHeader(t, m, "@1")
		}
	}
}

func TestHiddenListCountAfterReconnect(t *testing.T) {
	m := visit(t, 2, 40)
	next := fixture(t).chat
	next.Initial.Reads = map[int64]int64{1: 12, 2: 7}
	next.Initial.Summary = []session.Summary{{Channel: 1, Latest: 12}, {Channel: 2, Latest: 30}, {Channel: 3, Latest: 31, Mentions: 1}}
	m.interrupt(session.ErrDisconnected)
	expectQuiet(t, m)
	m.restore(connected{chat: next})
	expectHeader(t, m, "#chat  1 unread · @1 ")
}

func TestHiddenListCountFitsAnyTitle(t *testing.T) {
	for _, name := range []string{strings.Repeat("long", 40), strings.Repeat("漢字", 40), strings.Repeat("1️⃣", 40), strings.Repeat("👩‍🚀🎉", 40), "e\u0301" + strings.Repeat("ж", 90)} {
		for _, plain := range []bool{true, false} {
			for width := 16; width < 82; width++ {
				m := visit(t, 2, width)
				m.plain = plain
				m.active.name = "#" + name
				m.rooms[1].mentions = 1234
				want := "1 unread · @1234 "
				if width < 30 {
					want = "•1 @1234 "
				}
				expectHeader(t, m, "…  "+want)
				m.height = 7
				expectHeader(t, m, want)
			}
		}
	}
}

func TestHiddenListCountsWhatTheListMarks(t *testing.T) {
	m := visit(t, 2, 80)
	m.receive(session.Event{Type: "read", Channel: 1, ReadID: 12})
	expectQuiet(t, m)
	thread := session.Thread{ID: 40, Channel: 1, Start: 11, Name: "plans"}
	m.receive(session.Event{Type: "thread", Thread: thread})
	m.receive(post(20, 40, "bob"))
	expectQuiet(t, m)
	m.receive(session.Event{Type: "follows", Follows: []int64{40}})
	expectHeader(t, m, "1 unread ")
	// a voice room chat counts once the program knows it.
	stored := m.add(50, "Voice · lounge", false)
	m.voice.stored = stored
	m.receive(post(21, 50, "bob"))
	expectHeader(t, m, "2 unread ")
	m.dropVoiceChat()
	expectHeader(t, m, "1 unread ")
}

func TestHiddenListCountRespectsBlocks(t *testing.T) {
	m := visit(t, 2, 80)
	m.blocks["mia"] = true
	expectHeader(t, m, "1 unread · @1? ")
	m.receive(session.Event{Type: "read", Channel: 1, ReadID: 12})
	m.receive(post(20, 3, "mia"))
	expectHeader(t, m, "1 unread ")
	if strings.Contains(header(m), "@") {
		t.Fatal("blocked direct message counted as a mention")
	}
}

func TestHiddenListCountShowsDirectWithoutMentions(t *testing.T) {
	m := visit(t, 2, 40)
	m.receive(session.Event{Type: "read", Channel: 1, ReadID: 12})
	m.receive(post(20, 3, "mia"))
	m.receive(session.Event{Type: "read", Channel: 3, ReadID: 20})
	// marked unread again on another device.
	m.receive(session.Event{Type: "read", Channel: 3, ReadID: 19, Back: true})
	expectHeader(t, m, "1 unread · @1 ")
}

func TestHiddenListCountKeepsAuthorTag(t *testing.T) {
	m := visit(t, 2, 40)
	m.active.messages = []session.Message{{ID: 7, Channel: 2, Author: strings.Repeat("界", 40)}}
	m.active.reply, m.mode = 7, compose
	expectHeader(t, m, " [unverified] ")
	expectHeader(t, m, "1 unread · @1 ")
	m.width = 16
	expectHeader(t, m, " [unverified] ")
	expectQuiet(t, m)
}

func TestHiddenListCountStandsOutForMentions(t *testing.T) {
	m := visit(t, 2, 80)
	m.plain = false
	if !strings.Contains(m.render(), "\x1b["+highlight+"m1 unread · @1") {
		t.Fatal("mention count is not highlighted")
	}
	m.plain = true
	if strings.Contains(m.render(), "\x1b") {
		t.Fatal("count is styled without colour")
	}
}
