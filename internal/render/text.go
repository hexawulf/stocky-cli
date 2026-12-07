package render

import (
	_ "embed"
	"image"
	"image/color"
	"math"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

var (
	//go:embed fonts/Inter-Regular.ttf
	interRegularTTF []byte
	//go:embed fonts/Inter-SemiBold.ttf
	interSemiBoldTTF []byte
	//go:embed fonts/JetBrainsMonoNL-Regular.ttf
	jbMonoRegularTTF []byte
	//go:embed fonts/JetBrainsMonoNL-Medium.ttf
	jbMonoMediumTTF []byte
)

// FontKind identifies one of the four embedded font weights.
type FontKind int

// Embedded font weights (Inter sans + JetBrains Mono NL).
const (
	FontSansRegular FontKind = iota
	FontSansBold
	FontMonoRegular
	FontMonoMedium
)

var (
	fontsOnce   sync.Once
	parsedFonts [4]*opentype.Font
	fontsErr    error

	faceMu    sync.RWMutex
	faceCache = map[faceKey]font.Face{}
)

type faceKey struct {
	kind       FontKind
	sizeTenths int
}

func initFonts() error {
	fontsOnce.Do(func() {
		raws := [4][]byte{interRegularTTF, interSemiBoldTTF, jbMonoRegularTTF, jbMonoMediumTTF}
		for i, r := range raws {
			f, err := opentype.Parse(r)
			if err != nil {
				fontsErr = err
				return
			}
			parsedFonts[i] = f
		}
	})
	return fontsErr
}

// getFace returns a cached font.Face for the given FontKind and pixel size.
func getFace(kind FontKind, sizePx float64) (font.Face, error) {
	if err := initFonts(); err != nil {
		return nil, err
	}
	key := faceKey{kind: kind, sizeTenths: int(math.Round(sizePx * 10))}
	faceMu.RLock()
	if f, ok := faceCache[key]; ok {
		faceMu.RUnlock()
		return f, nil
	}
	faceMu.RUnlock()

	f, err := opentype.NewFace(parsedFonts[kind], &opentype.FaceOptions{
		Size:    float64(key.sizeTenths) / 10.0,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil, err
	}

	faceMu.Lock()
	if existing, ok := faceCache[key]; ok {
		faceMu.Unlock()
		_ = f.Close()
		return existing, nil
	}
	faceCache[key] = f
	faceMu.Unlock()
	return f, nil
}

// measureWidth returns the pixel advance width of s at sizePx.
func measureWidth(kind FontKind, sizePx float64, s string) float64 {
	if s == "" {
		return 0
	}
	face, err := getFace(kind, sizePx)
	if err != nil {
		return float64(len(s)) * sizePx * 0.6
	}
	faceMu.Lock()
	adv := font.MeasureString(face, s)
	faceMu.Unlock()
	return float64(adv) / 64.0
}

// ellipsize truncates s with "…" so its measured width fits within maxWidth.
func ellipsize(kind FontKind, sizePx float64, s string, maxWidth float64) string {
	if maxWidth <= 0 || s == "" {
		return ""
	}
	if measureWidth(kind, sizePx, s) <= maxWidth {
		return s
	}
	runes := []rune(s)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		cand := string(runes[:mid]) + "…"
		if measureWidth(kind, sizePx, cand) <= maxWidth {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo == 0 {
		if measureWidth(kind, sizePx, "…") <= maxWidth {
			return "…"
		}
		return ""
	}
	return string(runes[:lo]) + "…"
}

func drawText(dst *image.RGBA, kind FontKind, sizePx float64, x, baselineY float64, col color.RGBA, s string) {
	if s == "" {
		return
	}
	face, err := getFace(kind, sizePx)
	if err != nil {
		return
	}
	faceMu.Lock()
	defer faceMu.Unlock()
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.P(int(math.Round(x)), int(math.Round(baselineY))),
	}
	d.DrawString(s)
}
