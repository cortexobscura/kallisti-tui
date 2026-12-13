package inbox

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"
)

const maxPictureBytes = 16 << 20

func decodePicture(data []byte) (image.Image, error) {
	if len(data) > maxPictureBytes {
		return nil, errors.New("image exceeds 16 MiB preview limit")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg" && format != "gif") || cfg.Width < 1 || cfg.Height < 1 {
		return nil, errors.New("invalid or unsupported image")
	}
	// bound the allocation before decoding compressed pixels.
	if cfg.Width > 16384 || cfg.Height > 16384 || cfg.Width*cfg.Height > 16_000_000 {
		return nil, errors.New("image dimensions exceed preview limit")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Empty() {
		return nil, errors.New("cannot decode image")
	}
	return img, nil
}

type pixel struct{ r, g, b uint32 }

// average four samples per half-cell to reduce aliasing on thin lines.
func pictureSample(img image.Image, x, y, width, height int) pixel {
	bounds := img.Bounds()
	var sum pixel
	for _, dy := range []int{1, 3} {
		for _, dx := range []int{1, 3} {
			sx := bounds.Min.X + (4*x+dx)*bounds.Dx()/(4*width)
			sy := bounds.Min.Y + (4*y+dy)*bounds.Dy()/(4*height)
			r, g, b, a := img.At(sx, sy).RGBA()
			// rgba returns premultiplied channels. composite over neutral gray.
			bg := (65535 - a) / 2
			sum.r += r + bg
			sum.g += g + bg
			sum.b += b + bg
		}
	}
	return pixel{sum.r >> 10, sum.g >> 10, sum.b >> 10}
}

func pictureLines(img image.Image, w, h int, plain bool) []string {
	if img == nil || img.Bounds().Empty() || w < 1 || h < 1 {
		return nil
	}
	// two square pixels per terminal cell, one above the other.
	w, h = min(w, 240), min(h, 100)
	dx, dy := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	scale := min(float64(w)/dx, float64(2*h)/dy)
	cols := max(1, int(math.Round(dx*scale)))
	rows := max(1, int(math.Round(dy*scale/2)))
	lines := make([]string, rows)
	const shades = " .:-=+*#%@"
	for y := range rows {
		var line strings.Builder
		for x := range cols {
			top := pictureSample(img, x, 2*y, cols, 2*rows)
			bottom := pictureSample(img, x, 2*y+1, cols, 2*rows)
			if plain {
				luma := 299*(top.r+bottom.r) + 587*(top.g+bottom.g) + 114*(top.b+bottom.b)
				line.WriteByte(shades[luma*uint32(len(shades))/512000])
			} else {
				fmt.Fprintf(&line, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm▀", top.r, top.g, top.b, bottom.r, bottom.g, bottom.b)
			}
		}
		if !plain {
			line.WriteString("\x1b[0m")
		}
		lines[y] = line.String()
	}
	return lines
}
