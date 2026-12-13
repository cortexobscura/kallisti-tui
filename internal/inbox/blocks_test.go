//go:build !js

package inbox

import (
	"strings"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestLocalBlocks(t *testing.T) {
	dir := t.TempDir()
	for _, k := range []string{"XDG_CONFIG_HOME", "HOME", "AppData"} {
		t.Setenv(k, dir)
	}
	m := fixture(t)
	if err := m.loadBlocks(); err != nil {
		t.Fatal(err)
	}
	key(m, "enter")
	history(m)
	key(m, "esc")
	r := m.active
	r.messages[1].Uploads = []session.Upload{{Name: "secret", Description: "secret"}}
	r.messages[2].Reply = &session.Quote{ID: 11, Author: "BOB", Text: "secret"}
	key(m, "r")
	key(m, "esc")
	key(m, "b")
	for _, k := range []string{"v", "o", "s", "i"} {
		key(m, k)
		if got := m.render(); strings.Contains(got, "secret") || strings.Contains(got, "hello") || !strings.Contains(got, hiddenMessage) || m.file != nil {
			t.Fatal(got)
		}
	}
	if r.mentions != 0 || m.pinged(r, r.messages[1]) {
		t.Fatal("blocked mention")
	}
	m.find = messageFinder{open: true, results: r.messages, index: 1}
	key(m, "ctrl+y")
	if got := m.render(); strings.Contains(got, "secret") || strings.Contains(got, "hello") {
		t.Fatal(got)
	}
	key(m, "esc")
	m.interrupt(session.ErrDisconnected)
	m.restore(connected{chat: fixture(t).chat})
	if !m.blocked("Bob") || !strings.Contains(strings.Join(m.sidebar(30, 5), ""), "@1?") {
		t.Fatal(m.render())
	}
	for _, tc := range []struct {
		server, user string
		blocked      bool
	}{{m.server, m.me, true}, {"https://elsewhere.org", m.me, false}, {m.server, "mia", false}} {
		n := fixture(t)
		n.server, n.me = tc.server, tc.user
		if err := n.loadBlocks(); err != nil || n.blocked("bob") != tc.blocked {
			t.Fatalf("%+v %v", tc, err)
		}
	}
	history(m)
	key(m, "b")
	if err := m.loadBlocks(); err != nil || m.blocked("bob") || m.active.mentions != 1 {
		t.Fatal("unblock", err)
	}
}
