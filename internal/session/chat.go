package session

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"sync"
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

type Reaction struct {
	Emoji string
	Users []string
	IDs   []uint32
}

type Thread struct {
	ID, Channel, Start int64
	Name               string
	Replies            int
	Archived           bool
	Quote              *Quote
}

type Message struct {
	Thread                   *Thread
	Edited                   int64
	Reactions                []Reaction
	Poll, Sticker            *struct{}
	Uploads                  []Upload
	ID, Channel, At          int64
	Author, Text, MentionAll string
	AuthorID                 *uint32
	Verified, Bot, NoPing    bool
	Reply                    *Quote
}

type Event struct {
	Token                     string
	UploadMax                 int64
	MaxUploads                int
	Thread                    Thread
	Threads                   []Thread
	Follows                   []int64
	Text                      string
	Reactions                 []Reaction
	VoiceChanged, VoiceDenied bool         `json:"-"`
	Audio                     *AudioPacket `json:"-"`
	Type, Nonce               string
	Channel, ID               int64
	IDs                       []int64
	Channels                  []Channel
	Messages                  []Message
	Message                   Message
	More, Back, Gone          bool
	ReadID                    int64
	Reads                     map[int64]int64
	Summary                   []Summary
	Directs                   []Direct
	Members                   []Peer
	Peer                      Peer
}

// chat has one reader. writes can run alongside it.
type Chat struct {
	account          *Session
	voiceMu          sync.RWMutex
	voice            VoiceState
	opened           bool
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

func (c *Chat) Next(ctx context.Context) (Event, error) {
	for {
		if len(c.pending) > 0 {
			e := c.pending[0]
			c.pending[0] = Event{}
			c.pending = c.pending[1:]
			return e, nil
		}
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
		var ev Event
		err = c.decoder.feed(data, func(kind uint16, body []byte) error {
			if kind == udpTunnel {
				if c.opened && len(c.pending) < 64 {
					if packet := decodeAudio(body); packet != nil {
						c.pending = append(c.pending, Event{Type: "audio", Audio: packet})
					}
				}
				return nil
			}
			if err := c.handleFrame(ctx, kind, body); err != nil {
				return err
			}
			if c.opened {
				switch kind {
				case channelState, channelRemove, userState, userRemove, permissionQuery:
					ev.Type = "voice"
					ev.VoiceChanged = true
				case permissionDenied:
					ev.Type = "voice"
					ev.VoiceDenied = true
				}
			}
			return nil
		})
		return ev, err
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
	case "reactions":
		// the reactions event uses a numeric message id where edits use an object.
		var update struct {
			Channel, Message int64
			Reactions        []Reaction
		}
		if json.Unmarshal(data, &update) != nil || update.Message <= 0 || update.Channel == 0 {
			return Event{}, errors.New("invalid reaction update")
		}
		return Event{Type: header.Type, Channel: update.Channel, ID: update.Message, Reactions: update.Reactions}, nil
	case "follows":
		var update struct{ Threads []int64 }
		if json.Unmarshal(data, &update) != nil {
			return Event{}, errors.New("invalid thread follows")
		}
		return Event{Type: header.Type, Follows: update.Threads}, nil
	case "upload-token", "thread", "thread-deleted", "search-results", "ready", "message", "history", "dm", "message-edited", "message-deleted", "messages-deleted":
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
	case channelState, channelRemove, userState, userRemove, permissionQuery:
		return c.updateVoice(kind, body)
	case serverSync:
		fields, err := parseFields(body)
		id := fields[1].value
		if err != nil || c.id != 0 || id == 0 || id > math.MaxUint32 {
			return errFrame
		}
		c.id = uint32(id)
		c.voice.Self = c.id
		c.voice.Lobby = fields[4].value&allowSpeak == 0
		if c.ws.Write(ctx, websocket.MessageBinary, silence(c.id)) != nil {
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
	return c.SendFiles(ctx, channel, reply, text, nonce, nil)
}

func (c *Chat) RequestUpload(ctx context.Context) error {
	return c.write(ctx, map[string]string{"type": "upload-token"})
}

func (c *Chat) SendFiles(ctx context.Context, channel, reply int64, text, nonce string, files []Upload) error {
	if nonce == "" || len(nonce) > 64 {
		return errors.New("invalid send nonce")
	}
	req := map[string]any{"type": "send", "channel": channel, "reply": reply, "text": text, "nonce": nonce}
	if len(files) > 0 {
		if len(files) > c.Initial.MaxUploads {
			return errors.New("too many attachments")
		}
		keys := make([]map[string]string, len(files))
		for i, file := range files {
			if file.Key == "" {
				return errors.New("missing attachment key")
			}
			keys[i] = map[string]string{"key": file.Key}
		}
		req["uploads"] = keys
	}
	return c.write(ctx, req)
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

func (c *Chat) React(ctx context.Context, id int64, emoji string, on bool) error {
	return c.write(ctx, map[string]any{"type": "react", "message": id, "emoji": emoji, "on": on})
}

func (c *Chat) Edit(ctx context.Context, id int64, text string) error {
	return c.write(ctx, map[string]any{"type": "edit-message", "message": id, "text": text})
}

func (c *Chat) Delete(ctx context.Context, id int64) error {
	return c.write(ctx, map[string]any{"type": "delete-message", "message": id})
}

func (c *Chat) Search(ctx context.Context, text string) error {
	return c.write(ctx, map[string]any{"type": "search", "text": text})
}

func (c *Chat) CreateThread(ctx context.Context, message int64, name string) error {
	return c.write(ctx, map[string]any{"type": "create-thread", "message": message, "name": name})
}
