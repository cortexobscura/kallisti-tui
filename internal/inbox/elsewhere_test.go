package inbox

import (
	"fmt"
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

func TestHiddenListCountLeavesTheName(t *testing.T) {
	unverified := session.Message{ID: 7, Channel: 2, Author: "eve", Text: "sample"}
	webhook := unverified
	webhook.Webhook = 42
	kinds := []struct {
		prefix   string
		focus    mode
		reply    *session.Message
		readOnly bool
	}{
		{prefix: " ", focus: browse},
		{prefix: " To ", focus: compose},
		{prefix: " Read-only · ", focus: browse, readOnly: true},
		{prefix: " [webhook] To ", focus: compose, reply: &webhook},
		{prefix: " [unverified] To ", focus: compose, reply: &unverified},
	}
	names := []string{"chat", "announcements", strings.Repeat("long", 40), strings.Repeat("漢字", 40), strings.Repeat("1️⃣", 40), strings.Repeat("👩‍🚀🎉", 40), "e\u0301" + strings.Repeat("ж", 90)}
	for _, kind := range kinds {
		for _, name := range names {
			for _, mentions := range []int{1, 1234} {
				for width := 16; width < 82; width++ {
					m := visit(t, 2, width)
					r := m.active
					r.name = "#" + name
					m.rooms[1].mentions = mentions
					m.mode = kind.focus
					if kind.reply != nil {
						r.messages, r.reply = []session.Message{*kind.reply}, kind.reply.ID
					}
					if kind.readOnly {
						r.mirror = 9
						m.restrictions = []session.Restriction{{Channel: 9}}
					}
					full, short := fmt.Sprintf("1 unread · @%d ", mentions), fmt.Sprintf("•1 @%d ", mentions)
					// the gap and the count, then an ellipsis when something is cut.
					whole := kind.prefix + r.name
					room := func(count string) int { return width - ansi.StringWidth(count) - 2 }
					least := kind.prefix + strings.TrimSuffix(shorten(r.name, 9), "…")
					got := header(m)
					expectHeader(t, m, kind.prefix[:min(len(kind.prefix), 13)])
					switch {
					case strings.Contains(got, full):
						if !strings.HasPrefix(got, whole) {
							t.Fatalf("width %d: full count cut the name: %q", width, got)
						}
					case strings.Contains(got, short):
						if !strings.HasPrefix(got, least) {
							t.Fatalf("width %d: short count cut too much: %q", width, got)
						}
						if ansi.StringWidth(whole)+1 <= room(full) {
							t.Fatalf("width %d: full count fits: %q", width, got)
						}
					default:
						if ansi.StringWidth(least)+1 <= room(short) {
							t.Fatalf("width %d: lost the count: %q", width, got)
						}
						if want := strings.TrimRight(fit(whole, width-1), "… "); !strings.HasPrefix(got, want) {
							t.Fatalf("width %d: cut without a count: %q", width, got)
						}
					}
					if width >= 40 && !strings.Contains(got, fmt.Sprintf("@%d ", mentions)) {
						t.Fatalf("width %d: no count: %q", width, got)
					}
					m.plain, m.height = false, 7
					if again := header(m); again != got {
						t.Fatalf("width %d: colour changed %q to %q", width, got, again)
					}
				}
			}
		}
	}
}

func TestAttachmentViewerCountsUnreadElsewhere(t *testing.T) {
	m := visit(t, 2, 80)
	m.receive(session.Event{Type: "history", Channel: 2, Messages: []session.Message{{ID: 7, Channel: 2, Author: "bob", Verified: true, Uploads: []session.Upload{{Name: "notes"}}}}})
	key(m, "o")
	if m.file == nil || m.file.viewer == nil {
		t.Fatal("viewer is not open")
	}
	for _, width := range []int{200, 100, 82, 81, 40} {
		m.width = width
		expectHeader(t, m, "Attachment 1/1 · notes")
		expectHeader(t, m, "@1 ")
	}
	m.width = 82
	expectHeader(t, m, "  1 unread · @1 ")
	key(m, "esc")
	expectQuiet(t, m)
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
