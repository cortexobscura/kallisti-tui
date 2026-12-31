package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestRefuseInvalidArgumentsBeforePrompt(t *testing.T) {
	for _, args := range [][]string{{"login", "http://example.org"}, {"recover", "https://example.org/recover#secret"}, {"login", "https://example.org", "secret"}} {
		var output bytes.Buffer
		err := run(t.Context(), args, &output, func(string, bool) (string, error) { t.Fatal("prompted for invalid arguments"); return "", nil })
		if err == nil || strings.Contains(err.Error()+output.String(), "secret") {
			t.Fatal("invalid or sensitive arguments accepted or printed")
		}
	}
}

// without the handler the signal ends the test process.
func TestClosedTerminalCancels(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGINT} {
		ctx, stop := interruptible()
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		if err := self.Signal(sig); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
			t.Error("ignored", sig)
		}
		stop()
	}
}

func TestVersion(t *testing.T) {
	info := &debug.BuildInfo{GoVersion: "go1.0", Main: debug.Module{Version: "v0.1.0-rc.1"}, Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc123"}}}
	if got := version(info); !strings.HasPrefix(got, "kallisti-tui v0.1.0-rc.1 commit abc123 go1.0 ") {
		t.Fatalf("unexpected version line %q", got)
	}
	if got := version(&debug.BuildInfo{}); !strings.HasPrefix(got, "kallisti-tui (devel) commit unknown ") {
		t.Fatalf("unexpected unstamped version line %q", got)
	}
	var out bytes.Buffer
	if err := run(t.Context(), []string{"--version"}, &out, nil); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); len(lines) != 2 || !strings.HasPrefix(lines[1], "voice ") {
		t.Fatalf("missing version or voice line: %q", out.String())
	}
}

func TestAccountCommands(t *testing.T) {
	for _, action := range []string{"login", "recover"} {
		t.Run(action, func(t *testing.T) {
			var loggedOut atomic.Bool
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/" + action:
					_, _ = fmt.Fprint(w, `{"name":"alice","token":"session-secret"}`)
				case "/ws":
					if action != "login" {
						t.Error("unexpected chat after password reset")
					}
					http.Error(w, "private detail", http.StatusForbidden)
				case "/api/logout":
					if r.Header.Get("Authorization") != "Bearer session-secret" {
						t.Error("missing login token")
					}
					loggedOut.Store(true)
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Error("unexpected request")
				}
			}))
			defer server.Close()
			prev := http.DefaultTransport
			http.DefaultTransport = server.Client().Transport
			defer func() { http.DefaultTransport = prev }()
			answers := []string{"alice", "secret-pass"}
			if action == "recover" {
				answers = []string{server.URL + "/recover#" + strings.Repeat("x", 32), "secret-pass", "secret-pass"}
			}
			var out bytes.Buffer
			err := run(t.Context(), []string{action, server.URL}, &out, func(label string, hidden bool) (string, error) {
				if !hidden && label != "Account: " {
					t.Fatal("visible secret prompt")
				}
				value := answers[0]
				answers = answers[1:]
				return value, nil
			})
			if (err != nil) != (action == "login") || !loggedOut.Load() || len(answers) != 0 {
				t.Fatal("unexpected session lifecycle")
			}
			text := fmt.Sprint(err) + out.String()
			for _, secret := range []string{"secret", "private detail", strings.Repeat("x", 32)} {
				if strings.Contains(text, secret) {
					t.Fatal("sensitive output")
				}
			}
		})
	}
}

func TestChannelListEscapesTerminalControls(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			_, _ = fmt.Fprint(w, `{"name":"alice","token":"test-session"}`)
		case "/api/logout":
			w.WriteHeader(http.StatusNoContent)
		case "/ws":
			ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"kallisti"}})
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = ws.CloseNow() }()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if _, _, err = ws.Read(ctx); err != nil {
				t.Error(err)
				return
			}
			// server sync assigns session one. echo the client's mute confirmation.
			if err = ws.Write(ctx, websocket.MessageBinary, []byte{0, 5, 0, 0, 0, 2, 8, 1}); err != nil {
				t.Error(err)
				return
			}
			_, mute, err := ws.Read(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			if err = ws.Write(ctx, websocket.MessageBinary, mute); err != nil {
				t.Error(err)
				return
			}
			if err = ws.Write(ctx, websocket.MessageText, []byte(`{"type":"ready","channels":[{"id":3,"name":"general\u001b[2J"}]}`)); err != nil {
				t.Error(err)
			}
		}
	}))
	defer srv.Close()
	prev := http.DefaultTransport
	http.DefaultTransport = srv.Client().Transport
	defer func() { http.DefaultTransport = prev }()
	var out bytes.Buffer
	err := run(t.Context(), []string{"login", srv.URL}, &out, func(_ string, hidden bool) (string, error) {
		if hidden {
			return "private password", nil
		}
		return "alice", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "general") || !strings.Contains(text, "Signed out.") || strings.ContainsAny(text, "\x1b") || strings.Contains(text, "test-session") {
		t.Fatal("unsafe or incomplete channel listing")
	}
}
