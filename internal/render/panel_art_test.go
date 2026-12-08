package render

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestEmbeddedPanelArtMask(t *testing.T) {
	const maxAssetBytes = 120 * 1024
	if len(panelArtPNG) == 0 {
		t.Fatal("embedded panel-art.png is empty")
	}
	if len(panelArtPNG) > maxAssetBytes {
		t.Fatalf("embedded panel-art.png is %d bytes, exceeds %d byte budget", len(panelArtPNG), maxAssetBytes)
	}
	mask := defaultPanelArtMask()
	if mask == nil {
		t.Fatal("defaultPanelArtMask returned nil")
	}
	b := mask.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		t.Fatalf("invalid mask bounds %v", b)
	}
}

func TestScaleGrayMaskSHA256Pins(t *testing.T) {
	mask := defaultPanelArtMask()
	if mask == nil {
		t.Fatal("defaultPanelArtMask returned nil")
	}
	// Byte-exact pins across 3 target sizes (downscale og@1x, downscale og@2x,
	// and upscale beyond embedded width) proving integer-only cross-arch parity.
	pins := []struct {
		name string
		w    int
		h    int
		want string
	}{
		{"downscale-og-1x", 326, 200, "ce8088eda59a792085ec882b7385a23a7370b227a0f1e2b29a793929ef936a2a"},
		{"downscale-og-2x", 652, 400, "d2ba94f04f0407813fd91280dfc5b9b18854109be80b26c750758c7c5d6e9721"},
		{"upscale-wide", 1200, 736, "9e9b8a787daba63d30568a2c2c62c7247aebf15e9d06eb61096f1103aacdfd2a"},
	}
	for _, tc := range pins {
		t.Run(tc.name, func(t *testing.T) {
			scaled := ScaleGrayMask(mask, tc.w, tc.h)
			if scaled == nil {
				t.Fatalf("ScaleGrayMask(%dx%d) returned nil", tc.w, tc.h)
			}
			if scaled.Bounds().Dx() != tc.w || scaled.Bounds().Dy() != tc.h {
				t.Fatalf("got %dx%d, want %dx%d", scaled.Bounds().Dx(), scaled.Bounds().Dy(), tc.w, tc.h)
			}
			sum := sha256.Sum256(scaled.Pix)
			got := hex.EncodeToString(sum[:])
			if got != tc.want {
				t.Errorf("%s (%dx%d) sha256 = %s, want %s", tc.name, tc.w, tc.h, got, tc.want)
			}
		})
	}
}
