package inbox

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

var wrapValues = map[string]string{
	"plain":     "the quick brown fox jumps over the lazy dog",
	"keycaps":   strings.Repeat("1️⃣", 30) + "end",
	"keys":      "press #️⃣ then *️⃣ then 0️⃣ and wait for the tone, then 9️⃣9️⃣9️⃣ end",
	"flags":     strings.Repeat("🇩🇪🇯🇵", 12) + "a🇫🇷b",
	"joined":    strings.Repeat("👩‍👩‍👧x👍🏽❤️🏳️‍🌈", 8),
	"combining": strings.Repeat("e\u0301a\u0308\u0323o", 20) + "1\u0301\u20e3",
	"wide":      strings.Repeat("漢字a", 15),
	"styled":    "**bold 1️⃣** _slanted 2️⃣_ `code 3️⃣` ~~gone 4️⃣~~ \x1b[1;31mred 5️⃣\x1b[0m end",
	"links":     "[step 1️⃣](https://example.org/1️⃣/a?b=c#d) https://example.org/a/long/path/2️⃣ \x1b]8;;https://example.org\x07three 3️⃣\x1b]8;;\x07 end",
	"rows":      "1️⃣ first\n\n2️⃣ second 2️⃣2️⃣2️⃣2️⃣2️⃣2️⃣2️⃣2️⃣\n3️⃣",
	"mixed":     strings.Repeat("a1️⃣漢🇩🇪👩‍🚀e\u0301 ", 10),
}

func TestWrapKeepsEveryCharacter(t *testing.T) {
	for name, value := range wrapValues {
		t.Run(name, func(t *testing.T) {
			m := fixture(t)
			msg := session.Message{ID: 11, Channel: 1, Author: "bob", Text: value}
			// no wide character fits in one cell.
			for w := 2; w <= 90; w++ {
				rows := m.messageLines(msg, w)[1:]
				for _, row := range rows {
					if got := ansi.StringWidth(row); got > w {
						t.Fatalf("row is %d cells wide, expected at most %d: %q", got, w, row)
					}
				}
				want := strings.ReplaceAll(clean(value), "\n", "")
				if got := strings.Join(rows, ""); got != want {
					t.Fatalf("width %d\ngot  %q\nwant %q", w, got, want)
				}
			}
		})
	}
}

func solid(s string) string { return strings.Join(strings.Fields(s), "") }

// checkShown looks for the whole value on the rendered screen, past the list
// and the bar beside a selected message.
func checkShown(t *testing.T, m *model, value string) {
	t.Helper()
	m.height = 200
	for _, w := range []int{16, 17, 18, 19, 23, 40, 81, 82, 83, 120} {
		m.width = w
		var shown strings.Builder
		for _, row := range strings.Split(ansi.Strip(m.render()), "\n") {
			if got := ansi.StringWidth(row); got != w {
				t.Fatalf("row is %d cells wide, expected %d: %q", got, w, row)
			}
			if i := strings.LastIndex(row, "│"); i >= 0 {
				row = row[i+len("│"):]
			}
			shown.WriteString(row)
		}
		if !strings.Contains(solid(shown.String()), solid(clean(value))) {
			t.Fatalf("text missing at width %d:\n%s", w, m.render())
		}
	}
}

func TestWrappedTextIsOnScreen(t *testing.T) {
	for name, value := range wrapValues {
		msg := func(channel int64) session.Message {
			return session.Message{ID: 90, Channel: channel, Author: "bob", Text: value}
		}
		show := func(m *model, channel int64, msg session.Message) {
			m.receive(session.Event{Type: "history", Channel: channel, Messages: []session.Message{msg}})
		}
		t.Run("message/"+name, func(t *testing.T) {
			m := fixture(t)
			m.open(m.rooms[1], browse)
			show(m, 1, msg(1))
			checkShown(t, m, value)
		})
		t.Run("reply/"+name, func(t *testing.T) {
			m := fixture(t)
			m.open(m.rooms[1], browse)
			reply := msg(1)
			reply.Reply = &session.Quote{Author: "mia", Text: strings.Repeat("9️⃣", 60)}
			show(m, 1, reply)
			checkShown(t, m, value)
		})
		t.Run("thread/"+name, func(t *testing.T) {
			m := fixture(t)
			m.open(m.rooms[1], browse)
			history(m)
			m.receive(session.Event{Type: "thread", Thread: session.Thread{ID: 40, Channel: 1, Start: 11, Name: "plans", Quote: &session.Quote{Author: "mia", Text: strings.Repeat("9️⃣", 60)}}})
			m.open(m.rooms[40], browse)
			show(m, 40, msg(40))
			checkShown(t, m, value)
		})
		t.Run("voice chat/"+name, func(t *testing.T) {
			m := joinedChat(t)
			m.receive(session.Event{Type: "voice-chat", Voice: 1, Channel: 77})
			show(m, 77, msg(77))
			checkShown(t, m, value)
		})
		t.Run("search/"+name, func(t *testing.T) {
			m := fixture(t)
			m.find = messageFinder{open: true, results: []session.Message{msg(1)}}
			checkShown(t, m, value)
		})
		t.Run("text file/"+name, func(t *testing.T) {
			m := fixture(t)
			m.open(m.rooms[1], browse)
			file := msg(1)
			file.Uploads = []session.Upload{{Name: "notes.txt", Type: "text/plain"}}
			show(m, 1, file)
			m.file = &filePrompt{message: file, viewer: &mediaViewer{text: clean(value)}}
			checkShown(t, m, value)
		})
	}
}

func TestLeadingMarksDoNotPushTextOut(t *testing.T) {
	letters := strings.Repeat("a", 40)
	for _, mark := range []string{"\ufe0f", "\ufe0f\u20e3", "\u20e3", "\u0301"} {
		m := fixture(t)
		m.open(m.rooms[1], browse)
		text := mark + letters + "\n" + mark + letters
		m.receive(session.Event{Type: "history", Channel: 1, Messages: []session.Message{{ID: 90, Channel: 1, Author: "bob", Text: text}}})
		checkShown(t, m, strings.ReplaceAll(text, "\ufe0f", ""))
	}
}

func TestWrapKeepsFileNamesAndReactions(t *testing.T) {
	m := fixture(t)
	name := strings.Repeat("1️⃣", 20) + ".txt"
	msg := session.Message{ID: 11, Channel: 1, Author: "bob", Uploads: []session.Upload{{Name: name, Type: "text/plain"}}}
	var counts string
	for i := range 10 {
		emoji := fmt.Sprintf("%d️⃣", i)
		msg.Reactions = append(msg.Reactions, session.Reaction{Emoji: emoji, Users: []string{"mia"}})
		counts += emoji + "1"
	}
	want := solid("▸ " + fileLabel(msg.Uploads[0]) + counts)
	for w := 2; w <= 60; w++ {
		rows := m.messageLines(msg, w)[1:]
		for _, row := range rows {
			if got := ansi.StringWidth(row); got > w {
				t.Fatalf("row is %d cells wide, expected at most %d: %q", got, w, row)
			}
		}
		if got := solid(strings.Join(rows, "")); got != want {
			t.Fatalf("width %d\ngot  %q\nwant %q", w, got, want)
		}
	}
}

// the composer scrolls its one line, so every character has to pass under the
// cursor in full.
func TestComposerShowsEveryCharacter(t *testing.T) {
	for name, value := range wrapValues {
		value = clean(value)
		for _, w := range []int{16, 17, 23, 40} {
			scroll := 0
			for pos := 0; pos < len(value); {
				g, n := ansi.FirstGraphemeCluster(value[pos:], ansi.GraphemeWidth)
				var row string
				row, scroll = field("> ", value, pos, scroll, w)
				if ansi.StringWidth(row) > w {
					t.Fatalf("%s: input wider than %d: %q", name, w, row)
				}
				if n > 0 && !strings.Contains(fit(row, w), caret(g)) {
					t.Fatalf("%s: lost %q at width %d: %q", name, g, w, row)
				}
				pos += len(g)
			}
		}
	}
}
