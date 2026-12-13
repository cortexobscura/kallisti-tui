package audio

const DefaultThresholdDB = -45

// zero options select level-based activation with the default threshold.
type CaptureOptions struct {
	Continuous, Noise bool
	ThresholdDB       int
}

// end marks the last audio packet of a talk spurt.
type Frame struct {
	Opus []byte
	End  bool
}
