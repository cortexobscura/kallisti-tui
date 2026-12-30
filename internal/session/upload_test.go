package session

import (
	"math"
	"testing"
)

func TestFormatSize(t *testing.T) {
	const kb, mb, gb = 1 << 10, 1 << 20, 1 << 30
	for _, tt := range []struct {
		size int64
		want string
	}{
		{math.MinInt64, "unknown size"},
		{-1, "unknown size"},
		{0, "0 B"},
		{1, "1 B"},
		{kb - 1, "1023 B"},
		{kb, "1.0 KB"},
		{kb + 51, "1.0 KB"},
		{kb + 52, "1.1 KB"},
		{1280, "1.3 KB"}, // a tie, 1.25
		{1536, "1.5 KB"},
		{1792, "1.8 KB"}, // a tie, 1.75
		{2*kb - 1, "2.0 KB"},
		{mb - 52, "1023.9 KB"},
		{mb - 51, "1.0 MB"},
		{mb - 1, "1.0 MB"},
		{mb, "1.0 MB"},
		{1258291, "1.2 MB"},
		{50 * mb, "50.0 MB"},
		{gb - 1, "1024.0 MB"},
		{gb, "1024.0 MB"},
		{5 * gb / 2, "2560.0 MB"},
		{math.MaxInt64, "8796093022208.0 MB"},
	} {
		if got := FormatSize(tt.size); got != tt.want {
			t.Errorf("%d: got %q, want %q", tt.size, got, tt.want)
		}
	}
}
