package inbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

type mediaViewer struct {
	picture               image.Image
	text, status          string
	offset, width, height int
	lines                 []string
}

type mediaResult struct {
	viewer       *mediaViewer
	picture      image.Image
	text, status string
	opened       <-chan error // the exit of the system opener.
}

type attachments interface {
	ReadAttachment(context.Context, session.Upload, io.Writer) error
}

func (m *model) viewerKey(key string) tea.Cmd {
	p := m.file
	v := p.viewer
	if key == "s" {
		if p.cancel != nil {
			p.cancel()
			p.cancel = nil
		}
		p.viewer = nil
		m.notice = ""
		return nil
	}
	if p.cancel != nil {
		return nil
	}
	switch key {
	case "left", "right", "up", "down":
		step := 1
		if key == "left" || key == "up" {
			step = -1
		}
		n := len(p.message.Uploads)
		if n > 1 {
			p.revealed = false
			p.index = (p.index + n + step) % n
			p.viewer = &mediaViewer{}
		}
	case "pgdown", "pgup", "j", "k", "home", "end":
		height := m.contentHeight(m.height) - 4
		delta := map[string]int{"pgdown": height - 1, "pgup": 1 - height, "j": 1, "k": -1, "home": -len(v.lines), "end": len(v.lines)}
		v.offset = max(0, min(v.offset+delta[key], len(v.lines)-height))
	case "enter":
		if v.picture != nil || v.text != "" {
			return nil
		}
		u := p.message.Uploads[p.index]
		ctx, cancel := context.WithCancel(m.ctx)
		p.cancel = cancel
		c, folder := m.chat, m.media
		// an opener that still runs reports to the viewer it started from.
		v = &mediaViewer{status: "Loading…"}
		p.viewer = v
		return func() tea.Msg {
			defer cancel()
			result := mediaResult{viewer: v}
			if err := result.open(ctx, c, folder, u); err != nil {
				result.status = oneLine(err.Error())
			}
			return result
		}
	}
	return nil
}

// systemOpener names the program that opens a file on this desktop. it is empty
// without one. open on macos always uses the screen of that mac, so an ssh
// session never gets it, even with a forwarded x11 display.
func systemOpener(goos string) string {
	switch goos {
	case "darwin":
		if os.Getenv("SSH_CONNECTION") == "" && os.Getenv("SSH_CLIENT") == "" && os.Getenv("SSH_TTY") == "" {
			return "open"
		}
	case "linux", "freebsd":
		if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
			return "xdg-open"
		}
	}
	return ""
}

func (v *mediaResult) open(ctx context.Context, c attachments, folder *mediaFolder, u session.Upload) error {
	picture := strings.HasPrefix(u.Type, "image/")
	playable := strings.HasPrefix(u.Type, "audio/") || strings.HasPrefix(u.Type, "video/")
	if _, listed := mediaFormats[u.Type]; !listed && (picture || playable) {
		return errors.New("this type cannot be opened · press s to save the file")
	}
	opener := systemOpener(runtime.GOOS)
	if playable && opener == "" {
		return errors.New("no desktop on the TUI host · press s to save the file")
	}
	program, err := exec.LookPath(opener)
	if playable && err != nil {
		return errors.New("cannot find " + opener + " on the TUI host · press s to save the file")
	}
	if playable && u.Size > 256<<20 {
		return errors.New("over 256 MiB limit · press s to save the file")
	}
	if picture && u.Size > maxPictureBytes {
		return errors.New("over 16 MiB picture limit")
	}
	if (picture || playable) && err == nil {
		opened, err := openMedia(ctx, c, folder, u, program)
		if err != nil {
			return err
		}
		v.opened = opened
		v.status = "Opened in the default program"
		return nil
	}
	if !picture && u.Size > 256<<10 {
		return errors.New("over 256 KiB text preview limit")
	}
	var buf bytes.Buffer
	if err := c.ReadAttachment(ctx, u, &buf); err != nil {
		return err
	}
	if picture {
		img, err := decodePicture(buf.Bytes())
		if err != nil {
			return err
		}
		v.picture = img
		return nil
	}
	if !utf8.Valid(buf.Bytes()) || bytes.IndexByte(buf.Bytes(), 0) >= 0 {
		return errors.New("unsupported binary document")
	}
	v.text = clean(buf.String())
	if strings.TrimSpace(v.text) == "" {
		return errors.New("no visible text")
	}
	return nil
}

func (m *model) viewerView(w, h int) (string, []string, string, string) {
	p := m.file
	v := p.viewer
	u := p.message.Uploads[p.index]
	if p.hidden() {
		return fmt.Sprintf("Attachment %d/%d", p.index+1, len(p.message.Uploads)), nil, "[spoiler file]", "Ctrl+Y reveal · ←/→ file · Esc back"
	}
	title := fmt.Sprintf("Attachment %d/%d · %s", p.index+1, len(p.message.Uploads), oneLine(u.Name))
	hint := "Enter open · ←/→ file · s save · Esc back"
	if p.cancel != nil {
		hint = "Esc stop · s save"
	}
	if spoilerFile(u) {
		hint = "Ctrl+Y hide · " + hint
	}
	if v.width != w || v.height != h {
		v.width, v.height = w, h
		if v.picture != nil {
			lines := pictureLines(v.picture, w, h, m.plain)
			v.lines = make([]string, (h-len(lines))/2)
			for _, line := range lines {
				v.lines = append(v.lines, strings.Repeat(" ", max(0, (w-ansi.StringWidth(line))/2))+line)
			}
		} else if v.text != "" {
			v.lines = wrap(v.text, w)
		}
	}
	if len(v.lines) == 0 {
		status := v.status
		if status == "" {
			status = oneLine(u.Description)
		}
		return title, []string{"", fileLabel(u)}, status, hint
	}
	v.offset = min(v.offset, max(0, len(v.lines)-h))
	status := oneLine(u.Description)
	if v.text != "" {
		status = fmt.Sprintf("Lines %d–%d of %d", v.offset+1, min(v.offset+h, len(v.lines)), len(v.lines))
		hint = "j/k or PgUp/PgDn scroll · ←/→ file · s save · Esc back"
	}
	return title, v.lines[v.offset:min(v.offset+h, len(v.lines))], status, hint
}
