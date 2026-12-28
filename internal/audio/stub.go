//go:build !cgo || (!linux && !darwin && !freebsd)

package audio

import "errors"

var unavailable = errors.New("voice needs a cgo build on linux, freebsd or macos")

type Engine struct{}

func Devices() ([]string, []string, error)                   { return nil, nil, unavailable }
func Open(string, string) (*Engine, error)                   { return nil, unavailable }
func (*Engine) Capture(CaptureOptions) (<-chan Frame, error) { return nil, unavailable }
func (*Engine) StopCapture()                                 {}
func (*Engine) Play(uint32, uint64, []byte, int)             {}
func (*Engine) Close()                                       {}
func (*Engine) Silence()                                     {}
func (*Engine) Stats() Stats                                 { return Stats{} }
func (*Engine) End(uint32)                                   {}

func (*Engine) Transmitting() bool { return false }
func Available() error             { return unavailable }
func NoiseAvailable() bool         { return false }
func (*Engine) DeviceLoss() string { return "" }
