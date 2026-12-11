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
func fillBackground(dst *image.RGBA, th Theme, accent color.RGBA, seedStr string) { //nolint:gocognit // hot pixel loop: CHANGELOG 1.2.0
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

	// Precompute packed 1D trig and gradient tables: O(W+H) trig calls instead of O(W*H),
	// single sequential stream per row to minimize cache misses and bounds checks.
	type bgX struct {
		sinX, sinDX, cosDX, gx float64
	}
	xTab := make([]bgX, w)
	for x := 0; x < w; x++ {
		nx := float64(x) * invW
		ax := nx*3.2*math.Pi + phase*0.7
		sdx, cdx := math.Sincos(ax)
		xTab[x] = bgX{
			sinX:  math.Sin(nx*freqX + phase),
			sinDX: sdx,
			cosDX: cdx,
			gx:    0.5 * nx,
		}
	}
	type bgY struct {
		cy4, sdy18, cdy18, nyHalf float64
	}
	yTab := make([]bgY, h)
	for y := 0; y < h; y++ {
		ny := float64(y) * invH
		ay := ny * 3.2 * math.Pi
		sdy, cdy := math.Sincos(ay)
		yTab[y] = bgY{
			cy4:    math.Cos(ny*freqY) * 4.0,
			sdy18:  sdy * 1.8,
			cdy18:  cdy * 1.8,
			nyHalf: 0.5 * ny,
		}
	}

	bR, bG, bB := float64(base.R), float64(base.G), float64(base.B)
	dR, dG, dB := float64(alt.R)-bR, float64(alt.G)-bG, float64(alt.B)-bB
	cR, cG, cB := float64(cCol.R), float64(cCol.G), float64(cCol.B)
	const invBand = 1.0 / 0.032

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
				yt := yTab[y]
				cy4, sdy18, cdy18, nyHalf := yt.cy4, yt.sdy18, yt.cdy18, yt.nyHalf
				row := dst.Pix[y*dst.Stride : y*dst.Stride+w*4]
				_ = row[len(row)-1]
				di := 0
				for x := 0; x < len(xTab); x++ {
					xt := xTab[x]
					g := xt.gx + nyHalf
					r := bR + dR*g
					gr := bG + dG*g
					bl := bB + dB*g
					fv := xt.sinX*cy4 + xt.sinDX*cdy18 + xt.cosDX*sdy18 + 8.0
					frac := fv - float64(int(fv))
					bands := frac - 0.5
					if bands < 0 {
						bands = -bands
					}
					if bands < 0.032 {
						blend := 1.0 - bands*invBand
						r += (cR - r) * blend
						gr += (cG - gr) * blend
						bl += (cB - bl) * blend
					}
					row[di] = uint8(r)
					row[di+1] = uint8(gr)
					row[di+2] = uint8(bl)
					row[di+3] = 0xff
					di += 4
				}
			}
		}(y0, y1)
	}
	wg.Wait()
}

func cov1D(p int, lo, hi float64) float64 {
	if hi <= lo {
		return 0
	}
	a := math.Max(float64(p), lo)
	b := math.Min(float64(p+1), hi)
	if b <= a {
		return 0
	}
	return b - a
}

func edgeMask16(p int, lo, hi, sw float64, stroke bool) uint32 {
	c := cov1D(p, lo, hi)
	if stroke && lo+sw < hi-sw {
		c -= cov1D(p, lo+sw, hi-sw)
	}
	if c <= 0 {
		return 0
	}
	if c >= 1 {
		return 0xffff
	}
	return uint32(float32(c) * 0xffff.ffp0)
}

func blendOver16(d []byte, sr, sg, sb, sa, invA uint32) {
	d[0] = uint8(((uint32(d[0])*0x101*invA + sr) / 0xffff) >> 8)
	d[1] = uint8(((uint32(d[1])*0x101*invA + sg) / 0xffff) >> 8)
	d[2] = uint8(((uint32(d[2])*0x101*invA + sb) / 0xffff) >> 8)
	d[3] = uint8(((uint32(d[3])*0x101*invA + sa) / 0xffff) >> 8)
}

// scaleRGBA16 widens col to 16 bits per channel and scales it by the
// 16-bit coverage ma, giving the premultiplied source terms for blendOver16.
func scaleRGBA16(col color.RGBA, ma uint32) (r, g, b, a uint32) {
	r = uint32(col.R) * 0x101 * ma
	g = uint32(col.G) * 0x101 * ma
	b = uint32(col.B) * 0x101 * ma
	a = uint32(col.A) * 0x101 * ma
	return r, g, b, a
}

func fillOpaqueSpan(row []byte, n int, col color.RGBA) {
	end := n * 4
	row[0], row[1], row[2], row[3] = col.R, col.G, col.B, 0xff
	for k := 4; k < end; k *= 2 {
		copy(row[k:end], row[:k])
	}
}

func fillRowSpan(dst *image.RGBA, x0, x1, dy int, col color.RGBA, ma uint32, opaqueTpl *[]byte) {
	if ma == 0 || x0 >= x1 {
		return
	}
	n := x1 - x0
	dOff := dst.PixOffset(x0, dy)
	span := dst.Pix[dOff : dOff+n*4]
	if ma == 0xffff && col.A == 0xff {
		if *opaqueTpl == nil {
			fillOpaqueSpan(span, n, col)
			*opaqueTpl = span
		} else {
			copy(span, *opaqueTpl)
		}
		return
	}
	sr, sg, sb, sa := scaleRGBA16(col, ma)
	invA := 0xffff - sa/0xffff
	for i := 0; i < n*4; i += 4 {
		blendOver16(span[i:i+4], sr, sg, sb, sa, invA)
	}
}

func copyRectPixels(dst *image.RGBA, dp image.Point, src *image.RGBA, sr image.Rectangle) {
	rowBytes := sr.Dx() * 4
	for row := 0; row < sr.Dy(); row++ {
		dOff := dst.PixOffset(dp.X, dp.Y+row)
		sOff := src.PixOffset(sr.Min.X, sr.Min.Y+row)
		copy(dst.Pix[dOff:dOff+rowBytes], src.Pix[sOff:sOff+rowBytes])
	}
}

func rasterizeRoundedUniform(dst *image.RGBA, bounds image.Rectangle, ox, oy, w, h, r, rawR, sw float64, col color.RGBA, stroke bool) {
	ras := vector.NewRasterizer(bounds.Dx(), bounds.Dy())
	addRoundedRectPath(ras, float32(ox), float32(oy), float32(w), float32(h), float32(r), false)
	if stroke {
		addRoundedRectPath(ras, float32(ox+sw), float32(oy+sw), float32(w-2*sw), float32(h-2*sw), float32(math.Max(0, rawR-sw)), true)
	}
	ras.DrawOp = draw.Over
	ras.Draw(dst, bounds, image.NewUniform(col), image.Point{})
}

// nineSlice describes how a rounded rectangle is split for drawing: the
// pixel box it covers, the size of the top-left corner patch, and how many
// straight interior columns and rows are cut out of the rasterized part.
type nineSlice struct {
	bx, by     int     // pixel box origin
	bw, bh     int     // pixel box size
	leftW      int     // width of the left corner patch
	topH       int     // height of the top corner patch
	cutX, cutY int     // interior columns and rows filled without rasterizing
	rc         float64 // corner radius clamped to the rectangle
}

func computeNineSlice(x, y, w, h, r, sw float64, stroke bool) nineSlice {
	var ns nineSlice
	ns.rc = math.Min(r, math.Min(w/2, h/2))
	margin, pad := 0.0, ns.rc+1
	if stroke {
		margin, pad = sw, math.Max(ns.rc, sw)+1
	}
	ns.bx = int(math.Floor(x - margin))
	ns.by = int(math.Floor(y - margin))
	ns.bw = int(math.Ceil(x+w+margin)) - ns.bx
	ns.bh = int(math.Ceil(y+h+margin)) - ns.by
	if ns.bw <= 0 || ns.bh <= 0 {
		return ns
	}
	lx, rx := int(math.Ceil(x+pad)), int(math.Floor(x+w-pad))
	ty, by2 := int(math.Ceil(y+pad)), int(math.Floor(y+h-pad))
	ns.leftW, ns.topH = ns.bw, ns.bh
	if rx-lx > 1 {
		ns.cutX = rx - lx - 1
		ns.leftW = lx - ns.bx
	}
	if by2-ty > 1 {
		ns.cutY = by2 - ty - 1
		ns.topH = ty - ns.by
	}
	return ns
}

func drawUniformRoundedRect(dst *image.RGBA, x, y, w, h, r, sw float64, col color.RGBA, stroke bool) { //nolint:gocognit,gocyclo // hot pixel loop: CHANGELOG 1.2.0
	ns := computeNineSlice(x, y, w, h, r, sw, stroke)
	bx, by, bw, bh := ns.bx, ns.by, ns.bw, ns.bh
	leftW, topH, cutX, cutY, rc := ns.leftW, ns.topH, ns.cutX, ns.cutY, ns.rc
	if bw <= 0 || bh <= 0 {
		return
	}
	if cutX == 0 || cutY == 0 || cutX*cutY < 4096 {
		rasterizeRoundedUniform(dst, image.Rect(bx, by, bx+bw, by+bh), x-float64(bx), y-float64(by), w, h, rc, r, sw, col, stroke)
		return
	}

	db := dst.Bounds()
	if max(bx, db.Min.X) >= min(bx+bw, db.Max.X) || max(by, db.Min.Y) >= min(by+bh, db.Max.Y) {
		return
	}

	mw, mh := bw-cutX, bh-cutY
	midXEnd, midYEnd := leftW+cutX+1, topH+cutY+1
	type patch struct{ dx, dy, sx, sy, pw, ph int }
	var patches [4]patch
	np := 0
	for _, c := range [4][6]int{
		{bx, by, 0, 0, leftW, topH},
		{bx + midXEnd, by, leftW + 1, 0, bw - midXEnd, topH},
		{bx, by + midYEnd, 0, topH + 1, leftW, bh - midYEnd},
		{bx + midXEnd, by + midYEnd, leftW + 1, topH + 1, bw - midXEnd, bh - midYEnd},
	} {
		cx0, cy0 := max(c[0], db.Min.X), max(c[1], db.Min.Y)
		cx1, cy1 := min(c[0]+c[4], db.Max.X), min(c[1]+c[5], db.Max.Y)
		if cx0 < cx1 && cy0 < cy1 {
			patches[np] = patch{cx0, cy0, c[2] + cx0 - c[0], c[3] + cy0 - c[1], cx1 - cx0, cy1 - cy0}
			np++
		}
	}
	if np > 0 {
		scratch := image.NewRGBA(image.Rect(0, 0, mw, mh))
		for _, p := range patches[:np] {
			copyRectPixels(scratch, image.Pt(p.sx, p.sy), dst, image.Rect(p.dx, p.dy, p.dx+p.pw, p.dy+p.ph))
		}
		rasterizeRoundedUniform(scratch, scratch.Bounds(), x-float64(bx), y-float64(by), w-float64(cutX), h-float64(cutY), rc, r, sw, col, stroke)
		for _, p := range patches[:np] {
			copyRectPixels(dst, image.Pt(p.dx, p.dy), scratch, image.Rect(p.sx, p.sy, p.sx+p.pw, p.sy+p.ph))
		}
	}

	hx0, hx1 := max(bx+leftW, db.Min.X), min(bx+midXEnd, db.Max.X)
	if hx0 < hx1 {
		for _, band := range [2][2]int{{by, by + topH}, {by + midYEnd, by + bh}} {
			var tpl []byte
			for dy := max(band[0], db.Min.Y); dy < min(band[1], db.Max.Y); dy++ {
				fillRowSpan(dst, hx0, hx1, dy, col, edgeMask16(dy, y, y+h, sw, stroke), &tpl)
			}
		}
	}

	vy0, vy1 := max(by+topH, db.Min.Y), min(by+midYEnd, db.Max.Y)
	if vy0 >= vy1 {
		return
	}
	for _, band := range [2][2]int{{bx, bx + leftW}, {bx + midXEnd, bx + bw}} {
		for dx := max(band[0], db.Min.X); dx < min(band[1], db.Max.X); dx++ {
			ma := edgeMask16(dx, x, x+w, sw, stroke)
			if ma == 0 {
				continue
			}
			opaque := ma == 0xffff && col.A == 0xff
			sr, sg, sb, sa := scaleRGBA16(col, ma)
			invA := 0xffff - sa/0xffff
			for dy := vy0; dy < vy1; dy++ {
				i := dst.PixOffset(dx, dy)
				if opaque {
					dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = col.R, col.G, col.B, 0xff
				} else {
					blendOver16(dst.Pix[i:i+4], sr, sg, sb, sa, invA)
				}
			}
		}
	}
	if !stroke && hx0 < hx1 {
		var tpl []byte
		for dy := vy0; dy < vy1; dy++ {
			fillRowSpan(dst, hx0, hx1, dy, col, 0xffff, &tpl)
		}
	}
}

func fillRoundedRect(dst *image.RGBA, x, y, w, h, r float64, col color.RGBA) {
	if w > 0 && h > 0 && col.A != 0 {
		drawUniformRoundedRect(dst, x, y, w, h, r, 0, col, false)
	}
}

func fillGradientRoundedRect(dst *image.RGBA, x, y, w, h, r float64, c0, c1 color.RGBA) (nineSlice, *image.Alpha) { //nolint:gocognit,gocyclo // hot pixel loop: CHANGELOG 1.2.0
	if w <= 0 || h <= 0 {
		return nineSlice{}, nil
	}
	ns := computeNineSlice(x, y, w, h, r, 0, false)
	bx, by, bw, bh := ns.bx, ns.by, ns.bw, ns.bh
	leftW, topH, cutX, cutY, rc := ns.leftW, ns.topH, ns.cutX, ns.cutY, ns.rc
	if bw <= 0 || bh <= 0 {
		return nineSlice{}, nil
	}
	db := dst.Bounds()
	x0, y0, x1, y1 := max(bx, db.Min.X), max(by, db.Min.Y), min(bx+bw, db.Max.X), min(by+bh, db.Max.Y)
	if x0 >= x1 || y0 >= y1 {
		return nineSlice{}, nil
	}

	mw, mh := bw-cutX, bh-cutY
	ras := vector.NewRasterizer(mw, mh)
	addRoundedRectPath(ras, float32(x-float64(bx)), float32(y-float64(by)), float32(w-float64(cutX)), float32(h-float64(cutY)), float32(rc), false)
	mask := image.NewAlpha(image.Rect(0, 0, mw, mh))
	ras.DrawOp = draw.Src
	ras.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})

	invW, invH := 0.55/float64(max(bw, 1)), 0.45/float64(max(bh, 1))
	r0, g0, b0 := float64(c0.R), float64(c0.G), float64(c0.B)
	dr := float64(c1.R) - r0
	dg := float64(c1.G) - g0
	dbCol := float64(c1.B) - b0
	px0, px1, py0, py1 := x0-bx, x1-bx, y0-by, y1-by
	midXEnd, midYEnd := leftW+cutX+1, topH+cutY+1
	dxBase := bx - db.Min.X

	blendGradPixel := func(dRow []byte, px int, ty float64, a uint8) {
		if a == 0 {
			return
		}
		t := float64(px)*invW + ty
		sr := uint8(r0 + dr*t)
		sg := uint8(g0 + dg*t)
		sb := uint8(b0 + dbCol*t)
		di := (dxBase + px) * 4
		if a == 0xff {
			dRow[di], dRow[di+1], dRow[di+2], dRow[di+3] = sr, sg, sb, 0xff
			return
		}
		ma := uint32(a) * 0x101
		blendOver16(dRow[di:di+4], uint32(sr)*0x101*ma, uint32(sg)*0x101*ma, uint32(sb)*0x101*ma, 0xffff*ma, 0xffff-ma)
	}

	for py := py0; py < py1; py++ {
		my := py
		if cutY > 0 && py >= topH {
			my = topH
			if py >= midYEnd {
				my = py - cutY
			}
		}
		ty := float64(py) * invH
		mRow := mask.Pix[my*mask.Stride : (my+1)*mask.Stride]
		dRow := dst.Pix[(by+py-db.Min.Y)*dst.Stride:]

		for px, l1 := px0, min(px1, leftW); px < l1; px++ {
			blendGradPixel(dRow, px, ty, mRow[px])
		}
		if cutX == 0 {
			continue
		}
		if m0, m1 := max(px0, leftW), min(px1, midXEnd); m0 < m1 {
			if a := mRow[leftW]; a == 0xff {
				_ = dRow[(dxBase+m1-1)*4+3]
				for px := m0; px < m1; px++ {
					t := float64(px)*invW + ty
					di := (dxBase + px) * 4
					dRow[di], dRow[di+1], dRow[di+2], dRow[di+3] = uint8(r0+dr*t), uint8(g0+dg*t), uint8(b0+dbCol*t), 0xff
				}
			} else if a != 0 {
				for px := m0; px < m1; px++ {
					blendGradPixel(dRow, px, ty, a)
				}
			}
		}
		for px := max(px0, midXEnd); px < px1; px++ {
			blendGradPixel(dRow, px, ty, mRow[px-cutX])
		}
	}
	return ns, mask
}

func strokeRoundedRect(dst *image.RGBA, x, y, w, h, r, sw float64, col color.RGBA) {
	if w > 0 && h > 0 && sw > 0 && col.A != 0 {
		drawUniformRoundedRect(dst, x, y, w, h, r, sw, col, true)
	}
}

func addRoundedRectPath(ras *vector.Rasterizer, x, y, w, h, r float32, ccw bool) {
	if w <= 0 || h <= 0 {
		return
	}
	r = min(r, min(w/2, h/2))
	c := r * 0.55228475
	ras.MoveTo(x+r, y)
	if !ccw {
		ras.LineTo(x+w-r, y)
		ras.CubeTo(x+w-r+c, y, x+w, y+r-c, x+w, y+r)
		ras.LineTo(x+w, y+h-r)
		ras.CubeTo(x+w, y+h-r+c, x+w-r+c, y+h, x+w-r, y+h)
		ras.LineTo(x+r, y+h)
		ras.CubeTo(x+r-c, y+h, x, y+h-r+c, x, y+h-r)
		ras.LineTo(x, y+r)
		ras.CubeTo(x, y+r-c, x+r-c, y, x+r, y)
	} else {
		ras.CubeTo(x+r-c, y, x, y+r-c, x, y+r)
		ras.LineTo(x, y+h-r)
		ras.CubeTo(x, y+h-r+c, x+r-c, y+h, x+r, y+h)
		ras.LineTo(x+w-r, y+h)
		ras.CubeTo(x+w-r+c, y+h, x+w, y+h-r+c, x+w, y+h-r)
		ras.LineTo(x+w, y+r)
		ras.CubeTo(x+w, y+r-c, x+w-r+c, y, x+w-r, y)
		ras.LineTo(x+r, y)
	}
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
	case iconInit, "board":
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
