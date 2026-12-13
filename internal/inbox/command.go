package inbox

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

const quitCommand = "/quit"

// only explicit keystrokes can form a command. keep the inbox slash search
// live and leave existing drafts, arbitrary messages and pasted text alone.
func (m *model) slash(key string) (bool, tea.Cmd) {
	overlay := m.chat == nil || m.voice.panel || m.help || m.mode == browse
	if m.command == "" {
		if !overlay {
			switch m.mode {
			case list:
				m.mode = search
				m.query = ""
				m.index = 0
			case search:
				if m.query != "" {
					return false, nil
				}
			case compose:
				if m.active.draft != "" {
					return false, nil
				}
			}
		}
		m.command = "/"
		return true, nil
	}
	prefix := m.command
	m.command = ""
	switch key {
	case "enter":
		if prefix == quitCommand {
			m.voice.close()
			return true, tea.Quit
		}
	case "esc":
		return overlay || m.mode == compose, nil
	case "backspace":
		prefix = prefix[:len(prefix)-1]
		m.command = prefix
		if !overlay && m.mode == search {
			m.query = strings.TrimPrefix(prefix, "/")
		}
		return true, nil
	default:
		if len(key) == 1 && strings.HasPrefix(quitCommand, prefix+key) {
			m.command = prefix + key
			if !overlay && m.mode == search {
				m.query = m.command[1:]
			}
			return true, nil
		}
	}
	if overlay {
		// a mistyped command must never toggle the mic or confirm a handoff.
		return key != "ctrl+g" && key != "ctrl+v" && key != "ctrl+k", nil
	}
	if m.mode == compose {
		m.edit("", prefix)
		if prefix == "/" && key == "/" {
			return true, nil
		}
	}
	return false, nil
}
