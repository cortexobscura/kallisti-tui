package inbox

import (
	"context"
	"strings"
	"testing"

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

func TestSystemOpener(t *testing.T) {
	all := []string{"DISPLAY", "WAYLAND_DISPLAY", "SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"}
	for _, test := range []struct{ goos, variable, want string }{
		{"darwin", "", "open"},
		{"darwin", "SSH_CONNECTION", ""},
		{"darwin", "SSH_CLIENT", ""},
		{"darwin", "SSH_TTY", ""},
		{"linux", "", ""},
		{"linux", "SSH_TTY", ""},
		{"linux", "DISPLAY", "xdg-open"},
		{"linux", "WAYLAND_DISPLAY", "xdg-open"},
		{"freebsd", "", ""},
		{"freebsd", "DISPLAY", "xdg-open"},
		{"js", "DISPLAY", ""},
	} {
		for _, name := range all {
			t.Setenv(name, "")
		}
		if test.variable != "" {
			t.Setenv(test.variable, "set")
		}
		if got := systemOpener(test.goos); got != test.want {
			t.Errorf("%s with %q: %q", test.goos, test.variable, got)
		}
	}
	// a forwarded display does not move the windows of open to the other side.
	t.Setenv("DISPLAY", "localhost:10.0")
	t.Setenv("SSH_CONNECTION", "set")
	if got := systemOpener("darwin"); got != "" {
		t.Error("would open on the screen of a remote mac")
	}
}
