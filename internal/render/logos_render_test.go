package render

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	xdraw "golang.org/x/image/draw"

	"github.com/hexawulf/stocky-cli/internal/render/logos"
	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

func synthSnap(id, name, version, idLike string) *snapshot.Snapshot {
	pretty := strings.TrimSpace(name + " " + version)
	if pretty == "" {
		pretty = id
	}
	return &snapshot.Snapshot{
		Schema:      snapshot.SchemaV1,
		CollectedAt: "2026-12-07",
		Model:       "Synthetic Test Node",
		Platform:    "x86_64",
		OS: &snapshot.OSInfo{
			ID:      id,
			Name:    name,
			Version: version,
			Pretty:  pretty,
			IDLike:  idLike,
			Kernel:  "6.12.0-generic",
		},
		CPUSummary:    &snapshot.CPUInfo{Model: "Synthetic CPU", PhysicalCores: 4, LogicalCores: 8, MaxMHz: 3200},
		MemorySummary: &snapshot.MemoryInfo{TotalBytes: 16 << 30, UsedBytes: 6 << 30},
	}
}

func TestBuiltInLogoInclusionAndExclusion(t *testing.T) {
	included := map[string]bool{}
	for _, m := range logos.All() {
		included[m.ID] = true
		snap := synthSnap(m.ID, m.Brand, "13", "")
		img, lay, err := Card(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: "midnight", Accent: "auto", Version: "1.1.0"})
		if err != nil {
			t.Fatalf("Card(%s): %v", m.ID, err)
		}
		if lay.BuiltInLogo == nil || lay.BuiltInLogoID != m.ID {
			t.Errorf("%s: expected BuiltInLogoID=%q, got nil/%q", m.ID, m.ID, lay.BuiltInLogoID)
		}
		if !strings.HasPrefix(lay.EmblemSub, m.Brand+" ") {
			t.Errorf("%s: expected pill %q to start with %q", m.ID, lay.EmblemSub, m.Brand+" ")
		}
		if lay.EmblemWord != "" {
			t.Errorf("%s: expected empty EmblemWord when built-in logo is shown, got %q", m.ID, lay.EmblemWord)
		}
		// Compare against a forced text-tile render (clone layout with BuiltInLogo=nil) to verify emblem pixels differ.
		textLay := *lay
		textLay.BuiltInLogo = nil
		textLay.EmblemWord = strings.ToUpper(m.Brand)
		textImg, err := Draw(&textLay)
		if err != nil {
			t.Fatalf("Draw text fallback %s: %v", m.ID, err)
		}
		if bytes.Equal(img.Pix, textImg.Pix) {
			t.Errorf("%s: built-in logo card pixels identical to text tile", m.ID)
		}
	}

	// All excluded IDs (pre-excluded + STEP 1 excluded) and unknown non-Linux ID must render text tile.
	excludedCases := []struct {
		id, name, version, idLike string
	}{
		{"macos", "macOS", "26.1", ""},
		{"windows", "Windows 11 Pro", "24H2", ""},
		{"dsm", "Synology DSM", "7.4", ""},
		{"ubuntu", "Ubuntu", "26.04", "debian"},
		{"raspbian", "Raspberry Pi OS", "12", "debian"},
		{"arch", "Arch Linux", "", ""},
		{"fedora", "Fedora Linux", "45", ""},
		{"opensuse", "openSUSE Tumbleweed", "", "suse"},
		{"linuxmint", "Linux Mint", "22.3", "ubuntu debian"},
		{"manjaro", "Manjaro Linux", "", "arch"},
		{"alpine", "Alpine Linux", "3.21", ""},
		{"kali", "Kali GNU/Linux", "2026.1", "debian"},
		{"omarchy", "Omarchy", "1.0", "arch"},
		{"pop", "Pop!_OS", "24.04", "ubuntu debian"},
		{"elementary", "elementary OS", "8", "ubuntu debian"},
		{"cachyos", "CachyOS", "", "arch"},
		{"zzz", "ZzzOS", "1.0", ""},
	}
	for _, tc := range excludedCases {
		if included[tc.id] {
			continue
		}
		snap := synthSnap(tc.id, tc.name, tc.version, tc.idLike)
		if tc.id == "zzz" || tc.id == "macos" || tc.id == "windows" {
			snap.OS.Kernel = "24.0.0"
		}
		lay, err := ComputeLayout(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: "midnight", Accent: "auto", Version: "1.1.0"})
		if err != nil {
			t.Fatalf("ComputeLayout(%s): %v", tc.id, err)
		}
		if lay.BuiltInLogo != nil {
			t.Errorf("excluded/unknown %q (idLike=%q) unexpectedly selected built-in logo %q", tc.id, tc.idLike, lay.BuiltInLogoID)
		}
		if lay.EmblemWord == "" {
			t.Errorf("excluded/unknown %q rendered empty EmblemWord", tc.id)
		}
	}
}

func TestUnknownLinuxFallsBackToTux(t *testing.T) {
	_, _, hasTux := logos.For("linux")
	snap := synthSnap("void", "Void Linux", "rolling", "")
	lay, err := ComputeLayout(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: "midnight", Accent: "auto", Version: "1.1.0"})
	if err != nil {
		t.Fatalf("ComputeLayout(void): %v", err)
	}
	if hasTux {
		if lay.BuiltInLogo == nil || lay.BuiltInLogoID != "linux" {
			t.Fatalf("expected unknown Linux to select Tux (linux), got nil/%q", lay.BuiltInLogoID)
		}
		if lay.EmblemSub != "Void Linux rolling" {
			t.Errorf("expected pill %q, got %q", "Void Linux rolling", lay.EmblemSub)
		}
	} else if lay.BuiltInLogo != nil {
		t.Errorf("expected nil BuiltInLogo when Tux is not included, got %q", lay.BuiltInLogoID)
	}
}

func TestIDLikeNeverSelectsDistroLogo(t *testing.T) {
	// Even with idLike listing INCLUDED distros (debian, gentoo, nixos),
	// a known excluded distro must never inherit a built-in logo.
	cases := []struct {
		id, name, idLike string
	}{
		{"pop", "Pop!_OS", "ubuntu debian"},
		{"ubuntu", "Ubuntu", "debian"},
		{"kali", "Kali Linux", "debian"},
		{"linuxmint", "Linux Mint", "ubuntu debian"},
		{"raspbian", "Raspberry Pi OS", "debian"},
	}
	for _, tc := range cases {
		snap := synthSnap(tc.id, tc.name, "24.04", tc.idLike)
		lay, err := ComputeLayout(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: "paper", Accent: "auto", Version: "1.1.0"})
		if err != nil {
			t.Fatalf("ComputeLayout(%s): %v", tc.id, err)
		}
		if lay.BuiltInLogo != nil {
			t.Errorf("id=%q idLike=%q leaked built-in logo %q", tc.id, tc.idLike, lay.BuiltInLogoID)
		}
	}
}

func TestUserLogoOverridesBuiltInLogo(t *testing.T) {
	dir := t.TempDir()
	userLogoPath := filepath.Join(dir, "custom.png")
	custom := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(custom, custom.Bounds(), image.NewUniform(color.RGBA{R: 16, G: 200, B: 90, A: 255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, custom); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userLogoPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadLogo(userLogoPath)
	if err != nil {
		t.Fatalf("LoadLogo: %v", err)
	}

	snap := synthSnap("debian", "Debian GNU/Linux", "13", "")
	builtInImg, builtInLay, err := Card(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: "midnight", Accent: "auto", Version: "1.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	if builtInLay.BuiltInLogo == nil {
		t.Fatal("expected debian to use built-in logo when --logo is unset")
	}

	userImg, userLay, err := Card(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: "midnight", Accent: "auto", Version: "1.1.0", Logo: loaded})
	if err != nil {
		t.Fatal(err)
	}
	if userLay.Logo == nil {
		t.Fatal("expected user Logo to be set")
	}
	if userLay.BuiltInLogo != nil {
		t.Fatalf("expected --logo to suppress BuiltInLogo, got %q", userLay.BuiltInLogoID)
	}
	if bytes.Equal(builtInImg.Pix, userImg.Pix) {
		t.Fatal("--logo card pixels identical to built-in logo card")
	}
}

func TestConcurrentBuiltInLogoRenders(t *testing.T) {
	ids := []string{"debian", "gentoo", "linux", "nixos", "ubuntu", "macos", "windows", "void"}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			id := ids[idx%len(ids)]
			snap := synthSnap(id, id+" Linux", "1.0", "")
			for i := 0; i < 3; i++ {
				img, _, err := Card(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: ThemeNames()[i%4], Accent: "auto", Version: "1.1.0"})
				if err != nil {
					t.Errorf("goroutine %d (%s): %v", idx, id, err)
					return
				}
				if img.Bounds().Dx() != 1200 || img.Bounds().Dy() != 630 {
					t.Errorf("goroutine %d (%s): unexpected bounds %v", idx, id, img.Bounds())
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestBuiltInLogoContrastWCAG(t *testing.T) {
	// Measure contrast of every INCLUDED mark's visible pixels against the exact
	// background pixels rendered directly behind it, in all 4 themes.
	// WCAG 1.4.11 non-text graphical object contrast requirement: >= 3.0:1.
	for _, m := range logos.All() {
		snap := synthSnap(m.ID, m.Brand, "1.0", "")
		for _, thName := range ThemeNames() {
			imgWith, lay, err := Card(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: thName, Accent: "auto", Version: "1.1.0"})
			if err != nil {
				t.Fatalf("%s/%s: %v", m.ID, thName, err)
			}
			// Render identical tile + badge background using an empty transparent mark.
			bgLay := *lay
			bgLay.BuiltInLogo = image.NewRGBA(image.Rect(0, 0, 16, 16))
			imgBg, err := Draw(&bgLay)
			if err != nil {
				t.Fatalf("%s/%s bg: %v", m.ID, thName, err)
			}

			er := lay.EmblemBox
			x0, y0 := int(er.X), int(er.Y)
			x1, y1 := int(er.Right()), int(er.Bottom())
			var ratios []float64
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					fg := imgWith.RGBAAt(x, y)
					bg := imgBg.RGBAAt(x, y)
					if absDiff(fg.R, bg.R)+absDiff(fg.G, bg.G)+absDiff(fg.B, bg.B) < 24 {
						continue
					}
					ratios = append(ratios, ContrastRatio(fg, bg))
				}
			}
			if len(ratios) < 50 {
				t.Fatalf("%s/%s: too few visible mark pixels (%d)", m.ID, thName, len(ratios))
			}
			sort.Float64s(ratios)
			p50 := ratios[len(ratios)/2]
			p75 := ratios[(len(ratios)*3)/4]
			t.Logf("CONTRAST %-8s %-8s badge=%-5s pixels=%5d p50=%.2f:1 p75=%.2f:1",
				m.ID, thName, m.Badge, len(ratios), p50, p75)
			if p50 < 3.0 {
				t.Errorf("%s/%s: median mark contrast %.2f:1 < 3.0:1 (p75=%.2f:1)", m.ID, thName, p50, p75)
			}
		}
	}
}

// TestGenerateContactSheets writes contact-<theme>.png for all 4 themes when
// STOCKY_CONTACT_DIR is set (skipped in normal test runs).
func TestGenerateContactSheets(t *testing.T) {
	outDir := strings.TrimSpace(os.Getenv("STOCKY_CONTACT_DIR"))
	if outDir == "" {
		t.Skip("STOCKY_CONTACT_DIR not set")
	}
	if err := os.MkdirAll(outDir, 0o750); err != nil {
		t.Fatal(err)
	}
	entries := []struct {
		id, name, version, idLike, kernel string
	}{
		{"debian", "Debian GNU/Linux", "13", "", "6.12.0-amd64"},
		{"gentoo", "Gentoo", "2.17", "", "6.12.0-gentoo"},
		{"nixos", "NixOS", "26.05pre", "", "6.12.0-nixos"},
		{"linux", "Linux", "6.12", "", "6.12.0-generic"},
		{"void", "Void Linux", "rolling", "", "6.12.0-void"},
		{"macos", "macOS", "26.1", "", "25.1.0"},
		{"windows", "Windows 11 Pro", "24H2", "", "10.0.26200"},
		{"dsm", "Synology DSM", "7.4", "", "5.10.55+"},
	}

	cols, rows := 2, 4
	tileW, tileH, pad := 600, 315, 20
	sheetW := cols*tileW + (cols+1)*pad
	sheetH := rows*tileH + (rows+1)*pad

	for _, thName := range ThemeNames() {
		sheet := image.NewRGBA(image.Rect(0, 0, sheetW, sheetH))
		bg := color.RGBA{R: 18, G: 22, B: 30, A: 255}
		if thName == "paper" || thName == "glacier" {
			bg = color.RGBA{R: 226, G: 232, B: 240, A: 255}
		}
		draw.Draw(sheet, sheet.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)

		for idx, e := range entries {
			snap := synthSnap(e.id, e.name, e.version, e.idLike)
			snap.OS.Kernel = e.kernel
			cardImg, _, err := Card(snap, Options{Width: 1200, Height: 630, Scale: 1, Theme: thName, Accent: "auto", Version: "1.1.0"})
			if err != nil {
				t.Fatalf("Card(%s/%s): %v", e.id, thName, err)
			}
			c, r := idx%cols, idx/cols
			ox := pad + c*(tileW+pad)
			oy := pad + r*(tileH+pad)
			xdraw.BiLinear.Scale(sheet, image.Rect(ox, oy, ox+tileW, oy+tileH), cardImg, cardImg.Bounds(), xdraw.Src, nil)
		}
		raw, err := EncodePNG(sheet)
		if err != nil {
			t.Fatalf("EncodePNG(%s): %v", thName, err)
		}
		dst := filepath.Join(outDir, "contact-"+thName+".png")
		if err := os.WriteFile(dst, raw, 0o600); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
		t.Logf("wrote %s (%dx%d, %d bytes)", dst, sheetW, sheetH, len(raw))
	}
}

func TestBuiltInLogoSourceIsBoundedMipLevel(t *testing.T) {
	for _, id := range []string{"debian", "gentoo", "linux", "nixos"} {
		_, lay, err := Card(synthSnap(id, id, "1.0", ""), Options{Width: 1200, Height: 630, Scale: 2, Theme: "midnight", Accent: "auto", Version: "1.1.0"})
		if err != nil || lay.BuiltInLogo == nil {
			t.Fatalf("%s: err=%v logo=%v", id, err, lay != nil && lay.BuiltInLogo != nil)
		}
		src := builtInLogoSource(lay, 240, 240)
		if b := src.Bounds(); max(b.Dx(), b.Dy()) >= 2*240 || max(b.Dx(), b.Dy()) < 240 {
			t.Errorf("%s: source %v for a 240px draw; want long edge in [240, 480)", id, b)
		}
	}
}
