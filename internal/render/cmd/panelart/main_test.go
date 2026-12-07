package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestConvertMaskCropLumaAndSize(t *testing.T) {
	// Build a 100x80 RGBA image with transparent margins, faint noise (alpha=5),
	// and a 40x20 content rectangle at (30,40)-(70,60):
	// top half = white opaque (255,255,255,255 -> mask 255),
	// bottom half = dark opaque (50,50,50,255 -> mask 50).
	src := image.NewNRGBA(image.Rect(0, 0, 100, 80))
	src.SetNRGBA(2, 2, color.NRGBA{R: 255, G: 255, B: 255, A: 5})
	for y := 40; y < 60; y++ {
		for x := 30; x < 70; x++ {
			if y < 50 {
				src.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			} else {
				src.SetNRGBA(x, y, color.NRGBA{R: 50, G: 50, B: 50, A: 255})
			}
		}
	}

	// No downscale when targetW >= cropped width (40): verifies exact crop and A*luma/255.
	full, err := convertMask(src, 40, 10)
	if err != nil {
		t.Fatalf("convertMask full: %v", err)
	}
	if full.Bounds().Dx() != 40 || full.Bounds().Dy() != 20 {
		t.Fatalf("cropped size = %dx%d, want 40x20", full.Bounds().Dx(), full.Bounds().Dy())
	}
	if got := full.GrayAt(0, 0).Y; got != 255 {
		t.Errorf("white pixel mask = %d, want 255", got)
	}
	if got := full.GrayAt(0, 15).Y; got != 50 {
		t.Errorf("dark fill pixel mask = %d, want 50", got)
	}

	// Half-alpha white pixel -> round(128 * 255 / 255) = 128.
	halfSrc := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			halfSrc.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 128})
		}
	}
	halfMask, err := convertMask(halfSrc, 4, 10)
	if err != nil {
		t.Fatalf("convertMask half alpha: %v", err)
	}
	if got := halfMask.GrayAt(0, 0).Y; got != 128 {
		t.Errorf("half-alpha white = %d, want 128", got)
	}

	// Downscale 40x20 to width 20 -> 20x10.
	scaled, err := convertMask(src, 20, 10)
	if err != nil {
		t.Fatalf("convertMask scaled: %v", err)
	}
	if scaled.Bounds().Dx() != 20 || scaled.Bounds().Dy() != 10 {
		t.Fatalf("scaled size = %dx%d, want 20x10", scaled.Bounds().Dx(), scaled.Bounds().Dy())
	}
	if got := scaled.GrayAt(0, 0).Y; got != 255 {
		t.Errorf("scaled top = %d, want 255", got)
	}
	if got := scaled.GrayAt(0, 9).Y; got != 50 {
		t.Errorf("scaled bottom = %d, want 50", got)
	}
}

func TestConvertMaskRejectsEmpty(t *testing.T) {
	empty := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	if _, err := convertMask(empty, 16, 10); err == nil {
		t.Fatal("expected error for fully transparent input")
	}
}

func TestRunDeterministic(t *testing.T) {
	dir := t.TempDir()
	inPath := filepath.Join(dir, "in.png")
	out1 := filepath.Join(dir, "out1.png")
	out2 := filepath.Join(dir, "out2.png")

	src := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for y := 10; y < 40; y++ {
		for x := 8; x < 56; x++ {
			src.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x * 4) % 256),
				G: uint8((y * 5) % 256),
				B: 200,
				A: 220,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(inPath, out1, 24, 10); err != nil {
		t.Fatalf("run 1: %v", err)
	}
	if err := run(inPath, out2, 24, 10); err != nil {
		t.Fatalf("run 2: %v", err)
	}
	b1, err := os.ReadFile(out1)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := os.ReadFile(out2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatal("panelart output is not deterministic across two runs")
	}
}
