package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // support JPEG --logo inputs
	"image/png"
	"math"
	"os"

	xdraw "golang.org/x/image/draw"

	"github.com/hexawulf/stocky-cli/internal/render/logos"
	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

const (
	// MaxLogoBytes caps --logo file size at 4 MiB.
	MaxLogoBytes = 4 << 20
	// MaxLogoDim caps --logo width/height before full decode (image bomb guard).
	MaxLogoDim = 4096
)

// Card computes layout and renders a complete RGBA card image.
func Card(snap *snapshot.Snapshot, opts Options) (*image.RGBA, *Layout, error) {
	lay, err := ComputeLayout(snap, opts)
	if err != nil {
		return nil, nil, err
	}
	img, err := Draw(lay)
	if err != nil {
		return nil, nil, err
	}
	return img, lay, nil
}

// Draw paints a precomputed Layout onto an *image.RGBA at Width*Scale x Height*Scale.
func Draw(l *Layout) (*image.RGBA, error) {
	if err := initFonts(); err != nil {
		return nil, fmt.Errorf("init embedded fonts: %w", err)
	}
	sc := float64(l.Scale)
	pw := l.Width * l.Scale
	ph := l.Height * l.Scale
	dst := image.NewRGBA(image.Rect(0, 0, pw, ph))

	th := l.Theme
	z := func(v float64) float64 { return v * sc }
	zz := func(v float64) float64 { return v * l.Zoom * sc }

	// 1. Background with subtle accent tint and deterministic generative contours.
	fillBackground(dst, th, l.Accent, l.Seed)

	// 2. Emblem tile (left column or top-left in square).
	drawEmblem(dst, l, z, zz)

	// 3. Status chips.
	for _, ch := range l.Chips {
		r := ch.Rect
		fillRoundedRect(dst, z(r.X), z(r.Y), z(r.W), z(r.H), zz(10), th.Surface)
		strokeRoundedRect(dst, z(r.X), z(r.Y), z(r.W), z(r.H), zz(10), math.Max(1, sc), th.Border)
		iconSz := zz(14)
		drawIcon(dst, ch.Icon, z(r.X)+zz(13), z(r.Y)+(z(r.H)-iconSz)/2, iconSz, l.AccentText)
		drawText(dst, FontMonoMedium, z(ch.FontSize), z(r.X)+zz(35), z(r.Y)+z(r.H)*0.63, th.TextPrimary, ch.Text)
	}

	// 4. Header block (eyebrow, title, subtitle, accent-tipped divider).
	hr := l.HeaderBox
	drawText(dst, FontSansBold, z(l.EyebrowSz), z(hr.X), z(hr.Y)+zz(14), l.AccentText, l.EyebrowText)
	drawText(dst, FontSansBold, z(l.TitleSz), z(hr.X), z(hr.Y)+zz(48), th.TextPrimary, l.TitleText)
	drawText(dst, FontMonoRegular, z(l.SubtitleSz), z(hr.X), z(hr.Y)+zz(72), th.TextSecondary, l.SubtitleText)
	divY := z(hr.Bottom()) + zz(3)
	fillLine(dst, z(hr.X), divY, z(hr.Right()), divY, math.Max(1, sc), th.Border)
	fillLine(dst, z(hr.X), divY, z(hr.X)+zz(72), divY, math.Max(2, 2.2*sc), l.Accent)

	// 5. Spec Grid container + cells.
	sp := l.SpecPanelBox
	fillRoundedRect(dst, z(sp.X), z(sp.Y), z(sp.W), z(sp.H), zz(14), th.Surface)
	strokeRoundedRect(dst, z(sp.X), z(sp.Y), z(sp.W), z(sp.H), zz(14), math.Max(1, sc), th.Border)

	for _, item := range l.Specs {
		r := item.Rect
		iconSz := zz(13)
		drawIcon(dst, item.Icon, z(r.X), z(r.Y)+zz(4), iconSz, l.AccentText)
		drawText(dst, FontSansBold, z(item.LabelSize), z(r.X)+zz(20), z(r.Y)+zz(14), th.TextMuted, item.Label)
		drawText(dst, FontMonoMedium, z(item.ValueSize), z(r.X)+zz(20), z(r.Y)+zz(34), th.TextPrimary, item.Value)
	}

	// 6. Meters row (Memory, Swap, Disk).
	for _, m := range l.Meters {
		r := m.Rect
		fillRoundedRect(dst, z(r.X), z(r.Y), z(r.W), z(r.H), zz(12), th.Surface)
		strokeRoundedRect(dst, z(r.X), z(r.Y), z(r.W), z(r.H), zz(12), math.Max(1, sc), th.Border)

		pad := zz(14)
		drawText(dst, FontSansBold, z(m.LabelSize), z(r.X)+pad, z(r.Y)+zz(22), th.TextMuted, m.Label)
		rw := measureWidth(FontMonoMedium, z(m.LabelSize), m.RightText)
		drawText(dst, FontMonoMedium, z(m.LabelSize), z(r.Right())-pad-rw, z(r.Y)+zz(22), th.TextPrimary, m.RightText)

		barX := z(r.X) + pad
		barY := z(r.Y) + zz(34)
		barW := z(r.W) - 2*pad
		barH := zz(9)
		fillRoundedRect(dst, barX, barY, barW, barH, barH/2, th.SurfaceAlt)
		if m.Percent > 0 {
			fillW := barW * math.Max(0.03, math.Min(1.0, m.Percent/100.0))
			fillRoundedRect(dst, barX, barY, fillW, barH, barH/2, m.FillColor)
		} else if m.Percent < 0 {
			// Capacity-only accent stripe (never a fake 0% usage bar).
			fillRoundedRect(dst, barX, barY, barW, barH, barH/2, mixColor(th.SurfaceAlt, m.FillColor, 0.35))
		}
		drawText(dst, FontMonoRegular, z(m.SubSize), barX, z(r.Y)+zz(62), th.TextSecondary, m.SubText)
	}

	// 7. Footer.
	fr := l.FooterBox
	fillLine(dst, z(fr.X), z(fr.Y), z(fr.Right()), z(fr.Y), math.Max(1, sc), th.Border)
	baseY := z(fr.Y) + z(fr.H)*0.72
	// Subtle Stocky family dot mark left of footer version.
	dotR := zz(4)
	fillRoundedRect(dst, z(fr.X), baseY-dotR*2.1, dotR*2, dotR*2, dotR, l.Accent)
	drawText(dst, FontMonoRegular, z(l.FooterSz), z(fr.X)+dotR*3.4, baseY, th.TextMuted, l.FooterLeft)

	if l.FooterCenter != "" {
		cw := measureWidth(FontSansRegular, z(l.FooterSz), l.FooterCenter)
		drawText(dst, FontSansRegular, z(l.FooterSz), z(fr.X)+(z(fr.W)-cw)/2, baseY, th.TextSecondary, l.FooterCenter)
	}
	if l.FooterRight != "" {
		rw := measureWidth(FontMonoRegular, z(l.FooterSz), l.FooterRight)
		drawText(dst, FontMonoRegular, z(l.FooterSz), z(fr.Right())-rw, baseY, th.TextMuted, l.FooterRight)
	}

	return dst, nil
}

func drawEmblem(dst *image.RGBA, l *Layout, z, zz func(float64) float64) {
	er := l.EmblemBox
	c0 := mixColor(l.Accent, color.RGBA{R: 255, G: 255, B: 255, A: 255}, 0.08)
	c1 := mixColor(l.Accent, color.RGBA{R: 8, G: 12, B: 22, A: 255}, 0.32)
	fillGradientRoundedRect(dst, z(er.X), z(er.Y), z(er.W), z(er.H), zz(16), c0, c1)
	strokeRoundedRect(dst, z(er.X), z(er.Y), z(er.W), z(er.H), zz(16), math.Max(1, float64(l.Scale)), mixColor(c0, l.OnAccent, 0.2))

	// Subtle geometric framing border inside tile (premultiplied alpha!).
	ringCol := premulAlpha(l.OnAccent, 42)
	strokeRoundedRect(dst, z(er.X)+zz(12), z(er.Y)+zz(12), z(er.W)-zz(24), z(er.H)-zz(24), zz(10), math.Max(1, float64(l.Scale)), ringCol)

	switch {
	case l.Logo != nil:
		drawLogoScaled(dst, l.Logo, z(er.X)+zz(24), z(er.Y)+zz(24), z(er.W)-zz(48), z(er.H)-zz(68))
	case l.BuiltInLogo != nil:
		drawBuiltInEmblem(dst, l, z, zz)
	default:
		// Centered typographic OS wordmark + version pill.
		ww := measureWidth(FontSansBold, z(l.EmblemWordSz), l.EmblemWord)
		wx := z(er.X) + (z(er.W)-ww)/2
		wy := z(er.Y) + z(er.H)*0.47
		drawText(dst, FontSansBold, z(l.EmblemWordSz), wx, wy, l.OnAccent, l.EmblemWord)

		if l.EmblemSub != "" {
			drawEmblemPill(dst, l, z, zz, wy+zz(32))
		}
	}

	// Subtle horizontal rule + architecture caption anchored at bottom of emblem tile.
	if l.EmblemArch != "" {
		ruleY := z(er.Bottom()) - zz(42)
		fillLine(dst, z(er.X)+zz(28), ruleY, z(er.Right())-zz(28), ruleY, math.Max(1, float64(l.Scale)), premulAlpha(l.OnAccent, 36))
		aw := measureWidth(FontMonoMedium, z(l.EmblemArchSz), l.EmblemArch)
		ax := z(er.X) + (z(er.W)-aw)/2
		ay := z(er.Bottom()) - zz(20)
		drawText(dst, FontMonoMedium, z(l.EmblemArchSz), ax, ay, premulAlpha(l.OnAccent, 220), l.EmblemArch)
	}
}

func drawBuiltInEmblem(dst *image.RGBA, l *Layout, z, zz func(float64) float64) {
	er := l.EmblemBox
	padX := zz(24)
	innerW := z(er.W) - 2*padX
	ruleY := z(er.Bottom()) - zz(16)
	if l.EmblemArch != "" {
		ruleY = z(er.Bottom()) - zz(42)
	}

	markTop := z(er.Y) + zz(22)
	markBottom := ruleY - zz(14)
	pillBaseY := 0.0
	if l.EmblemSub != "" {
		pillH := zz(24)
		pillTop := ruleY - zz(12) - pillH
		pillBaseY = pillTop + zz(16)
		markBottom = pillTop - zz(12)
	}

	availH := math.Max(zz(48), markBottom-markTop)
	markH := math.Min(availH, z(er.H)*0.60)
	markY := markTop + (availH-markH)/2

	switch l.BuiltInLogoBadge {
	case "light", "dark":
		side := math.Min(innerW*0.84, markH)
		bx := z(er.X) + (z(er.W)-side)/2
		by := markTop + (availH-side)/2
		badgeBg := color.RGBA{R: 248, G: 250, B: 252, A: 255}
		badgeBorder := color.RGBA{R: 203, G: 213, B: 225, A: 255}
		if l.BuiltInLogoBadge == "dark" {
			badgeBg = color.RGBA{R: 15, G: 23, B: 42, A: 255}
			badgeBorder = color.RGBA{R: 51, G: 65, B: 85, A: 255}
		}
		rad := side * 0.16
		fillRoundedRect(dst, bx, by, side, side, rad, badgeBg)
		strokeRoundedRect(dst, bx, by, side, side, rad, math.Max(1, float64(l.Scale)), badgeBorder)
		clearPad := side * 0.15
		inner := side - 2*clearPad
		drawLogoKernel(dst, xdraw.BiLinear, builtInLogoSource(l, inner, inner), bx+clearPad, by+clearPad, inner, inner)
	default:
		drawLogoKernel(dst, xdraw.BiLinear, builtInLogoSource(l, innerW, markH), z(er.X)+padX, markY, innerW, markH)
	}

	if l.EmblemSub != "" {
		drawEmblemPill(dst, l, z, zz, pillBaseY)
	}
}

func drawEmblemPill(dst *image.RGBA, l *Layout, z, zz func(float64) float64, sy float64) {
	er := l.EmblemBox
	sw := measureWidth(FontMonoRegular, z(l.EmblemSubSz), l.EmblemSub)
	sx := z(er.X) + (z(er.W)-sw)/2
	pillBg := premulAlpha(color.RGBA{R: 0, G: 0, B: 0, A: 255}, 56)
	if l.OnAccent.R < 50 {
		pillBg = premulAlpha(color.RGBA{R: 255, G: 255, B: 255, A: 255}, 72)
	}
	fillRoundedRect(dst, sx-zz(12), sy-zz(16), sw+zz(24), zz(24), zz(12), pillBg)
	drawText(dst, FontMonoRegular, z(l.EmblemSubSz), sx, sy, l.OnAccent, l.EmblemSub)
}

// builtInLogoSource picks the smallest cached mip level that still covers the
// fitted draw size, so CatmullRom never downsamples a built-in mark by more than 2x.
func builtInLogoSource(l *Layout, maxW, maxH float64) image.Image {
	if full, _, ok := logos.For(l.BuiltInLogoID); !ok || full != l.BuiltInLogo {
		return l.BuiltInLogo // not the embedded mark: draw what the layout holds
	}
	sb := l.BuiltInLogo.Bounds()
	r := math.Min(maxW/float64(sb.Dx()), maxH/float64(sb.Dy()))
	if lvl := logos.Level(l.BuiltInLogoID, int(math.Ceil(float64(sb.Dx())*r)), int(math.Ceil(float64(sb.Dy())*r))); lvl != nil {
		return lvl
	}
	return l.BuiltInLogo
}

func drawLogoScaled(dst *image.RGBA, logo image.Image, x, y, maxW, maxH float64) {
	drawLogoKernel(dst, xdraw.CatmullRom, logo, x, y, maxW, maxH)
}

// drawLogoKernel fits logo into the box, centred, resampling with kernel k.
func drawLogoKernel(dst *image.RGBA, k *xdraw.Kernel, logo image.Image, x, y, maxW, maxH float64) {
	sb := logo.Bounds()
	if sb.Dx() <= 0 || sb.Dy() <= 0 || maxW <= 0 || maxH <= 0 {
		return
	}
	ratio := math.Min(maxW/float64(sb.Dx()), maxH/float64(sb.Dy()))
	dw := int(math.Round(float64(sb.Dx()) * ratio))
	dh := int(math.Round(float64(sb.Dy()) * ratio))
	dx := int(math.Round(x + (maxW-float64(dw))/2))
	dy := int(math.Round(y + (maxH-float64(dh))/2))
	k.Scale(dst, image.Rect(dx, dy, dx+dw, dy+dh), logo, sb, xdraw.Over, nil)
}

// LoadLogo safely reads and decodes a PNG/JPEG --logo image with size and dimension caps.
func LoadLogo(path string) (image.Image, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat logo %q: %w", path, err)
	}
	if info.Size() > MaxLogoBytes {
		return nil, fmt.Errorf("logo %q exceeds %d byte limit", path, MaxLogoBytes)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read logo %q: %w", path, err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode logo header %q: %w", path, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxLogoDim || cfg.Height > MaxLogoDim {
		return nil, fmt.Errorf("logo %q dimensions %dx%d exceed %dx%d limit", path, cfg.Width, cfg.Height, MaxLogoDim, MaxLogoDim)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode logo %q: %w", path, err)
	}
	return img, nil
}

// EncodePNG encodes img deterministically as PNG bytes.
func EncodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
