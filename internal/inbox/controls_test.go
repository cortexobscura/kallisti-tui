package inbox

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// some terminals run c1 characters, also as utf-8, like the escape sequences
// they stand for. follow them from other users through our view to the terminal.
func TestHostileTextNeverReachesTheTerminal(t *testing.T) {
	hostile := func(name string) string {
		return name + "\u009b2J\u009d0;pwned\u009c\u0090q\u0085\x9b31m\x9d0;raw\x9c\x1b]0;esc\x07\x1b[2J" + name
	}
	m := fixture(t)
	key(m, "enter")
	m.receive(session.Event{Type: "history", Channel: 1, Messages: []session.Message{{
		ID: 11, Channel: 1, Author: hostile("author"), Text: hostile("text"),
		Uploads: []session.Upload{{Name: hostile("file"), Type: hostile("type"), Description: hostile("about"), Size: 1}},
	}}})
	m.active.name = hostile("room")
	m.width, m.height = 200, 30

	safe := func(where, out string) {
		t.Helper()
		for _, name := range []string{"author", "text", "file", "type", "about", "room"} {
			if !strings.Contains(out, name) {
				t.Errorf("%s: %s is not shown", where, name)
			}
		}
		for _, r := range out {
			if r >= 0x80 && r < 0xa0 {
				t.Errorf("%s: control character %U", where, r)
			}
		}
		if !strings.Contains(out, "\ufffd") || strings.ToValidUTF8(out, "") != out {
			t.Errorf("%s: raw 8-bit bytes were not replaced", where)
		}
		for _, command := range []string{"\x1b]0;", "\x1b[31m", "\a"} {
			if strings.Contains(out, command) {
				t.Errorf("%s: terminal command %q", where, command)
			}
		}
	}
	view := m.View().Content
	safe("view", view)
	if strings.Contains(withoutCaret(view), "\x1b") {
		t.Error("view: escape character")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	_, err := tea.NewProgram(still{m.View()}, tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(&out),
		tea.WithWindowSize(m.width, m.height), tea.WithEnvironment([]string{"TERM=xterm-256color"}), tea.WithoutSignals()).Run()
	if err != nil {
		t.Fatal(err)
	}
	safe("terminal", out.String())
}

// still draws one view and quits.
type still struct{ view tea.View }

func (s still) Init() tea.Cmd                       { return tea.Quit }
func (s still) Update(tea.Msg) (tea.Model, tea.Cmd) { return s, nil }
func (s still) View() tea.View                      { return s.view }
