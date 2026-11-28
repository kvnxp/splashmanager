package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// trayIcon renders the menu-bar template icon: a 32×32 black ring (the
// app's status dot) on transparent, tinted by macOS to match the menu bar.
// resources/icon.png is the 1024×1024 color app icon — no stdlib resampler,
// so the glyph is drawn at native size instead.
func trayIcon() []byte {
	const size = 32
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	c := float64(size) / 2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			r := math.Hypot(float64(x)+0.5-c, float64(y)+0.5-c)
			if r >= 9.5 && r <= 13.5 {
				img.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
