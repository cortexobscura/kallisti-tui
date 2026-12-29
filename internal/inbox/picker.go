package inbox

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// a directory that cannot be listed says nothing about the file in it.
const (
	noHome     = "Home directory unavailable"
	unreadable = "Cannot read directory"
)

type fileSearch struct {
	cancel context.CancelFunc
}

type fileMatches struct {
	search *fileSearch
	paths  []string
	status string
	exact  bool // the typed path itself names a file
}

func (p *filePrompt) stopSearch() {
	if p.search != nil {
		p.search.cancel()
	}
	p.search = nil
	p.matches = nil
	p.status = ""
	p.exact, p.moved, p.submit = false, false, false
}

// showMatches replaces the previous rows. a row the user moved to stays
// selected while it still matches. it reports whether such a row was lost.
func (p *filePrompt) showMatches(v fileMatches) bool {
	index, moved := -1, p.moved
	if moved && len(p.matches) > 0 {
		index = slices.Index(v.paths, p.matches[p.index])
	}
	p.search = nil
	p.index, p.moved = max(0, index), index >= 0
	p.matches, p.status, p.exact = v.paths, v.status, v.exact
	p.listed, _ = filepath.Split(p.path)
	return moved && !p.moved
}

// ready reports whether enter uploads the typed path instead of filling in the
// selected row. rows from an earlier search never count.
func (p *filePrompt) ready() bool {
	if p.search != nil {
		return false
	}
	return len(p.matches) == 0 || p.path == p.matches[p.index] || (p.exact && !p.moved)
}

// suggest leaves the previous rows on screen until the new results arrive.
func (p *filePrompt) suggest(parent context.Context) tea.Cmd {
	if p.search != nil {
		p.search.cancel()
	}
	p.submit = false
	ctx, cancel := context.WithCancel(parent)
	job := &fileSearch{cancel}
	p.search = job
	input := p.path
	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(120 * time.Millisecond):
		}
		defer cancel()
		result := searchFiles(ctx, input)
		result.search = job
		return result
	}
}

func expandPath(path string) (string, error) {
	if !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, path[2:]), nil
}

// prefer exact names, prefixes and substrings before subsequence matches.
func fileRank(name, query string) int {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, query) {
		return 1
	}
	if strings.Contains(name, query) {
		return 2
	}
	for _, r := range name {
		want, n := utf8.DecodeRuneInString(query)
		if r == want {
			query = query[n:]
			if query == "" {
				return 3
			}
		}
	}
	return -1
}

// read in batches so a large directory cannot allocate an unbounded listing.
// list just one level until the user types a filename fragment.
func searchFiles(ctx context.Context, input string) fileMatches {
	prefix, fragment := filepath.Split(input)
	dir, err := expandPath(prefix)
	if err != nil {
		return fileMatches{status: noHome}
	}
	if dir == "" {
		dir = "."
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fileMatches{status: unreadable}
	}
	defer func() { _ = root.Close() }()
	query := strings.ToLower(fragment)
	recursive := query != "" && filepath.Clean(dir) != "/"
	var ranked [4][]string
	queue := []string{"."}
	remaining := 20000
	for len(queue) > 0 && remaining > 0 {
		if ctx.Err() != nil {
			return fileMatches{}
		}
		rel := queue[0]
		queue = queue[1:]
		d, err := root.Open(rel)
		if err != nil {
			continue
		}
		for remaining > 0 && ctx.Err() == nil {
			entries, readErr := d.ReadDir(min(128, remaining))
			remaining -= len(entries)
			for _, e := range entries {
				name := e.Name()
				if e.Type()&os.ModeSymlink != 0 || (!e.IsDir() && !e.Type().IsRegular()) || strings.HasPrefix(name, ".") || !utf8.ValidString(name) || oneLine(name) != name {
					continue
				}
				child := filepath.Join(rel, name)
				if e.IsDir() {
					if recursive && len(child) < 2000 {
						queue = append(queue, child)
					}
					child += "/"
				}
				rank := fileRank(name, query)
				if prefix+child == input {
					rank = 0
				}
				if rank >= 0 && len(prefix)+len(child) <= 2000 {
					ranked[rank] = append(ranked[rank], prefix+child)
				}
			}
			if readErr != nil || len(entries) == 0 {
				break
			}
		}
		_ = d.Close()
	}
	result := fileMatches{exact: len(ranked[0]) > 0}
	for _, bucket := range ranked {
		slices.Sort(bucket)
		result.paths = append(result.paths, bucket...)
	}
	// the listing omits hidden files, links and anything past the limit. a name
	// listed in another letter case is not exact, even if the volume accepts it.
	if !result.exact && fragment != "" {
		info, err := root.Lstat(fragment)
		result.exact = err == nil && !info.IsDir() && !slices.ContainsFunc(result.paths, func(path string) bool { return strings.EqualFold(path, input) })
	}
	if remaining == 0 {
		result.status = "Search limited · narrow directory"
	} else if len(result.paths) == 0 {
		result.status = "No visible matches"
	}
	return result
}

func (m *model) pickerLines(w, h int) []string {
	p := m.file
	if p == nil || len(p.message.Uploads) > 0 || p.waiting || p.cancel != nil {
		return nil
	}
	if len(p.matches) == 0 {
		if p.status != "" {
			return []string{fit("  "+p.status, w)}
		}
		return nil
	}
	n := min(7, len(p.matches), h)
	start := max(0, min(p.index-n/2, len(p.matches)-n))
	rows := make([]string, n)
	for i := range rows {
		name := strings.TrimPrefix(p.matches[start+i], p.listed)
		if start+i == p.index {
			rows[i] = m.paint(fit(" › "+name, w), highlight)
		} else {
			rows[i] = fit("   "+name, w)
		}
	}
	return rows
}
