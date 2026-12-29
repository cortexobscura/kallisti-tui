package inbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// pickerFixture opens the upload prompt in a directory holding the named files.
func pickerFixture(t *testing.T, names ...string) (*model, string) {
	t.Helper()
	dir := t.TempDir() + "/"
	for _, name := range names {
		if err := os.MkdirAll(filepath.Dir(dir+name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir+name, []byte("ok"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := fileFixture(t)
	key(m, "ctrl+a")
	return m, dir
}

// settle delivers the results of a search and returns what they start.
func settle(m *model, search tea.Cmd) tea.Cmd {
	_, cmd := m.Update(search())
	return cmd
}

func selected(m *model) string {
	if len(m.file.matches) == 0 {
		return ""
	}
	return filepath.Base(m.file.matches[m.file.index])
}

func TestEnterWaitsForSearch(t *testing.T) {
	for _, c := range []struct {
		name, typed string
		files       []string
		uploads     bool
	}{
		{"exact beside longer names", "plan", []string{"plan", "plan.txt"}, true},
		{"only longer names", "plan", []string{"plan.txt", "plan-old.txt"}, false},
		{"other letter case", "plan", []string{"Plan"}, false},
		{"directory", "plan", []string{"plan/inner.txt"}, false},
		{"nothing there", "plan", []string{"other.txt"}, false},
		{"hidden file", ".plan", []string{".plan"}, true},
		{"hidden file beside a match", ".plan", []string{".plan", "my.plan"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, dir := pickerFixture(t, c.files...)
			search := m.key("", dir+c.typed)
			if key(m, "enter") != nil || m.file.waiting {
				t.Fatal("enter did not wait for the results")
			}
			if !strings.Contains(m.render(), "Waiting for results") {
				t.Fatal("no sign of the waiting enter")
			}
			cmd := settle(m, search)
			if (cmd != nil) != c.uploads || m.file.waiting != c.uploads {
				t.Fatalf("upload started: %v", m.file.waiting)
			}
			if m.file.path != dir+c.typed || m.file.submit {
				t.Fatal("typed path changed or enter still waiting")
			}
		})
	}
}

func TestEnterWithoutExactMatchKeepsList(t *testing.T) {
	m, dir := pickerFixture(t, "plan.txt", "plan-old.txt")
	search := m.key("", dir+"plan")
	key(m, "enter")
	settle(m, search)
	if len(m.file.matches) != 2 || !strings.Contains(m.render(), "› plan-old.txt") {
		t.Fatal("list missing after enter")
	}
	if key(m, "enter") != nil || m.file.waiting || m.file.path != dir+"plan-old.txt" {
		t.Fatal("second enter should fill in the row")
	}
}

func TestWaitingEnterIsDropped(t *testing.T) {
	m, dir := pickerFixture(t, "plan", "plan.txt")
	old := m.key("", dir+"pla")
	key(m, "enter")
	search := m.key("n", "n")
	if old() != nil {
		t.Fatal("cancelled search returned results")
	}
	if settle(m, search) != nil || m.file.waiting {
		t.Fatal("edit kept the waiting enter")
	}

	m.key("", ".txtx")
	key(m, "enter")
	search = m.key("backspace", "")
	if settle(m, search) != nil || m.file.waiting {
		t.Fatal("backspace kept the waiting enter")
	}

	search = m.key("backspace", "")
	key(m, "enter")
	if key(m, "down"); m.file.submit {
		t.Fatal("moving kept the waiting enter")
	}
	key(m, "enter")
	key(m, "esc")
	if m.file != nil || search() != nil {
		t.Fatal("esc kept the search")
	}
	key(m, "ctrl+a")
	if m.file.submit {
		t.Fatal("new prompt inherited enter")
	}
}

func TestExactPathAfterResults(t *testing.T) {
	m, dir := pickerFixture(t, ".plan", "my.plan")
	settle(m, m.key("", dir+".plan"))
	if selected(m) != "my.plan" || !strings.Contains(m.render(), "Enter upload") {
		t.Fatal("exact unlisted path not offered")
	}
	key(m, "down")
	if key(m, "enter") != nil || m.file.path != dir+"my.plan" {
		t.Fatal("a row the user chose should win")
	}
	key(m, "esc")
	key(m, "ctrl+a")
	settle(m, m.key("", dir+".plan"))
	if key(m, "enter") == nil || !m.file.waiting {
		t.Fatal("exact unlisted path did not upload")
	}
}

func TestPickerHoldsRowsWhileSearching(t *testing.T) {
	m, dir := pickerFixture(t, "long/a.txt", "long/b.txt")
	settle(m, m.key("", dir+"long"))
	search := m.key("/", "/")
	if !strings.Contains(m.render(), "› long/") {
		t.Fatal("previous rows left the screen")
	}
	if key(m, "tab") != nil || m.file.path != dir+"long/" || m.file.search == nil {
		t.Fatal("tab accepted an outdated row")
	}
	if key(m, "enter") != nil || m.file.path != dir+"long/" {
		t.Fatal("enter accepted an outdated row")
	}
	settle(m, search)
	if s := m.render(); !strings.Contains(s, "› a.txt") || strings.Contains(s, "› long/") {
		t.Fatal("new results did not replace the rows")
	}
	search = m.key("z", "z")
	settle(m, search)
	if len(m.file.matches) != 0 || !strings.Contains(m.render(), "No visible matches") {
		t.Fatal("outdated rows kept after an empty result")
	}
}

func TestPickerKeepsChosenRow(t *testing.T) {
	m, dir := pickerFixture(t, "map-1", "map-2", "map-3", "other")
	settle(m, m.key("", dir))
	key(m, "down")
	key(m, "down")
	search := m.key("m", "m")
	if selected(m) != "map-3" {
		t.Fatal("selection moved during the search")
	}
	if settle(m, search); selected(m) != "map-3" {
		t.Fatal("chosen row lost:", selected(m))
	}
	// a move made on the previous rows counts too.
	search = m.key("a", "a")
	key(m, "up")
	if settle(m, search); selected(m) != "map-2" {
		t.Fatal("move during the search lost:", selected(m))
	}
	settle(m, m.key("", "p-3"))
	if selected(m) != "map-3" || m.file.index != 0 {
		t.Fatal("first row not selected")
	}
	// a row the user did not choose is not followed.
	settle(m, m.key("ctrl+u", ""))
	if settle(m, m.key("", dir)); m.file.index != 0 || selected(m) != "map-1" {
		t.Fatal("unchosen row followed:", selected(m))
	}
}
