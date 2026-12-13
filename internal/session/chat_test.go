package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestFrameBoundaries(t *testing.T) {
	data := handshake("alice")
	for split := 0; split <= len(data); split++ {
		var d decoder
		var kinds []uint16
		for _, part := range [][]byte{data[:split], data[split:]} {
			if err := d.feed(part, func(k uint16, _ []byte) error { kinds = append(kinds, k); return nil }); err != nil {
				t.Fatal(err)
			}
		}
		if len(d.pending) != 0 || !slices.Equal(kinds, []uint16{version, authenticate}) {
			t.Fatalf("incorrect framing at split %d", split)
		}
	}
	var d decoder
	if !errors.Is(d.feed([]byte{0, 1, 0, 128, 0, 0}, nil), errFrame) {
		t.Fatal("oversized frame accepted")
	}
}

func TestInvalidSync(t *testing.T) {
	for _, body := range [][]byte{nil, {8, 0}, {8, 128}, number(nil, 1, 1<<32)} {
		var c Chat
		if !errors.Is(c.handleFrame(t.Context(), serverSync, body), errFrame) {
			t.Error("accepted invalid sync")
		}
	}
}

func TestChatStartup(t *testing.T) {
	for _, first := range []bool{false, true} {
		t.Run(fmt.Sprintf("ready-first=%t", first), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			done := make(chan struct{})
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(done)
				if r.URL.RequestURI() != "/ws" || r.Header.Get("Origin") != "https://"+r.Host || r.Header.Get("Sec-WebSocket-Protocol") != "kallisti,kallisti.session.test-value" {
					t.Error("wrong websocket request")
					return
				}
				ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"kallisti"}})
				if err != nil {
					t.Error(err)
					return
				}
				defer func() { _ = ws.CloseNow() }()
				expect := func(want []byte) {
					kind, b, err := ws.Read(ctx)
					if err != nil || kind != websocket.MessageBinary || !bytes.Equal(b, want) {
						t.Error("unexpected client frame")
					}
				}
				write := func(kind websocket.MessageType, b []byte) {
					if err := ws.Write(ctx, kind, b); err != nil {
						t.Error(err)
					}
				}
				expect(handshake("alice"))
				write(websocket.MessageBinary, frame(serverSync, number(nil, 1, 7)))
				expect(silence(7))
				ready := func() { write(websocket.MessageText, []byte(`{"type":"ready","channels":[{"id":1,"name":"test"}]}`)) }
				if first {
					ready()
				}
				write(websocket.MessageBinary, silence(8))
				write(websocket.MessageBinary, silence(7))
				if !first {
					ready()
				}
				write(websocket.MessageText, []byte(`{"type":"reactions","message":42}`))
				write(websocket.MessageText, []byte(`{"type":"history","channel":1,"messages":[{"id":42}]}`))
			}))
			defer srv.Close()
			s := Session{Name: "alice", token: "test-value", origin: srv.URL, client: srv.Client()}
			c, err := s.Open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.Close() }()
			if !c.silenceConfirmed || len(c.Channels) != 1 || c.Channels[0].Name != "test" {
				t.Fatal("incomplete startup")
			}
			e, err := c.Next(ctx)
			if err != nil || e.Type != "history" || len(e.Messages) != 1 || e.Messages[0].ID != 42 {
				t.Fatal("missing history")
			}
			<-done
		})
	}
}
