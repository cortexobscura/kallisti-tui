package inbox

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// covers are the views that replace the timeline of an open conversation.
var covers = []struct {
	name        string
	open, close func(*model)
}{
	{"picker", func(m *model) {
		key(m, "ctrl+a")
		m.Update(fileMatches{search: m.file.search, paths: []string{"notes"}})
	}, func(m *model) {
		// the attached file takes a row from the timeline.
		m.Update(fileResult{prompt: m.file, upload: session.Upload{Key: "key", Name: "notes"}})
	}},
	{"preview", func(m *model) {
		key(m, "esc")
		m.active.messages[m.active.selected].Uploads = []session.Upload{{Name: "notes"}}
		key(m, "o")
	}, func(m *model) {
		key(m, "esc")
		key(m, "i")
	}},
}

func TestCoveredMessagesDoNotCountAsShown(t *testing.T) {
	for _, c := range covers {
		t.Run(c.name, func(t *testing.T) {
			m := fileFixture(t)
			// every frame before the last key passes here.
			unseen := func() {
				t.Helper()
				if strings.Contains(m.render(), "message 13") {
					t.Fatal("message 13 was drawn")
				}
			}
			m.height = 14
			unseen()
			c.open(m)
			for id := int64(13); id <= 16; id++ {
				e := post(id, 1, "bob")
				e.Message.Text = fmt.Sprintf("message %d", id)
				m.receive(e)
				unseen()
			}
			m.height = 12
			unseen()
			c.close(m)
			unseen()
			answer(t, m, 17)
			unseen()
			if m.seen != 17 {
				t.Fatal("expected the own message in view")
			}
			expectPress(t, m, "a", "a", 0)

			// reading on from there still marks.
			key(m, "esc")
			expectPress(t, m, "end", "", 0)
			expectPress(t, m, "end", "", 17)
		})
	}
}

func TestCoverKeepsWhatWasShown(t *testing.T) {
	for _, c := range covers {
		t.Run(c.name, func(t *testing.T) {
			m := fileFixture(t)
			e := post(13, 1, "bob")
			e.Message.Text = strings.TrimSuffix(strings.Repeat("row\n", 30), "\n")
			m.receive(e)
			m.render()
			r := m.active
			shown, part := r.shown, r.partial
			if shown != 12 || part.id != 13 || part.rows == 0 || part.rows == part.total {
				t.Fatalf("expected a part of message 13 on screen, got %d %+v", shown, part)
			}
			c.open(m)
			// room for more of the message, but none of it is drawn.
			height := m.height
			m.height = 60
			if strings.Contains(m.render(), "row") {
				t.Fatal("timeline is not covered")
			}
			if r.shown != shown || r.partial != part {
				t.Fatalf("record changed from %d %+v to %d %+v", shown, part, r.shown, r.partial)
			}
			m.height = height
			c.close(m)
			m.render()
			if r.shown != shown || r.partial.id != 13 || r.partial.rows < part.rows-1 {
				t.Fatalf("record lost: %d %+v", r.shown, r.partial)
			}
			// the rest of it on screen completes the record.
			m.height = 60
			expectPress(t, m, "a", "a", 13)
		})
	}
}
