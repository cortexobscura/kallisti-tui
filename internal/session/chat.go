package session

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

var ErrRevoked = errors.New("session revoked")

type Channel struct {
	ID   int64
	Name string
}

type Message struct {
	ID, Channel   int64
	Author, Text  string
	Verified, Bot bool
	Reply         *struct{ ID int64 }
}

type Event struct {
	Type, Nonce string
	Channel     int64
	Channels    []Channel
	Messages    []Message
	Message     Message
}

// chat is a short-lived, single-reader session for the protocol experiment.
type Chat struct {
	ws               *websocket.Conn
	decoder          decoder
	id               uint32
	silenceConfirmed bool
	Channels         []Channel
}

func (c *Chat) Close() error { return c.ws.CloseNow() }

func (s *Session) Open(ctx context.Context) (*Chat, error) {
	if s.token == "" || len(s.Name) == 0 || len(s.Name) > 256 {
		return nil, errors.New("missing or invalid session")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, s.origin+"/ws", &websocket.DialOptions{
		HTTPClient:   s.client,
		HTTPHeader:   http.Header{"Origin": {s.origin}},
		Subprotocols: []string{"kallisti", "kallisti.session." + s.token},
	})
	if err != nil {
		return nil, errors.New("session websocket connection failed")
	}
	ws.SetReadLimit(maxPayload + 1)
	c := &Chat{ws: ws}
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
			c.Channels = ev.Channels
			ready = true
		}
	}
	return c, nil
}

func (c *Chat) Next(ctx context.Context) (Event, error) {
	for {
		ev, err := c.read(ctx)
		if err != nil || ev.Type != "" {
			return ev, err
		}
	}
}

func (c *Chat) read(ctx context.Context) (Event, error) {
	kind, data, err := c.ws.Read(ctx)
	if err != nil {
		if websocket.CloseStatus(err) == websocket.StatusPolicyViolation {
			return Event{}, ErrRevoked
		}
		return Event{}, errors.New("session read failed")
	}
	if kind == websocket.MessageBinary {
		err = c.decoder.feed(data, func(kind uint16, body []byte) error { return c.handleFrame(ctx, kind, body) })
		return Event{}, err
	}
	var header struct{ Type string }
	if json.Unmarshal(data, &header) != nil || header.Type == "" {
		return Event{}, errors.New("invalid chat event")
	}
	switch header.Type {
	case "error", "resync":
		return Event{}, errors.New("chat request failed or requires resync")
	case "ready", "message", "history":
		var ev Event
		if json.Unmarshal(data, &ev) != nil {
			return Event{}, errors.New("invalid chat payload")
		}
		return ev, nil
	default:
		return Event{}, nil
	}
}

func (c *Chat) handleFrame(ctx context.Context, kind uint16, body []byte) error {
	switch kind {
	case reject:
		return errors.New("mumble login rejected")
	case userState:
		if c.id != 0 && !c.silenceConfirmed {
			id, mute, deaf, err := stateFields(body)
			if err != nil {
				return err
			}
			if id == c.id && mute && deaf {
				c.silenceConfirmed = true
			}
		}
	case serverSync:
		if c.id != 0 {
			return errFrame
		}
		id, _, _, err := stateFields(body)
		if err != nil || id == 0 {
			return errFrame
		}
		c.id = id
		if c.ws.Write(ctx, websocket.MessageBinary, silence(id)) != nil {
			return errors.New("cannot mute session")
		}
	}
	return nil
}

func (c *Chat) write(ctx context.Context, req any) error {
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if c.ws.Write(ctx, websocket.MessageText, data) != nil {
		return errors.New("chat write failed")
	}
	return nil
}

func (c *Chat) History(ctx context.Context, channel int64) error {
	return c.write(ctx, map[string]any{"type": "history", "channel": channel})
}

func (c *Chat) Send(ctx context.Context, channel, reply int64, text, nonce string) error {
	if nonce == "" || len(nonce) > 64 {
		return errors.New("invalid send nonce")
	}
	return c.write(ctx, map[string]any{"type": "send", "channel": channel, "reply": reply, "text": text, "nonce": nonce})
}
