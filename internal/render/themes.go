// Package render draws privacy-safe stocky.card/1 snapshots as anti-aliased
// PNG spec cards and compact terminal summaries.
package render

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
)

// Theme defines a typed, WCAG-checked colour palette for card rendering.
type Theme struct {
	Name          string
	Description   string
	Dark          bool
	Bg            color.RGBA
	Surface       color.RGBA
	SurfaceAlt    color.RGBA
	Border        color.RGBA
	TextPrimary   color.RGBA
	TextSecondary color.RGBA
	TextMuted     color.RGBA
	DefaultAccent color.RGBA
	Warn          color.RGBA
	Danger        color.RGBA
	ContourDelta  int
}

// Built-in card theme names.
const (
	ThemeMidnight = "midnight"
	ThemePaper    = "paper"
	ThemeEmber    = "ember"
	ThemeGlacier  = "glacier"
)

var (
	colorWhite = color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	colorInk   = color.RGBA{R: 0x0b, G: 0x11, B: 0x20, A: 0xff}
)

var themes = map[string]Theme{
	ThemeMidnight: {
		Name:          ThemeMidnight,
		Description:   "Deep slate dark theme (Stocky family default)",
		Dark:          true,
		Bg:            hexRGBA("#0B1120"),
		Surface:       hexRGBA("#131D31"),
		SurfaceAlt:    hexRGBA("#1A2740"),
		Border:        hexRGBA("#273854"),
		TextPrimary:   hexRGBA("#F8FAFC"),
		TextSecondary: hexRGBA("#CBD5E1"),
		TextMuted:     hexRGBA("#94A3B8"),
		DefaultAccent: hexRGBA("#14B8A6"),
		Warn:          hexRGBA("#F59E0B"),
		Danger:        hexRGBA("#F87171"),
		ContourDelta:  7,
	},
	ThemePaper: {
		Name:          ThemePaper,
		Description:   "Crisp light spec-sheet theme (Stocky family light)",
		Dark:          false,
		Bg:            hexRGBA("#F4F7FA"),
		Surface:       hexRGBA("#FFFFFF"),
		SurfaceAlt:    hexRGBA("#EEF2F7"),
		Border:        hexRGBA("#CBD5E1"),
		TextPrimary:   hexRGBA("#0F172A"),
		TextSecondary: hexRGBA("#334155"),
		TextMuted:     hexRGBA("#475569"),
		DefaultAccent: hexRGBA("#0F766E"),
		Warn:          hexRGBA("#B45309"),
		Danger:        hexRGBA("#B91C1C"),
		ContourDelta:  9,
	},
	ThemeEmber: {
		Name:          ThemeEmber,
		Description:   "Warm obsidian and copper dark theme",
		Dark:          true,
		Bg:            hexRGBA("#15110E"),
		Surface:       hexRGBA("#211A15"),
		SurfaceAlt:    hexRGBA("#2B221B"),
		Border:        hexRGBA("#413328"),
		TextPrimary:   hexRGBA("#FAF5F0"),
		TextSecondary: hexRGBA("#D9C9BC"),
		TextMuted:     hexRGBA("#B8A290"),
		DefaultAccent: hexRGBA("#F97316"),
		Warn:          hexRGBA("#FBBF24"),
		Danger:        hexRGBA("#FB7185"),
		ContourDelta:  7,
	},
	ThemeGlacier: {
		Name:          ThemeGlacier,
		Description:   "Cool frost-tinted light theme",
		Dark:          false,
		Bg:            hexRGBA("#EAF2F8"),
		Surface:       hexRGBA("#FFFFFF"),
		SurfaceAlt:    hexRGBA("#E1ECF4"),
		Border:        hexRGBA("#BBD0DF"),
		TextPrimary:   hexRGBA("#0C2233"),
		TextSecondary: hexRGBA("#27465C"),
		TextMuted:     hexRGBA("#3D5E75"),
		DefaultAccent: hexRGBA("#0284C7"),
		Warn:          hexRGBA("#B45309"),
		Danger:        hexRGBA("#BE123C"),
		ContourDelta:  9,
	},
}

// ThemeNames returns the canonical ordered list of built-in theme names.
func ThemeNames() []string {
	return []string{ThemeMidnight, ThemePaper, ThemeEmber, ThemeGlacier}
}

// GetTheme returns a built-in theme by name.
func GetTheme(name string) (Theme, bool) {
	if name == "" {
		name = ThemeMidnight
	}
	t, ok := themes[strings.ToLower(strings.TrimSpace(name))]
	return t, ok
}

var distroAccents = map[string]color.RGBA{
	"ubuntu":     hexRGBA("#C94416"),
	"debian":     hexRGBA("#C40B4D"),
	"raspbian":   hexRGBA("#B81845"),
	"arch":       hexRGBA("#0E74AD"),
	"fedora":     hexRGBA("#3562A6"),
	"opensuse":   hexRGBA("#3D7D14"),
	"linuxmint":  hexRGBA("#3B7F1E"),
	"manjaro":    hexRGBA("#1B7E43"),
	"nixos":      hexRGBA("#4366B3"),
	"alpine":     hexRGBA("#0D597F"),
	"gentoo":     hexRGBA("#6249C4"),
	"pop":        hexRGBA("#167C88"),
	"elementary": hexRGBA("#276DC2"),
	"kali":       hexRGBA("#2168D6"),
	"cachyos":    hexRGBA("#0E7C6B"),
	"omarchy":    hexRGBA("#0E7A5A"),
	"dsm":        hexRGBA("#2563EB"),
	"macos":      hexRGBA("#4F46E5"),
	"windows":    hexRGBA("#006CBE"),
	"linux":      hexRGBA("#0F766E"),
}

// ResolveAccent chooses the card accent colour from --accent ("auto" or "#RRGGBB")
// and the snapshot's OS ID/IDLike.
func ResolveAccent(spec, osID, osIDLike string, th Theme) (color.RGBA, error) {
	spec = strings.TrimSpace(spec)
	if spec != "" && !strings.EqualFold(spec, "auto") {
		c, err := ParseHexColor(spec)
		if err != nil {
			return color.RGBA{}, err
		}
		return c, nil
	}
	if c, ok := distroAccents[strings.ToLower(osID)]; ok {
		return c, nil
	}
	for _, tok := range strings.Fields(strings.ToLower(osIDLike)) {
		if c, ok := distroAccents[tok]; ok {
			return c, nil
		}
	}
	return th.DefaultAccent, nil
}

// ParseHexColor parses "#RRGGBB" into color.RGBA.
func ParseHexColor(s string) (color.RGBA, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return color.RGBA{}, fmt.Errorf("invalid hex color %q (expected #RRGGBB)", s)
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return color.RGBA{}, fmt.Errorf("invalid hex color %q: %w", s, err)
	}
	return color.RGBA{
		R: uint8((v >> 16) & 0xff),
		G: uint8((v >> 8) & 0xff),
		B: uint8(v & 0xff),
		A: 0xff,
	}, nil
}

func hexRGBA(s string) color.RGBA {
	c, err := ParseHexColor(s)
	if err != nil {
		panic(err)
	}
	return c
}

// ContrastRatio computes WCAG 2.1 contrast ratio between two opaque colours (1..21).
func ContrastRatio(a, b color.RGBA) float64 {
	l1 := relLuminance(a)
	l2 := relLuminance(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func relLuminance(c color.RGBA) float64 {
	lin := func(u uint8) float64 {
		v := float64(u) / 255.0
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

// PickOnAccent chooses high-contrast text colour (#FFFFFF or #0B1120) over accent.
func PickOnAccent(bg color.RGBA) color.RGBA {
	if ContrastRatio(colorWhite, bg) >= ContrastRatio(colorInk, bg) {
		return colorWhite
	}
	return colorInk
}

// EnsureAccentText adjusts an accent colour until its contrast against bg is >= 4.5:1.
func EnsureAccentText(fg, bg color.RGBA) color.RGBA {
	if ContrastRatio(fg, bg) >= 4.5 {
		return fg
	}
	target := colorWhite
	if relLuminance(bg) > 0.5 {
		target = colorInk
	}
	for i := 1; i <= 20; i++ {
		cand := mixColor(fg, target, float64(i)/20.0)
		if ContrastRatio(cand, bg) >= 4.5 {
			return cand
		}
	}
	return target
}

func mixColor(a, b color.RGBA, t float64) color.RGBA {
	t = max(0, min(1, t))
	lerp := func(x, y uint8) uint8 {
		return uint8(math.Round(float64(x)*(1-t) + float64(y)*t))
	}
	return color.RGBA{R: lerp(a.R, b.R), G: lerp(a.G, b.G), B: lerp(a.B, b.B), A: 0xff}
}

// premulAlpha converts an opaque RGBA colour and alpha (0..255) into a valid
// premultiplied color.RGBA so Porter-Duff draw.Over never overflows.
func premulAlpha(c color.RGBA, a uint8) color.RGBA {
	fa := float64(a) / 255.0
	return color.RGBA{
		R: uint8(math.Round(float64(c.R) * fa)),
		G: uint8(math.Round(float64(c.G) * fa)),
		B: uint8(math.Round(float64(c.B) * fa)),
		A: a,
	}
}
