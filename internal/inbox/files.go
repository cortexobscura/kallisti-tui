package inbox

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

type filePrompt struct {
	path          string
	cursor, index int
	message       session.Message
	waiting       bool
	cancel        context.CancelFunc
}

type tokenTimeout struct{ prompt *filePrompt }
type fileResult struct {
	prompt *filePrompt
	upload session.Upload
	err    error
}

func (r *room) hasDraft() bool { return r.draft != "" || len(r.files) > 0 }

func fileLabel(u session.Upload) string {
	return fmt.Sprintf("%s · %d bytes · %s", oneLine(u.Name), u.Size, oneLine(u.Type))
}

func (m *model) startFile(upload bool) {
	p := &filePrompt{}
	if upload {
		if m.chat.Initial.UploadMax <= 0 || m.chat.Initial.MaxUploads <= 0 {
			m.notice = "Uploads unavailable"
			return
		}
		if len(m.active.files) >= m.chat.Initial.MaxUploads {
			m.notice = "Attachment limit reached · Ctrl+X removes last"
			return
		}
	} else {
		p.message = m.active.current()
		if len(p.message.Uploads) == 0 {
			m.notice = "No attachments"
			return
		}
	}
	m.notice = ""
	m.file = p
}

func (m *model) closeFile() {
	if m.file != nil && m.file.cancel != nil {
		m.file.cancel()
	}
	m.file = nil
}

func (m *model) fileKey(key, text string) tea.Cmd {
	p := m.file
	if key == "esc" {
		m.closeFile()
		m.notice = ""
		return nil
	}
	if p.waiting || p.cancel != nil {
		return nil
	}
	m.notice = ""
	switch key {
	case "up", "down":
		if n := len(p.message.Uploads); n > 1 {
			step := 1
			if key == "up" {
				step = -1
			}
			p.index = (p.index + n + step) % n
			p.path, p.cursor = "", 0
		}
	case "enter":
		if strings.TrimSpace(p.path) == "" {
			m.notice = "Enter a file path"
			return nil
		}
		if len(p.message.Uploads) > 0 {
			return m.transfer("")
		}
		p.waiting = true
		return tea.Batch(m.write((*session.Chat).RequestUpload), tea.Tick(10*time.Second, func(time.Time) tea.Msg { return tokenTimeout{p} }))
	default:
		if clean(text) != text || strings.Contains(text, "\n") || key == "ctrl+j" || key == "alt+enter" {
			m.notice = "Enter one plain path"
			return nil
		}
		value, cursor, ok := editText(p.path, p.cursor, key, text)
		if !ok {
			m.notice = "Path too long"
			return nil
		}
		p.path, p.cursor = value, cursor
	}
	return nil
}

func (m *model) fileEvent(e session.Event) tea.Cmd {
	p := m.file
	if p == nil {
		return nil
	}
	if p.waiting {
		if e.Type == "upload-token" && e.Token != "" {
			p.waiting = false
			return m.transfer(e.Token)
		}
		if e.Type == "error" && e.Nonce == "" {
			m.closeFile()
		}
	}
	if id := p.message.ID; id != 0 && ((e.Type == "message-edited" && e.Message.ID == id) || ((e.Type == "message-deleted" || e.Type == "messages-deleted") && (e.ID == id || slices.Contains(e.IDs, id)))) {
		m.closeFile()
		m.notice = "Message changed · select the file again"
	}
	return nil
}

func (m *model) transfer(token string) tea.Cmd {
	p, c := m.file, m.chat
	ctx, cancel := context.WithCancel(m.ctx)
	p.cancel = cancel
	return func() tea.Msg {
		defer cancel()
		result := fileResult{prompt: p}
		path := p.path
		if strings.HasPrefix(path, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				result.err = fmt.Errorf("home directory unavailable")
				return result
			}
			path = filepath.Join(home, path[2:])
		}
		if len(p.message.Uploads) > 0 {
			result.err = c.Download(ctx, p.message.Uploads[p.index], path)
		} else {
			result.upload, result.err = c.Upload(ctx, token, path)
		}
		return result
	}
}

func (m *model) finishFile(v fileResult) {
	if m.file != v.prompt {
		return
	}
	m.closeFile()
	if v.err != nil {
		retry := *v.prompt
		retry.cancel = nil
		m.file = &retry
		m.notice = oneLine(v.err.Error())
		return
	}
	if v.upload.Key != "" {
		m.active.files = append(m.active.files, v.upload)
		m.notice = "Uploaded · Enter send · Ctrl+X remove last"
	} else {
		m.notice = "Saved " + oneLine(v.prompt.path)
	}
}

func (m *model) fileFooter(w int) (string, string) {
	p := m.file
	label, hint := "Upload › ", "Enter upload to server · Esc cancel"
	if len(p.message.Uploads) > 0 {
		label = "Save as › "
		hint = fmt.Sprintf("↑↓ %d/%d · Enter save · %s", p.index+1, len(p.message.Uploads), fileLabel(p.message.Uploads[p.index]))
	}
	if p.waiting || p.cancel != nil {
		hint = "Transferring… · Esc cancel"
	} else if m.notice != "" {
		hint = m.notice
	}
	before := p.path[:p.cursor]
	return label + ansi.TruncateLeft(before, max(0, ansi.StringWidth(before)-w+12), "…") + "▏" + p.path[p.cursor:], hint
}
