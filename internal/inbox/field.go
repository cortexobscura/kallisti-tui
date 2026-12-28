package inbox

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// caret marks the cell under the cursor. reverse video takes no room, needs no
// color and stays on its character however wide the terminal draws it.
func caret(s string) string { return "\x1b[7m" + s + "\x1b[27m" }

// field draws a one-line input in at most w cells, its label included. the
// text only moves when the cursor would leave the visible part, so callers keep
// the returned scroll offset for the next frame.
func field(label, value string, cursor, scroll, w int) (string, int) {
	inline := func(s string) string { return strings.ReplaceAll(s, "\n", "↵ ") }
	text := inline(value)
	cursor = len(inline(value[:cursor]))
	w -= ansi.StringWidth(label)

	// past the text the cursor sits on an empty cell, which is always reserved.
	at, size, total := -1, 1, 0
	for rest := text; rest != ""; {
		g, n := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		rest = rest[len(g):]
		if at < 0 && n > 0 && len(text)-len(rest) > cursor {
			at, size = total, n
		}
		total += n
	}
	if at < 0 {
		at = total
	}
	// keep the cursor clear of the ellipsis on either side.
	scroll = max(scroll, min(at+size, total)+1-w)
	scroll = max(0, min(scroll, at-1, total+1-w))

	var b strings.Builder
	b.WriteString(label)
	first, end := 0, scroll+w
	if scroll > 0 {
		b.WriteString("…")
		first = scroll + 1
	}
	pos := 0
	for rest := text; rest != ""; {
		g, n := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		rest = rest[len(g):]
		start := pos
		pos += n
		if start < first {
			// a wide character cut in half leaves a blank.
			b.WriteString(strings.Repeat(" ", max(0, pos-first)))
			continue
		}
		if total > end && pos >= end {
			b.WriteString(strings.Repeat(" ", end-1-start) + "…")
			break
		}
		if start == at && n > 0 {
			g = caret(g)
		}
		b.WriteString(g)
	}
	if at == total {
		b.WriteString(caret(" "))
	}
	return b.String(), scroll
}
