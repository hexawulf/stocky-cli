// Command panelart converts a source RGBA PNG into a cropped, downscaled 8-bit
// grayscale mask PNG for embedding in internal/render/assets/.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
)

const (
	defaultTargetWidth    = 1044
	defaultAlphaThreshold = 10
)

func main() {
	inPath := flag.String("in", "", "input RGBA PNG path")
	outPath := flag.String("out", "", "output 8-bit grayscale mask PNG path")
	width := flag.Int("width", defaultTargetWidth, "target mask width in pixels")
	alphaThresh := flag.Int("alpha-threshold", defaultAlphaThreshold, "minimum alpha (0..255) for content bounding box")
	flag.Parse()

	if *inPath == "" || *outPath == "" {
		fmt.Fprintln(os.Stderr, "usage: panelart -in INPUT.png -out OUTPUT.png [-width 1044] [-alpha-threshold 10]")
		os.Exit(2)
	}
	if *width <= 0 || *alphaThresh < 0 || *alphaThresh > 255 {
		fmt.Fprintln(os.Stderr, "invalid -width or -alpha-threshold")
		os.Exit(2)
	}
	if err := run(*inPath, *outPath, *width, uint8(*alphaThresh)); err != nil {
		fmt.Fprintf(os.Stderr, "panelart: %v\n", err)
		os.Exit(1)
	}
}

func run(inPath, outPath string, targetW int, alphaThresh uint8) error {
	raw, err := os.ReadFile(inPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", inPath, err)
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("decode %s: %w", inPath, err)
	}
	mask, err := convertMask(src, targetW, alphaThresh)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, mask); err != nil {
		return fmt.Errorf("encode png: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o750); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(outPath), err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(outPath), ".panelart-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("write temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp: %w", err)
	}
	if err := os.Rename(tmpName, outPath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename %s: %w", outPath, err)
	}
	fmt.Printf("wrote %s (%dx%d, %d bytes)\n", outPath, mask.Bounds().Dx(), mask.Bounds().Dy(), buf.Len())
	return nil
}

// convertMask crops src to the bounding box of pixels with alpha > alphaThresh,
// converts each pixel to round(A * luma / 255), and scales to targetW using
// integer-only arithmetic.
func convertMask(src image.Image, targetW int, alphaThresh uint8) (*image.Gray, error) {
	b := src.Bounds()
	minX, minY := b.Max.X, b.Max.Y
	maxX, maxY := b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
			if c.A > alphaThresh {
				minX = min(minX, x)
				minY = min(minY, y)
				maxX = max(maxX, x+1)
				maxY = max(maxY, y+1)
			}
		}
	}
	if minX >= maxX || minY >= maxY {
		return nil, errors.New("no pixels above alpha threshold")
	}
	cw, ch := maxX-minX, maxY-minY
	cropped := image.NewGray(image.Rect(0, 0, cw, ch))
	for y := range ch {
		for x := range cw {
			c := color.NRGBAModel.Convert(src.At(minX+x, minY+y)).(color.NRGBA)
			luma := (299*uint32(c.R) + 587*uint32(c.G) + 114*uint32(c.B) + 500) / 1000
			cropped.Pix[y*cropped.Stride+x] = uint8((uint32(c.A)*luma + 127) / 255)
		}
	}
	if targetW >= cw {
		return cropped, nil
	}
	dstH := max(1, (ch*targetW+cw/2)/cw)
	return downscaleBox(cropped, targetW, dstH), nil
}

func downscaleBox(src *image.Gray, dstW, dstH int) *image.Gray {
	srcW := src.Bounds().Dx()
	srcH := src.Bounds().Dy()
	dst := image.NewGray(image.Rect(0, 0, dstW, dstH))
	denom := uint64(srcW) * uint64(srcH)
	half := denom / 2
	for dy := range dstH {
		sy0 := (dy * srcH) / dstH
		sy1 := ((dy+1)*srcH - 1) / dstH
		dRow := dst.Pix[dy*dst.Stride:]
		for dx := range dstW {
			sx0 := (dx * srcW) / dstW
			sx1 := ((dx+1)*srcW - 1) / dstW
			var sum uint64
			for sy := sy0; sy <= sy1; sy++ {
				wy := uint64(min((sy+1)*dstH, (dy+1)*srcH) - max(sy*dstH, dy*srcH))
				sRow := src.Pix[sy*src.Stride:]
				for sx := sx0; sx <= sx1; sx++ {
					wx := uint64(min((sx+1)*dstW, (dx+1)*srcW) - max(sx*dstW, dx*srcW))
					sum += uint64(sRow[sx]) * wx * wy
				}
			}
			dRow[dx] = uint8((sum + half) / denom)
		}
	}
	return dst
}
