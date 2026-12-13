//go:build cgo && (linux || darwin || freebsd)

package audio

import (
	"math"
	"testing"
)

func TestVoiceGate(t *testing.T) {
	requireOpus(t)
	m, err := newMicrophone(CaptureOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.close()
	e := Engine{mic: m}
	feed := func(amp float64, want int, end bool) {
		t.Helper()
		for i := range frame {
			m.samples[i] = float32(amp * math.Sin(2*math.Pi*440*float64(i)/rate))
		}
		m.process()
		if len(m.packets) != want {
			t.Fatalf("got %d frames want %d", len(m.packets), want)
		}
		for i := range want {
			f := <-m.packets
			if len(f.Opus) == 0 || f.End != (end && i == want-1) {
				t.Fatal("bad frame or terminator")
			}
		}
		if e.Transmitting() != (want > 0 && !end) {
			t.Fatal("incorrect transmitter state")
		}
	}
	for range 10 {
		feed(0.001, 0, false)
	}
	feed(0.02, 3, false)
	for range 14 {
		feed(0, 1, false)
	}
	feed(0.02, 1, false)
	for range 14 {
		feed(0, 1, false)
	}
	feed(0, 1, true)
	feed(0, 0, false)
	feed(0.02, 2, false)
}

func TestThresholdAndBackpressure(t *testing.T) {
	requireOpus(t)
	m, err := newMicrophone(CaptureOptions{ThresholdDB: -20})
	if err != nil {
		t.Fatal(err)
	}
	defer m.close()
	for i := range frame {
		m.samples[i] = 0.05
	}
	m.process()
	if len(m.packets) != 0 {
		t.Fatal("high threshold ignored")
	}
	for i := range frame {
		m.samples[i] = 0.3
	}
	m.process()
	clear(m.samples[:])
	for range 15 {
		m.process()
	}
	n := len(m.packets)
	if n != cap(m.packets) {
		t.Fatal("missing packets")
	}
	for i := range n {
		if (<-m.packets).End != (i == n-1) {
			t.Fatal("missing terminator under load")
		}
	}
}

func TestNoiseSuppression(t *testing.T) {
	requireOpus(t)
	m, err := newMicrophone(CaptureOptions{Continuous: true, Noise: true})
	if !NoiseAvailable() {
		if err == nil {
			m.close()
			t.Fatal("silently captured without requested suppression")
		}
		t.Skip("rnnoise unavailable")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer m.close()
	var before, after float64
	var seed uint32 = 17
	for n := range 100 {
		for i := range frame {
			seed = 1664525*seed + 1013904223
			x := (float64(seed)/4294967296 - 0.5) * 0.1
			m.samples[i] = float32(x)
			if n >= 50 {
				before += x * x
			}
		}
		m.process()
		if len(m.packets) != 1 || (<-m.packets).End {
			t.Fatal("continuous capture gated")
		}
		if n >= 50 {
			for _, x := range m.samples {
				after += float64(x) * float64(x)
			}
		}
	}
	if !(after < before*0.5) {
		t.Fatalf("insufficient attenuation: input %.2f output %.2f", before, after)
	}
	t.Logf("synthetic stationary noise output %.2f%% of input energy", 100*after/before)
}

func TestSpeechProbability(t *testing.T) {
	m := microphone{minEnergy: 1}
	if m.detected(1) {
		t.Fatal("silent samples activated capture")
	}
	for i := range m.samples {
		m.samples[i] = 0.2
	}
	if m.detected(0.49) || !m.detected(0.5) {
		t.Fatal("speech probability threshold ignored")
	}
}
