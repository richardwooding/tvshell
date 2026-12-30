package splash

import "testing"

func TestRenderDrawsTextOnBackground(t *testing.T) {
	const w, h = 320, 180
	px := Render(w, h)
	if len(px) != w*h*4 {
		t.Fatalf("got %d bytes, want %d", len(px), w*h*4)
	}
	// Corner: the background colour, as B, G, R, X.
	if px[0] != background.B || px[1] != background.G || px[2] != background.R || px[3] != 0xff {
		t.Fatalf("corner pixel = %v, want the background", px[:4])
	}
	// Somewhere along the title's baseline row, the text is drawn.
	bright := 0
	for y := h/2 - h/20; y < h/2; y++ {
		for x := 0; x < w; x++ {
			if px[(y*w+x)*4+2] > 0xc0 {
				bright++
			}
		}
	}
	if bright == 0 {
		t.Fatal("no title text drawn")
	}
}
