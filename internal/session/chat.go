package session

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

var (
	ErrRevoked      = errors.New("session revoked")
	ErrDisconnected = errors.New("connection interrupted")
	ErrRefresh      = errors.New("chat access or state changed")
)

type Channel struct {
	ID   int64
	Name string
}

type Peer struct {
	ID   uint32
	Name string
}

type Direct struct {
	Channel int64
	Peer    Peer
}

type Summary struct {
	Channel, Latest int64
	Mentions        int
}

type Quote struct {
	ID           int64
	Author, Text string
}

type Message struct {
	ID, Channel, At          int64
	Author, Text, MentionAll string
	AuthorID                 *uint32
	Verified, Bot, NoPing    bool
	Reply                    *Quote
}

type Event struct {
	Type, Nonce      string
	Channel, ID      int64
	IDs              []int64
	Channels         []Channel
	Messages         []Message
	Message          Message
	More, Back, Gone bool
	ReadID           int64
	Reads            map[int64]int64
	Summary          []Summary
	Directs          []Direct
	Members          []Peer
	Peer             Peer
}

// chat has one reader. writes can run alongside it.
type Chat struct {
	ws               *websocket.Conn
	decoder          decoder
	id               uint32
	silenceConfirmed bool
	Channels         []Channel
	Initial          Event
	pending          []Event
}

func (c *Chat) Close() error {
	if c.ws == nil {
		return nil
	}
	return c.ws.CloseNow()
}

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
	return c, nil
}

func (c *Chat) Next(ctx context.Context) (Event, error) {
	if len(c.pending) > 0 {
		e := c.pending[0]
		c.pending[0] = Event{}
		c.pending = c.pending[1:]
		return e, nil
	}
	for {
		ev, err := c.read(ctx)
		if err != nil || ev.Type != "" {
			return ev, err
		}
	}
}

func (c *Chat) read(ctx context.Context) (Event, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	kind, data, err := c.ws.Read(ctx)
	if err != nil {
		switch websocket.CloseStatus(err) {
		case websocket.StatusPolicyViolation:
			return Event{}, ErrRevoked
		case -1, websocket.StatusGoingAway, websocket.StatusInternalError:
			return Event{}, ErrDisconnected
		}
		return Event{}, errors.New("server closed chat")
	}
	if kind == websocket.MessageBinary {
		err = c.decoder.feed(data, func(kind uint16, body []byte) error { return c.handleFrame(ctx, kind, body) })
		return Event{}, err
	}
	return decodeEvent(data)
}

func decodeEvent(data []byte) (Event, error) {
	var header struct{ Type, Nonce string }
	if json.Unmarshal(data, &header) != nil || header.Type == "" {
		return Event{}, errors.New("invalid chat event")
	}
	switch header.Type {
	case "resync", "channels", "private", "roles", "read-only":
		return Event{}, ErrRefresh
	case "error":
		return Event{Type: "error", Nonce: header.Nonce}, nil
	case "member":
		var m struct {
			Peer
			Gone bool
		}
		if json.Unmarshal(data, &m) != nil {
			return Event{}, errors.New("invalid member event")
		}
		if !m.Gone && m.Name == "" {
			return Event{}, nil
		}
		return Event{Type: "member", Peer: m.Peer, Gone: m.Gone}, nil
	case "read":
		var mark struct {
			Channel, Message int64
			Back             bool
		}
		if json.Unmarshal(data, &mark) != nil {
			return Event{}, errors.New("invalid read event")
		}
		return Event{Type: "read", Channel: mark.Channel, ReadID: mark.Message, Back: mark.Back}, nil
	case "ready", "message", "history", "dm", "message-edited", "message-deleted", "messages-deleted":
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
			return ErrDisconnected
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
		return ErrDisconnected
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

func (c *Chat) Older(ctx context.Context, channel, before int64) error {
	return c.write(ctx, map[string]any{"type": "history", "channel": channel, "before": before})
}

func (c *Chat) MarkRead(ctx context.Context, channel, message int64) error {
	return c.write(ctx, map[string]any{"type": "mark-read", "channel": channel, "message": message})
}

func (c *Chat) Direct(ctx context.Context, user uint32) error {
	return c.write(ctx, map[string]any{"type": "dm", "user": user})
}

func (c *Chat) Ping(ctx context.Context) error {
	if c.ws.Write(ctx, websocket.MessageBinary, frame(3, nil)) != nil {
		return ErrDisconnected
	}
	return nil
}
