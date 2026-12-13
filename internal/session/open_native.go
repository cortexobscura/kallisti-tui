//go:build !js

package session

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

func (s *Session) Open(ctx context.Context) (*Chat, error) {
	if s.token == "" || len(s.Name) == 0 || len(s.Name) > 256 {
		return nil, errors.New("missing or invalid session")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ws, resp, err := websocket.Dial(ctx, s.origin+"/ws", &websocket.DialOptions{
		HTTPClient:   s.client,
		HTTPHeader:   http.Header{"Origin": {s.origin}},
		Subprotocols: []string{"kallisti", "kallisti.session." + s.token},
	})
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			return nil, ErrRevoked
		}
		return nil, ErrDisconnected
	}
	ws.SetReadLimit(maxPayload + 1)
	snapshot := *s
	c := &Chat{ws: ws, account: &snapshot}
	if ws.Subprotocol() != "kallisti" || ws.Write(ctx, websocket.MessageBinary, handshake(s.Name)) != nil {
		_ = c.Close()
		return nil, errors.New("session handshake failed")
	}
	ready := false
	for !ready || !c.silenceConfirmed {
		ev, err := c.read(ctx)
		if err != nil {
			_ = c.Close()
			return nil, err
		}
		if ev.Type == "ready" {
			if c.id == 0 {
				_ = c.Close()
				return nil, errors.New("chat ready before server sync")
			}
			c.Initial = ev
			c.Channels = ev.Channels
			ready = true
		} else if ev.Type != "" {
			if ev.Type == "error" || len(c.pending) >= 64 {
				_ = c.Close()
				return nil, errors.New("chat startup failed")
			}
			c.pending = append(c.pending, ev)
		}
	}
	c.opened = true
	return c, nil
}
