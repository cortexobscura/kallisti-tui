//go:build cgo && (linux || darwin || freebsd)

package audio

import (
	"encoding/binary"
	"math"
	"sync"
	"time"
)

const (
	perMS           = rate / 1000
	capacitySamples = 300 * perMS
	maxPLC          = 60 * perMS
	pause           = 200 * time.Millisecond
)

type stream struct {
	decoder  uintptr
	arrived  time.Time
	sequence uint64
	duration int
	jitter   time.Duration

	// the device consumes delay before the first sample, even for a single
	// packet utterance. the ring never grows or shifts inside the callback.
	queue              [capacitySamples]float32
	head, count, delay int
	dry                bool
}

type mixer struct {
	// only the producer and lifecycle operations touch the decoders. the
	// callback needs just the output lock, never held across opus calls.
	ingest           sync.Mutex
	output           sync.Mutex
	streams          map[uint32]*stream
	samples          [maxSamples + maxPLC]float32
	underruns, drops int
}

func (m *mixer) speaker(id uint32) *stream {
	if s := m.streams[id]; s != nil {
		return s
	}
	var status int32
	decoder := opus.newDecoder(rate, 1, &status)
	if decoder == 0 {
		return nil
	}
	s := &stream{decoder: decoder}
	if len(m.streams) >= 32 {
		var oldest uint32
		var victim *stream
		for k, v := range m.streams {
			if victim == nil || v.arrived.Before(victim.arrived) {
				oldest, victim = k, v
			}
		}
		m.output.Lock()
		delete(m.streams, oldest)
		m.output.Unlock()
		opus.freeDecoder(victim.decoder)
	}
	m.output.Lock()
	m.streams[id] = s
	m.output.Unlock()
	return s
}

func (m *mixer) enqueue(sender uint32, seq uint64, packet []byte, volume int, now time.Time) {
	m.ingest.Lock()
	defer m.ingest.Unlock()
	if m.streams == nil {
		return
	}
	size := len(packet)
	if size == 0 || size > maxPacket {
		m.drops++
		return
	}
	s := m.speaker(sender)
	if s == nil {
		m.drops++
		return
	}
	elapsed := now.Sub(s.arrived)
	fresh := s.arrived.IsZero() || elapsed > pause
	if !fresh && seq <= s.sequence {
		m.drops++
		return
	}
	missing := 0
	if !fresh {
		delta := seq - s.sequence
		// bound the untrusted frame delta before converting 10 ms units.
		if delta > 32 {
			fresh = true
		} else {
			span := time.Duration(delta) * 10 * time.Millisecond
			gap := int(delta)*10*perMS - s.duration
			if gap > maxPLC {
				fresh = true
			} else {
				s.jitter += ((elapsed - span).Abs() - s.jitter) / 16
				if gap > s.duration/2 {
					missing = gap
				}
			}
		}
	}
	// a nil packet requests concealment from the decoder before it sees
	// the next valid packet. never synthesize speech across a long pause.
	if missing > 0 {
		if opus.decode(s.decoder, nil, 0, &m.samples[0], int32(missing), 0) <= 0 {
			missing = 0
		}
	}
	n := opus.decode(s.decoder, &packet[0], int32(size), &m.samples[missing], maxSamples, 0)
	if n <= 0 {
		m.drops++
		return
	}
	s.sequence, s.duration, s.arrived = seq, int(n), now
	pcm := m.samples[:missing+int(n)]
	gain := float32(max(0, min(200, volume))) / 100
	m.output.Lock()
	defer m.output.Unlock()
	if s.dry || (fresh && s.count == 0) {
		pcm = pcm[missing:]
		if s.dry && !fresh {
			m.underruns++
		}
		s.delay = perMS * (60 + min(80, int(4*s.jitter/time.Millisecond)))
		s.dry = false
	}
	if s.delay+s.count+len(pcm) > capacitySamples {
		m.drops++
		return
	}
	tail := (s.head + s.count) % capacitySamples
	for _, sample := range pcm {
		s.queue[tail] = sample * gain
		tail = (tail + 1) % capacitySamples
	}
	s.count += len(pcm)
}

func (m *mixer) render(out, _ []byte, _ uint32) {
	clear(out)
	m.output.Lock()
	for _, s := range m.streams {
		skip := min(len(out)/4, s.delay)
		s.delay -= skip
		wanted := len(out)/4 - skip
		n := min(wanted, s.count)
		for i := range n {
			p := out[(skip+i)*4:]
			sum := math.Float32frombits(binary.NativeEndian.Uint32(p)) + s.queue[s.head]
			binary.NativeEndian.PutUint32(p, math.Float32bits(sum))
			s.head = (s.head + 1) % capacitySamples
		}
		s.count -= n
		if n < wanted {
			s.dry = true
		}
	}
	m.output.Unlock()
	for len(out) >= 4 {
		sum := math.Float32frombits(binary.NativeEndian.Uint32(out))
		binary.NativeEndian.PutUint32(out, math.Float32bits(max(-1, min(1, sum))))
		out = out[4:]
	}
}

func (e *Engine) Stats() Stats {
	m := &e.mix
	m.ingest.Lock()
	defer m.ingest.Unlock()
	m.output.Lock()
	defer m.output.Unlock()
	result := Stats{Drops: m.drops, Underruns: m.underruns}
	for _, s := range m.streams {
		if !s.dry {
			result.DepthMS = max(result.DepthMS, (s.count+s.delay)/perMS)
			result.JitterMS = max(result.JitterMS, int(s.jitter/time.Millisecond))
		}
	}
	return result
}

func (m *mixer) close() { m.reset(true) }

func (m *mixer) reset(closeAll bool) {
	m.ingest.Lock()
	defer m.ingest.Unlock()
	m.output.Lock()
	old := m.streams
	m.streams = nil
	if !closeAll && old != nil {
		m.streams = make(map[uint32]*stream)

	}
	m.output.Unlock()
	for _, s := range old {
		opus.freeDecoder(s.decoder)
	}
}

// keep the final pcm queued, but never bridge a terminator with concealment.
func (e *Engine) End(sender uint32) {
	m := &e.mix
	m.ingest.Lock()
	defer m.ingest.Unlock()
	if s := m.streams[sender]; s != nil {
		s.arrived = time.Time{}
	}
}
