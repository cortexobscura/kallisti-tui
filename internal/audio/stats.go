package audio

// jitter and depth are maxima across active streams. counters span one join.
type Stats struct {
	JitterMS, DepthMS, Underruns, Drops int
}
