//go:build cgo && (linux || darwin || freebsd)

package audio

import (
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
)

const noiseFrame = rate / 100

var rnnoise struct {
	create    func(uintptr) uintptr
	destroy   func(uintptr)
	process   func(uintptr, *float32, *float32) float32
	frameSize func() int32
}

// resolve the optional library once, before starting a device callback.
var noiseAvailable = sync.OnceValue(func() bool {
	names := []string{"librnnoise.so.0", "librnnoise.so"}
	if runtime.GOOS == "darwin" {
		names = []string{"librnnoise.0.dylib", "/opt/homebrew/lib/librnnoise.0.dylib", "/usr/local/lib/librnnoise.0.dylib"}
	}
	for _, name := range names {
		handle, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			continue
		}
		for symbol, target := range map[string]any{
			"rnnoise_create":         &rnnoise.create,
			"rnnoise_destroy":        &rnnoise.destroy,
			"rnnoise_process_frame":  &rnnoise.process,
			"rnnoise_get_frame_size": &rnnoise.frameSize,
		} {
			addr, err := purego.Dlsym(handle, symbol)
			if err != nil {
				return false
			}
			purego.RegisterFunc(target, addr)
		}
		return rnnoise.frameSize() == noiseFrame
	}
	return false
})

func NoiseAvailable() bool { return noiseAvailable() }

// rnnoise operates in 10 ms blocks scaled like signed 16-bit pcm.
func suppress(state uintptr, samples *[frame]float32) float32 {
	for i := range samples {
		samples[i] *= 32768
	}
	var probability float32
	for i := 0; i < frame; i += noiseFrame {
		probability = max(probability, rnnoise.process(state, &samples[i], &samples[i]))
	}
	for i := range samples {
		samples[i] = min(1, max(-1, samples[i]/32768))
	}
	return probability
}
