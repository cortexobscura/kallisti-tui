package inbox

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

var fieldValues = map[string]string{
	"empty":        "",
	"plain":        "the weird thing",
	"wide":         "a漢字b",
	"emoji":        "a👩‍👩‍👧b👍🏽c❤️d🇩🇪",
	"combined":     "cafe\u0301 a\u200bb",
	"lone mark":    "one\n\u0301two",
	"several rows": "one\n\ntwo\n",
}

// tests that forbid terminal controls let only the cursor through.
func withoutCaret(s string) string {
	return strings.NewReplacer("\x1b[7m", "", "\x1b[27m", "").Replace(s)
}

func inputRow(m *model) string {
	rows := strings.Split(m.render(), "\n")
	return rows[len(rows)-2]
}

// steps through a whole input and wants the same text in the same cells at
// every cursor position.
func checkStill(t *testing.T, m *model, value string) {
	t.Helper()
	key(m, "end")
	want := ansi.Strip(inputRow(m))
	for range len(value) + 1 {
		row := inputRow(m)
		if got := ansi.Strip(row); got != want || ansi.StringWidth(row) != m.width {
			t.Fatalf("text moved with the cursor:\nend  %q\nhere %q", want, got)
		}
		key(m, "left")
	}
	for range len(value) + 1 {
		if row := inputRow(m); strings.Count(row, "\x1b[7m") != 1 || strings.Contains(row, "\x1b[7m\x1b[27m") {
			t.Fatalf("want one visible cursor: %q", row)
		}
		key(m, "right")
	}
}

func TestCursorDoesNotMoveText(t *testing.T) {
	for name, value := range fieldValues {
		t.Run(name, func(t *testing.T) {
			m := fixture(t)
			m.width, m.height = 60, 12
			key(m, "enter")
			history(m)
			m.mode = compose
			m.active.draft, m.active.cursor = value, len(value)
			checkStill(t, m, value)

			for _, action := range []string{"t", "e"} {
				m.action = &messageAction{key: action, value: value, cursor: len(value)}
				checkStill(t, m, value)
			}
			m.action = nil
			m.file = &filePrompt{path: value, cursor: len(value)}
			checkStill(t, m, value)
		})
	}
}

func TestCursorMarksCharacterUnderIt(t *testing.T) {
	for _, tc := range []struct {
		value  string
		cursor int
		want   string
	}{
		{"", 0, "> [ ]"},
		{"weird", 5, "> weird[ ]"},
		{"weird", 3, "> wei[r]d"},
		{"weird", 0, "> [w]eird"},
		{"a漢b", 1, "> a[漢]b"},
		{"a👩‍👩‍👧b", 1, "> a[👩‍👩‍👧]b"},
		{"cafe\u0301s", 3, "> caf[e\u0301]s"},
		{"a\nb", 1, "> a[↵] b"},
		{"a\nb", 2, "> a↵ [b]"},
		{"a\n", 2, "> a↵ [ ]"},
	} {
		got, _ := field("> ", tc.value, tc.cursor, 0, 40)
		got = strings.NewReplacer("\x1b[7m", "[", "\x1b[27m", "]").Replace(got)
		if got != tc.want {
			t.Errorf("%q at %d: got %q, want %q", tc.value, tc.cursor, got, tc.want)
		}
	}
}

func TestFieldScrollsOnlyAtTheEdges(t *testing.T) {
	const w = 16
	for name, value := range map[string]string{
		"plain": "abcdefghijklmnopqrstuvwxyz0123456789",
		"mixed": strings.Repeat("a漢e\u0301👩‍👩‍👧\nz", 6),
		"exact": "abcdefghijklmn",
	} {
		t.Run(name, func(t *testing.T) {
			cursor, scroll := len(value), 0
			last, still := "", 0
			step := func(move string) {
				var line string
				before := scroll
				line, scroll = field("> ", value, cursor, scroll, w)
				if ansi.StringWidth(line) > w || strings.Count(line, "\x1b[7m") != 1 || strings.Contains(line, "\x1b[7m…") {
					t.Fatalf("cursor %d scroll %d: %q", cursor, scroll, line)
				}
				if again, s := field("> ", value, cursor, scroll, w); again != line || s != scroll {
					t.Fatalf("drawing again moved %q to %q", line, again)
				}
				// the empty cell after the text is only drawn under the cursor.
				text := strings.TrimRight(ansi.Strip(line), " ")
				if last != "" && scroll == before {
					still++
					if text != last {
						t.Fatalf("text moved without scrolling: %q to %q", last, text)
					}
				}
				last = text
				_, cursor, _ = editText(value, cursor, move, "")
			}
			for cursor > 0 {
				step("left")
			}
			for cursor < len(value) {
				step("right")
			}
			step("end")
			if still < 5 {
				t.Fatalf("text scrolled on nearly every move, still for %d", still)
			}
		})
	}
	// text that fits again is shown from its start.
	if line, scroll := field("> ", "ab", 2, 30, w); scroll != 0 || !strings.HasPrefix(line, "> ab") {
		t.Fatal(line, scroll)
	}
}

func TestLongSearchKeepsCursorVisible(t *testing.T) {
	m := fixture(t)
	m.width, m.height = 40, 12
	query := strings.Repeat("x", 80) + "end"
	m.mode, m.query = search, query
	if row := strings.Split(m.render(), "\n")[0]; !strings.Contains(row, "end\x1b[7m \x1b[27m") {
		t.Fatalf("%q", row)
	}
	m.find.open, m.find.query = true, query
	if row := strings.Split(m.render(), "\n")[0]; !strings.Contains(row, "end\x1b[7m \x1b[27m") {
		t.Fatalf("%q", row)
	}
}
