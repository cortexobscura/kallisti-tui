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
