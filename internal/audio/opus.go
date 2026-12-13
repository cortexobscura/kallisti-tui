//go:build cgo && (linux || darwin || freebsd)

package audio

import (
	"encoding/binary"
	"errors"
	"math"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
)

const (
	rate       = 48000
	frame      = rate / 50 // 20 ms
	maxSamples = 6 * frame // opus permits 120 ms
	maxPacket  = 1275
	voip       = 2048
)

// keep libopus optional even in builds with native device support.
var opus struct {
	newEncoder  func(int32, int32, int32, *int32) uintptr
	freeEncoder func(uintptr)
	encode      func(uintptr, *float32, int32, *byte, int32) int32
	newDecoder  func(int32, int32, *int32) uintptr
	freeDecoder func(uintptr)
	decode      func(uintptr, *byte, int32, *float32, int32, int32) int32
}

var loadOpus = sync.OnceValue(func() error {
	names := []string{"libopus.so.0"}
	if runtime.GOOS == "darwin" {
		names = []string{"libopus.0.dylib", "/opt/homebrew/lib/libopus.0.dylib", "/usr/local/lib/libopus.0.dylib"}
	}
	for _, name := range names {
		handle, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			continue
		}
		for symbol, target := range map[string]any{
			"opus_encoder_create": &opus.newEncoder, "opus_encoder_destroy": &opus.freeEncoder, "opus_encode_float": &opus.encode,
			"opus_decoder_create": &opus.newDecoder, "opus_decoder_destroy": &opus.freeDecoder, "opus_decode_float": &opus.decode,
		} {
			addr, err := purego.Dlsym(handle, symbol)
			if err != nil {
				return err
			}
			purego.RegisterFunc(target, addr)
		}
		return nil
	}
	return errors.New("voice needs the libopus runtime")
})

type microphone struct {
	encoder uintptr
	samples [frame]float32
	count   int
	packets chan []byte
}

func newMicrophone() (*microphone, error) {
	var status int32
	enc := opus.newEncoder(rate, 1, voip, &status)
	if enc == 0 {
		return nil, errors.New("cannot create opus encoder")
	}
	return &microphone{encoder: enc, packets: make(chan []byte, 3)}, nil
}

// device callback sizes vary independently of the network frame size.
func (m *microphone) record(_ []byte, in []byte, _ uint32) {
	for len(in) >= 4 {
		m.samples[m.count] = math.Float32frombits(binary.NativeEndian.Uint32(in))
		in = in[4:]
		m.count++
		if m.count != frame {
			continue
		}
		m.count = 0
		packet := make([]byte, maxPacket)
		n := opus.encode(m.encoder, &m.samples[0], frame, &packet[0], maxPacket)
		if n > 0 {
			select {
			case m.packets <- packet[:n]:
			default:
			}
		}
	}
}

// called after the device has stopped producing samples.
func (m *microphone) close() {
	opus.freeEncoder(m.encoder)
	close(m.packets)
	for range m.packets {
	}
}

type stream struct {
	decoder uintptr
	queue   []float32
	last    uint64
}
type mixer struct {
	mu      sync.Mutex
	streams map[uint32]*stream
	tick    uint64
	samples [maxSamples]float32
}

func (m *mixer) enqueue(sender uint32, packet []byte, volume int) {
	size := len(packet)
	if size == 0 || size > maxPacket {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.streams == nil {
		return
	}
	s := m.streams[sender]
	if s == nil {
		if len(m.streams) >= 32 {
			var oldest uint32
			var minTick uint64 = math.MaxUint64
			for id, v := range m.streams {
				if v.last < minTick {
					oldest, minTick = id, v.last
				}
			}
			opus.freeDecoder(m.streams[oldest].decoder)
			delete(m.streams, oldest)
		}
		var status int32
		dec := opus.newDecoder(rate, 1, &status)
		if dec == 0 {
			return
		}
		s = &stream{decoder: dec}
		m.streams[sender] = s
	}
	m.tick++
	s.last = m.tick
	// bound latency even if packets arrive in a burst after a stall.
	n := opus.decode(s.decoder, &packet[0], int32(size), &m.samples[0], maxSamples, 0)
	if n <= 0 {
		return
	}
	gain := float32(max(0, min(200, volume))) / 100
	if excess := len(s.queue) + int(n) - maxSamples; excess > 0 {
		s.queue = s.queue[:copy(s.queue, s.queue[excess:])]
	}
	for _, sample := range m.samples[:n] {
		s.queue = append(s.queue, sample*gain)
	}
}

func (m *mixer) render(out, _ []byte, _ uint32) {
	clear(out)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.streams {
		n := min(len(out)/4, len(s.queue))
		for i, sample := range s.queue[:n] {
			p := out[i*4:]
			sum := math.Float32frombits(binary.NativeEndian.Uint32(p)) + sample
			binary.NativeEndian.PutUint32(p, math.Float32bits(sum))
		}
		s.queue = s.queue[:copy(s.queue, s.queue[n:])]
	}
	for len(out) >= 4 {
		sum := math.Float32frombits(binary.NativeEndian.Uint32(out))
		binary.NativeEndian.PutUint32(out, math.Float32bits(max(-1, min(1, sum))))
		out = out[4:]
	}
}

func (m *mixer) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.streams {
		opus.freeDecoder(s.decoder)
	}
	m.streams = nil
}
