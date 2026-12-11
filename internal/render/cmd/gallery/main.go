// Command gallery generates deterministic showcase PNGs from synthetic
// fixtures in testdata/snapshots/ into docs/screenshots/ (or -out DIR).
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/hexawulf/stocky-cli/internal/render"
	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

const (
	defaultGalleryVersion = "1.3.0"
	hero1200MaxBytes      = 200 * 1024
	siteThumbWidth        = 640
)

type entry struct {
	file  string
	snap  string
	theme string
	size  string
	scale int
}

var showcaseEntries = []entry{
	{"hero-pi5-midnight.png", "pi5.json", render.ThemeMidnight, "og", 2},
	{"laptop-paper.png", "laptop.json", render.ThemePaper, "og", 2},
	{"desktop-ember.png", "desktop.json", render.ThemeEmber, "og", 2},
	{"nas-glacier.png", "nas.json", render.ThemeGlacier, "og", 2},
	{"macbook-midnight-square.png", "macbook.json", render.ThemeMidnight, "square", 1},
	{"vps-paper-wide.png", "vps.json", render.ThemePaper, "wide", 1},
	{"windows-midnight.png", "windows.json", render.ThemeMidnight, "og", 1},
}

func main() {
	outDir := flag.String("out", "docs/screenshots", "output directory")
	siteDir := flag.String("site", "", "if set, also write landing-page PNGs, 1200px hero, and 640px thumbnails to DIR")
	sheetMode := flag.Bool("sheets", false, "render all 10 fixtures in midnight and paper plus contact sheets")
	snapDir := flag.String("snapshots", "testdata/snapshots", "synthetic snapshots directory")
	ver := flag.String("version", defaultGalleryVersion, "footer version string rendered on cards")
	flag.Parse()

	if err := os.MkdirAll(*outDir, 0o750); err != nil {
		fatalf("mkdir %s: %v", *outDir, err)
	}
	if *siteDir != "" {
		if err := os.MkdirAll(*siteDir, 0o750); err != nil {
			fatalf("mkdir %s: %v", *siteDir, err)
		}
	}
	if *sheetMode {
		renderSheets(*snapDir, *outDir, *ver)
		return
	}
	for _, e := range showcaseEntries {
		img, raw := renderEntry(*snapDir, e, *ver)
		dst := filepath.Join(*outDir, e.file)
		writeFileOrFatal(dst, raw)
		fmt.Printf("wrote %s (%dx%d, %d bytes)\n", dst, img.Bounds().Dx(), img.Bounds().Dy(), len(raw))

		if *siteDir != "" {
			writeSiteAssets(*siteDir, e, img, raw)
		}
	}
}

func renderEntry(snapDir string, e entry, ver string) (*image.RGBA, []byte) {
	snap := mustLoad(filepath.Join(snapDir, e.snap))
	w, h, err := render.ParseSize(e.size)
	if err != nil {
		fatalf("size %s: %v", e.size, err)
	}
	img, _, err := render.Card(snap, render.Options{
		Width:   w,
		Height:  h,
		Scale:   e.scale,
		Theme:   e.theme,
		Accent:  "auto",
		Version: ver,
	})
	if err != nil {
		fatalf("render %s: %v", e.file, err)
	}
	raw, err := render.EncodePNG(img)
	if err != nil {
		fatalf("encode %s: %v", e.file, err)
	}
	return img, raw
}

func writeFileOrFatal(path string, data []byte) {
	if err := os.WriteFile(path, data, 0o600); err != nil {
		fatalf("write %s: %v", path, err)
	}
}

func writeSiteAssets(siteDir string, e entry, fullImg *image.RGBA, fullRaw []byte) {
	dst := filepath.Join(siteDir, e.file)
	writeFileOrFatal(dst, fullRaw)
	fmt.Printf("wrote %s (%dx%d, %d bytes)\n", dst, fullImg.Bounds().Dx(), fullImg.Bounds().Dy(), len(fullRaw))

	if e.file == "hero-pi5-midnight.png" {
		scaled := scalePNG(fullImg, 1200, 630)
		raw := encodeBestPNG(quantize256(scaled))
		if len(raw) > hero1200MaxBytes {
			fatalf("hero-pi5-midnight-1200.png exceeds %d byte budget: %d bytes", hero1200MaxBytes, len(raw))
		}
		heroDst := filepath.Join(siteDir, "hero-pi5-midnight-1200.png")
		writeFileOrFatal(heroDst, raw)
		fmt.Printf("wrote %s (%dx%d, %d bytes)\n", heroDst, scaled.Bounds().Dx(), scaled.Bounds().Dy(), len(raw))
		return
	}

	sb := fullImg.Bounds()
	thH := int(math.Round(float64(sb.Dy()) * float64(siteThumbWidth) / float64(sb.Dx())))
	thumbRaw := encodeBestPNG(quantize256(scalePNG(fullImg, siteThumbWidth, thH)))
	thumbDst := filepath.Join(siteDir, "thumb-"+e.file)
	writeFileOrFatal(thumbDst, thumbRaw)
	fmt.Printf("wrote %s (%dx%d, %d bytes)\n", thumbDst, siteThumbWidth, thH, len(thumbRaw))
}

type rgbBucket struct{ colors [][3]uint8 }

func (b *rgbBucket) rangeChannel() (int, uint8) {
	minC, maxC := [3]uint8{255, 255, 255}, [3]uint8{0, 0, 0}
	for _, c := range b.colors {
		for k := range 3 {
			minC[k] = min(minC[k], c[k])
			maxC[k] = max(maxC[k], c[k])
		}
	}
	bestCh, bestSpan := 0, uint8(0)
	for k := range 3 {
		if span := maxC[k] - minC[k]; span > bestSpan {
			bestCh, bestSpan = k, span
		}
	}
	return bestCh, bestSpan
}

// quantize256 deterministically reduces an opaque RGBA image to a 256-colour
// median-cut paletted PNG so site thumbnails and hero-1200 stay compact.
func quantize256(src *image.RGBA) *image.Paletted {
	b := src.Bounds()
	samples := make([][3]uint8, 0, (b.Dx()/2+1)*(b.Dy()/2+1))
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		off := (y - b.Min.Y) * src.Stride
		for x := b.Min.X; x < b.Max.X; x += 2 {
			i := off + (x-b.Min.X)*4
			samples = append(samples, [3]uint8{src.Pix[i], src.Pix[i+1], src.Pix[i+2]})
		}
	}
	buckets := []rgbBucket{{colors: samples}}
	for len(buckets) < 256 {
		bestIdx, bestCh, bestSpan := -1, 0, uint8(0)
		for i := range buckets {
			if len(buckets[i].colors) < 2 {
				continue
			}
			if ch, span := buckets[i].rangeChannel(); span > bestSpan {
				bestIdx, bestCh, bestSpan = i, ch, span
			}
		}
		if bestIdx < 0 || bestSpan == 0 {
			break
		}
		cols := buckets[bestIdx].colors
		sort.Slice(cols, func(i, j int) bool { return cols[i][bestCh] < cols[j][bestCh] })
		mid := len(cols) / 2
		buckets[bestIdx].colors = cols[:mid]
		buckets = append(buckets, rgbBucket{colors: cols[mid:]})
	}
	pal := make(color.Palette, 0, len(buckets))
	for _, bk := range buckets {
		var sr, sg, sb uint64
		for _, c := range bk.colors {
			sr, sg, sb = sr+uint64(c[0]), sg+uint64(c[1]), sb+uint64(c[2])
		}
		n := uint64(max(len(bk.colors), 1))
		pal = append(pal, color.RGBA{R: uint8(sr / n), G: uint8(sg / n), B: uint8(sb / n), A: 255})
	}
	dst := image.NewPaletted(image.Rect(0, 0, b.Dx(), b.Dy()), pal)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func scalePNG(src image.Image, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	return dst
}

func encodeBestPNG(img image.Image) []byte {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func renderSheets(snapDir, outDir, ver string) {
	names := []string{"pi5", "pizero", "nas", "laptop", "desktop", "vps", "macbook", "windows", "long", "sparse"}
	for _, theme := range []string{render.ThemeMidnight, render.ThemePaper} {
		const cols, rows, thumbW, thumbH, pad = 2, 5, 600, 315, 20
		sheetW, sheetH := cols*thumbW+(cols+1)*pad, rows*thumbH+(rows+1)*pad
		sheet := image.NewRGBA(image.Rect(0, 0, sheetW, sheetH))
		bg := color.RGBA{R: 18, G: 22, B: 30, A: 255}
		if theme == render.ThemePaper {
			bg = color.RGBA{R: 226, G: 232, B: 240, A: 255}
		}
		draw.Draw(sheet, sheet.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)

		for idx, name := range names {
			e := entry{fmt.Sprintf("%s-%s.png", name, theme), name + ".json", theme, "og", 1}
			img, raw := renderEntry(snapDir, e, ver)
			writeFileOrFatal(filepath.Join(outDir, e.file), raw)
			ox, oy := pad+(idx%cols)*(thumbW+pad), pad+(idx/cols)*(thumbH+pad)
			xdraw.BiLinear.Scale(sheet, image.Rect(ox, oy, ox+thumbW, oy+thumbH), img, img.Bounds(), xdraw.Src, nil)
		}
		raw, err := render.EncodePNG(sheet)
		if err != nil {
			fatalf("encode sheet %s: %v", theme, err)
		}
		sheetPath := filepath.Join(outDir, fmt.Sprintf("contact-sheet-%s.png", theme))
		writeFileOrFatal(sheetPath, raw)
		fmt.Printf("wrote %s (%dx%d)\n", sheetPath, sheetW, sheetH)
	}
	for _, e := range []entry{
		{"extra-desktop-ember-og.png", "desktop.json", render.ThemeEmber, "og", 1},
		{"extra-nas-glacier-og.png", "nas.json", render.ThemeGlacier, "og", 1},
		{"extra-macbook-midnight-square.png", "macbook.json", render.ThemeMidnight, "square", 1},
		{"extra-vps-paper-wide.png", "vps.json", render.ThemePaper, "wide", 1},
	} {
		_, raw := renderEntry(snapDir, e, ver)
		writeFileOrFatal(filepath.Join(outDir, e.file), raw)
	}
}

func mustLoad(p string) *snapshot.Snapshot {
	raw, err := os.ReadFile(p)
	if err != nil {
		fatalf("read %s: %v", p, err)
	}
	s, err := snapshot.Parse(raw, false)
	if err != nil {
		fatalf("parse %s: %v", p, err)
	}
	return s
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, strings.TrimSpace(format)+"\n", args...)
	os.Exit(1)
}
