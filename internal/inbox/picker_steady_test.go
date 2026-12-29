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

// an early enter waits for the results and then does what a late one does. the
// exception is in TestEnterIsDroppedWithChosenRow.
func TestEarlyAndLateEnterAgree(t *testing.T) {
	for _, c := range []struct {
		name, first string
		moves       int
		typed       string
		files       []string
		path        string
		uploads     bool
	}{
		{"exact beside longer names", "", 0, "plan", []string{"plan", "plan.txt"}, "plan", true},
		{"chosen row beats exact path", "pla", 1, "n", []string{"plan", "plan.txt"}, "plan.txt", false},
		{"chosen row is the exact path", "pla", 2, "n", []string{"plan", "plan.txt"}, "plan", true},
		{"chosen folder", "pla", 1, "n", []string{"plan", "planned/inner.txt"}, "planned/", false},
		{"only longer names", "", 0, "plan", []string{"plan.txt", "plan-old.txt"}, "plan-old.txt", false},
		{"other letter case", "", 0, "plan", []string{"Plan"}, "Plan", false},
		{"folder", "", 0, "plan", []string{"plan/inner.txt"}, "plan/", false},
		{"nothing there", "", 0, "plan", []string{"other.txt"}, "plan", false},
		{"nothing typed", "", 0, "", []string{"other.txt"}, "other.txt", false},
		{"hidden file", "", 0, ".plan", []string{".plan"}, ".plan", true},
		{"hidden file beside a match", "", 0, ".plan", []string{".plan", "my.plan"}, ".plan", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var frames [2]string
			for i, early := range []bool{true, false} {
				m, dir := pickerFixture(t, c.files...)
				settle(m, m.key("", dir+c.first))
				for range c.moves {
					key(m, "down")
				}
				search := m.file.suggest(m.ctx)
				if c.typed != "" {
					search = m.key("", c.typed)
				}
				var cmd tea.Cmd
				if early {
					if key(m, "enter") != nil || m.file.waiting || m.file.path != dir+c.first+c.typed {
						t.Fatal("enter did not wait for the results")
					}
					if !strings.Contains(m.render(), "Waiting for results") {
						t.Fatal("no sign of the waiting enter")
					}
					cmd = settle(m, search)
				} else {
					settle(m, search)
					cmd = key(m, "enter")
				}
				if m.file.waiting != c.uploads || m.file.path != dir+c.path || m.file.submit {
					t.Fatalf("early %v: uploads %v, path %q", early, m.file.waiting, strings.TrimPrefix(m.file.path, dir))
				}
				if folder := strings.HasSuffix(c.path, "/"); (cmd != nil) != (c.uploads || folder) {
					t.Fatalf("early %v: unexpected command", early)
				}
				frames[i] = strings.ReplaceAll(m.render(), dir, "")
				key(m, "esc")
			}
			if len(c.files) > 0 && c.path == "plan" && !c.uploads && !strings.Contains(frames[0], "No file at this path") {
				t.Fatal("missing file not reported")
			}
		})
	}
}

func TestWaitingEnterIsDropped(t *testing.T) {
	m, dir := pickerFixture(t, "plan", "plan.txt")
	old := m.key("", dir+"pla")
	if key(m, "tab"); m.file.submit {
		t.Fatal("tab waited like enter")
	}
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

// enter was meant for the highlighted row. when that row is gone from the
// results, the typed path must not upload in its place.
func TestEnterIsDroppedWithChosenRow(t *testing.T) {
	for _, c := range []struct {
		name, first, typed, row string
		early, remove           bool
	}{
		{"moved during the search", "p", "lan", "pot", false, false},
		{"moved before typing", "p", "lan", "pot", true, false},
		{"deleted after a move during the search", "pla", "n", "plan.txt", false, true},
		{"deleted after a move before typing", "pla", "n", "plan.txt", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, dir := pickerFixture(t, "plan", "plan.txt", "pot")
			settle(m, m.key("", dir+c.first))
			if c.early {
				key(m, "up")
			}
			search := m.key("", c.typed)
			if !c.early {
				key(m, "up")
			}
			if selected(m) != c.row {
				t.Fatal("wrong row chosen:", selected(m))
			}
			key(m, "enter")
			if c.remove {
				if err := os.Remove(dir + c.row); err != nil {
					t.Fatal(err)
				}
			}
			if settle(m, search) != nil || m.file.waiting || m.file.submit || m.file.path != dir+"plan" {
				t.Fatal("enter acted without its row")
			}
			if selected(m) != "plan" || !strings.Contains(m.render(), "› plan ") {
				t.Fatal("new rows not shown")
			}
			// the screen now shows what another enter does.
			if key(m, "enter") == nil || !m.file.waiting {
				t.Fatal("later enter did not upload")
			}
		})
	}
}

func TestRejectedTextDropsWaitingEnter(t *testing.T) {
	for _, text := range []string{"two\nlines", "bell\a", strings.Repeat("x", 2001)} {
		m, dir := pickerFixture(t, "plan")
		search := m.key("", dir+"plan")
		key(m, "enter")
		if m.key("", text) != nil || m.file.path != dir+"plan" {
			t.Fatal("text was not rejected")
		}
		if settle(m, search) != nil || m.file.waiting {
			t.Fatal("rejected text kept the waiting enter")
		}
	}
}

func TestHintDuringSearch(t *testing.T) {
	m, dir := pickerFixture(t, "plan", "plan.txt")
	settle(m, m.key("", dir+"plan"))
	if !strings.Contains(m.render(), "Enter upload") {
		t.Fatal("exact path not offered")
	}
	m.key("", ".")
	if strings.Contains(m.render(), "Enter upload") {
		t.Fatal("outdated results offer an upload")
	}
}

func TestEnterInUnreadableFolder(t *testing.T) {
	m, dir := pickerFixture(t, "locked/plan")
	if err := os.Chmod(dir+"locked", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir+"locked", 0700) })
	if d, err := os.Open(dir + "locked"); err == nil {
		_ = d.Close()
		t.Skip("this user can read every folder")
	}
	settle(m, m.key("", dir+"locked/plan"))
	if key(m, "enter") != nil || m.file.waiting || m.notice != "Cannot read directory" {
		t.Fatal(m.notice)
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
