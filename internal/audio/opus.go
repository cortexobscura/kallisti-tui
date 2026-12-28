//go:build cgo && (linux || darwin || freebsd)

package audio

import (
	"encoding/binary"
	"errors"
	"math"
	"runtime"
	"sync"
	"sync/atomic"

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

// Available reports whether voice can load its codec. It opens no audio device.
func Available() error { return loadOpus() }

type microphone struct {
	encoder    uintptr
	samples    [frame]float32
	count      int
	packets    chan Frame
	noise      uintptr
	continuous bool
	minEnergy  float64
	active     atomic.Bool
	remaining  int
	history    [2][frame]float32
	buffered   int
}

func newMicrophone(options CaptureOptions) (*microphone, error) {
	if options.ThresholdDB == 0 {
		options.ThresholdDB = DefaultThresholdDB
	}
	if options.ThresholdDB > 0 || options.ThresholdDB < -100 {
		return nil, errors.New("invalid voice threshold")
	}
	if options.Noise && !NoiseAvailable() {
		return nil, errors.New("noise suppression unavailable")
	}
	var status int32
	enc := opus.newEncoder(rate, 1, voip, &status)
	if enc == 0 {
		return nil, errors.New("cannot create opus encoder")
	}
	m := &microphone{encoder: enc, packets: make(chan Frame, 5), continuous: options.Continuous, minEnergy: frame * math.Pow(10, float64(options.ThresholdDB)/10)}
	if options.Noise {
		m.noise = rnnoise.create(0)
		if m.noise == 0 {
			opus.freeEncoder(enc)
			return nil, errors.New("cannot initialize noise suppression")
		}
	}
	return m, nil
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
		m.process()
	}
}

func (m *microphone) process() {
	probability := float32(1)
	if m.noise != 0 {
		probability = suppress(m.noise, &m.samples)
	}
	if m.continuous {
		m.active.Store(true)
		m.encode(&m.samples, false)
		return
	}
	m.gate(m.detected(probability))
}

func (m *microphone) detected(probability float32) bool {
	if !(probability >= 0.5) {
		return false
	}
	var energy float64
	for _, sample := range m.samples {
		energy += float64(sample) * float64(sample)
	}
	return energy >= m.minEnergy
}

// keep two filtered frames before the onset and hold for 300 ms of quiet.
// all state belongs to one capture, so mute discards any pending onset.
func (m *microphone) gate(voice bool) {
	if voice {
		for i := range m.buffered {
			m.encode(&m.history[i], false)
		}
		m.buffered = 0
		m.remaining = 300 / 20
		m.active.Store(true)
	} else if m.remaining > 0 {
		m.remaining--
	} else {
		if m.buffered == len(m.history) {
			m.history[0] = m.history[1]
			m.buffered--
		}
		m.history[m.buffered] = m.samples
		m.buffered++
		return
	}
	end := m.remaining == 0
	m.encode(&m.samples, end)
	if end {
		m.active.Store(false)
	}
}

func (m *microphone) encode(samples *[frame]float32, end bool) {
	packet := make([]byte, maxPacket)
	n := opus.encode(m.encoder, &samples[0], frame, &packet[0], maxPacket)
	if n <= 0 {
		return
	}
	f := Frame{Opus: packet[:n], End: end}
	select {
	case m.packets <- f:
	default:
		// never block the device callback. reserve a slot for the terminator.
		if end {
			select {
			case <-m.packets:
			default:
			}
			m.packets <- f
		}
	}
}

// called after the device has stopped producing samples.
func (m *microphone) close() {
	if m.noise != 0 {
		rnnoise.destroy(m.noise)
	}
	opus.freeEncoder(m.encoder)
	close(m.packets)
	for range m.packets {
	}
}
