package render

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"sync"
)

//go:embed assets/panel-art.png
var panelArtPNG []byte

var (
	panelArtOnce sync.Once
	panelArtImg  *image.Gray
)

// defaultPanelArtMask lazily decodes the embedded 8-bit grayscale panel art mask.
// Dimensions and aspect ratio are always read from the decoded image.
func defaultPanelArtMask() *image.Gray {
	panelArtOnce.Do(func() {
		img, err := png.Decode(bytes.NewReader(panelArtPNG))
		if err != nil {
			return
		}
		if g, ok := img.(*image.Gray); ok && g.Bounds().Min == (image.Point{}) {
			panelArtImg = g
			return
		}
		b := img.Bounds()
		g := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
		for y := range b.Dy() {
			for x := range b.Dx() {
				g.SetGray(x, y, color.GrayModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.Gray))
			}
		}
		panelArtImg = g
	})
	return panelArtImg
}

// scaleGrayMask scales an 8-bit grayscale mask to dstW x dstH using integer
// arithmetic only so arm64 and amd64 produce byte-identical results.
// Uses exact 2D area-box averaging when downscaling and bilinear interpolation
// when upscaling.
func scaleGrayMask(src *image.Gray, dstW, dstH int) *image.Gray {
	if src == nil || dstW <= 0 || dstH <= 0 {
		return nil
	}
	sb := src.Bounds()
	srcW := sb.Dx()
	srcH := sb.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil
	}
	if srcW == dstW && srcH == dstH && sb.Min == (image.Point{}) {
		return src
	}
	if dstW <= srcW && dstH <= srcH {
		return downscaleGrayBox(src, dstW, dstH)
	}
	return scaleGrayBilinear(src, dstW, dstH)
}

func downscaleGrayBox(src *image.Gray, dstW, dstH int) *image.Gray {
	sb := src.Bounds()
	srcW := sb.Dx()
	srcH := sb.Dy()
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

func scaleGrayBilinear(src *image.Gray, dstW, dstH int) *image.Gray {
	sb := src.Bounds()
	srcW := sb.Dx()
	srcH := sb.Dy()
	dst := image.NewGray(image.Rect(0, 0, dstW, dstH))
	denX := max(dstW-1, 1)
	denY := max(dstH-1, 1)
	denom := uint64(denX) * uint64(denY)
	half := denom / 2
	for dy := range dstH {
		numY := dy * (srcH - 1)
		sy0 := numY / denY
		remY := numY % denY
		sy1 := sy0
		if remY > 0 && sy0+1 < srcH {
			sy1 = sy0 + 1
		}
		wy0 := uint64(denY - remY)
		wy1 := uint64(remY)
		row0 := src.Pix[sy0*src.Stride:]
		row1 := src.Pix[sy1*src.Stride:]
		dRow := dst.Pix[dy*dst.Stride:]
		for dx := range dstW {
			numX := dx * (srcW - 1)
			sx0 := numX / denX
			remX := numX % denX
			sx1 := sx0
			if remX > 0 && sx0+1 < srcW {
				sx1 = sx0 + 1
			}
			wx0 := uint64(denX - remX)
			wx1 := uint64(remX)
			sum := uint64(row0[sx0])*wx0*wy0 +
				uint64(row0[sx1])*wx1*wy0 +
				uint64(row1[sx0])*wx0*wy1 +
				uint64(row1[sx1])*wx1*wy1
			dRow[dx] = uint8((sum + half) / denom)
		}
	}
	return dst
}
