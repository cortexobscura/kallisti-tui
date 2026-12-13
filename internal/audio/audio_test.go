//go:build cgo && (linux || darwin || freebsd)

package audio

import (
	"encoding/binary"
	"math"
	"testing"
	"time"

	"github.com/gen2brain/malgo"
)

func requireOpus(t *testing.T) {
	t.Helper()
	if err := loadOpus(); err != nil {
		t.Skip(err)
	}
}

func TestRoundTrip(t *testing.T) {
	requireOpus(t)
	mic, err := newMicrophone(CaptureOptions{Continuous: true})
	if err != nil {
		t.Fatal(err)
	}
	defer mic.close()
	pcm := make([]byte, frame*4)
	for i := range frame {
		sample := float32(0.4 * math.Sin(2*math.Pi*440*float64(i)/rate))
		binary.NativeEndian.PutUint32(pcm[i*4:], math.Float32bits(sample))
	}
	mic.record(nil, pcm[:400], 100)
	if len(mic.packets) != 0 {
		t.Fatal("encoded a partial frame")
	}
	mic.record(nil, pcm[400:], frame-100)
	if len(mic.packets) != 1 {
		t.Fatal("expected one packet")
	}
	packet := (<-mic.packets).Opus
	render := func(volumes ...int) float64 {
		e := &Engine{}
		e.mix.streams = make(map[uint32]*stream)
		defer e.mix.close()
		for i, volume := range volumes {
			e.Play(uint32(i), 0, packet, volume)
		}
		out := make([]byte, len(pcm))
		for range 3 {
			e.mix.render(out, nil, frame)
		}
		e.mix.render(out, nil, frame)
		var energy float64
		for i := range frame {
			sample := float64(math.Float32frombits(binary.NativeEndian.Uint32(out[i*4:])))
			if math.Abs(sample) > 1 || math.IsNaN(sample) {
				t.Fatal("out of range sample")
			}
			energy += sample * sample
		}
		e.Play(1, 2, packet, 100)
		e.Silence()
		e.mix.render(out, nil, frame)
		for _, b := range out {
			if b != 0 {
				t.Fatal("played stale audio after deafen")
			}
		}
		return energy
	}
	full := render(100)
	if full < 1 || math.Abs(render(50, 50)-full) > 0.01 || math.Abs(render(50)*4-full) > 0.01 || render(0) != 0 {
		t.Fatalf("unexpected mixed signal, full energy %v", full)
	}
	render(200, 200, 200)
}

func TestVirtualDevices(t *testing.T) {
	requireOpus(t)
	ctx, err := malgo.InitContext([]malgo.Backend{malgo.BackendNull}, malgo.ContextConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	input, err := ctx.Devices(malgo.Capture)
	if err != nil || len(input) == 0 {
		release(ctx)
		t.Fatalf("missing virtual input: %v", err)
	}
	output, err := ctx.Devices(malgo.Playback)
	if err != nil || len(output) == 0 {
		release(ctx)
		t.Fatalf("missing virtual output: %v", err)
	}
	if _, err := selectDevice(ctx.Context, malgo.Capture, "missing"); err == nil {
		release(ctx)
		t.Fatal("silently fell back to default microphone")
	}
	e, err := openWithContext(ctx, input[0].Name(), output[0].Name())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if e.mic != nil {
		t.Fatal("opening playback started capture")
	}
	for range 2 {
		packets, err := e.Capture(CaptureOptions{Continuous: true})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case packet := <-packets:
			if len(packet.Opus) == 0 {
				t.Fatal("missing opus data")
			}
			e.Play(1, 2, packet.Opus, 100)
		case <-time.After(3 * time.Second):
			t.Fatal("no virtual audio")
		}
		e.StopCapture()
		if _, ok := <-packets; ok {
			t.Fatal("stale capture packet")
		}
	}
	packets, err := e.Capture(CaptureOptions{Continuous: true})
	if err != nil {
		t.Fatal(err)
	}
	e.Close()
	if _, ok := <-packets; ok {
		t.Fatal("capture continued after close")
	}
	if _, err := e.Capture(CaptureOptions{Continuous: true}); err == nil {
		t.Fatal("reopened closed device")
	}
}

// use a virtual clock and 20 ms opus frames to keep burst and stall tests
// independent of scheduler timing and device availability.
func TestPlaybackTiming(t *testing.T) {
	requireOpus(t)
	e := &Engine{}
	e.mix.streams = make(map[uint32]*stream)
	defer e.mix.close()
	send := func(seq uint64, ms int) {
		e.mix.enqueue(1, seq, []byte{0xf8, 0xff, 0xfe}, 100, time.UnixMilli(int64(ms)))
	}
	play := func(ms int) { e.mix.render(make([]byte, ms*perMS*4), nil, 0) }
	send(0, 0)
	if d := e.Stats().DepthMS; d != 80 {
		t.Fatal("initial delay", d)
	}
	play(55)
	send(2, 55)
	send(4, 55)
	if stats := e.Stats(); stats.DepthMS != 65 || stats.Underruns != 0 || stats.JitterMS == 0 {
		t.Fatal("burst", stats)
	}
	play(15)
	send(8, 70)
	if d := e.Stats().DepthMS; d != 90 {
		t.Fatal("missing concealment", d)
	}
	send(8, 71)
	send(6, 72)
	if stats := e.Stats(); stats.Drops != 2 || stats.DepthMS != 90 {
		t.Fatal("late or duplicate", stats)
	}
	play(100)
	send(10, 170)
	if stats := e.Stats(); stats.Underruns != 1 || stats.DepthMS <= 80 || stats.DepthMS > 160 {
		t.Fatal("stall did not increase delay", stats)
	}
	e.End(1)
	depth := e.Stats().DepthMS
	send(0, 190)
	if stats := e.Stats(); stats.DepthMS != depth+20 || stats.Drops != 2 {
		t.Fatal("terminator cut tail or rejected restart", stats)
	}
	play(300)
	send(100, 500)
	if stats := e.Stats(); stats.Underruns != 1 || stats.DepthMS > 160 {
		t.Fatal("pause counted as loss", stats)
	}
	for i := range 50 {
		send(102+2*uint64(i), 500)
	}
	if stats := e.Stats(); stats.DepthMS > 300 || stats.Drops <= 2 {
		t.Fatal("unbounded backlog", stats)
	}
	e.Silence()
	send(0, 501)
	if stats := e.Stats(); stats.DepthMS != 80 || stats.JitterMS != 0 {
		t.Fatal("stale audio", stats)
	}
}

func TestPlaybackConcurrentReset(t *testing.T) {
	requireOpus(t)
	e := &Engine{}
	e.mix.streams = make(map[uint32]*stream)
	defer e.mix.close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		out := make([]byte, frame*4)
		for range 200 {
			e.mix.render(out, nil, frame)
			e.Stats()
		}
	}()
	for i := range 100 {
		e.Play(uint32(i), 0, []byte{0xf8, 0xff, 0xfe}, 100)
		if i%40 == 0 {
			e.Silence()
		}
	}
	<-done
}

// deliver one second of audio in uneven bursts and omit one packet. check
// actual decoded samples every 10 ms, including the concealed interval.
func TestContinuousToneUnderJitter(t *testing.T) {
	requireOpus(t)
	mic, err := newMicrophone(CaptureOptions{Continuous: true})
	if err != nil {
		t.Fatal(err)
	}
	defer mic.close()
	e := &Engine{}
	e.mix.streams = make(map[uint32]*stream)
	defer e.mix.close()
	input := make([]byte, frame*4)
	output := make([]byte, frame*2)
	arrivals := []int{0, 50, 50, 90, 90}
	next := 0
	for ms := 0; ms < 1060; ms += 10 {
		for next < 50 && (next/5)*100+arrivals[next%5] == ms {
			for i := range frame {
				sample := float32(0.4 * math.Sin(2*math.Pi*440*float64(next*frame+i)/rate))
				binary.NativeEndian.PutUint32(input[i*4:], math.Float32bits(sample))
			}
			mic.record(nil, input, frame)
			packet := (<-mic.packets).Opus
			if next != 20 {
				e.mix.enqueue(1, uint64(next*2), packet, 100, time.UnixMilli(int64(ms)))
			}
			next++
		}
		e.mix.render(output, nil, frame/2)
		var energy float64
		for i := range frame / 2 {
			sample := float64(math.Float32frombits(binary.NativeEndian.Uint32(output[i*4:])))
			energy += sample * sample
		}
		if (ms < 60 && energy != 0) || (ms >= 60 && !(energy > 0.01)) {
			t.Fatalf("unexpected output at %d ms: energy %v", ms, energy)
		}
	}
	if stats := e.Stats(); stats.Drops != 0 || stats.Underruns != 0 || stats.DepthMS != 0 {
		t.Fatal(stats)
	}
}

func TestDeviceHealth(t *testing.T) {
	h := streamHealth{start: time.Now()}
	if !h.beat() || h.lost() {
		t.Fatal("healthy device marked lost")
	}
	h.stopped.Store(true)
	if h.beat() || !h.lost() {
		t.Fatal("callback restarted stopped device")
	}
	expired := streamHealth{start: time.Now().Add(-2 * stall)}
	if expired.beat() || !expired.lost() {
		t.Fatal("stalled stream resumed")
	}
}

func TestNativeDeviceStop(t *testing.T) {
	requireOpus(t)
	for _, input := range []bool{false, true} {
		ctx, err := malgo.InitContext([]malgo.Backend{malgo.BackendNull}, malgo.ContextConfig{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		e, err := openWithContext(ctx, "", "")
		if err != nil {
			t.Fatal(err)
		}
		defer e.Close()
		if _, err := e.Capture(CaptureOptions{}); err != nil {
			t.Fatal(err)
		}
		device, want := e.playback.device, "Output lost"
		if input {
			device, want = e.capture.device, "Input lost"
		}
		if err := device.Stop(); err != nil {
			t.Fatal(err)
		}
		if got := e.DeviceLoss(); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
		e.Close()
	}
}

func TestUnavailableInputKeepsPlayback(t *testing.T) {
	requireOpus(t)
	ctx, err := malgo.InitContext([]malgo.Backend{malgo.BackendNull}, malgo.ContextConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	e, err := openWithContext(ctx, "missing", "")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if _, err := e.Capture(CaptureOptions{}); err == nil || e.mic != nil || e.DeviceLoss() != "" {
		t.Fatal("missing input changed output or opened fallback")
	}
}
