//go:build unix

package inbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/coder/websocket"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// a whole run leaves timers behind, so it gets a process of its own.
func TestRunDeletesMedia(t *testing.T) {
	exit := os.Getenv("RUN_EXIT")
	if exit != "" {
		runWithMedia(t, exit)
		if !t.Failed() {
			fmt.Println("folder deleted")
			os.Exit(0)
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, exit := range []string{"quit", "cancel", "revoked"} {
		t.Run(exit, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestRunDeletesMedia$", "-test.timeout=30s")
			home := t.TempDir()
			cmd.Env = append(os.Environ(), "RUN_EXIT="+exit, "HOME="+home, "XDG_CONFIG_HOME="+home)
			if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "folder deleted") {
				t.Fatalf("%v\n%s", err, out)
			}
		})
	}
}

func runWithMedia(t *testing.T, exit string) {
	tmp, log := fakeDesktop(t, recordArguments)
	leftover := filepath.Join(tmp, mediaPrefix+strings.Repeat("A", 26))
	if err := os.Mkdir(leftover, 0700); err != nil {
		t.Fatal(err)
	}
	wav := samples["audio/wav"].data
	revoke := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			_, _ = fmt.Fprint(w, `{"name":"alice","token":"test-session"}`)
		case "/files/tone":
			_, _ = io.WriteString(w, wav)
		case "/ws":
			ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"kallisti"}})
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = ws.CloseNow() }()
			go func() {
				<-revoke
				_ = ws.Close(websocket.StatusPolicyViolation, "")
			}()
			// server sync and the echo of the mute request complete the startup.
			ctx := context.Background()
			_, _, _ = ws.Read(ctx)
			_ = ws.Write(ctx, websocket.MessageBinary, []byte{0, 5, 0, 0, 0, 2, 8, 1})
			_, mute, _ := ws.Read(ctx)
			_ = ws.Write(ctx, websocket.MessageBinary, mute)
			_ = ws.Write(ctx, websocket.MessageText, []byte(`{"type":"ready","channels":[{"id":3,"name":"general"}]}`))
			for {
				_, data, err := ws.Read(ctx)
				if err != nil {
					return
				}
				if strings.Contains(string(data), `"history"`) {
					_ = ws.Write(ctx, websocket.MessageText, fmt.Appendf(nil, `{"type":"history","channel":3,"messages":[{"id":1,"channel":3,"author":"bob","text":"tone","uploads":[{"key":"k","name":"tone.wav","type":"audio/wav","url":"/files/tone","size":%d}]}]}`, len(wav)))
				}
			}
		}
	}))
	http.DefaultTransport = srv.Client().Transport
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	account, err := session.Login(ctx, srv.URL, "alice", "password")
	if err != nil {
		t.Fatal(err)
	}
	chat, err := account.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	keys, typed := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- runProgram(ctx, chat, srv.URL, account, tea.WithInput(keys), tea.WithOutput(io.Discard), tea.WithWindowSize(80, 24))
	}()
	// an escape needs a pause to be a key of its own. the open key is repeated
	// because the history may arrive after it.
	for _, k := range []string{"\r", "\x1b"} {
		_, _ = io.WriteString(typed, k)
		time.Sleep(200 * time.Millisecond)
	}
	for ctx.Err() == nil {
		if _, err := os.Stat(log); err == nil {
			break
		}
		_, _ = io.WriteString(typed, "o")
		time.Sleep(100 * time.Millisecond)
		_, _ = io.WriteString(typed, "\r")
		time.Sleep(200 * time.Millisecond)
	}
	if len(leftovers(t, tmp)) == 0 {
		t.Fatal("nothing was opened")
	}
	if _, err := os.Stat(leftover); !errors.Is(err, os.ErrNotExist) {
		t.Error("the start kept a leftover")
	}
	switch exit {
	case "quit":
		_, _ = io.WriteString(typed, "\x03")
	case "cancel":
		cancel()
	case "revoked":
		close(revoke)
	}
	select {
	case err := <-done:
		if (err == nil) != (exit == "quit") {
			t.Error("unexpected result", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still running")
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Error("files left after exit", entries, err)
	}
}
