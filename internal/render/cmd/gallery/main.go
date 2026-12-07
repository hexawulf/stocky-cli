// Command gallery generates deterministic showcase PNGs from synthetic
// fixtures in testdata/snapshots/ into docs/screenshots/ (or -out DIR).
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/hexawulf/stocky-cli/internal/render"
	"github.com/hexawulf/stocky-cli/internal/snapshot"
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
	sheetMode := flag.Bool("sheets", false, "render all 10 fixtures in midnight and paper plus contact sheets")
	snapDir := flag.String("snapshots", "testdata/snapshots", "synthetic snapshots directory")
	flag.Parse()

	if err := os.MkdirAll(*outDir, 0o750); err != nil {
		fatalf("mkdir %s: %v", *outDir, err)
	}
	if *sheetMode {
		renderSheets(*snapDir, *outDir)
		return
	}
	for _, e := range showcaseEntries {
		snap := mustLoad(filepath.Join(*snapDir, e.snap))
		w, h, err := render.ParseSize(e.size)
		if err != nil {
			fatalf("size %s: %v", e.size, err)
		}
		img, _, err := render.Card(snap, render.Options{
			Width: w, Height: h, Scale: e.scale, Theme: e.theme, Accent: "auto", Version: "0.1.0",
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
	}
}

func renderSheets(snapDir, outDir string) {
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
				Width: 1200, Height: 630, Scale: 1, Theme: theme, Accent: "auto", Version: "0.1.0",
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
			Width: w, Height: h, Scale: e.scale, Theme: e.theme, Accent: "auto", Version: "0.1.0",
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
