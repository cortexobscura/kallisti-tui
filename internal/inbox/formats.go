package inbox

import (
	"bytes"
	"io"
	"slices"
	"strings"
)

// only these types open in another program. the extension comes from here and
// never from the server. on some desktops file(1) looks at the content to choose
// the program, so each check asks for enough of the format that file(1) does not
// take a document behind a short signature for the type of the file.
var mediaFormats = map[string]struct {
	extension string
	matches   func(io.ReaderAt) bool
}{
	"image/jpeg": {".jpg", prefix("\xff\xd8\xff")},
	"image/png":  {".png", prefix("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR")},
	"image/gif":  {".gif", func(r io.ReaderAt) bool { return prefix("GIF87a")(r) || prefix("GIF89a")(r) }},
	"audio/mpeg": {".mp3", isMP3},
	"audio/mp4":  {".m4a", isMP4("M4A ", "M4B ", "isom", "iso2", "iso4", "iso5", "iso6", "mp41", "mp42", "dash", "3gp4", "3gp5", "3gp6")},
	"audio/ogg":  {".ogg", prefix("OggS\x00")},
	"audio/wav":  {".wav", func(r io.ReaderAt) bool { return prefix("RIFF")(r) && string(readAt(r, 8, 4)) == "WAVE" }},
	"audio/flac": {".flac", prefix("fLaC")},
	"video/mp4": {".mp4", isMP4("isom", "iso2", "iso3", "iso4", "iso5", "iso6", "iso7", "iso8", "iso9", "mp41", "mp42", "avc1", "hvc1", "av01",
		"dash", "cmfc", "mmp4", "M4V ", "M4VH", "M4VP", "MSNV", "XAVC", "f4v ", "3gp4", "3gp5", "3gp6", "3gp7")},
	// the same container holds matroska files. only its document type names webm.
	"video/webm": {".webm", func(r io.ReaderAt) bool {
		return prefix("\x1a\x45\xdf\xa3")(r) && bytes.Contains(readAt(r, 0, 64), []byte("\x42\x82\x84webm"))
	}},
}

func matchesType(mime string, r io.ReaderAt) bool {
	// archives and disk images have their signature far from the start, so any
	// format can come before it.
	if string(readAt(r, 257, 5)) == "ustar" || string(readAt(r, 32769, 5)) == "CD001" {
		return false
	}
	format, ok := mediaFormats[mime]
	return ok && format.matches(r)
}

// readAt returns fewer bytes at the end of the file.
func readAt(r io.ReaderAt, offset int64, size int) []byte {
	b := make([]byte, size)
	n, _ := r.ReadAt(b, offset)
	return b[:n]
}

func prefix(p string) func(io.ReaderAt) bool {
	return func(r io.ReaderAt) bool { return string(readAt(r, 0, len(p))) == p }
}

// the major brand tells mp4 from heic, avif and quicktime, which share the box.
func isMP4(brands ...string) func(io.ReaderAt) bool {
	return func(r io.ReaderAt) bool {
		b := readAt(r, 0, 16)
		return len(b) == 16 && strings.HasPrefix(string(b), "\x00\x00") && string(b[4:8]) == "ftyp" && slices.Contains(brands, string(b[8:12]))
	}
}

// two frames in a row, after any id3 tags. file(1) also looks behind a tag, so
// only the padding that some encoders write may come before the first frame.
func isMP3(r io.ReaderAt) bool {
	start := int64(0)
	for range 3 {
		b := readAt(r, start, 10)
		if len(b) < 10 || string(b[:3]) != "ID3" {
			break
		}
		if b[3] < 2 || b[3] > 4 || (b[6]|b[7]|b[8]|b[9])&0x80 != 0 {
			return false
		}
		start += 10 + int64(b[6])<<21 + int64(b[7])<<14 + int64(b[8])<<7 + int64(b[9])
		if b[3] == 4 && b[5]&0x10 != 0 {
			start += 10 // the footer repeats the header.
		}
	}
	if start > 0 {
		padding := readAt(r, start, 64<<10)
		start += int64(len(padding) - len(bytes.TrimLeft(padding, "\x00")))
	}
	first := readAt(r, start, 4)
	size := mp3Frame(first)
	if size == 0 {
		return false
	}
	second := readAt(r, start+int64(size), 4)
	// version, layer and sample rate never change inside a stream.
	return mp3Frame(second) > 0 && first[1]&0xfe == second[1]&0xfe && first[2]&0x0c == second[2]&0x0c
}

// kbit/s for mpeg 1 layer three, mpeg 1 layer two, and mpeg 2 and 2.5.
var mp3Bitrates = [3][16]int{
	{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320},
	{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384},
	{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
}

// mp3Frame returns the length of the frame that a header starts, or zero for an
// invalid header. layer one is not used in mp3 files, and mpeg 2.5 has only layer
// three. a free bitrate gives no length to check.
func mp3Frame(h []byte) int {
	if len(h) < 4 || h[0] != 0xff || h[1]&0xe0 != 0xe0 || h[3]&3 == 2 {
		return 0
	}
	version, layer, rate := h[1]>>3&3, h[1]>>1&3, h[2]>>2&3
	if version == 1 || (layer != 1 && layer != 2) || (version == 0 && layer == 2) || rate == 3 {
		return 0
	}
	table, factor := 2, 144_000
	switch {
	case version == 3 && layer == 1:
		table = 0
	case version == 3:
		table = 1
	case layer == 1:
		factor = 72_000
	}
	divisor := [4]int{4, 1, 2, 1}[version]
	bitrate := mp3Bitrates[table][h[2]>>4]
	if bitrate == 0 {
		return 0
	}
	return factor*bitrate/([3]int{44100, 48000, 32000}[rate]/divisor) + int(h[2]>>1&1)
}
