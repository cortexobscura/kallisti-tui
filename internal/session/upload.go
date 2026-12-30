package session

import "fmt"

type Upload struct {
	Spoiler                           bool
	Key, Name, Type, URL, Description string
	Size                              int64
}

// FormatSize writes a size like the web client, so both show the same number:
// steps of 1024, one decimal with ties rounded up, and nothing above MB.
// unlike there, a size that rounds up to 1024 KB is shown as 1.0 MB.
func FormatSize(n int64) string {
	const kb, mb = 1 << 10, 1 << 20
	if n < 0 {
		return "unknown size"
	}
	if n < kb {
		return fmt.Sprintf("%d B", n)
	}
	unit, name := int64(kb), "KB"
	if n >= mb-kb/20 {
		unit, name = mb, "MB"
	}
	// %.1f would round ties to even. adding before the division could overflow.
	whole, tenths := n/unit, (n%unit*10+unit/2)/unit
	return fmt.Sprintf("%d.%d %s", whole+tenths/10, tenths%10, name)
}
