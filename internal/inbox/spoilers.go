package inbox

import (
	"regexp"
	"strings"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// match across lines before wrapping. a server-truncated quote may have
// lost the closing delimiter, so conceal the remaining suffix too.
var spoilerSpan = regexp.MustCompile(`(?s)\|\|[^|].*?\|\|`)

func concealed(text string) string {
	if !strings.Contains(text, "||") {
		return text
	}
	return spoilerSpan.ReplaceAllString(text, "[spoiler]")
}

var clippedSpan = regexp.MustCompile(`(?s)(^|[^|])\|\|[^|].*$`)

func concealedPreview(text string) string {
	return clippedSpan.ReplaceAllString(concealed(text), "${1}[spoiler]")
}

func spoilerFile(u session.Upload) bool {
	return u.Spoiler || strings.HasPrefix(u.Name, "SPOILER_")
}

func (p *filePrompt) hidden() bool {
	return len(p.message.Uploads) > 0 && !p.revealed && spoilerFile(p.message.Uploads[p.index])
}

func (m *model) toggleSpoilers(id int64) {
	if m.revealed == id {
		m.revealed = 0
	} else {
		m.revealed = id
	}
}
