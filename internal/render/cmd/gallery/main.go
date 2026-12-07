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
	defaultGalleryVersion = "1.1.0"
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
	{"hero-pi5-midnight.png", "pi5.json", "midnight", "og", 2},
	{"laptop-paper.png", "laptop.json", "paper", "og", 2},
	{"desktop-ember.png", "desktop.json", "ember", "og", 2},
	{"nas-glacier.png", "nas.json", "glacier", "og", 2},
	{"macbook-midnight-square.png", "macbook.json", "midnight", "square", 1},
	{"vps-paper-wide.png", "vps.json", "paper", "wide", 1},
	{"windows-midnight.png", "windows.json", "midnight", "og", 1},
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
		snap := mustLoad(filepath.Join(*snapDir, e.snap))
		w, h, err := render.ParseSize(e.size)
		if err != nil {
			fatalf("size %s: %v", e.size, err)
		}
		img, _, err := render.Card(snap, render.Options{
			Width: w, Height: h, Scale: e.scale, Theme: e.theme, Accent: "auto", Version: *ver,
		})
		if err != nil {
			fatalf("render %s: %v", e.file, err)
		}
		raw, err := render.EncodePNG(img)
		if err != nil {
			fatalf("encode %s: %v", e.file, err)
		}
		dst := filepath.Join(*outDir, e.file)
		if err := os.WriteFile(dst, raw, 0o600); err != nil {
			fatalf("write %s: %v", dst, err)
		}
		fmt.Printf("wrote %s (%dx%d, %d bytes)\n", dst, img.Bounds().Dx(), img.Bounds().Dy(), len(raw))

		if *siteDir != "" {
			writeSiteAssets(*siteDir, e, img, raw)
		}
	}
}

func writeSiteAssets(siteDir string, e entry, fullImg *image.RGBA, fullRaw []byte) {
	dst := filepath.Join(siteDir, e.file)
	if err := os.WriteFile(dst, fullRaw, 0o600); err != nil {
		fatalf("write %s: %v", dst, err)
	}
	fmt.Printf("wrote %s (%dx%d, %d bytes)\n", dst, fullImg.Bounds().Dx(), fullImg.Bounds().Dy(), len(fullRaw))

	if e.file == "hero-pi5-midnight.png" {
		scaled := scalePNG(fullImg, 1200, 630)
		raw := encodeBestPNG(quantize256(scaled))
		if len(raw) > hero1200MaxBytes {
			fatalf("hero-pi5-midnight-1200.png exceeds %d byte budget: %d bytes", hero1200MaxBytes, len(raw))
		}
		heroDst := filepath.Join(siteDir, "hero-pi5-midnight-1200.png")
		if err := os.WriteFile(heroDst, raw, 0o600); err != nil {
			fatalf("write %s: %v", heroDst, err)
		}
		fmt.Printf("wrote %s (%dx%d, %d bytes)\n", heroDst, scaled.Bounds().Dx(), scaled.Bounds().Dy(), len(raw))
		return
	}

	sb := fullImg.Bounds()
	thH := int(math.Round(float64(sb.Dy()) * float64(siteThumbWidth) / float64(sb.Dx())))
	thumb := scalePNG(fullImg, siteThumbWidth, thH)
	thumbRaw := encodeBestPNG(quantize256(thumb))
	thumbDst := filepath.Join(siteDir, "thumb-"+e.file)
	if err := os.WriteFile(thumbDst, thumbRaw, 0o600); err != nil {
		fatalf("write %s: %v", thumbDst, err)
	}
	fmt.Printf("wrote %s (%dx%d, %d bytes)\n", thumbDst, siteThumbWidth, thH, len(thumbRaw))
}

type rgbBucket struct {
	colors [][3]uint8
}

func (b *rgbBucket) rangeChannel() (int, uint8) {
	var minC = [3]uint8{255, 255, 255}
	var maxC = [3]uint8{0, 0, 0}
	for _, c := range b.colors {
		for k := 0; k < 3; k++ {
			if c[k] < minC[k] {
				minC[k] = c[k]
			}
			if c[k] > maxC[k] {
				maxC[k] = c[k]
			}
		}
	}
	bestCh, bestSpan := 0, uint8(0)
	for k := 0; k < 3; k++ {
		if span := maxC[k] - minC[k]; span > bestSpan {
			bestSpan = span
			bestCh = k
		}
	}
	return bestCh, bestSpan
}

// quantize256 deterministically reduces an opaque RGBA image to a 256-colour
// median-cut paletted PNG so site thumbnails and hero-1200 stay compact.
func quantize256(src *image.RGBA) *image.Paletted {
	b := src.Bounds()
	// Sample every 2nd pixel deterministically to build the median-cut palette.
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
			ch, span := buckets[i].rangeChannel()
			if span > bestSpan {
				bestSpan = span
				bestCh = ch
				bestIdx = i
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
			sr += uint64(c[0])
			sg += uint64(c[1])
			sb += uint64(c[2])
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
	for _, theme := range []string{"midnight", "paper"} {
		cols, rows := 2, 5
		thumbW, thumbH, pad := 600, 315, 20
		sheetW := cols*thumbW + (cols+1)*pad
		sheetH := rows*thumbH + (rows+1)*pad
		sheet := image.NewRGBA(image.Rect(0, 0, sheetW, sheetH))
		bg := color.RGBA{R: 18, G: 22, B: 30, A: 255}
		if theme == "paper" {
			bg = color.RGBA{R: 226, G: 232, B: 240, A: 255}
		}
		draw.Draw(sheet, sheet.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)

		for idx, name := range names {
			snap := mustLoad(filepath.Join(snapDir, name+".json"))
			img, _, err := render.Card(snap, render.Options{
				Width: 1200, Height: 630, Scale: 1, Theme: theme, Accent: "auto", Version: ver,
			})
			if err != nil {
				fatalf("render %s/%s: %v", name, theme, err)
			}
			raw, err := render.EncodePNG(img)
			if err != nil {
				fatalf("encode %s/%s: %v", name, theme, err)
			}
			cardPath := filepath.Join(outDir, fmt.Sprintf("%s-%s.png", name, theme))
			if err := os.WriteFile(cardPath, raw, 0o600); err != nil {
				fatalf("write %s: %v", cardPath, err)
			}
			c := idx % cols
			r := idx / cols
			ox := pad + c*(thumbW+pad)
			oy := pad + r*(thumbH+pad)
			xdraw.BiLinear.Scale(sheet, image.Rect(ox, oy, ox+thumbW, oy+thumbH), img, img.Bounds(), xdraw.Src, nil)
		}
		raw, err := render.EncodePNG(sheet)
		if err != nil {
			fatalf("encode sheet %s: %v", theme, err)
		}
		sheetPath := filepath.Join(outDir, fmt.Sprintf("contact-sheet-%s.png", theme))
		if err := os.WriteFile(sheetPath, raw, 0o600); err != nil {
			fatalf("write %s: %v", sheetPath, err)
		}
		fmt.Printf("wrote %s (%dx%d)\n", sheetPath, sheetW, sheetH)
	}
	// Also render extra theme/size cards (ember, glacier, square, wide) for visual inspection.
	extras := []entry{
		{"extra-desktop-ember-og.png", "desktop.json", "ember", "og", 1},
		{"extra-nas-glacier-og.png", "nas.json", "glacier", "og", 1},
		{"extra-macbook-midnight-square.png", "macbook.json", "midnight", "square", 1},
		{"extra-vps-paper-wide.png", "vps.json", "paper", "wide", 1},
	}
	for _, e := range extras {
		snap := mustLoad(filepath.Join(snapDir, e.snap))
		w, h, _ := render.ParseSize(e.size)
		img, _, err := render.Card(snap, render.Options{
			Width: w, Height: h, Scale: e.scale, Theme: e.theme, Accent: "auto", Version: ver,
		})
		if err != nil {
			fatalf("render %s: %v", e.file, err)
		}
		raw, _ := render.EncodePNG(img)
		_ = os.WriteFile(filepath.Join(outDir, e.file), raw, 0o600)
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
