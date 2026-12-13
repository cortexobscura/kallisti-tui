package inbox

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/cortexobscura/kallisti-tui/internal/audio"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

type sound interface {
	Capture(audio.CaptureOptions) (<-chan audio.Frame, error)
	Transmitting() bool
	DeviceLoss() string
	StopCapture()
	Play(uint32, uint64, []byte, int)
	End(uint32)
	Stats() audio.Stats
	Silence()
	Close()
}

type voice struct {
	lookup            *voiceChatRequest
	stored            *room
	recording         []uint32
	capture           audio.CaptureOptions
	state             session.VoiceState
	panel, confirming bool
	cancelUnmute      bool
	started           time.Time
	index             int
	target            uint32
	input, output     string
	message           string
	deviceLoss        string
	engine            sound
	room              uint32
	pending           *voiceRequest
	mic               *microphone
	deaf              bool
	volumes           map[uint32]int
	outputPath        *playback
}

type microphone struct{ stop context.CancelFunc }
type micStopped struct{ mic *microphone }
type voiceRequest struct{ muted, deaf, join, leave bool }
type voiceTimeout struct{ request *voiceRequest }

func (v *voice) self() session.VoiceUser { return v.state.Users[v.state.Self] }

func (v *voice) mute() {
	if v.mic != nil {
		v.mic.stop()
		v.mic = nil
		v.engine.StopCapture()
	}
}

func (v *voice) close() {
	v.mute()
	if v.engine != nil {
		v.deaf = true
		v.route()
		v.engine.Close()
	}
	v.engine = nil
	v.pending = nil
	v.deaf = false

	v.confirming = false
}

func (m *model) joinVoice(engine sound, room uint32) tea.Cmd {
	v := &m.voice
	if v.started.IsZero() {
		v.started = time.Now()
	}
	v.deviceLoss = ""
	v.engine = engine
	v.room = room
	v.message = ""
	return tea.Batch(m.requestVoice(&voiceRequest{join: true, muted: true}), speakerTimer(engine))
}

func (m *model) requestVoice(req *voiceRequest) tea.Cmd {
	v := &m.voice
	if req.muted {
		v.mute()
	}
	if req.deaf && v.engine != nil {
		v.deaf = true
		v.route()
		v.engine.Silence()
	}
	v.cancelUnmute = false
	v.pending = req
	room := v.room
	return tea.Batch(m.write(func(c *session.Chat, ctx context.Context) error {
		switch {
		case req.join:
			return c.JoinVoice(ctx, room)
		case req.leave:
			return c.LeaveVoice(ctx)
		default:
			return c.SetVoice(ctx, req.muted, req.deaf)
		}
	}), tea.Tick(5*time.Second, func(time.Time) tea.Msg { return voiceTimeout{req} }))
}

func (m *model) leaveVoice(reason string) tea.Cmd {
	v := &m.voice
	m.closeVoice()
	v.message = reason
	if !v.state.Lobby && v.self().Muted && v.self().Deaf {
		return nil
	}
	return m.requestVoice(&voiceRequest{leave: true, muted: true, deaf: true})
}

// only a confirmed unmute requested by this terminal can start capture.
func (m *model) syncVoice(state session.VoiceState, denied bool) tea.Cmd {
	v := &m.voice
	v.state = state
	if !v.joined() {
		m.dropVoiceChat()
	} else if v.stored != nil {
		v.stored.name = "Voice · " + state.Rooms[v.room]
	}
	defer v.route()
	for id := range v.volumes {
		if _, ok := state.Users[id]; !ok {
			delete(v.volumes, id)
		}
	}
	self, present := state.Users[state.Self]
	req := v.pending
	if denied && req != nil {
		m.closeVoice()
		v.message = "Voice request refused · audio off"
		return nil
	}
	if req != nil && req.leave {
		if self.Room == session.TextOnly || ((!state.Lobby || self.Room == 0) && self.Muted && self.Deaf) {
			v.pending = nil
		}
		return nil
	}
	if v.engine == nil {
		return nil
	}
	if req != nil && req.join && self.Room != v.room {
		return nil
	}
	if !present || self.Room != v.room || self.Room == session.TextOnly {
		m.closeVoice()
		v.message = "Voice moved · audio off"
		return m.write(func(c *session.Chat, ctx context.Context) error { return c.SetVoice(ctx, true, true) })
	}
	if self.Muted || self.Deaf || self.ServerMuted || self.ServerDeaf || self.Suppressed {
		live := v.mic != nil
		v.mute()
		if live && !self.Muted && !self.Deaf {
			return m.requestVoice(&voiceRequest{muted: true})
		}
	}
	if self.Deaf || self.ServerDeaf {
		v.route()
		v.engine.Silence()
	}
	if req == nil || self.Muted != req.muted || self.Deaf != req.deaf {
		return nil
	}
	v.pending = nil
	v.deaf = self.Deaf
	if req.muted {
		return nil
	}
	if v.cancelUnmute {
		return m.requestVoice(&voiceRequest{muted: true})
	}
	if self.ServerMuted || self.ServerDeaf || self.Suppressed {
		v.message = "Server blocked microphone"
		return m.requestVoice(&voiceRequest{muted: true})
	}
	packets, err := v.engine.Capture(v.capture)
	if err != nil {
		v.message = "Microphone unavailable · listening only"
		return m.requestVoice(&voiceRequest{muted: true})
	}
	ctx, cancel := context.WithCancel(m.ctx)
	mic := &microphone{stop: cancel}
	v.mic = mic
	chat, parent := m.chat, m.ctx
	room, started := v.room, v.started
	return func() tea.Msg {
		var seq uint64
		start := true
		for {
			select {
			case <-ctx.Done():
				return nil
			case p, ok := <-packets:
				if ctx.Err() != nil {
					return nil
				}
				if !ok {
					return micStopped{mic}
				}
				// mumble counts 10 ms units even for 20 ms opus packets.
				if start {
					elapsed := time.Since(started) / (10 * time.Millisecond)
					if elapsed < 0 {
						return micStopped{mic}
					}
					seq = max(seq, uint64(elapsed))
				}
				writeCtx, done := context.WithTimeout(parent, 2*time.Second)
				err := chat.SendRoomAudio(writeCtx, room, seq, p.Opus, p.End)
				seq += 2
				start = p.End
				done()
				if err != nil {
					return micStopped{mic}
				}
			}
		}
	}
}

func (v *voice) volume(user uint32) int {
	if gain, ok := v.volumes[user]; ok {
		return gain
	}
	return 100
}
