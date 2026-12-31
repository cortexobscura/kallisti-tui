package session

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/encoding/protowire"
)

const (
	udpTunnel               = 1
	channelRemove           = 6
	channelState            = 7
	userRemove              = 8
	permissionDenied        = 12
	permissionQuery         = 20
	allowSpeak              = 8
	makeChannel             = 0x40
	TextOnly         uint32 = math.MaxUint32 - 1
	maxOpus                 = 1275
)

var ErrVoiceInactive = errors.New("voice transmission inactive")

type VoiceState struct {
	Self  uint32
	Lobby bool
	Rooms map[uint32]string
	Users map[uint32]VoiceUser
	// may manage the text channels of the built-in server.
	Manage bool
}

type VoiceUser struct {
	account                             uint32
	registered                          bool
	Name                                string
	Room                                uint32
	Muted, Deaf                         bool
	ServerMuted, ServerDeaf, Suppressed bool
}

type AudioContext uint32

const (
	RoomAudio AudioContext = iota
	Shout
	Whisper
	Listener
)

type AudioPacket struct {
	Context  AudioContext
	End      bool
	Sender   uint32
	Sequence uint64
	Opus     []byte
}

// account ids identify message authors across sessions. zero is a valid id.
func (c *Chat) AccountID() *uint32 {
	c.voiceMu.RLock()
	defer c.voiceMu.RUnlock()
	u := c.voice.Users[c.id]
	if !u.registered {
		return nil
	}
	return &u.account
}

func (c *Chat) Voice() VoiceState {
	c.voiceMu.RLock()
	defer c.voiceMu.RUnlock()
	v := c.voice
	v.Rooms = maps.Clone(v.Rooms)
	v.Users = maps.Clone(v.Users)
	return v
}

func (f wireField) apply(flag *bool) {
	if f.present {
		*flag = f.value != 0
	}
}

func (c *Chat) updateVoice(kind uint16, body []byte) error {
	f, err := parseFields(body)
	rawID := f[1].value
	if err != nil || !f[1].present || rawID > math.MaxUint32 {
		return errFrame
	}
	id := uint32(rawID)
	c.voiceMu.Lock()
	defer c.voiceMu.Unlock()
	v := &c.voice
	switch kind {
	case channelState:
		if f[3].data != nil {
			if v.Rooms == nil {
				v.Rooms = make(map[uint32]string)
			}
			v.Rooms[id] = string(f[3].data)
		}
	case channelRemove:
		delete(v.Rooms, id)
	case permissionQuery:
		if id == 0 && f[2].present {
			v.Lobby = f[2].value&allowSpeak == 0
			v.Manage = f[2].value&makeChannel != 0
		}
	case userRemove:
		if id == c.id {
			return ErrRevoked
		}
		delete(v.Users, id)
	case userState:
		if v.Users == nil {
			v.Users = make(map[uint32]VoiceUser)
		}
		u := v.Users[id]
		if f[3].data != nil {
			u.Name = string(f[3].data)
		}
		if f[4].present {
			account := f[4].value
			if account > math.MaxUint32 {
				return errFrame
			}
			u.account = uint32(account)
			u.registered = true
		}
		if f[5].present {
			room := f[5].value
			if room > math.MaxUint32 {
				return errFrame
			}
			u.Room = uint32(room)
		}
		f[6].apply(&u.ServerMuted)
		f[7].apply(&u.ServerDeaf)
		f[8].apply(&u.Suppressed)
		f[9].apply(&u.Muted)
		f[10].apply(&u.Deaf)
		v.Users[id] = u
		if id == c.id && id != 0 && f[9].value != 0 && f[10].value != 0 {
			c.silenceConfirmed = true
		}
	}
	return nil
}

func (c *Chat) writeVoice(ctx context.Context, kind uint16, body []byte) error {
	if c.ws.Write(ctx, websocket.MessageBinary, frame(kind, body)) != nil {
		return ErrDisconnected
	}
	return nil
}

func (c *Chat) JoinVoice(ctx context.Context, room uint32) error {
	if room >= TextOnly {
		return ErrVoiceInactive
	}
	return c.configureVoice(ctx, &room, true, false)
}

func (c *Chat) SetVoice(ctx context.Context, muted, deaf bool) error {
	return c.configureVoice(ctx, nil, muted, deaf)
}

func (c *Chat) LeaveVoice(ctx context.Context) error {
	c.voiceMu.RLock()
	room := c.voice.Users[c.id].Room
	lobby := c.voice.Lobby
	c.voiceMu.RUnlock()
	// never take voice back from another device just to leave.
	if room == TextOnly || !lobby {
		return c.SetVoice(ctx, true, true)
	}
	root := uint32(0)
	return c.configureVoice(ctx, &root, true, true)
}

func (c *Chat) configureVoice(ctx context.Context, room *uint32, muted, deaf bool) error {
	body := number(nil, 1, uint64(c.id))
	if room != nil {
		body = number(body, 5, uint64(*room))
	}
	var muteFlag, deafFlag uint64
	if muted || deaf {
		muteFlag = 1
	}
	if deaf {
		deafFlag = 1
	}
	return c.writeVoice(ctx, userState, number(number(body, 9, muteFlag), 10, deafFlag))
}

func (c *Chat) SendRoomAudio(ctx context.Context, room uint32, sequence uint64, opus []byte, end bool) error {
	c.voiceMu.RLock()
	u, ok := c.voice.Users[c.id]
	lobby := c.voice.Lobby && u.Room == 0
	c.voiceMu.RUnlock()
	if !ok || room != u.Room || lobby || u.Room == TextOnly || u.Muted || u.Deaf || u.ServerMuted || u.ServerDeaf || u.Suppressed {
		return ErrVoiceInactive
	}
	if len(opus) == 0 || len(opus) > maxOpus {
		return errFrame
	}
	body := number([]byte{0}, 1, 0)
	body = number(body, 4, sequence)
	body = protowire.AppendBytes(protowire.AppendTag(body, 5, protowire.BytesType), opus)
	if end {
		body = number(body, 16, 1)
	}
	return c.writeVoice(ctx, udpTunnel, body)
}

func decodeAudio(body []byte) *AudioPacket {
	if len(body) == 0 || body[0] != 0 {
		return nil
	}
	f, err := parseFields(body[1:])
	scope, sender := f[2].value, f[3].value
	if err != nil || scope > math.MaxUint32 || sender == 0 || sender > math.MaxUint32 || (len(f[5].data) == 0 && f[16].value == 0) || len(f[5].data) > maxOpus {
		return nil
	}
	return &AudioPacket{Context: AudioContext(scope), End: f[16].value != 0, Sender: uint32(sender), Sequence: f[4].value, Opus: slices.Clone(f[5].data)}
}
