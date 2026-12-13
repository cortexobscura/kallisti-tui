package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/profiles"
	"github.com/cortexobscura/kallisti-tui/internal/session"
	"github.com/zalando/go-keyring"
)

func TestSavedProfiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("AppData", home)
	keyring.MockInit()
	var failLogout, revoked atomic.Bool
	var logins, logouts atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/login" && r.Header.Get("Authorization") != "Bearer test-secret" {
			t.Error("missing saved login")
		}
		switch r.URL.Path {
		case "/api/login":
			logins.Add(1)
			_, _ = fmt.Fprint(w, `{"name":"alice","token":"test-secret"}`)
		case "/api/me":
			if revoked.Load() {
				w.WriteHeader(401)
				return
			}
			_, _ = fmt.Fprint(w, `{"name":"renamed"}`)
		case "/api/logout":
			logouts.Add(1)
			if failLogout.Load() {
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(204)
		default:
			t.Error("unexpected request")
		}
	}))
	defer srv.Close()
	old := http.DefaultTransport
	http.DefaultTransport = srv.Client().Transport
	defer func() { http.DefaultTransport = old }()
	command := func(success bool, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		err := run(t.Context(), args, &out, func(label string, hidden bool) (string, error) {
			if args[0] != "login" {
				t.Fatal("unexpected prompt")
			}
			if hidden {
				return "private-password", nil
			}
			return "alice", nil
		})
		result := out.String() + fmt.Sprint(err)
		if (err == nil) != success || strings.Contains(result, "secret") || strings.Contains(result, "private-password") {
			t.Fatalf("unexpected result for %v", args)
		}
		return result
	}
	command(false, "profile", "add", "../bad", srv.URL)
	command(false, "profile", "add", "bad", "http://example.org")
	command(true, "profile", "add", "work", srv.URL)
	command(false, "profile", "add", "work", "https://other.example")
	command(true, "profile", "add", "home", "https://other.example")
	command(true, "login", "work")
	command(true, "login", "work")
	command(false, "profile", "remove", "work")
	if logins.Load() != 1 || logouts.Load() != 0 {
		t.Fatal("unexpected login lifecycle")
	}
	text := command(true, "profile", "list")
	if !strings.Contains(text, "saved login") || !strings.Contains(text, "one-shot") || strings.Index(text, "home") > strings.Index(text, "work") {
		t.Fatal(text)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "kallisti-tui", "profiles.json")
	data, err := os.ReadFile(file)
	if err != nil || bytes.Contains(data, []byte("secret")) || bytes.Contains(data, []byte("private-password")) || bytes.Contains(data, []byte("alice")) {
		t.Fatal("leaked credentials")
	}
	store, err := profiles.Open()
	if err != nil {
		t.Fatal(err)
	}
	p := store.Entries()["work"]
	store.Close()
	if _, err = p.Restore("home"); err == nil {
		t.Fatal("cross-profile restore")
	}
	changed := p
	changed.Origin = "https://other.example"
	if _, err = changed.Restore("work"); err == nil {
		t.Fatal("cross-origin restore")
	}
	s, err := p.Restore("work")
	if err != nil || s.Verify(t.Context()) != nil || s.Name != "renamed" {
		t.Fatal("failed to verify current identity")
	}
	revoked.Store(true)
	if !errors.Is(resumeChat(t.Context(), srv.URL, s), session.ErrRevoked) {
		t.Fatal("revoked login reopened")
	}
	command(true, "login", "work")
	if logins.Load() != 2 {
		t.Fatal("expired login not replaced")
	}
	if _, err = p.Restore("work"); err == nil {
		t.Fatal("stale key remains")
	}
	store, err = profiles.Open()
	if err != nil {
		t.Fatal(err)
	}
	p = store.Entries()["work"]
	store.Close()
	failLogout.Store(true)
	command(false, "logout", "work")
	if _, err = p.Restore("work"); err != nil {
		t.Fatal("lost retry credential")
	}
	failLogout.Store(false)
	command(true, "logout", "work")
	if _, err = p.Restore("work"); err == nil {
		t.Fatal("keyring entry survived logout")
	}
	command(true, "login", "work")
	command(true, "profile", "forget", "work")
	if logouts.Load() != 2 {
		t.Fatal("local forget contacted server")
	}
	command(true, "profile", "remove", "work")
	keyring.MockInitWithError(errors.New("keyring secret"))
	command(true, "profile", "add", "test", srv.URL)
	command(false, "login", "test")
	if logouts.Load() != 3 {
		t.Fatal("failed save leaked a session")
	}
	if strings.Contains(command(true, "profile", "list"), "saved login") {
		t.Fatal("failed save recorded")
	}
}

func TestMumbleOnlyLoginStopsBeforeSession(t *testing.T) {
	home := t.TempDir()
	for _, env := range []string{"XDG_CONFIG_HOME", "HOME", "AppData"} {
		t.Setenv(env, home)
	}
	keyring.MockInit()
	var requests atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/api/login" {
			t.Error("unexpected connection after login")
		}
		_, _ = fmt.Fprint(w, `{"name":"private-name","mumble":true}`)
	}))
	defer srv.Close()
	old := http.DefaultTransport
	http.DefaultTransport = srv.Client().Transport
	defer func() { http.DefaultTransport = old }()
	var out bytes.Buffer
	if err := run(t.Context(), []string{"profile", "add", "work", srv.URL}, &out, nil); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"login", "work"}, {"chat", srv.URL}} {
		err := run(t.Context(), args, &out, func(string, bool) (string, error) { return "private-input", nil })
		if err == nil || !strings.Contains(err.Error(), "Kallisti web account") || !strings.Contains(err.Error(), "password") || strings.Contains(out.String()+err.Error(), "private") {
			t.Fatal("missing or unsafe account guidance")
		}
	}
	store, err := profiles.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if store.Entries()["work"].Key != "" || requests.Load() != 2 {
		t.Fatal("stored a session or tried to connect after login")
	}
}
