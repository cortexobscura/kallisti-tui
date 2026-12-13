package inbox

import (
	"context"
	"maps"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// each connection owns one reader. chat can queue briefly while the terminal
// redraws. voice control changes are barriers so a move or deafen always
// takes effect before the next packet reaches playback.
type reader struct {
	events  chan tea.Msg
	applied chan struct{}
	stop    context.CancelFunc
}

func (m *model) read() tea.Cmd {
	ctx, c := m.ctx, m.chat
	var start func()
	if m.reader == nil {
		parent, cancel := context.WithCancel(ctx)
		r := &reader{events: make(chan tea.Msg, 32), applied: make(chan struct{}, 1), stop: cancel}
		m.reader = r
		output := m.voice.outputPath
		start = func() { r.run(parent, c, c.Next, output) }
	}
	r := m.reader
	return func() tea.Msg {
		if start != nil {
			go start()
		}
		select {
		case msg := <-r.events:
			return msg
		case <-ctx.Done():
			return nil
		}
	}
}

func (r *reader) run(ctx context.Context, c *session.Chat, next func(context.Context) (session.Event, error), output *playback) {
	defer close(r.events)
	for ctx.Err() == nil {
		e, err := next(ctx)
		if err == nil && e.Audio != nil {
			output.play(e.Audio)
			continue
		}
		var msg tea.Msg = incoming{c, e}
		if err != nil {
			msg = failure{c, err}
		}
		select {
		case r.events <- msg:
		case <-ctx.Done():
			return
		}
		if err != nil {
			return
		}
		if e.VoiceChanged || e.VoiceDenied {
			select {
			case <-r.applied:
			case <-ctx.Done():
				return
			}
		}
	}
}

// only the socket reader and the update loop share this playback state.
// holding the lock through play lets silence and close drain in-flight work.
type playback struct {
	mu       sync.Mutex
	engine   sound
	users    map[uint32]session.VoiceUser
	self     uint32
	gains    map[uint32]int
	speakers map[uint32]speech
}

func (v *voice) route() {
	p := v.outputPath
	p.mu.Lock()
	defer p.mu.Unlock()
	self := v.self()
	if v.engine == nil || v.deaf || self.Deaf || self.ServerDeaf || self.Room != v.room || (v.pending != nil && v.pending.join) {
		p.engine = nil
		p.speakers = nil
		return
	}
	p.engine = v.engine
	for id := range p.speakers {
		if _, ok := v.state.Users[id]; !ok {
			delete(p.speakers, id)
		}
	}
	p.users = v.state.Users
	p.self = v.state.Self
	p.gains = maps.Clone(v.volumes)
}

func (p *playback) play(packet *session.AudioPacket) {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := packet.Sender
	if _, ok := p.users[id]; !ok || p.engine == nil || id == p.self {
		return
	}
	if len(packet.Opus) > 0 {
		gain, ok := p.gains[id]
		if !ok {
			gain = 100
		}
		p.engine.Play(id, packet.Sequence, packet.Opus, gain)
		if p.speakers == nil {
			p.speakers = make(map[uint32]speech)
		}
		p.speakers[id] = speech{packet.Context, time.Now()}
	}
	if packet.End {
		p.engine.End(id)
		delete(p.speakers, id)
	}
}

type speech struct {
	scope session.AudioContext
	last  time.Time
}

func (p *playback) active() map[uint32]speech {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, talk := range p.speakers {
		if time.Since(talk.last) > 400*time.Millisecond {
			delete(p.speakers, id)
		}
	}
	return maps.Clone(p.speakers)
}

type speakerTick struct{ engine sound }

func speakerTimer(engine sound) tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return speakerTick{engine} })
}
