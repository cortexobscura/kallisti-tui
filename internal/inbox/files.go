package inbox

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

type filePrompt struct {
	revealed      bool
	viewer        *mediaViewer
	search        *fileSearch
	matches       []string
	status        string
	listed        string // directory part the matches were found under
	exact         bool
	moved         bool // the user chose the selected row
	submit        bool // enter is waiting for the search
	path          string
	cursor, index int
	scroll        int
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
	return fmt.Sprintf("%s · %s · %s", oneLine(u.Name), session.FormatSize(u.Size), oneLine(u.Type))
}

func (m *model) startFile(upload bool) {
	p := &filePrompt{}
	if upload {
		if m.readOnly(m.active) {
			m.notice = "Read-only channel"
			return
		}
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
	if m.file != nil {
		m.file.stopSearch()
	}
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
	if key == "ctrl+y" && len(p.message.Uploads) > 0 && spoilerFile(p.message.Uploads[p.index]) {
		if p.viewer != nil {
			if p.cancel != nil {
				p.cancel()
				p.cancel = nil
			}
			p.viewer = &mediaViewer{}
		} else if p.cancel != nil {
			return nil
		}
		p.revealed = !p.revealed
		m.notice = ""
		return nil
	}
	if p.hidden() && key == "enter" {
		return nil
	}
	if p.viewer != nil {
		return m.viewerKey(key)
	}
	if p.waiting || p.cancel != nil {
		return nil
	}
	m.notice = ""
	switch key {
	case "up", "down":
		if n := len(p.matches); n > 0 {
			if key == "up" {
				p.index = (p.index + n - 1) % n
			} else {
				p.index = (p.index + 1) % n
			}
			p.moved, p.submit = true, false
		} else if n := len(p.message.Uploads); n > 1 {
			step := 1
			if key == "up" {
				step = -1
			}
			p.index = (p.index + n + step) % n
			p.revealed = false
			p.path, p.cursor = "", 0
		}
	case "tab", "enter":
		if p.search != nil {
			p.submit = p.submit || key == "enter"
			return nil
		}
		if len(p.matches) > 0 && (key == "tab" || !p.ready()) {
			p.path = p.matches[p.index]
			p.cursor = len(p.path)
			if strings.HasSuffix(p.path, "/") {
				// the pick is used up. its row is never part of its own listing.
				p.moved = false
				return p.suggest(m.ctx)
			}
			p.stopSearch()
			m.notice = "Enter uploads selected file · Esc cancel"
			return nil
		}
		if key == "tab" {
			return nil
		}
		if strings.TrimSpace(p.path) == "" {
			m.notice = "Enter a file path"
			return nil
		}
		if len(p.message.Uploads) > 0 {
			return m.transfer("")
		}
		// a search that found nothing leaves its status. there is nothing to upload.
		if p.status != "" && !p.exact && len(p.matches) == 0 {
			m.notice = "No file at this path"
			if p.status == noHome || p.status == unreadable {
				m.notice = p.status
			}
			return nil
		}
		if m.readOnly(m.active) {
			m.notice = "Read-only channel"
			return nil
		}
		p.stopSearch()
		p.waiting = true
		return tea.Batch(m.write((*session.Chat).RequestUpload), tea.Tick(10*time.Second, func(time.Time) tea.Msg { return tokenTimeout{p} }))
	default:
		if text != "" {
			p.submit = false
		}
		if clean(text) != text || strings.Contains(text, "\n") || key == "ctrl+j" || key == "alt+enter" {
			m.notice = "Enter one plain path"
			return nil
		}
		value, cursor, ok := editText(p.path, p.cursor, key, text)
		if !ok {
			m.notice = "Path too long"
			return nil
		}
		changed := p.path != value
		p.path, p.cursor = value, cursor
		if changed && len(p.message.Uploads) == 0 {
			return p.suggest(m.ctx)
		}
	}
	return nil
}

// fileFound shows the results. an enter pressed before they came then acts as if
// it was pressed now, unless the row the user moved to is gone: it was meant for
// that row and not for the typed path.
func (m *model) fileFound(v fileMatches) tea.Cmd {
	p := m.file
	if p == nil || p.search == nil || p.search != v.search {
		return nil
	}
	submit := p.submit
	p.submit = false
	if lost := p.showMatches(v); submit && !lost {
		return m.fileKey("enter", "")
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
		path, err := expandPath(p.path)
		if err != nil {
			result.err = fmt.Errorf("home directory unavailable")
			return result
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
		m.notice = "In draft · Enter send · Ctrl+X detach last file"
	} else {
		m.notice = "Saved " + oneLine(v.prompt.path)
	}
}

func (m *model) fileFooter(w int) (string, string) {
	p := m.file
	label, hint := "Upload › ", "Enter upload to server · Esc cancel"
	if len(p.message.Uploads) > 0 {
		label = "Save as › "
		u := p.message.Uploads[p.index]
		detail := "Enter save · " + fileLabel(u)
		if p.hidden() {
			detail = "[spoiler file] · Ctrl+Y reveal"
		} else if spoilerFile(u) {
			detail = "Ctrl+Y hide · " + detail
		}
		hint = fmt.Sprintf("↑↓ %d/%d · %s", p.index+1, len(p.message.Uploads), detail)
	}
	if len(p.matches) > 0 {
		action := "Tab or Enter select"
		if p.ready() {
			action = "Enter upload"
		}
		hint = fmt.Sprintf("↑↓ %d/%d · %s · Esc cancel", p.index+1, len(p.matches), action)
		if p.status != "" {
			hint += " · " + p.status
		}
	}
	if p.submit {
		hint = "Waiting for results · Esc cancel"
	} else if p.waiting && p.status != "" {
		hint = p.status
	} else if p.waiting || p.cancel != nil {
		hint = "Transferring… · Esc cancel"
	} else if m.notice != "" {
		hint = m.notice
	}
	line, scroll := field(label, p.path, p.cursor, p.scroll, w)
	p.scroll = scroll
	return line, hint
}
