package render

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
)

const (
	panelArtTintMix       = 0.70
	panelArtOpacity       = 0.22
	panelArtPillGapPx     = 8.0
	panelArtMinHeightFrac = 0.15
	panelUnderlayFrac     = 0.16
	panelUnderlayMaxAlpha = 0.60
	panelUnderlayShade    = 0.65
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
	hRow := make([]uint32, dstW)
	rowSum := make([]uint64, dstW)
	cachedSy := -1
	for dy := range dstH {
		clear(rowSum)
		sy0 := (dy * srcH) / dstH
		sy1 := ((dy+1)*srcH - 1) / dstH
		for sy := sy0; sy <= sy1; sy++ {
			if sy != cachedSy {
				clear(hRow)
				sRow := src.Pix[sy*src.Stride : sy*src.Stride+srcW]
				for sx, b := range sRow {
					if b == 0 {
						continue
					}
					v := uint32(b)
					dx0 := (sx * dstW) / srcW
					dx1 := ((sx+1)*dstW - 1) / srcW
					for dx := dx0; dx <= dx1; dx++ {
						wx := uint32(min((sx+1)*dstW, (dx+1)*srcW) - max(sx*dstW, dx*srcW))
						hRow[dx] += v * wx
					}
				}
				cachedSy = sy
			}
			wy := uint64(min((sy+1)*dstH, (dy+1)*srcH) - max(sy*dstH, dy*srcH))
			for dx, h := range hRow {
				if h != 0 {
					rowSum[dx] += uint64(h) * wy
				}
			}
		}
		dRow := dst.Pix[dy*dst.Stride : dy*dst.Stride+dstW]
		for dx, s := range rowSum {
			if s != 0 {
				dRow[dx] = uint8((s + half) / denom)
			}
		}
	}
	return dst
}

func mixColorInt(a, b color.RGBA, frac float64) color.RGBA {
	t := max(0, min(1000, int(math.Round(frac*1000))))
	inv := 1000 - t
	return color.RGBA{
		R: uint8((int(a.R)*inv + int(b.R)*t + 500) / 1000),
		G: uint8((int(a.G)*inv + int(b.G)*t + 500) / 1000),
		B: uint8((int(a.B)*inv + int(b.B)*t + 500) / 1000),
		A: 0xff,
	}
}

func panelUnderlayColor(accent, onAccent color.RGBA) color.RGBA {
	target := hexRGBA("#0B1120")
	if onAccent.R < 50 {
		target = hexRGBA("#FFFFFF")
	}
	return mixColorInt(accent, target, panelUnderlayShade)
}

// emblemPillBottomOffset is the distance from the OS word baseline to the
// bottom of the version pill, in layout units before zoom and scale.
func emblemPillBottomOffset() float64 {
	return emblemPillBaselineGap - emblemPillAscent + emblemPillHeight
}

func panelArtRect(er Rect, zoom float64, scale int, hasSub bool, maskW, maskH int) (image.Rectangle, bool) {
	if maskW <= 0 || maskH <= 0 || er.W <= 0 || er.H <= 0 {
		return image.Rectangle{}, false
	}
	sc := float64(scale)
	py := er.Y * sc
	ph := er.H * sc
	wy := py + ph*emblemWordYFrac
	offset := 8.0 + panelArtPillGapPx
	if hasSub {
		offset = emblemPillBottomOffset() + panelArtPillGapPx
	}
	minTopPx := int(math.Ceil(wy + offset*zoom*sc))
	panelBottom := int(math.Ceil(py + ph))
	availH := panelBottom - minTopPx
	if availH <= 0 || float64(availH) < panelArtMinHeightFrac*ph {
		return image.Rectangle{}, false
	}
	panelW := int(math.Round(er.W * sc))
	dstW := panelW
	dstH := max(1, (dstW*maskH+maskW/2)/maskW)
	if dstH > availH {
		dstH = availH
		dstW = max(1, (dstH*maskW+maskH/2)/maskH)
	}
	dstX := int(math.Floor(er.X*sc)) + (panelW-dstW)/2
	dstY := panelBottom - dstH
	return image.Rect(dstX, dstY, dstX+dstW, dstY+dstH), true
}

func clipMaskRow(ns nineSlice, clip *image.Alpha, py int) []byte {
	my := py
	if ns.cutY > 0 && py >= ns.topH {
		my = ns.topH
		if py >= ns.topH+ns.cutY+1 {
			my = py - ns.cutY
		}
	}
	return clip.Pix[my*clip.Stride : (my+1)*clip.Stride]
}

func clipMaskCol(ns nineSlice, cRow []byte, px int) uint8 {
	mx := px
	if ns.cutX > 0 && px >= ns.leftW {
		mx = ns.leftW
		if px >= ns.leftW+ns.cutX+1 {
			mx = px - ns.cutX
		}
	}
	return cRow[mx]
}

func drawPanelArt(dst *image.RGBA, l *Layout, ns nineSlice, clip *image.Alpha, mask *image.Gray) {
	if clip == nil || mask == nil {
		return
	}
	rect, ok := panelArtRect(l.EmblemBox, l.Zoom, l.Scale, l.EmblemSub != "", mask.Bounds().Dx(), mask.Bounds().Dy())
	if !ok {
		return
	}
	scaled := ScaleGrayMask(mask, rect.Dx(), rect.Dy())
	if scaled == nil {
		return
	}
	tint := mixColorInt(l.Accent, l.OnAccent, panelArtTintMix)
	op16 := uint32(math.Round(panelArtOpacity * 0xffff))
	vis := rect.Intersect(dst.Bounds())
	db := dst.Bounds()
	for y := vis.Min.Y; y < vis.Max.Y; y++ {
		py := y - ns.by
		if py < 0 || py >= ns.bh {
			continue
		}
		cRow := clipMaskRow(ns, clip, py)
		mRow := scaled.Pix[(y-rect.Min.Y)*scaled.Stride:]
		dRow := dst.Pix[(y-db.Min.Y)*dst.Stride:]
		for x := vis.Min.X; x < vis.Max.X; x++ {
			m := mRow[x-rect.Min.X]
			if m == 0 {
				continue
			}
			px := x - ns.bx
			if px < 0 || px >= ns.bw {
				continue
			}
			cov := clipMaskCol(ns, cRow, px)
			if cov == 0 {
				continue
			}
			a16 := (uint32(m)*op16 + 127) / 255
			if cov < 255 {
				a16 = (a16*uint32(cov) + 127) / 255
			}
			if a16 > 0 {
				sr, sg, sb, sa := scaleRGBA16(tint, a16)
				di := (x - db.Min.X) * 4
				blendOver16(dRow[di:di+4], sr, sg, sb, sa, 0xffff-a16)
			}
		}
	}
}

func drawPanelFooterUnderlay(dst *image.RGBA, l *Layout, ns nineSlice, clip *image.Alpha) {
	if clip == nil || ns.bw <= 0 || ns.bh <= 0 {
		return
	}
	uh := max(1, int(math.Round(float64(ns.bh)*panelUnderlayFrac)))
	startY := ns.by + ns.bh - uh
	ucol := panelUnderlayColor(l.Accent, l.OnAccent)
	maxA16 := uint32(math.Round(panelUnderlayMaxAlpha * 0xffff))
	den := uint32(max(uh-1, 1))
	db := dst.Bounds()
	vis := image.Rect(ns.bx, startY, ns.bx+ns.bw, ns.by+ns.bh).Intersect(db)
	for y := vis.Min.Y; y < vis.Max.Y; y++ {
		rowA16 := (uint32(y-startY) * maxA16) / den
		if rowA16 == 0 {
			continue
		}
		cRow := clipMaskRow(ns, clip, y-ns.by)
		dRow := dst.Pix[(y-db.Min.Y)*dst.Stride:]
		sr, sg, sb, sa := scaleRGBA16(ucol, rowA16)
		invA := 0xffff - rowA16
		for x := vis.Min.X; x < vis.Max.X; x++ {
			cov := clipMaskCol(ns, cRow, x-ns.bx)
			if cov == 0 {
				continue
			}
			di := (x - db.Min.X) * 4
			if cov == 255 {
				blendOver16(dRow[di:di+4], sr, sg, sb, sa, invA)
				continue
			}
			a16 := (rowA16*uint32(cov) + 127) / 255
			if a16 > 0 {
				csr, csg, csb, csa := scaleRGBA16(ucol, a16)
				blendOver16(dRow[di:di+4], csr, csg, csb, csa, 0xffff-a16)
			}
		}
	}
}
