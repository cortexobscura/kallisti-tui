package inbox

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPickerListsOnlyTypedFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{
		"Downloads/map.pdf", "Downloads/2025/map-old.pdf", "Documents/window.txt", "shadow.txt",
		"old wow.txt", "projects/downloading/dow.txt", ".config/dow.txt", ".dow",
		"order/map", "order/map.txt", "order/Map 2.txt", "order/my map.txt", "order/m-a-p.txt", "order/sub/map",
	} {
		file := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("ok"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(filepath.Join(home, "Downloads"))
	for _, c := range []struct {
		input string
		want  []string
		exact bool
	}{
		{"~/dow", []string{"~/Downloads/", "~/shadow.txt", "~/old wow.txt"}, false},
		{"~/", []string{"~/Documents/", "~/Downloads/", "~/old wow.txt", "~/order/", "~/projects/", "~/shadow.txt"}, false},
		{"~/Downloads", []string{"~/Downloads/"}, false},
		{"~/Downloads/", []string{"~/Downloads/2025/", "~/Downloads/map.pdf"}, false},
		{"~/order/map", []string{"~/order/map", "~/order/Map 2.txt", "~/order/map.txt", "~/order/my map.txt", "~/order/m-a-p.txt"}, true},
		{"", []string{"2025/", "map.pdf"}, false},
		{"map-old", nil, false},
		{"../doc", []string{"../Documents/"}, false},
		{"../Downloads/../order/sub/", []string{"../Downloads/../order/sub/map"}, false},
		{"~/.d", nil, false},
		{"~/.dow", nil, true},
		{"~/.config/", []string{"~/.config/dow.txt"}, false},
		{home + "/shadow.txt", []string{home + "/shadow.txt"}, true},
		{"~/missing/", nil, false},
	} {
		got := searchFiles(context.Background(), c.input)
		if !slices.Equal(got.paths, c.want) || got.exact != c.exact {
			t.Errorf("%q: %q, exact %v", c.input, got.paths, got.exact)
		}
	}
}

func TestPickerTabGoesOneLevelDeeper(t *testing.T) {
	m, dir := pickerFixture(t, "trips/map.pdf", "trips/summer/lake.png")
	settle(m, m.key("", dir+"tri"))
	for _, step := range []struct {
		path string
		rows []string
	}{
		{"trips/", []string{"trips/map.pdf", "trips/summer/"}},
		{"trips/summer/", []string{"trips/summer/lake.png"}},
	} {
		search := key(m, "tab")
		if m.file.path != dir+step.path || search == nil {
			t.Fatal("tab did not enter", step.path)
		}
		settle(m, search)
		for i, row := range step.rows {
			step.rows[i] = dir + row
		}
		if !slices.Equal(m.file.matches, step.rows) {
			t.Fatal(m.file.matches)
		}
		key(m, "down")
	}
}

func TestEnterAfterPickedFolder(t *testing.T) {
	for _, open := range []string{"tab", "enter"} {
		m, dir := pickerFixture(t, "a/other", "b/plan")
		settle(m, m.key("", dir))
		key(m, "down")
		key(m, open)
		if m.file.path != dir+"b/" {
			t.Fatal("picked folder not entered:", m.file.path)
		}
		search := m.key("", "plan")
		key(m, "enter")
		if settle(m, search) == nil || !m.file.waiting || m.file.path != dir+"b/plan" {
			t.Fatal("enter lost after", open)
		}

		// a move on the old rows after that is a new pick, and still counts.
		key(m, "esc")
		key(m, "ctrl+a")
		settle(m, m.key("", dir))
		key(m, "down")
		key(m, open)
		search = m.key("", "plan")
		key(m, "up")
		key(m, "enter")
		if settle(m, search) != nil || m.file.waiting {
			t.Fatal("enter acted without its row after", open)
		}
	}
}

func TestPickerListsLargeFolder(t *testing.T) {
	// more than the 20,000 entries a search once stopped at.
	const count = 20100
	dir := t.TempDir() + "/"
	for i := range count {
		f, err := os.Create(fmt.Sprintf("%sitem-%05d", dir, i))
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	got := searchFiles(context.Background(), dir+"item")
	if len(got.paths) != count || got.status != "" {
		t.Fatal(len(got.paths), got.status)
	}
}

// cancelDuringRead reports a cancelled search from the third check on, when the
// listing is already being read.
type cancelDuringRead struct {
	context.Context
	checks int
}

func (c *cancelDuringRead) Err() error {
	if c.checks++; c.checks > 2 {
		return context.Canceled
	}
	return nil
}

func TestCancelStopsListing(t *testing.T) {
	var names []string
	for i := range 600 {
		names = append(names, fmt.Sprintf("item-%03d", i))
	}
	_, dir := pickerFixture(t, names...)
	ctx := &cancelDuringRead{Context: context.Background()}
	if got := searchFiles(ctx, dir); got.paths != nil || ctx.checks != 3 {
		t.Fatalf("listing went on: %d paths after %d checks", len(got.paths), ctx.checks)
	}
}
