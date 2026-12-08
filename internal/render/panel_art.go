package render

import (
	"bytes"
	_ "embed"
	"image"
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
		if g, ok := img.(*image.Gray); ok {
			panelArtImg = g
		}
	})
	return panelArtImg
}

// ScaleGrayMask scales an 8-bit grayscale mask to dstW x dstH using exact
// integer area resampling only, so arm64 and amd64 produce identical bytes.
func ScaleGrayMask(src *image.Gray, dstW, dstH int) *image.Gray {
	if src == nil || dstW <= 0 || dstH <= 0 {
		return nil
	}
	srcW := src.Bounds().Dx()
	srcH := src.Bounds().Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil
	}
	if srcW == dstW && srcH == dstH && src.Bounds().Min == (image.Point{}) {
		return src
	}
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
