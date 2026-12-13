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
					write(websocket.MessageText, []byte(`{"type":"read","channel":1,"message":41,"back":true}`))
				}
				write(websocket.MessageBinary, silence(8))
				write(websocket.MessageBinary, silence(7))
				if !first {
					ready()
				}
				write(websocket.MessageText, []byte(`{"type":"reactions","channel":1,"message":42,"reactions":[{"emoji":"👍","users":["alice"],"ids":[0]}]}`))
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
			if first {
				mark, err := c.Next(ctx)
				if err != nil || mark.Type != "read" || mark.ReadID != 41 || !mark.Back {
					t.Fatal("lost startup read event")
				}
			}
			e, err := c.Next(ctx)
			if err != nil || e.Type != "reactions" || e.Channel != 1 || e.ID != 42 || len(e.Reactions) != 1 || e.Reactions[0].Emoji != "👍" || !slices.Equal(e.Reactions[0].Users, []string{"alice"}) || !slices.Equal(e.Reactions[0].IDs, []uint32{0}) {
				t.Fatal("missing reaction update")
			}
			e, err = c.Next(ctx)
			if err != nil || e.Type != "history" || len(e.Messages) != 1 || e.Messages[0].ID != 42 {
				t.Fatal("missing history")
			}
			<-done
		})
	}
}

func TestInboxEvents(t *testing.T) {
	for _, kind := range []string{"channels", "private", "roles", "read-only", "resync"} {
		if _, err := decodeEvent(fmt.Appendf(nil, `{"type":%q}`, kind)); err != ErrRefresh {
			t.Errorf("unsafe continuation on %s", kind)
		}
	}
	e, err := decodeEvent([]byte(`{"type":"error","nonce":"local","message":"secret"}`))
	if err != nil || e.Type != "error" || e.Nonce != "local" || e.Message.Text != "" {
		t.Fatal("unexpected send rejection")
	}
	e, err = decodeEvent([]byte(`{"type":"member","id":12,"name":"alice"}`))
	if err != nil || e.Peer.ID != 12 || e.Peer.Name != "alice" {
		t.Fatal("missing member")
	}
	e, err = decodeEvent([]byte(`{"type":"messages-deleted","channel":7,"ids":[10,11]}`))
	if err != nil || e.Channel != 7 || !slices.Equal(e.IDs, []int64{10, 11}) {
		t.Fatal("missing deletions")
	}
	e, err = decodeEvent([]byte(`{"type":"message-edited","message":{"channel":7,"at":123,"reply":{"id":9,"author":"alice","text":"hello"}}}`))
	if err != nil || e.Message.At != 123 || e.Message.Reply == nil || e.Message.Reply.Text != "hello" {
		t.Fatal("missing quote")
	}
}

func TestMessageSearchResults(t *testing.T) {
	e, err := decodeEvent([]byte(`{"type":"search-results","text":"word","messages":[{"id":42,"channel":-3,"authorId":0,"text":"word","edited":1234,"reactions":[{"emoji":"👍","users":["alice"],"ids":[0]}],"uploads":[{"name":"file"}],"poll":{}}]}`))
	if err != nil || e.Type != "search-results" || e.Text != "word" || len(e.Messages) != 1 {
		t.Fatal("missing search results")
	}
	m := e.Messages[0]
	if m.ID != 42 || m.Channel != -3 || m.Edited != 1234 || m.AuthorID == nil || *m.AuthorID != 0 || m.Poll == nil || m.Sticker != nil || len(m.Uploads) != 1 || len(m.Reactions) != 1 {
		t.Fatal("missing message metadata")
	}
	for _, wire := range []string{`{"type":"reactions","channel":1,"message":{}}`, `{"type":"reactions","channel":1}`, `{"type":"search-results","messages":1}`} {
		if _, err := decodeEvent([]byte(wire)); err == nil {
			t.Error("accepted malformed update")
		}
	}
}

func TestAccountID(t *testing.T) {
	c := &Chat{id: 7}
	if c.AccountID() != nil {
		t.Fatal("invented user id")
	}
	if err := c.updateVoice(userState, number(number(nil, 1, 7), 4, 0)); err != nil {
		t.Fatal(err)
	}
	if id := c.AccountID(); id == nil || *id != 0 {
		t.Fatal("lost zero account id")
	}
	if err := c.updateVoice(userState, number(number(nil, 1, 7), 4, 1<<32)); err == nil {
		t.Fatal("accepted invalid account id")
	}
}

func TestDecodeVoiceChat(t *testing.T) {
	for _, raw := range []string{`{"type":"voice-chat","channel":2}`, `{"type":"voice-chat","voice":0,"channel":-1}`} {
		if _, err := decodeEvent([]byte(raw)); err != ErrRefresh {
			t.Fatal(raw, err)
		}
	}
	e, err := decodeEvent([]byte(`{"type":"voice-chat","voice":0,"channel":9}`))
	if err != nil || e.Type != "voice-chat" || e.Voice != 0 || e.Channel != 9 {
		t.Fatal(e, err)
	}
}
