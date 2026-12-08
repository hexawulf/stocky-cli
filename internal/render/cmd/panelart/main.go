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

	"github.com/hexawulf/stocky-cli/internal/render"
)

func main() {
	inPath := flag.String("in", "", "input RGBA PNG path")
	outPath := flag.String("out", "", "output 8-bit grayscale mask PNG path")
	width := flag.Int("width", 1044, "target mask width in pixels")
	alphaThresh := flag.Int("alpha-threshold", 10, "minimum alpha (0..255) for content bounding box")
	flag.Parse()

	if *inPath == "" || *outPath == "" || *width <= 0 || *alphaThresh < 0 || *alphaThresh > 255 {
		fmt.Fprintln(os.Stderr, "usage: panelart -in INPUT.png -out OUTPUT.png [-width 1044] [-alpha-threshold 10]")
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
		return err
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	mask, err := convertMask(src, targetW, alphaThresh)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, mask); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(outPath, buf.Bytes(), 0o600); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%dx%d, %d bytes)\n", outPath, mask.Bounds().Dx(), mask.Bounds().Dy(), buf.Len())
	return nil
}

// convertMask crops src to the bbox of pixels with alpha > alphaThresh, maps
// each pixel to round(A * luma / 255), and downscales to targetW with integer math.
func convertMask(src image.Image, targetW int, alphaThresh uint8) (*image.Gray, error) {
	b := src.Bounds()
	minX := b.Max.X
	minY := b.Max.Y
	maxX := b.Min.X
	maxY := b.Min.Y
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
	cw := maxX - minX
	ch := maxY - minY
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
	return render.ScaleGrayMask(cropped, targetW, dstH), nil
}
