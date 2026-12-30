// Package splash shows a start-up screen in the kiosk's compositor while
// Chromium starts, which takes 10-15 s on a Pi 4 booting from an SD card.
package splash

import (
	"image"
	"image/color"
	"image/draw"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Background matches the default wallpaper colour, so the home screen
// fades in over the same dark blue.
var background = color.RGBA{0x0b, 0x10, 0x20, 0xff}

var (
	fontsOnce        sync.Once
	titleTT, smallTT *opentype.Font
)

// Render draws the splash at w x h as XRGB8888 (little-endian B, G, R, X).
func Render(w, h int) []byte {
	fontsOnce.Do(func() {
		titleTT, _ = opentype.Parse(gomedium.TTF)
		smallTT, _ = opentype.Parse(goregular.TTF)
	})
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{background}, image.Point{}, draw.Src)
	centre := func(f *opentype.Font, size float64, c color.Color, s string, baseline int) {
		if f == nil {
			return
		}
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return
		}
		defer face.Close()
		d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face}
		width := d.MeasureString(s).Round()
		d.Dot = fixed.P((w-width)/2, baseline)
		d.DrawString(s)
	}
	centre(titleTT, float64(h)*0.09, color.RGBA{0xf2, 0xf4, 0xf8, 0xff}, "tvshell", h/2)
	centre(smallTT, float64(h)*0.03, color.RGBA{0x8a, 0x93, 0xa6, 0xff}, "Starting…", h/2+h/12)

	out := make([]byte, w*h*4)
	for i := 0; i < w*h; i++ {
		out[4*i+0] = img.Pix[4*i+2]
		out[4*i+1] = img.Pix[4*i+1]
		out[4*i+2] = img.Pix[4*i+0]
		out[4*i+3] = 0xff
	}
	return out
}
