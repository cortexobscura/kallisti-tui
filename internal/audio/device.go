//go:build cgo && (linux || darwin || freebsd)

package audio

// #include <stdlib.h>
import "C"

import (
	"errors"
	"runtime"
	"sync"
	"time"

	"github.com/gen2brain/malgo"
)

func context() (*malgo.AllocatedContext, error) {
	backends := []malgo.Backend{malgo.BackendPulseaudio, malgo.BackendAlsa}
	switch runtime.GOOS {
	case "darwin":
		backends = []malgo.Backend{malgo.BackendCoreaudio}
	case "freebsd":
		backends = []malgo.Backend{malgo.BackendPulseaudio, malgo.BackendOss}
	}
	return malgo.InitContext(backends, malgo.ContextConfig{}, nil)
}

func release(ctx *malgo.AllocatedContext) {
	_ = ctx.Uninit()
	ctx.Free()
}

func Devices() (inputs, outputs []string, err error) {
	ctx, err := context()
	if err != nil {
		return nil, nil, err
	}
	defer release(ctx)
	for _, kind := range []malgo.DeviceType{malgo.Capture, malgo.Playback} {
		devices, err := ctx.Devices(kind)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range devices {
			if kind == malgo.Capture {
				inputs = append(inputs, d.Name())
			} else {
				outputs = append(outputs, d.Name())
			}
		}
	}
	return inputs, outputs, nil
}

func start(ctx malgo.Context, kind malgo.DeviceType, name string, data malgo.DataProc) (*malgo.Device, error) {
	cfg := malgo.DefaultDeviceConfig(kind)
	cfg.SampleRate = rate
	cfg.PeriodSizeInFrames = frame
	side := &cfg.Playback
	if kind == malgo.Capture {
		side = &cfg.Capture
	}
	side.Format = malgo.FormatF32
	side.Channels = 1
	if name != "" {
		devices, err := ctx.Devices(kind)
		if err != nil {
			return nil, err
		}
		for _, d := range devices {
			if d.Name() == name {
				if side.DeviceID != nil {
					return nil, errors.New("ambiguous audio device name")
				}
				side.DeviceID = d.ID.Pointer()
				defer C.free(side.DeviceID)
			}
		}
		if side.DeviceID == nil {
			return nil, errors.New("selected audio device unavailable")
		}
	}
	dev, err := malgo.InitDevice(ctx, cfg, malgo.DeviceCallbacks{Data: data})
	if err != nil {
		return nil, err
	}
	if err = dev.Start(); err != nil {
		dev.Uninit()
		return nil, err
	}
	return dev, nil
}

type Engine struct {
	mu                sync.Mutex
	ctx               *malgo.AllocatedContext
	input             string
	playback, capture *malgo.Device
	mic               *microphone
	mix               mixer
}

func Open(input, output string) (*Engine, error) {
	if err := loadOpus(); err != nil {
		return nil, err
	}
	ctx, err := context()
	if err != nil {
		return nil, err
	}
	return openWithContext(ctx, input, output)
}

func openWithContext(ctx *malgo.AllocatedContext, input, output string) (*Engine, error) {
	var err error
	e := &Engine{ctx: ctx, input: input}
	e.mix.streams = make(map[uint32]*stream)
	e.playback, err = start(ctx.Context, malgo.Playback, output, e.mix.render)
	if err != nil {
		release(ctx)
		return nil, err
	}
	return e, nil
}

func (e *Engine) Capture(options CaptureOptions) (<-chan Frame, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx == nil {
		return nil, errors.New("audio closed")
	}
	if e.mic != nil {
		return nil, errors.New("capture already active")
	}
	mic, err := newMicrophone(options)
	if err != nil {
		return nil, err
	}
	dev, err := start(e.ctx.Context, malgo.Capture, e.input, mic.record)
	if err != nil {
		mic.close()
		return nil, err
	}
	e.capture, e.mic = dev, mic
	return mic.packets, nil
}

func (e *Engine) stop() {
	if e.mic != nil {
		e.capture.Uninit()
		e.mic.close()
		e.capture, e.mic = nil, nil
	}
}

func (e *Engine) StopCapture() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stop()
}

func (e *Engine) Play(sender uint32, sequence uint64, opus []byte, volume int) {
	e.mix.enqueue(sender, sequence, opus, volume, time.Now())
}

func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx == nil {
		return
	}
	e.stop()
	e.playback.Uninit()
	e.mix.close()
	release(e.ctx)
	e.ctx = nil
}

func (e *Engine) Silence() {
	e.mix.reset(false)
}

func (e *Engine) Transmitting() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mic != nil && e.mic.active.Load()
}
