package logos

import (
	"image"
	"image/color"
	"testing"
)

func TestHalveAveragesPremultipliedPixels(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	src.SetRGBA(0, 0, color.RGBA{R: 255, A: 255}) // one opaque red pixel, three transparent
	src.SetRGBA(2, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	src.SetRGBA(3, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	src.SetRGBA(2, 1, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	src.SetRGBA(3, 1, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	got := halve(src)
	if got.Bounds().Dx() != 2 || got.Bounds().Dy() != 1 {
		t.Fatalf("halve bounds = %v, want 2x1", got.Bounds())
	}
	if c := got.RGBAAt(0, 0); c != (color.RGBA{R: 64, A: 64}) {
		t.Errorf("transparent-edge average = %v, want premultiplied {64 0 0 64}", c)
	}
	if c := got.RGBAAt(1, 0); c != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("opaque average = %v, want white", c)
	}
}

func TestLevelCoversRequestWithinTwoX(t *testing.T) {
	for _, m := range All() {
		full, _, ok := For(m.ID)
		if !ok {
			t.Fatalf("%s: For failed", m.ID)
		}
		fw, fh := full.Bounds().Dx(), full.Bounds().Dy()
		for _, want := range []int{40, 120, 200, 300} {
			tw, th := want*fw/max(fw, fh), want*fh/max(fw, fh)
			lvl := Level(m.ID, tw, th)
			if lvl == nil {
				t.Fatalf("%s: Level(%d,%d) = nil", m.ID, tw, th)
			}
			lw, lh := lvl.Bounds().Dx(), lvl.Bounds().Dy()
			if lw < tw || lh < th {
				t.Errorf("%s: level %dx%d smaller than request %dx%d", m.ID, lw, lh, tw, th)
			}
			if lw/2 >= tw && lh/2 >= th && max(lw, lh)/2 >= 32 {
				t.Errorf("%s: level %dx%d is not the smallest level covering %dx%d", m.ID, lw, lh, tw, th)
			}
		}
	}
	if Level("zzz", 10, 10) != nil {
		t.Error("Level for unknown id must be nil")
	}
}
