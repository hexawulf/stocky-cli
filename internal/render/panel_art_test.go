package render

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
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

func loadFixtureForPanelTest(t *testing.T, name string) *snapshot.Snapshot {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "snapshots", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	snap, err := snapshot.Parse(raw, false)
	if err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	return snap
}

func TestPanelArtPlacementPresetsAndFixtures(t *testing.T) {
	mask := defaultPanelArtMask()
	mb := mask.Bounds()
	fixtures := []string{"pi5.json", "windows.json"}
	presets := []struct {
		name  string
		scale int
	}{
		{"og", 2},
		{"hd", 2},
		{"square", 2},
		{"wide", 2},
		{"4k", 1},
	}

	for _, fx := range fixtures {
		snap := loadFixtureForPanelTest(t, fx)
		for _, pr := range presets {
			t.Run(fx+"/"+pr.name, func(t *testing.T) {
				w, h, err := ParseSize(pr.name)
				if err != nil {
					t.Fatal(err)
				}
				lay, err := ComputeLayout(snap, Options{
					Width:   w,
					Height:  h,
					Scale:   pr.scale,
					Theme:   "midnight",
					Accent:  "auto",
					Version: "1.3.0",
				})
				if err != nil {
					t.Fatal(err)
				}
				sc := float64(lay.Scale)
				er := lay.EmblemBox
				py := er.Y * sc
				ph := er.H * sc
				pillBottom := py + ph*emblemWordYFrac + emblemPillBottomOffset()*lay.Zoom*sc
				minTop := pillBottom + panelArtPillGapPx*lay.Zoom*sc
				panelLeft := int(math.Floor(er.X * sc))
				panelRight := int(math.Ceil((er.X + er.W) * sc))
				panelBottom := int(math.Ceil(py + ph))

				rect, ok := panelArtRect(er, lay.Zoom, lay.Scale, lay.EmblemSub != "", mb.Dx(), mb.Dy())
				availH := float64(panelBottom) - math.Ceil(minTop)
				if availH < panelArtMinHeightFrac*ph {
					if ok {
						t.Fatalf("expected art skipped when availH %.1f < 15%% of %.1f", availH, ph)
					}
					return
				}
				if !ok {
					t.Fatalf("expected art drawn (availH=%.1f, ph=%.1f)", availH, ph)
				}
				if float64(rect.Min.Y) < minTop {
					t.Errorf("art top %d above pill clearance %.2f (pillBottom=%.2f)", rect.Min.Y, minTop, pillBottom)
				}
				if rect.Max.Y != panelBottom {
					t.Errorf("art bottom %d != panel bottom %d", rect.Max.Y, panelBottom)
				}
				if rect.Min.X < panelLeft || rect.Max.X > panelRight {
					t.Errorf("art X [%d,%d) outside panel [%d,%d)", rect.Min.X, rect.Max.X, panelLeft, panelRight)
				}
				leftPad := rect.Min.X - panelLeft
				rightPad := panelRight - rect.Max.X
				if absInt(leftPad-rightPad) > 1 {
					t.Errorf("art not horizontally centred: leftPad=%d rightPad=%d", leftPad, rightPad)
				}
			})
		}
	}

	// Cramped panel (< 15% remaining height below pill) must skip art completely.
	cramped := Rect{X: 28, Y: 28, W: 260, H: 100}
	if _, ok := panelArtRect(cramped, 1.0, 2, true, mb.Dx(), mb.Dy()); ok {
		t.Error("expected art skipped on cramped 100px panel with zoom=1")
	}
}

func TestPanelArtSwapDifferentMaskShape(t *testing.T) {
	// Build a synthetic 200x200 square mask to prove the renderer assumes nothing
	// about the embedded art's dimensions or aspect ratio.
	sq := image.NewGray(image.Rect(0, 0, 200, 200))
	for y := range 200 {
		for x := range 200 {
			if x < 20 || x >= 180 || y < 20 || y >= 180 || absInt(x-y) < 12 {
				sq.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	snap := loadFixtureForPanelTest(t, "windows.json")
	for _, sizeName := range []string{"og", "square"} {
		w, h, err := ParseSize(sizeName)
		if err != nil {
			t.Fatal(err)
		}
		lay, err := ComputeLayout(snap, Options{
			Width:   w,
			Height:  h,
			Scale:   1,
			Theme:   "midnight",
			Accent:  "auto",
			Version: "1.3.0",
		})
		if err != nil {
			t.Fatal(err)
		}
		rect, ok := panelArtRect(lay.EmblemBox, lay.Zoom, lay.Scale, lay.EmblemSub != "", 200, 200)
		if !ok {
			t.Fatalf("%s: expected square test mask to be placed", sizeName)
		}
		if absInt(rect.Dx()-rect.Dy()) > 1 {
			t.Errorf("%s: square mask lost 1:1 aspect ratio: %dx%d", sizeName, rect.Dx(), rect.Dy())
		}
		minTop := lay.EmblemBox.Y + lay.EmblemBox.H*emblemWordYFrac + (emblemPillBottomOffset()+panelArtPillGapPx)*lay.Zoom
		if float64(rect.Min.Y) < minTop {
			t.Errorf("%s: square mask top %d above pill clearance %.2f", sizeName, rect.Min.Y, minTop)
		}
		lay.panelArtOverride = sq
		withSq, err := Draw(lay)
		if err != nil {
			t.Fatal(err)
		}
		lay.panelArtOverride = nil
		lay.noPanelDecor = true
		noArt, err := Draw(lay)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(withSq.Pix, noArt.Pix) {
			t.Errorf("%s: rendering with synthetic square mask produced no pixel difference", sizeName)
		}
	}
}

func TestPanelArtSkippedWithUserLogo(t *testing.T) {
	logo := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := 0; i < len(logo.Pix); i += 4 {
		logo.Pix[i] = 240
		logo.Pix[i+1] = 200
		logo.Pix[i+2] = 40
		logo.Pix[i+3] = 255
	}
	solidMask := image.NewGray(image.Rect(0, 0, 100, 60))
	for i := range solidMask.Pix {
		solidMask.Pix[i] = 255
	}
	snap := loadFixtureForPanelTest(t, "pi5.json")
	lay, err := ComputeLayout(snap, Options{
		Width:   1200,
		Height:  630,
		Scale:   1,
		Theme:   "midnight",
		Accent:  "auto",
		Version: "1.3.0",
		Logo:    logo,
	})
	if err != nil {
		t.Fatal(err)
	}
	lay.panelArtOverride = solidMask
	withArt, err := Draw(lay)
	if err != nil {
		t.Fatal(err)
	}
	emptyMask := image.NewGray(image.Rect(0, 0, 100, 60))
	lay.panelArtOverride = emptyMask
	withoutArt, err := Draw(lay)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(withArt.Pix, withoutArt.Pix) {
		t.Fatal("user --logo tile changed pixels when panel art mask was present")
	}
}

func TestPanelUnderlayWCAGContrast(t *testing.T) {
	type accentCase struct {
		name   string
		accent color.RGBA
	}
	cases := make([]accentCase, 0, len(distroAccents)+len(ThemeNames())+2)
	for id, col := range distroAccents {
		cases = append(cases, accentCase{"distro:" + id, col})
	}
	for _, thName := range ThemeNames() {
		th, ok := GetTheme(thName)
		if !ok {
			t.Fatalf("missing theme %s", thName)
		}
		cases = append(cases, accentCase{"theme:" + thName, th.DefaultAccent})
	}
	cases = append(cases,
		accentCase{"custom:#FACC15", hexRGBA("#FACC15")},
		accentCase{"custom:#A3E635", hexRGBA("#A3E635")},
	)

	for _, tc := range cases {
		on := PickOnAccent(tc.accent)
		ucol := panelUnderlayColor(tc.accent, on)
		if r := ContrastRatio(on, ucol); r < 4.5 {
			t.Errorf("%s: OnAccent over underlay colour contrast = %.2f (< 4.5)", tc.name, r)
		}
		// Worst-case bottom pixel: panel bottom c1 + full art tint at 22% + underlay at 60%.
		c1 := mixColor(tc.accent, color.RGBA{R: 8, G: 12, B: 22, A: 255}, 0.32)
		tint := mixColorInt(tc.accent, on, panelArtTintMix)
		withArt := mixColor(c1, tint, panelArtOpacity)
		bottomBG := mixColor(withArt, ucol, panelUnderlayMaxAlpha)
		if r := ContrastRatio(on, bottomBG); r < 4.5 {
			t.Errorf("%s: OnAccent over composited underlay bottom contrast = %.2f (< 4.5)", tc.name, r)
		}
		// Arch label is drawn at alpha 220/255 over bottomBG.
		archFG := mixColor(bottomBG, on, 220.0/255.0)
		if r := ContrastRatio(archFG, bottomBG); r < 4.5 {
			t.Errorf("%s: alpha-220 arch label over composited underlay bottom contrast = %.2f (< 4.5)", tc.name, r)
		}
	}
}

func TestPanelArtOutsideEmblemBoxUnchanged(t *testing.T) {
	cases := []struct {
		name  string
		snap  string
		theme string
		size  string
		scale int
	}{
		{"pi5-midnight-og", "pi5.json", "midnight", "og", 1},
		{"laptop-paper-og", "laptop.json", "paper", "og", 1},
		{"desktop-ember-og", "desktop.json", "ember", "og", 1},
		{"nas-glacier-og", "nas.json", "glacier", "og", 1},
		{"macbook-midnight-square", "macbook.json", "midnight", "square", 1},
		{"vps-paper-wide", "vps.json", "paper", "wide", 1},
		{"pi5-midnight-og-2x", "pi5.json", "midnight", "og", 2},
		{"windows-midnight-og-2x", "windows.json", "midnight", "og", 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := loadFixtureForPanelTest(t, tc.snap)
			w, h, err := ParseSize(tc.size)
			if err != nil {
				t.Fatal(err)
			}
			lay, err := ComputeLayout(snap, Options{
				Width:   w,
				Height:  h,
				Scale:   tc.scale,
				Theme:   tc.theme,
				Accent:  "auto",
				Version: "0.1.0",
			})
			if err != nil {
				t.Fatal(err)
			}
			withDecor, err := Draw(lay)
			if err != nil {
				t.Fatal(err)
			}
			lay.noPanelDecor = true
			noDecor, err := Draw(lay)
			if err != nil {
				t.Fatal(err)
			}

			pad := lay.Scale
			er := lay.EmblemBox
			ex0 := int(math.Floor(er.X*float64(lay.Scale))) - pad
			ey0 := int(math.Floor(er.Y*float64(lay.Scale))) - pad
			ex1 := int(math.Ceil((er.X+er.W)*float64(lay.Scale))) + pad
			ey1 := int(math.Ceil((er.Y+er.H)*float64(lay.Scale))) + pad

			b := withDecor.Bounds()
			outsideDiffs := 0
			insideDiffs := 0
			for y := b.Min.Y; y < b.Max.Y; y++ {
				for x := b.Min.X; x < b.Max.X; x++ {
					i := withDecor.PixOffset(x, y)
					if withDecor.Pix[i] == noDecor.Pix[i] &&
						withDecor.Pix[i+1] == noDecor.Pix[i+1] &&
						withDecor.Pix[i+2] == noDecor.Pix[i+2] &&
						withDecor.Pix[i+3] == noDecor.Pix[i+3] {
						continue
					}
					if x >= ex0 && x < ex1 && y >= ey0 && y < ey1 {
						insideDiffs++
					} else {
						outsideDiffs++
					}
				}
			}
			if outsideDiffs > 0 {
				t.Errorf("%s: %d pixels changed outside EmblemBox+1px*scale [%d,%d)-[%d,%d)", tc.name, outsideDiffs, ex0, ey0, ex1, ey1)
			}
			if insideDiffs == 0 {
				t.Errorf("%s: expected panel art/underlay to change pixels inside EmblemBox", tc.name)
			}
		})
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
