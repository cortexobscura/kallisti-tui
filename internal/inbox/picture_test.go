package inbox

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestPictureFormats(t *testing.T) {
	frame := image.NewPaletted(image.Rect(0, 0, 1, 2), color.Palette{color.Black, color.White})
	frame.SetColorIndex(0, 1, 1)
	var data bytes.Buffer
	for _, encode := range []func() error{
		func() error {
			return gif.EncodeAll(&data, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{1, 1}})
		},
		func() error { return jpeg.Encode(&data, frame, nil) },
		func() error { return png.Encode(&data, frame) },
	} {
		data.Reset()
		if err := encode(); err != nil {
			t.Fatal(err)
		}
		img, err := decodePicture(data.Bytes())
		if err != nil || img.Bounds() != frame.Bounds() {
			t.Fatalf("unexpected picture: %v", err)
		}
	}
}

func TestInvalidPicture(t *testing.T) {
	// a large gif logical screen requires no real pixel allocation.
	for _, data := range [][]byte{nil, []byte("GIF89a\xff\xff\xff\xff\x00\x00\x00"), []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00"), []byte("bad data")} {
		if _, err := decodePicture(data); err == nil {
			t.Fatal("accepted invalid or oversized image")
		}
	}
}

func TestPictureTerminal(t *testing.T) {
	img := image.NewRGBA(image.Rect(5, 7, 6, 9))
	img.Set(5, 7, color.RGBA{R: 255, A: 255})
	img.Set(5, 8, color.RGBA{B: 255, A: 255})
	if got := pictureLines(img, 1, 1, false); len(got) != 1 || got[0] != "\x1b[38;2;255;0;0;48;2;0;0;255m▀\x1b[0m" {
		t.Fatal(got)
	}
	if got := pictureLines(img, 0, 1, false); len(got) != 0 {
		t.Fatal(got)
	}
	square := image.NewGray(image.Rect(0, 0, 10, 10))
	for _, plain := range []bool{true, false} {
		lines := pictureLines(square, 40, 15, plain)
		if len(lines) != 15 {
			t.Fatal("wrong row count")
		}
		for _, line := range lines {
			if ansi.StringWidth(line) != 30 || plain && strings.Contains(line, "\x1b") {
				t.Fatal("wrong aspect or plain mode")
			}
		}
	}
}
