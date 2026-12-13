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

// resolve even default devices to explicit ids, so a route change cannot
// silently choose a new microphone during this join.
func selectDevice(ctx malgo.Context, kind malgo.DeviceType, name string) (*malgo.DeviceID, error) {
	devices, err := ctx.Devices(kind)
	if err != nil {
		return nil, err
	}
	var selected *malgo.DeviceID
	for _, d := range devices {
		if (name == "" && d.IsDefault != 0) || (name != "" && d.Name() == name) {
			if selected != nil {
				return nil, errors.New("ambiguous audio device")
			}
			selected = &d.ID
		}
	}
	if selected == nil {
		return nil, errors.New("selected audio device unavailable")
	}
	return selected, nil
}

func start(ctx malgo.Context, kind malgo.DeviceType, id *malgo.DeviceID, data malgo.DataProc) (*endpoint, error) {
	cfg := malgo.DefaultDeviceConfig(kind)
	cfg.SampleRate = rate
	cfg.PeriodSizeInFrames = frame
	side := &cfg.Playback
	if kind == malgo.Capture {
		side = &cfg.Capture
	}
	side.Format = malgo.FormatF32
	side.Channels = 1
	side.DeviceID = id.Pointer()
	defer C.free(side.DeviceID)
	d := &endpoint{streamHealth: streamHealth{start: time.Now()}}
	dev, err := malgo.InitDevice(ctx, cfg, malgo.DeviceCallbacks{
		Stop: func() { d.stopped.Store(true) },
		Data: func(out, in []byte, n uint32) {
			d.callback.Lock()
			defer d.callback.Unlock()
			if !d.beat() {
				clear(out)
				return
			}
			data(out, in, n)
		},
	})
	if err != nil {
		return nil, err
	}
	d.last.Store(int64(time.Since(d.start)))
	if err = dev.Start(); err != nil {
		dev.Uninit()
		return nil, err
	}
	d.device = dev
	return d, nil
}

type Engine struct {
	mu                sync.Mutex
	ctx               *malgo.AllocatedContext
	input             *malgo.DeviceID
	closing           sync.WaitGroup
	playback, capture *endpoint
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
	out, err := selectDevice(ctx.Context, malgo.Playback, output)
	if err != nil {
		release(ctx)
		return nil, err
	}
	// missing input still permits listening.
	in, _ := selectDevice(ctx.Context, malgo.Capture, input)
	e := &Engine{ctx: ctx, input: in}
	e.mix.streams = make(map[uint32]*stream)
	e.playback, err = start(ctx.Context, malgo.Playback, out, e.mix.render)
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
	if e.input == nil || e.playback.lost() {
		return nil, errors.New("audio device unavailable")
	}
	mic, err := newMicrophone(options)
	if err != nil {
		return nil, err
	}
	dev, err := start(e.ctx.Context, malgo.Capture, e.input, func(out, in []byte, n uint32) {
		if !e.playback.lost() {
			mic.record(out, in, n)
		}
	})
	if err != nil {
		mic.close()
		return nil, err
	}
	e.capture, e.mic = dev, mic
	return mic.packets, nil
}

func (e *Engine) stop() {
	if e.mic != nil {
		e.detach(e.capture)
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
	e.detach(e.playback)
	e.mix.close()
	ctx := e.ctx
	e.ctx = nil
	go func() {
		e.closing.Wait()
		release(ctx)
	}()
}

func (e *Engine) Silence() {
	e.mix.reset(false)
}

func (e *Engine) Transmitting() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mic != nil && e.mic.active.Load()
}
