package inbox

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestViewerSelectionAndCancellation(t *testing.T) {
	m := fileFixture(t)
	typeKeys(m, "draft")
	key(m, "esc")
	m.active.messages[m.active.selected].Uploads = []session.Upload{{Name: "notes"}, {Name: "clip", Type: "video/webm", URL: "secret"}}
	if key(m, "o") != nil || key(m, "right") != nil || m.file.index != 1 || m.file.cancel != nil || strings.Contains(m.render(), "secret") {
		t.Fatal(m.render())
	}
	old := m.file.viewer
	if key(m, "enter") == nil || m.file.cancel == nil || key(m, "enter") != nil {
		t.Fatal("expected one explicit playback")
	}
	key(m, "s")
	m.Update(mediaResult{viewer: old, status: "late"})
	if m.file.viewer != nil || m.file.index != 1 || m.file.cancel != nil {
		t.Fatal("save lost selection")
	}
	key(m, "esc")
	key(m, "o")
	m.Update(mediaResult{viewer: m.file.viewer, text: strings.Repeat("line\n", 100) + "last"})
	_ = m.render()
	key(m, "end")
	if !strings.Contains(m.render(), "last") {
		t.Fatal(m.render())
	}
	key(m, "home")
	key(m, "j")
	if m.file.viewer.offset != 1 {
		t.Fatal("scroll failed")
	}
	key(m, "right")
	if key(m, "enter") == nil {
		t.Fatal("playback missing")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	original := m.file.cancel
	m.file.cancel = func() { original(); cancel() }
	key(m, "esc")
	if ctx.Err() == nil || m.file != nil || m.active.draft != "draft" || m.mode != browse {
		t.Fatal("cancel lost draft or playback")
	}
}

func TestMediaUnavailable(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	for _, u := range []session.Upload{{Type: "video/webm"}, {Type: "audio/unknown"}, {Type: "audio/wav", Size: 257 << 20}, {Type: "image/png", Size: 17 << 20}, {Size: 257 << 10}} {
		var result mediaResult
		if err := result.open(t.Context(), nil, u); err == nil {
			t.Fatal(u)
		}
	}
	t.Setenv("PATH", t.TempDir())
	var result mediaResult
	if err := result.open(t.Context(), nil, session.Upload{Type: "audio/wav"}); err == nil || !strings.Contains(err.Error(), "install mpv") {
		t.Fatal(err)
	}
}

func TestPlayerCommand(t *testing.T) {
	if playerCommand(t.Context(), "audio/wav --playlist=bad") != nil {
		t.Fatal("accepted unknown format")
	}
	for mime, format := range mediaFormats {
		cmd := playerCommand(t.Context(), mime)
		if cmd.Args[0] != "mpv" || cmd.Args[len(cmd.Args)-1] != "fd://0" || !slices.Contains(cmd.Args, "--demuxer-lavf-format="+format) || !slices.Contains(cmd.Args, "--no-access-references") || slices.Contains(cmd.Args, "--no-video") != strings.HasPrefix(mime, "audio/") {
			t.Fatal(cmd.Args)
		}
	}
}

func TestHeadlessPlayback(t *testing.T) {
	if _, err := exec.LookPath("mpv"); err != nil {
		t.Skip("mpv unavailable")
	}
	for mime, name := range map[string]string{"audio/wav": "tone.wav", "video/webm": "pattern.webm"} {
		t.Run(mime, func(t *testing.T) {
			f, err := os.Open("../../testdata/builtin/media/" + name)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := playerCommand(ctx, mime)
			cmd.Args = slices.Insert(cmd.Args, 1, "--ao=null", "--vo=null")
			cmd.Stdin = f
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
		})
	}
}
