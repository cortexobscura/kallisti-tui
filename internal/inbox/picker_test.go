package inbox

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestUploadPicker(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(filepath.Join(dir, "trips"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Fun.jpg", "trips/afternoon fun.png", "trips/First unique name.mp4", ".fun", "fun\nunsafe"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("ok"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("trips", filepath.Join(dir, "funlink")); err != nil {
		t.Fatal(err)
	}
	m := fileFixture(t)
	typeKeys(m, "caption")
	key(m, "ctrl+a")
	old := m.file.search
	cmd := m.key("", "~/Downloads/fun")
	m.Update(fileMatches{search: old, paths: []string{"wrong"}})
	if len(m.file.matches) != 0 {
		t.Fatal("stale matches")
	}
	m.Update(cmd())
	want := []string{"~/Downloads/Fun.jpg", "~/Downloads/trips/afternoon fun.png", "~/Downloads/trips/First unique name.mp4"}
	if !slices.Equal(m.file.matches, want) || !strings.Contains(m.render(), "trips/afternoon fun.png") {
		t.Fatal(m.file.matches)
	}
	key(m, "down")
	if key(m, "enter") != nil || m.file.waiting || m.file.path != want[1] {
		t.Fatal("selection started upload")
	}
	if key(m, "enter") == nil || !m.file.waiting {
		t.Fatal("no explicit upload")
	}
	key(m, "esc")
	if m.active.draft != "caption" {
		t.Fatal("draft changed")
	}
	key(m, "ctrl+a")
	cmd = m.key("", "~/Downloads/tr")
	m.Update(cmd())
	cmd = key(m, "tab")
	if m.file.path != "~/Downloads/trips/" || cmd == nil {
		t.Fatal("directory completion")
	}
	key(m, "esc")
	if cmd() != nil {
		t.Fatal("cancelled directory listing")
	}
}

func TestExactUploadAndSavePaths(t *testing.T) {
	m := fileFixture(t)
	key(m, "ctrl+a")
	m.key("", "relative")
	m.Update(fileMatches{search: m.file.search, paths: []string{"relative", "relative.png"}})
	if key(m, "enter") == nil || !m.file.waiting {
		t.Fatal("exact path should upload")
	}
	key(m, "esc")
	key(m, "esc")
	m.active.messages[m.active.selected].Uploads = []session.Upload{{Name: "file"}}
	key(m, "s")
	if m.key("", "~/Downloads/new") != nil || m.file.search != nil {
		t.Fatal("save started a search")
	}
}
