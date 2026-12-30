package inbox

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func fileFixture(t *testing.T) *model {
	t.Helper()
	m := fixture(t)
	m.chat.Initial.UploadMax = 1024
	m.chat.Initial.MaxUploads = 2
	key(m, "enter")
	history(m)
	return m
}

func TestFileDraft(t *testing.T) {
	m := fileFixture(t)
	r := m.active
	for _, name := range []string{"one", "two"} {
		key(m, "ctrl+a")
		typeKeys(m, "/tmp/"+name)
		key(m, "enter")
		if _, cmd := m.Update(fileMatches{search: m.file.search, exact: true}); m.file.path != "/tmp/"+name || cmd == nil || !m.file.waiting {
			t.Fatal(m.file)
		}
		if m.receive(session.Event{Type: "upload-token", Token: "secret"}) == nil {
			t.Fatal("missing transfer")
		}
		m.Update(fileResult{prompt: m.file, upload: session.Upload{Name: name, Key: name}})
	}
	key(m, "ctrl+a")
	if m.file != nil || len(r.files) != 2 || !strings.Contains(m.render(), "two") {
		t.Fatal(m.render())
	}
	key(m, "ctrl+x")
	if len(r.files) != 1 || r.files[0].Name != "one" {
		t.Fatal("wrong removal")
	}
	if key(m, "enter") == nil || r.pending == "" {
		t.Fatal("file-only send blocked")
	}
	m.receive(session.Event{Type: "error", Nonce: r.pending})
	if !r.hasDraft() || r.pending != "" {
		t.Fatal("refused send lost draft")
	}
	key(m, "enter")
	m.receive(session.Event{Type: "message", Nonce: r.pending, Message: session.Message{ID: 25, Channel: r.id, Uploads: r.files}})
	if r.hasDraft() || !strings.Contains(m.render(), "one") {
		t.Fatal(m.render())
	}
}

func TestFileCancellation(t *testing.T) {
	m := fileFixture(t)
	typeKeys(m, "draft")
	key(m, "ctrl+a")
	m.key("", "~/a file")
	key(m, "enter")
	old := m.file
	key(m, "esc")
	if m.receive(session.Event{Type: "upload-token", Token: "late"}) != nil {
		t.Fatal("cancelled upload started")
	}
	key(m, "ctrl+a")
	m.Update(fileResult{prompt: old, upload: session.Upload{Key: "stale"}})
	if len(m.active.files) != 0 || m.active.draft != "draft" || m.file == nil {
		t.Fatal("stale result applied")
	}
	m.Update(tokenTimeout{old})
	if m.file == nil {
		t.Fatal("stale timeout")
	}
	key(m, "esc")
	key(m, "esc")
	msg := &m.active.messages[m.active.selected]
	msg.Uploads = []session.Upload{{Name: "photo", URL: "secret"}, {Name: "clip", Description: "sound"}}
	key(m, "s")
	key(m, "down")
	if m.file.index != 1 || strings.Contains(m.render(), "secret") || !strings.Contains(m.render(), "sound") {
		t.Fatal(m.render())
	}
	typeKeys(m, "local")
	if key(m, "enter") == nil {
		t.Fatal("download missing")
	}
	m.Update(fileResult{prompt: m.file, err: errors.New("file exists")})
	if m.file.path != "local" || !strings.Contains(m.render(), "file exists") {
		t.Fatal("lost path")
	}
	m.receive(session.Event{Type: "message-deleted", Channel: msg.Channel, ID: msg.ID})
	if m.file != nil {
		t.Fatal("deleted file still selectable")
	}
}

func TestFileOnlyRecovery(t *testing.T) {
	m := fileFixture(t)
	m.active.files = []session.Upload{{Name: "song", Key: "key"}}
	key(m, "enter")
	nonce := m.active.pending
	m.interrupt(session.ErrDisconnected)
	m.restore(connected{chat: &session.Chat{Channels: []session.Channel{{ID: 1, Name: "work"}}}})
	history(m)
	if !m.active.retryable() || m.active.pending != nonce || len(m.active.files) != 1 {
		t.Fatal("lost pending file")
	}
	key(m, "D")
	if m.active.hasDraft() {
		t.Fatal("discard retained attachment")
	}
}

func TestFileSizeIsReadable(t *testing.T) {
	const label = "a.pdf · 1.2 MB · application/pdf"
	for _, view := range []string{"timeline", "save", "viewer"} {
		m := fileFixture(t)
		key(m, "esc")
		r := m.active
		r.messages[r.selected].Uploads = []session.Upload{{Name: "a.pdf", Type: "application/pdf", Size: 1258291}}
		switch view {
		case "save":
			key(m, "s")
		case "viewer":
			key(m, "o")
		}
		if (m.file != nil) != (view != "timeline") || m.file != nil && (m.file.viewer != nil) != (view == "viewer") {
			t.Fatalf("%s: wrong mode: %+v", view, m.file)
		}
		for _, w := range []int{120, 48, 24, 16} {
			m.width = w
			rows := strings.Split(ansi.Strip(m.render()), "\n")
			for _, row := range rows {
				if got := ansi.StringWidth(row); got != w {
					t.Errorf("%s: row is %d cells wide, expected %d: %q", view, got, w, row)
				}
			}
			// the save prompt has its own label below the timeline. the viewer hides
			// the timeline, so a label on its screen is its own.
			screen, want := strings.Join(rows, "\n"), "▸ "+label
			switch view {
			case "save":
				screen, want = rows[len(rows)-1], "Enter save · "+label
			case "viewer":
				want = label
				if strings.Contains(screen, "▸") {
					t.Errorf("timeline behind the viewer at %d columns:\n%s", w, screen)
				}
			}
			if w == 48 {
				want, _, _ = strings.Cut(want, " · application")
			}
			if w >= 48 && !strings.Contains(screen, want) {
				t.Errorf("%s at %d columns: no %q in\n%s", view, w, want, screen)
			}
			if got := solid(strings.Join(m.messageLines(r.messages[r.selected], w), "")); !strings.Contains(got, solid(label)) {
				t.Errorf("%d columns: got %q", w, got)
			}
		}
	}
}
