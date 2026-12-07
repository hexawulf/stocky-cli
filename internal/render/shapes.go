package render

import (
	"crypto/sha256"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"math"
	"runtime"
	"sync"

	"golang.org/x/image/vector"
)

// fillBackground paints the theme base background with a subtle accent wash
// and a deterministic generative contour pattern seeded from non-private fields.
// Uses precomputed 1D trig tables and deterministic parallel row strips for speed.
func fillBackground(dst *image.RGBA, th Theme, accent color.RGBA, seedStr string) {
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	tintAmt := 0.035
	if !th.Dark {
		tintAmt = 0.025
	}
	base := mixColor(th.Bg, accent, tintAmt)
	alt := mixColor(th.Bg, accent, tintAmt*2.2)

	sum := sha256.Sum256([]byte("stocky-contour:" + seedStr))
	p1 := float64(binary.BigEndian.Uint32(sum[0:4])) / float64(math.MaxUint32)
	p2 := float64(binary.BigEndian.Uint32(sum[4:8])) / float64(math.MaxUint32)
	p3 := float64(binary.BigEndian.Uint32(sum[8:12])) / float64(math.MaxUint32)

	freqX := (2.4 + p1*1.8) * math.Pi
	freqY := (2.1 + p2*1.6) * math.Pi
	phase := p3 * math.Pi * 2
	invW := 1.0 / float64(w)
	invH := 1.0 / float64(h)

	cCol := base
	d := th.ContourDelta
	if th.Dark {
		cCol = color.RGBA{
			R: clampU8(int(base.R) + d),
			G: clampU8(int(base.G) + d),
			B: clampU8(int(base.B) + d + 2),
			A: 0xff,
		}
	} else {
		cCol = color.RGBA{
			R: clampU8(int(base.R) - d),
			G: clampU8(int(base.G) - d),
			B: clampU8(int(base.B) - d),
			A: 0xff,
		}
	}

	// Precompute 1D trig tables: O(W+H) trig calls instead of O(W*H).
	sinX := make([]float64, w)
	sinDX := make([]float64, w)
	cosDX := make([]float64, w)
	for x := 0; x < w; x++ {
		nx := float64(x) * invW
		sinX[x] = math.Sin(nx*freqX + phase)
		ax := nx*3.2*math.Pi + phase*0.7
		sinDX[x], cosDX[x] = math.Sincos(ax)
	}
	cosY := make([]float64, h)
	sinDY := make([]float64, h)
	cosDY := make([]float64, h)
	for y := 0; y < h; y++ {
		ny := float64(y) * invH
		cosY[y] = math.Cos(ny * freqY)
		ay := ny * 3.2 * math.Pi
		sinDY[y], cosDY[y] = math.Sincos(ay)
	}

	bR, bG, bB := float64(base.R), float64(base.G), float64(base.B)
	dR, dG, dB := float64(alt.R)-bR, float64(alt.G)-bG, float64(alt.B)-bB
	cR, cG, cB := float64(cCol.R), float64(cCol.G), float64(cCol.B)

	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}
	if workers < 1 || h < 64 {
		workers = 1
	}
	var wg sync.WaitGroup
	rowsPer := (h + workers - 1) / workers
	for wi := 0; wi < workers; wi++ {
		y0 := wi * rowsPer
		y1 := min(h, y0+rowsPer)
		if y0 >= y1 {
			continue
		}
		wg.Add(1)
		go func(startY, endY int) {
			defer wg.Done()
			for y := startY; y < endY; y++ {
				ny := float64(y) * invH
				cy := cosY[y]
				sdy, cdy := sinDY[y], cosDY[y]
				rowOff := y * dst.Stride
				pix := dst.Pix
				for x := 0; x < w; x++ {
					g := 0.5 * (float64(x)*invW + ny)
					r := bR + dR*g
					gr := bG + dG*g
					bl := bB + dB*g

					v := sinX[x]*cy + 0.45*(sinDX[x]*cdy+cosDX[x]*sdy)
					fv := v*4.0 + 8.0
					frac := fv - float64(int(fv))
					bands := math.Abs(frac - 0.5)
					if bands < 0.032 {
						blend := 1.0 - bands*(1.0/0.032)
						r += (cR - r) * blend
						gr += (cG - gr) * blend
						bl += (cB - bl) * blend
					}

					i := rowOff + x*4
					pix[i] = uint8(r)
					pix[i+1] = uint8(gr)
					pix[i+2] = uint8(bl)
					pix[i+3] = 0xff
				}
			}
		}(y0, y1)
	}
	wg.Wait()
}

func fillRoundedRect(dst *image.RGBA, x, y, w, h, r float64, col color.RGBA) {
	if w <= 0 || h <= 0 || col.A == 0 {
		return
	}
	bx := int(math.Floor(x))
	by := int(math.Floor(y))
	bw := int(math.Ceil(x+w)) - bx
	bh := int(math.Ceil(y+h)) - by
	if bw <= 0 || bh <= 0 {
		return
	}
	ras := vector.NewRasterizer(bw, bh)
	addRoundedRectPath(ras, float32(x-float64(bx)), float32(y-float64(by)), float32(w), float32(h), float32(r))
	ras.DrawOp = draw.Over
	ras.Draw(dst, image.Rect(bx, by, bx+bw, by+bh), image.NewUniform(col), image.Point{})
}

func fillGradientRoundedRect(dst *image.RGBA, x, y, w, h, r float64, c0, c1 color.RGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	bx := int(math.Floor(x))
	by := int(math.Floor(y))
	bw := int(math.Ceil(x+w)) - bx
	bh := int(math.Ceil(y+h)) - by
	if bw <= 0 || bh <= 0 {
		return
	}
	ras := vector.NewRasterizer(bw, bh)
	addRoundedRectPath(ras, float32(x-float64(bx)), float32(y-float64(by)), float32(w), float32(h), float32(r))
	mask := image.NewAlpha(image.Rect(0, 0, bw, bh))
	ras.DrawOp = draw.Src
	ras.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})

	db := dst.Bounds()
	x0, y0 := max(bx, db.Min.X), max(by, db.Min.Y)
	x1, y1 := min(bx+bw, db.Max.X), min(by+bh, db.Max.Y)
	if x0 >= x1 || y0 >= y1 {
		return
	}

	invW := 0.55 / float64(max(bw, 1))
	invH := 0.45 / float64(max(bh, 1))
	r0, g0, b0 := float64(c0.R), float64(c0.G), float64(c0.B)
	dr, dg, dbCol := float64(c1.R)-r0, float64(c1.G)-g0, float64(c1.B)-b0
	for dy := y0; dy < y1; dy++ {
		py := dy - by
		ty := float64(py) * invH
		mRow := mask.Pix[py*mask.Stride : py*mask.Stride+bw]
		dRow := dst.Pix[(dy-db.Min.Y)*dst.Stride:]
		for dx := x0; dx < x1; dx++ {
			px := dx - bx
			a := mRow[px]
			if a == 0 {
				continue
			}
			t := float64(px)*invW + ty
			sr := uint8(r0 + dr*t)
			sg := uint8(g0 + dg*t)
			sb := uint8(b0 + dbCol*t)
			di := (dx - db.Min.X) * 4
			if a == 0xff {
				dRow[di] = sr
				dRow[di+1] = sg
				dRow[di+2] = sb
				dRow[di+3] = 0xff
				continue
			}
			ma := uint32(a) * 0x101
			invA := 0xffff - ma
			dRow[di] = uint8(((uint32(sr)*0x101*ma + uint32(dRow[di])*0x101*invA) / 0xffff) >> 8)
			dRow[di+1] = uint8(((uint32(sg)*0x101*ma + uint32(dRow[di+1])*0x101*invA) / 0xffff) >> 8)
			dRow[di+2] = uint8(((uint32(sb)*0x101*ma + uint32(dRow[di+2])*0x101*invA) / 0xffff) >> 8)
			dRow[di+3] = uint8(((0xffff*ma + uint32(dRow[di+3])*0x101*invA) / 0xffff) >> 8)
		}
	}
}

func strokeRoundedRect(dst *image.RGBA, x, y, w, h, r, sw float64, col color.RGBA) {
	if w <= 0 || h <= 0 || sw <= 0 {
		return
	}
	bx := int(math.Floor(x - sw))
	by := int(math.Floor(y - sw))
	bw := int(math.Ceil(x+w+sw)) - bx
	bh := int(math.Ceil(y+h+sw)) - by
	if bw <= 0 || bh <= 0 {
		return
	}
	ras := vector.NewRasterizer(bw, bh)
	ox := float32(x - float64(bx))
	oy := float32(y - float64(by))
	addRoundedRectPath(ras, ox, oy, float32(w), float32(h), float32(r))
	// Cut inner path in reverse winding (CCW) to produce a crisp border ring.
	ir := float32(math.Max(0, r-sw))
	addRoundedRectPathCCW(ras, ox+float32(sw), oy+float32(sw), float32(w-2*sw), float32(h-2*sw), ir)
	ras.DrawOp = draw.Over
	ras.Draw(dst, image.Rect(bx, by, bx+bw, by+bh), image.NewUniform(col), image.Point{})
}

func addRoundedRectPath(ras *vector.Rasterizer, x, y, w, h, r float32) {
	if r > w/2 {
		r = w / 2
	}
	if r > h/2 {
		r = h / 2
	}
	const k = float32(0.55228475)
	c := r * k
	ras.MoveTo(x+r, y)
	ras.LineTo(x+w-r, y)
	ras.CubeTo(x+w-r+c, y, x+w, y+r-c, x+w, y+r)
	ras.LineTo(x+w, y+h-r)
	ras.CubeTo(x+w, y+h-r+c, x+w-r+c, y+h, x+w-r, y+h)
	ras.LineTo(x+r, y+h)
	ras.CubeTo(x+r-c, y+h, x, y+h-r+c, x, y+h-r)
	ras.LineTo(x, y+r)
	ras.CubeTo(x, y+r-c, x+r-c, y, x+r, y)
	ras.ClosePath()
}

func addRoundedRectPathCCW(ras *vector.Rasterizer, x, y, w, h, r float32) {
	if w <= 0 || h <= 0 {
		return
	}
	if r > w/2 {
		r = w / 2
	}
	if r > h/2 {
		r = h / 2
	}
	const k = float32(0.55228475)
	c := r * k
	ras.MoveTo(x+r, y)
	ras.CubeTo(x+r-c, y, x, y+r-c, x, y+r)
	ras.LineTo(x, y+h-r)
	ras.CubeTo(x, y+h-r+c, x+r-c, y+h, x+r, y+h)
	ras.LineTo(x+w-r, y+h)
	ras.CubeTo(x+w-r+c, y+h, x+w, y+h-r+c, x+w, y+h-r)
	ras.LineTo(x+w, y+r)
	ras.CubeTo(x+w, y+r-c, x+w-r+c, y, x+w-r, y)
	ras.LineTo(x+r, y)
	ras.ClosePath()
}

func fillLine(dst *image.RGBA, x1, y1, x2, y2, sw float64, col color.RGBA) {
	dx, dy := x2-x1, y2-y1
	length := math.Hypot(dx, dy)
	if length < 0.01 {
		return
	}
	nx := -dy / length * (sw / 2)
	ny := dx / length * (sw / 2)
	minX := int(math.Floor(min(x1, x2) - sw))
	minY := int(math.Floor(min(y1, y2) - sw))
	maxX := int(math.Ceil(max(x1, x2) + sw))
	maxY := int(math.Ceil(max(y1, y2) + sw))
	ras := vector.NewRasterizer(max(1, maxX-minX), max(1, maxY-minY))
	ox, oy := float64(minX), float64(minY)
	ras.MoveTo(float32(x1+nx-ox), float32(y1+ny-oy))
	ras.LineTo(float32(x2+nx-ox), float32(y2+ny-oy))
	ras.LineTo(float32(x2-nx-ox), float32(y2-ny-oy))
	ras.LineTo(float32(x1-nx-ox), float32(y1-ny-oy))
	ras.ClosePath()
	ras.DrawOp = draw.Over
	ras.Draw(dst, image.Rect(minX, minY, maxX, maxY), image.NewUniform(col), image.Point{})
}

// drawIcon draws a crisp 14x14-normalized geometric vector icon scaled to size.
func drawIcon(dst *image.RGBA, kind string, x, y, size float64, col color.RGBA) {
	s := size / 14.0
	sw := math.Max(1.2, 1.4*s)
	switch kind {
	case "cpu":
		strokeRoundedRect(dst, x+3*s, y+3*s, 8*s, 8*s, 1.5*s, sw, col)
		fillRoundedRect(dst, x+5.5*s, y+5.5*s, 3*s, 3*s, 0.5*s, col)
		for _, off := range []float64{5, 9} {
			fillLine(dst, x+off*s, y+0.8*s, x+off*s, y+3*s, sw, col)
			fillLine(dst, x+off*s, y+11*s, x+off*s, y+13.2*s, sw, col)
			fillLine(dst, x+0.8*s, y+off*s, x+3*s, y+off*s, sw, col)
			fillLine(dst, x+11*s, y+off*s, x+13.2*s, y+off*s, sw, col)
		}
	case "gpu":
		strokeRoundedRect(dst, x+1*s, y+3*s, 12*s, 7.5*s, 1.5*s, sw, col)
		strokeRoundedRect(dst, x+3*s, y+4.8*s, 3.8*s, 3.8*s, 1.9*s, sw*0.9, col)
		strokeRoundedRect(dst, x+8*s, y+4.8*s, 3.2*s, 3.8*s, 1.6*s, sw*0.9, col)
		fillLine(dst, x+3*s, y+12*s, x+11*s, y+12*s, sw, col)
	case "display":
		strokeRoundedRect(dst, x+1*s, y+2*s, 12*s, 8*s, 1.5*s, sw, col)
		fillLine(dst, x+7*s, y+10*s, x+7*s, y+12.5*s, sw, col)
		fillLine(dst, x+4*s, y+12.5*s, x+10*s, y+12.5*s, sw, col)
	case "desktop":
		strokeRoundedRect(dst, x+1.5*s, y+2*s, 11*s, 10*s, 1.5*s, sw, col)
		fillLine(dst, x+1.5*s, y+5*s, x+12.5*s, y+5*s, sw, col)
		fillLine(dst, x+5.5*s, y+5*s, x+5.5*s, y+12*s, sw, col)
	case "shell", "terminal":
		strokeRoundedRect(dst, x+1*s, y+2*s, 12*s, 10*s, 1.5*s, sw, col)
		fillLine(dst, x+3.5*s, y+5.2*s, x+6*s, y+7*s, sw, col)
		fillLine(dst, x+6*s, y+7*s, x+3.5*s, y+8.8*s, sw, col)
		fillLine(dst, x+7.2*s, y+8.8*s, x+10.5*s, y+8.8*s, sw, col)
	case "packages":
		strokeRoundedRect(dst, x+2*s, y+2*s, 10*s, 10*s, 1.5*s, sw, col)
		fillLine(dst, x+2*s, y+6.2*s, x+12*s, y+6.2*s, sw, col)
		fillLine(dst, x+7*s, y+2*s, x+7*s, y+6.2*s, sw, col)
	case "init", "board":
		strokeRoundedRect(dst, x+2*s, y+2*s, 10*s, 10*s, 2*s, sw, col)
		fillRoundedRect(dst, x+4.5*s, y+4.5*s, 5*s, 5*s, 2.5*s, col)
	case "load":
		fillLine(dst, x+1.5*s, y+10*s, x+4.5*s, y+6.5*s, sw, col)
		fillLine(dst, x+4.5*s, y+6.5*s, x+7.5*s, y+8.5*s, sw, col)
		fillLine(dst, x+7.5*s, y+8.5*s, x+12.5*s, y+3*s, sw, col)
	case "os", "kernel":
		strokeRoundedRect(dst, x+2*s, y+2*s, 10*s, 10*s, 5*s, sw, col)
		fillRoundedRect(dst, x+5.5*s, y+5.5*s, 3*s, 3*s, 1.5*s, col)
	case "temp":
		strokeRoundedRect(dst, x+5.2*s, y+1.5*s, 3.6*s, 7.5*s, 1.8*s, sw, col)
		fillRoundedRect(dst, x+4.2*s, y+8*s, 5.6*s, 5.2*s, 2.6*s, col)
	case "battery":
		strokeRoundedRect(dst, x+1.2*s, y+3.5*s, 10.2*s, 7*s, 1.2*s, sw, col)
		fillRoundedRect(dst, x+11.5*s, y+5.5*s, 1.8*s, 3*s, 0.5*s, col)
		fillRoundedRect(dst, x+3*s, y+5.2*s, 5*s, 3.6*s, 0.5*s, col)
	case "uptime":
		strokeRoundedRect(dst, x+1.8*s, y+1.8*s, 10.4*s, 10.4*s, 5.2*s, sw, col)
		fillLine(dst, x+7*s, y+4.2*s, x+7*s, y+7.2*s, sw, col)
		fillLine(dst, x+7*s, y+7.2*s, x+9.5*s, y+8.5*s, sw, col)
	default:
		strokeRoundedRect(dst, x+2*s, y+2*s, 10*s, 10*s, 2*s, sw, col)
	}
}

func clampU8(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
