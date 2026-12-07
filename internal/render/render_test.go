package render

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hexawulf/stocky-cli/internal/privacy"
	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

var updateGolden = flag.Bool("update", false, "regenerate golden PNG fixtures")

func TestThemeContrastWCAG(t *testing.T) {
	for _, name := range ThemeNames() {
		th, ok := GetTheme(name)
		if !ok {
			t.Fatalf("missing theme %q", name)
		}
		bgs := []struct {
			name string
			c    color.RGBA
		}{
			{"Bg", th.Bg},
			{"Surface", th.Surface},
		}
		fgs := []struct {
			name string
			c    color.RGBA
		}{
			{"TextPrimary", th.TextPrimary},
			{"TextSecondary", th.TextSecondary},
			{"TextMuted", th.TextMuted},
		}
		for _, bg := range bgs {
			for _, fg := range fgs {
				ratio := ContrastRatio(fg.c, bg.c)
				if ratio < 4.5 {
					t.Errorf("theme %s: %s on %s contrast = %.2f (< 4.5)", name, fg.name, bg.name, ratio)
				}
			}
			// Check contour worst-case shift still keeps TextMuted >= 4.5.
			shifted := bg.c
			if th.Dark {
				shifted.R = clampU8(int(shifted.R) + th.ContourDelta)
				shifted.G = clampU8(int(shifted.G) + th.ContourDelta)
				shifted.B = clampU8(int(shifted.B) + th.ContourDelta + 2)
			} else {
				shifted.R = clampU8(int(shifted.R) - th.ContourDelta)
				shifted.G = clampU8(int(shifted.G) - th.ContourDelta)
				shifted.B = clampU8(int(shifted.B) - th.ContourDelta)
			}
			if r := ContrastRatio(th.TextMuted, shifted); r < 4.5 {
				t.Errorf("theme %s: TextMuted on contour-shifted %s contrast = %.2f (< 4.5)", name, bg.name, r)
			}
		}

		// Verify every distro accent produces >= 4.5 contrast for OnAccent and AccentText.
		for distro, acc := range distroAccents {
			on := PickOnAccent(acc)
			if r := ContrastRatio(on, acc); r < 4.5 {
				t.Errorf("distro %s: PickOnAccent contrast = %.2f (< 4.5)", distro, r)
			}
			adj := EnsureAccentText(acc, th.Surface)
			if r := ContrastRatio(adj, th.Surface); r < 4.5 {
				t.Errorf("theme %s distro %s: EnsureAccentText contrast = %.2f (< 4.5)", name, distro, r)
			}
		}
	}
}

func loadAllFixtureSnapshots(t *testing.T) map[string]*snapshot.Snapshot {
	t.Helper()
	out := map[string]*snapshot.Snapshot{}

	loadDir := func(prefix, dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("readdir %s: %v", dir, err)
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".json") || e.Name() == "invalid-json.json" {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			snap, err := snapshot.Parse(raw, false)
			if err != nil {
				t.Fatalf("Parse %s/%s: %v", prefix, e.Name(), err)
			}
			out[prefix+strings.TrimSuffix(e.Name(), ".json")] = snap
		}
	}
	loadDir("card/", filepath.Join("..", "..", "testdata", "snapshots"))
	loadDir("disc/", filepath.Join("..", "..", "testdata", "stocky-discovery"))
	return out
}

func TestLayoutInvariantsAllFixturesThemesSizes(t *testing.T) {
	snaps := loadAllFixtureSnapshots(t)
	if len(snaps) < 21 {
		t.Fatalf("expected >= 21 fixtures (10 card + 11 discovery), got %d", len(snaps))
	}
	sizes := []struct {
		name string
		w, h int
	}{
		{"og", 1200, 630},
		{"hd", 1920, 1080},
		{"square", 1080, 1080},
		{"4k", 3840, 2160},
		{"wide", 1500, 500},
	}

	for sname, snap := range snaps {
		for _, th := range ThemeNames() {
			for _, sz := range sizes {
				scale := 2
				if sz.name == "4k" {
					scale = 1
				}
				lay, err := ComputeLayout(snap, Options{
					Width:   sz.w,
					Height:  sz.h,
					Scale:   scale,
					Theme:   th,
					Accent:  "auto",
					Footer:  "linux-machine.com",
					Version: "0.1.0",
				})
				if err != nil {
					t.Fatalf("%s/%s/%s ComputeLayout: %v", sname, th, sz.name, err)
				}

				// Every top-level region must be inside [Margin, W-Margin] x [Margin, H-Margin].
				checkBounds := func(label string, r Rect) {
					const eps = 1.0
					if r.X < lay.Margin-eps || r.Y < lay.Margin-eps ||
						r.Right() > float64(sz.w)-lay.Margin+eps ||
						r.Bottom() > float64(sz.h)-lay.Margin+eps {
						t.Errorf("%s/%s/%s: %s out of canvas bounds: %+v (margin=%.1f canvas=%dx%d)",
							sname, th, sz.name, label, r, lay.Margin, sz.w, sz.h)
					}
					if r.W <= 0 || r.H <= 0 {
						t.Errorf("%s/%s/%s: %s has non-positive size %+v", sname, th, sz.name, label, r)
					}
				}

				type namedBox struct {
					name string
					r    Rect
				}
				boxes := []namedBox{
					{"emblem", lay.EmblemBox},
					{"header", lay.HeaderBox},
					{"spec_panel", lay.SpecPanelBox},
					{"footer", lay.FooterBox},
				}
				for _, ch := range lay.Chips {
					boxes = append(boxes, namedBox{"chip:" + ch.Label, ch.Rect})
				}
				for _, m := range lay.Meters {
					boxes = append(boxes, namedBox{"meter:" + m.Name, m.Rect})
				}
				for _, b := range boxes {
					checkBounds(b.name, b.r)
				}
				// Pairwise non-overlap of top-level boxes.
				for i := 0; i < len(boxes); i++ {
					for j := i + 1; j < len(boxes); j++ {
						if rectOverlaps(boxes[i].r, boxes[j].r) {
							t.Errorf("%s/%s/%s: overlap between %s (%+v) and %s (%+v)",
								sname, th, sz.name, boxes[i].name, boxes[i].r, boxes[j].name, boxes[j].r)
						}
					}
				}
				// Spec items inside SpecPanelBox and mutually non-overlapping.
				for i, sp := range lay.Specs {
					if sp.Rect.X < lay.SpecPanelBox.X-0.5 || sp.Rect.Right() > lay.SpecPanelBox.Right()+0.5 ||
						sp.Rect.Y < lay.SpecPanelBox.Y-0.5 || sp.Rect.Bottom() > lay.SpecPanelBox.Bottom()+0.5 {
						t.Errorf("%s/%s/%s: spec %s outside panel: %+v vs %+v",
							sname, th, sz.name, sp.Key, sp.Rect, lay.SpecPanelBox)
					}
					if sp.MeasuredVW > sp.MaxValW+1.0 {
						t.Errorf("%s/%s/%s: spec %s text width %.1f > box %.1f (%q)",
							sname, th, sz.name, sp.Key, sp.MeasuredVW, sp.MaxValW, sp.Value)
					}
					for j := i + 1; j < len(lay.Specs); j++ {
						if rectOverlaps(sp.Rect, lay.Specs[j].Rect) {
							t.Errorf("%s/%s/%s: spec overlap %s vs %s", sname, th, sz.name, sp.Key, lay.Specs[j].Key)
						}
					}
				}
				// Title, subtitle, and chip text widths inside boxes.
				if lay.TitleMeasW > lay.TitleMaxW+1.0 {
					t.Errorf("%s/%s/%s: title overflow %.1f > %.1f", sname, th, sz.name, lay.TitleMeasW, lay.TitleMaxW)
				}
				if lay.SubtitleMeasW > lay.SubtitleMaxW+1.0 {
					t.Errorf("%s/%s/%s: subtitle overflow %.1f > %.1f", sname, th, sz.name, lay.SubtitleMeasW, lay.SubtitleMaxW)
				}
				for _, ch := range lay.Chips {
					if ch.MeasW > ch.MaxTextW+1.0 {
						t.Errorf("%s/%s/%s: chip %s overflow %.1f > %.1f", sname, th, sz.name, ch.Label, ch.MeasW, ch.MaxTextW)
					}
				}
				// Privacy check on all drawn strings.
				for _, s := range lay.DrawnStrings {
					if err := privacy.ValidateString("drawn", s); err != nil {
						t.Errorf("%s/%s/%s: drawn string %q failed privacy: %v", sname, th, sz.name, s, err)
					}
				}
			}
		}
	}
}

func TestDeterminism(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "snapshots", "pi5.json"))
	if err != nil {
		t.Fatal(err)
	}
	snap, err := snapshot.Parse(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Width: 1200, Height: 630, Scale: 1, Theme: "midnight", Accent: "auto", Version: "0.1.0"}
	img1, _, err := Card(snap, opts)
	if err != nil {
		t.Fatal(err)
	}
	b1, err := EncodePNG(img1)
	if err != nil {
		t.Fatal(err)
	}
	img2, _, err := Card(snap, opts)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := EncodePNG(img2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatalf("non-deterministic PNG output (%d vs %d bytes)", len(b1), len(b2))
	}
}

func TestComputeLayoutPixelCap(t *testing.T) {
	snap := &snapshot.Snapshot{Schema: snapshot.SchemaV1, Platform: "x86_64"}
	// 7680x4320 @ scale 4 = 530,841,600 px > 64,000,000 cap -> must fail.
	if _, err := ComputeLayout(snap, Options{Width: 7680, Height: 4320, Scale: 4, Theme: "midnight"}); err == nil {
		t.Fatal("expected error when Width*Scale*Height*Scale exceeds MaxOutputPixels")
	}
}

func TestLoadLogoSecurityBounds(t *testing.T) {
	dir := t.TempDir()
	// Oversized file (> 4 MiB) must be rejected before decode.
	big := filepath.Join(dir, "big.png")
	if err := os.WriteFile(big, make([]byte, MaxLogoBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLogo(big); err == nil {
		t.Fatal("expected error for logo > 4 MiB")
	}
	// Corrupt header must fail DecodeConfig cleanly.
	bad := filepath.Join(dir, "bad.png")
	if err := os.WriteFile(bad, []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLogo(bad); err == nil {
		t.Fatal("expected error for invalid logo header")
	}
}

func TestGoldenCards(t *testing.T) {
	goldenDir := filepath.Join("..", "..", "testdata", "golden")
	// The first six goldens are the v1.0.0 cards: the card design must not
	// drift from them. The last one (added in 1.2.0, generated by 1.2.0)
	// covers the default scale 2, where the 9-slice rounded-rect path
	// differs from 1.0.0 by up to 3/255 on anti-aliased edges; it pins that
	// output so later changes to it are caught. (An hd golden was tried and
	// dropped: amd64 without FMA lands 2 levels off on a few edge pixels.)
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
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "snapshots", tc.snap))
			if err != nil {
				t.Fatal(err)
			}
			snap, err := snapshot.Parse(raw, false)
			if err != nil {
				t.Fatal(err)
			}
			w, h, err := ParseSize(tc.size)
			if err != nil {
				t.Fatal(err)
			}
			img, _, err := Card(snap, Options{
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
			got, err := EncodePNG(img)
			if err != nil {
				t.Fatal(err)
			}
			gpath := filepath.Join(goldenDir, tc.name+".png")
			if *updateGolden {
				if err := os.MkdirAll(goldenDir, 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(gpath, got, 0o600); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(gpath)
			if err != nil {
				t.Fatalf("golden %s missing (run with -update): %v", gpath, err)
			}
			if !bytes.Equal(got, want) {
				if err := goldenClose(got, want); err != nil {
					t.Errorf("golden mismatch for %s: %v", tc.name, err)
				}
			}
		})
	}
}

// Golden PNGs are generated on linux/arm64, where Go fuses multiply-adds
// (FMA) and amd64 does not, so anti-aliased edges can round one colour
// level apart (measured: max delta 1 on about 0.001% of pixels). When the
// bytes differ, goldenClose accepts only that rounding noise: same size,
// every channel within goldenMaxDelta, and at most goldenMaxDiffFrac of
// the pixels touched. Any visible change breaks both limits.
const (
	goldenMaxDelta    = 1
	goldenMaxDiffFrac = 0.0005
)

func goldenClose(gotPNG, wantPNG []byte) error {
	got, err := png.Decode(bytes.NewReader(gotPNG))
	if err != nil {
		return fmt.Errorf("decode got: %w", err)
	}
	want, err := png.Decode(bytes.NewReader(wantPNG))
	if err != nil {
		return fmt.Errorf("decode golden: %w", err)
	}
	if got.Bounds() != want.Bounds() {
		return fmt.Errorf("size %v, golden %v", got.Bounds(), want.Bounds())
	}
	b := got.Bounds()
	var diffPx, maxDelta int
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			g := color.NRGBAModel.Convert(got.At(x, y)).(color.NRGBA)
			w := color.NRGBAModel.Convert(want.At(x, y)).(color.NRGBA)
			d := max(absDiff(g.R, w.R), absDiff(g.G, w.G), absDiff(g.B, w.B), absDiff(g.A, w.A))
			if d > 0 {
				diffPx++
				maxDelta = max(maxDelta, d)
			}
		}
	}
	total := b.Dx() * b.Dy()
	if maxDelta > goldenMaxDelta || float64(diffPx) > goldenMaxDiffFrac*float64(total) {
		return fmt.Errorf("max channel delta %d (limit %d), %d of %d pixels differ (limit %.3f%%)",
			maxDelta, goldenMaxDelta, diffPx, total, goldenMaxDiffFrac*100)
	}
	return nil
}

func absDiff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func TestGoldenCloseRejectsVisibleChange(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for i := range img.Pix {
		img.Pix[i] = 0x80
	}
	enc := func(m image.Image) []byte {
		var buf bytes.Buffer
		if err := png.Encode(&buf, m); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	base := enc(img)

	// Rounding noise on one pixel: accepted (1 of 10000 = 0.01% < 0.05%).
	noisy := image.NewNRGBA(img.Rect)
	copy(noisy.Pix, img.Pix)
	noisy.Pix[0]++
	if err := goldenClose(enc(noisy), base); err != nil {
		t.Errorf("1-level delta on one pixel rejected: %v", err)
	}
	// A 2-level change on one pixel: rejected.
	noisy.Pix[0]++
	if goldenClose(enc(noisy), base) == nil {
		t.Error("2-level delta accepted")
	}
	// 1-level noise on 1% of pixels: rejected.
	spread := image.NewNRGBA(img.Rect)
	copy(spread.Pix, img.Pix)
	for i := 0; i < 100; i++ {
		spread.Pix[i*4]++
	}
	if goldenClose(enc(spread), base) == nil {
		t.Error("1-level delta on 1% of pixels accepted")
	}
	// Different size: rejected.
	if goldenClose(enc(image.NewNRGBA(image.Rect(0, 0, 99, 100))), base) == nil {
		t.Error("size change accepted")
	}
}

func TestAllOSIDsUseTextTileEmblem(t *testing.T) {
	cases := make([]struct {
		name   string
		osInfo *snapshot.OSInfo
	}, 0, len(distroAccents)+2)
	for id := range distroAccents {
		cases = append(cases, struct {
			name   string
			osInfo *snapshot.OSInfo
		}{
			name:   id,
			osInfo: &snapshot.OSInfo{ID: id, Name: id, Pretty: id + " 1.0", Version: "1.0"},
		})
	}
	cases = append(cases,
		struct {
			name   string
			osInfo *snapshot.OSInfo
		}{
			name:   "unknown-linux",
			osInfo: &snapshot.OSInfo{ID: "zzz-linux", IDLike: "debian", Name: "Zzz Linux", Pretty: "Zzz Linux 2026", Kernel: "6.12.0-linux"},
		},
		struct {
			name   string
			osInfo *snapshot.OSInfo
		}{
			name:   "zzz",
			osInfo: &snapshot.OSInfo{ID: "zzz", Name: "ZzzOS", Pretty: "ZzzOS"},
		},
	)
	for _, tc := range cases {
		snap := &snapshot.Snapshot{
			Schema:   snapshot.SchemaV1,
			Platform: "x86_64",
			Model:    "Test Box",
			OS:       tc.osInfo,
		}
		lay, err := ComputeLayout(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: "midnight", Accent: "auto", Version: "1.2.0"})
		if err != nil {
			t.Fatalf("%s: ComputeLayout: %v", tc.name, err)
		}
		if strings.TrimSpace(lay.EmblemWord) == "" {
			t.Errorf("%s: expected non-empty EmblemWord for text tile", tc.name)
		}
		if lay.Logo != nil {
			t.Errorf("%s: expected nil Logo when no user --logo is passed", tc.name)
		}
	}
}

func TestUserLogoRendersInEmblem(t *testing.T) {
	dir := t.TempDir()
	logoImg := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := 0; i < len(logoImg.Pix); i += 4 {
		logoImg.Pix[i] = 240
		logoImg.Pix[i+1] = 200
		logoImg.Pix[i+2] = 40
		logoImg.Pix[i+3] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, logoImg); err != nil {
		t.Fatal(err)
	}
	logoPath := filepath.Join(dir, "user-logo.png")
	if err := os.WriteFile(logoPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadLogo(logoPath)
	if err != nil {
		t.Fatalf("LoadLogo: %v", err)
	}
	snap := &snapshot.Snapshot{
		Schema:   snapshot.SchemaV1,
		Platform: "x86_64",
		Model:    "Debian Box",
		OS:       &snapshot.OSInfo{ID: "debian", Name: "Debian", Pretty: "Debian GNU/Linux 13", Version: "13"},
	}
	textImg, _, err := Card(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: "midnight", Accent: "auto", Version: "1.2.0"})
	if err != nil {
		t.Fatal(err)
	}
	userImg, userLay, err := Card(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: "midnight", Accent: "auto", Version: "1.2.0", Logo: loaded})
	if err != nil {
		t.Fatal(err)
	}
	if userLay.Logo == nil {
		t.Fatal("expected user Logo to be preserved on Layout")
	}
	if bytes.Equal(textImg.Pix, userImg.Pix) {
		t.Fatal("--logo card pixels identical to text-tile card")
	}
}

func rectOverlaps(r, o Rect) bool {
	const eps = 0.01
	return r.X+eps < o.Right() && o.X+eps < r.Right() && r.Y+eps < o.Bottom() && o.Y+eps < r.Bottom()
}
