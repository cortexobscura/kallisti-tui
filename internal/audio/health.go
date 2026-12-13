//go:build cgo && (linux || darwin || freebsd)

package audio

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/gen2brain/malgo"
)

// a removed stream can keep reporting started without delivering callbacks.
// use monotonic elapsed time and latch failures, even if callbacks resume.
const stall = 2 * time.Second

type streamHealth struct {
	start   time.Time
	last    atomic.Int64
	stopped atomic.Bool
}

func (h *streamHealth) lost() bool {
	if time.Since(h.start)-time.Duration(h.last.Load()) > stall {
		h.stopped.Store(true)
	}
	return h.stopped.Load()
}

func (h *streamHealth) beat() bool {
	now := time.Since(h.start)
	if now-time.Duration(h.last.Swap(int64(now))) > stall {
		h.stopped.Store(true)
	}
	return !h.stopped.Load()
}

type endpoint struct {
	streamHealth
	device   *malgo.Device
	callback sync.Mutex
}

// detach the callback before releasing codec state. native teardown can
// block indefinitely on a vanished pulse stream, so never wait on it here.
func (e *Engine) detach(d *endpoint) {
	d.callback.Lock()
	d.stopped.Store(true)
	d.callback.Unlock()
	e.closing.Go(d.device.Uninit)
}

func (e *Engine) DeviceLoss() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx == nil {
		return ""
	}
	if e.playback.lost() {
		return "Output lost"
	}
	if e.capture != nil && e.capture.lost() {
		return "Input lost"
	}
	return ""
}
