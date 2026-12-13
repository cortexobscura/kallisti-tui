package inbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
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
}

var mediaFormats = map[string]string{
	"audio/mpeg": "mp3", "audio/mp4": "mov", "video/mp4": "mov", "audio/ogg": "ogg",
	"video/webm": "matroska", "audio/wav": "wav", "audio/flac": "flac",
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
		c := m.chat
		v.status = "Loading preview…"
		if mediaFormats[u.Type] != "" {
			v.status = "Loading or playing in mpv · Esc stops playback"
		}
		return func() tea.Msg {
			defer cancel()
			result := mediaResult{viewer: v}
			if err := result.open(ctx, c, u); err != nil {
				result.status = oneLine(err.Error())
			}
			return result
		}
	}
	return nil
}

// native macos windows do not require x11. avoid opening a window on
// a remote desktop for an ssh session without a forwarded display.
func videoDisplay(goos string) bool {
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		return true
	}
	return goos == "darwin" && os.Getenv("SSH_CONNECTION") == "" &&
		os.Getenv("SSH_CLIENT") == "" && os.Getenv("SSH_TTY") == ""
}

func (v *mediaResult) open(ctx context.Context, c *session.Chat, u session.Upload) error {
	if mediaFormats[u.Type] != "" {
		if u.Size > 256<<20 {
			return errors.New("over 256 MiB playback limit")
		}
		if _, err := exec.LookPath("mpv"); err != nil {
			return errors.New("install mpv on the TUI host for playback")
		}
		if strings.HasPrefix(u.Type, "video/") && !videoDisplay(runtime.GOOS) {
			return errors.New("video needs a display on the TUI host")
		}
		if err := playMedia(ctx, c, u); err != nil {
			return err
		}
		v.status = "Playback ended"
		return nil
	}
	if strings.HasPrefix(u.Type, "audio/") || strings.HasPrefix(u.Type, "video/") {
		return errors.New("unsupported playback format")
	}
	picture := strings.HasPrefix(u.Type, "image/")
	if picture && u.Size > maxPictureBytes {
		return errors.New("over 16 MiB picture limit")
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

// only pass a seekable anonymous file to mpv. never pass a signed url or
// a remote filename and never let a playlist select another resource.
func playMedia(ctx context.Context, c *session.Chat, u session.Upload) error {
	f, err := os.CreateTemp("", "kallisti-*")
	if err != nil {
		return errors.New("cannot create temporary media file")
	}
	defer func() { _ = f.Close() }()
	if os.Remove(f.Name()) != nil {
		return errors.New("cannot unlink temporary media file")
	}
	if err := c.ReadAttachment(ctx, u, f); err != nil {
		return err
	}
	if _, err := f.Seek(0, 0); err != nil {
		return errors.New("cannot rewind media")
	}
	cmd := playerCommand(ctx, u.Type)
	if cmd == nil {
		return errors.New("unsupported playback format")
	}
	cmd.Stdin = f
	if cmd.Run() != nil {
		return errors.New("mpv playback failed · check format, display and audio output")
	}
	return nil
}

func playerCommand(ctx context.Context, mime string) *exec.Cmd {
	format, ok := mediaFormats[mime]
	if !ok {
		return nil
	}
	cmd := exec.CommandContext(ctx, "mpv", "--no-config", "--no-load-scripts", "--no-ytdl", "--no-access-references", "--no-autoload-files", "--no-terminal", "--demuxer=lavf", "--demuxer-lavf-o=protocol_whitelist=pipe")
	cmd.Args = append(cmd.Args, "--demuxer-lavf-format="+format)
	if strings.HasPrefix(mime, "audio/") {
		cmd.Args = append(cmd.Args, "--no-video")
	}
	cmd.Args = append(cmd.Args, "--", "fd://0")
	return cmd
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
	if mediaFormats[u.Type] != "" {
		hint = "Enter play on TUI host · ←/→ file · s save · Esc back"
	}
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
			v.lines = strings.Split(ansi.Hardwrap(v.text, w, true), "\n")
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
