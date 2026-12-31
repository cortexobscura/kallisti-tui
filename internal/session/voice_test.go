package session

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

func TestVoiceDeltas(t *testing.T) {
	c := &Chat{id: 7}
	apply := func(kind uint16, body []byte) {
		t.Helper()
		if err := c.handleFrame(t.Context(), kind, body); err != nil {
			t.Fatal(err)
		}
	}
	room := number(nil, 1, 5)
	user := number(nil, 1, 7)
	apply(channelState, fieldString(room, 3, "studio"))
	apply(userState, number(fieldString(user, 3, "alice"), 5, 5))
	apply(userState, number(user, 9, 1))
	apply(userState, number(user, 6, 1))
	snapshot := c.Voice()
	if snapshot.Rooms[5] != "studio" || snapshot.Users[7] != (VoiceUser{Name: "alice", Room: 5, Muted: true, ServerMuted: true}) {
		t.Fatalf("lost state: %+v", snapshot)
	}
	apply(userState, number(user, 9, 0))
	apply(channelRemove, room)
	if !snapshot.Users[7].Muted || snapshot.Rooms[5] != "studio" || len(c.Voice().Rooms) != 0 || c.Voice().Users[7].Muted {
		t.Fatal("snapshot shared with live state")
	}
	apply(permissionQuery, number(number(nil, 1, 0), 2, 0))
	if !c.Voice().Lobby {
		t.Fatal("missing lobby")
	}
	apply(permissionQuery, number(number(nil, 1, 0), 2, allowSpeak))
	if c.Voice().Lobby {
		t.Fatal("stale lobby")
	}
	for _, manage := range []bool{true, false} {
		rights := uint64(allowSpeak)
		if manage {
			rights |= makeChannel
		}
		apply(permissionQuery, number(number(nil, 1, 0), 2, rights))
		apply(permissionQuery, number(number(nil, 1, 5), 2, makeChannel^rights&makeChannel))
		if c.Voice().Manage != manage {
			t.Fatal("wrong right to manage text channels", manage)
		}
	}
	apply(userState, number(nil, 1, 8))
	apply(userRemove, number(nil, 1, 8))
	if _, ok := c.Voice().Users[8]; ok {
		t.Fatal("removed user retained")
	}
	for _, bad := range [][]byte{{8, 128}, number(nil, 1, 1<<32), number(user, 5, 1<<32)} {
		if !errors.Is(c.updateVoice(userState, bad), errFrame) {
			t.Error("accepted invalid user state")
		}
	}
}

func TestBlockedTransmission(t *testing.T) {
	for _, u := range []VoiceUser{{Muted: true}, {Deaf: true}, {ServerMuted: true}, {ServerDeaf: true}, {Suppressed: true}, {Room: TextOnly}, {Room: 0}} {
		c := &Chat{id: 1, voice: VoiceState{Users: map[uint32]VoiceUser{1: u}, Lobby: u.Room == 0 && u == (VoiceUser{})}}
		if !errors.Is(c.SendRoomAudio(t.Context(), u.Room, 5, []byte{1}, false), ErrVoiceInactive) {
			t.Errorf("not blocked: %+v", u)
		}
	}
}

func TestAudioPacket(t *testing.T) {
	body := number([]byte{0}, 3, 12)
	body = number(body, 4, math.MaxUint64)
	opus := []byte{0xf8, 0xff, 0xfe}
	body = fieldString(body, 5, string(opus))
	packet := decodeAudio(body)
	clear(body)
	if packet == nil || packet.Sender != 12 || packet.Sequence != math.MaxUint64 || !bytes.Equal(packet.Opus, opus) {
		t.Fatalf("bad packet: %+v", packet)
	}
	for _, bad := range [][]byte{nil, {1, 2}, {0, 24, 128}, number([]byte{0}, 3, 1), fieldString(number([]byte{0}, 3, 1<<32), 5, "x"), fieldString(number([]byte{0}, 3, 1), 5, string(make([]byte, maxOpus+1)))} {
		if decodeAudio(bad) != nil {
			t.Error("accepted invalid packet")
		}
	}
}

func TestVoiceIsolation(t *testing.T) {
	ev, err := decodeEvent([]byte(`{"type":"message","VoiceChanged":true,"VoiceDenied":true,"Audio":{"Sender":42,"Opus":"AAAA"}}`))
	if err != nil || ev.VoiceChanged || ev.VoiceDenied || ev.Audio != nil {
		t.Fatal("chat event injected voice data")
	}

	c := &Chat{id: 1, voice: VoiceState{Users: map[uint32]VoiceUser{1: {Room: 2}}}}
	if !errors.Is(c.SendRoomAudio(t.Context(), 3, 5, []byte{1}, false), ErrVoiceInactive) {
		t.Fatal("transmission continued across room move")
	}
}

func TestVoiceTerminator(t *testing.T) {
	for _, data := range []string{"", "opus"} {
		body := number([]byte{0}, 3, 7)
		if data != "" {
			body = fieldString(body, 5, data)
		}
		got := decodeAudio(number(body, 16, 1))
		if got == nil || !got.End || got.Sender != 7 || string(got.Opus) != data {
			t.Fatalf("lost terminator: %+v", got)
		}
	}
}

func TestAudioDeliveryContext(t *testing.T) {
	for raw, want := range map[uint64]AudioContext{0: RoomAudio, 1: Shout, 2: Whisper, 3: Listener, 44: 44} {
		body := number(number([]byte{0}, 2, raw), 3, 11)
		packet := decodeAudio(fieldString(body, 5, "opus"))
		if packet == nil || packet.Context != want || packet.Sender != 11 {
			t.Fatal(packet)
		}
	}
	if decodeAudio(number(number(number([]byte{0}, 2, 1<<32+2), 3, 11), 16, 1)) != nil {
		t.Fatal("overflow changed scope")
	}
}
