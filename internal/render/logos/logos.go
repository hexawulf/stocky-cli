// Package logos embeds licence-verified official OS logomarks as RGBA PNGs
// together with their provenance manifest and decodes them lazily on demand.
package logos

import (
	"bytes"
	"embed"
	"encoding/json"
	"image"
	"image/draw"
	"image/png"
	"strings"
	"sync"
)

//go:embed *.png manifest.json
var assetsFS embed.FS

// Meta describes one embedded OS logomark and its provenance metadata.
type Meta struct {
	ID         string `json:"id"`
	Brand      string `json:"brand"`
	Owner      string `json:"owner"`
	Variant    string `json:"variant"`
	Badge      string `json:"badge"`
	Homepage   string `json:"homepage"`
	Trademark  string `json:"trademark"`
	ArtworkURL string `json:"artworkURL"`
	PolicyURL  string `json:"policyURL"`
	Licence    string `json:"licence"`
	Retrieved  string `json:"retrieved"`
	SrcSHA256  string `json:"srcSHA256"`
	PNGSHA256  string `json:"pngSHA256"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
}

type manifestDoc struct {
	Logos []Meta `json:"logos"`
}

type cachedEntry struct {
	meta    Meta
	once    sync.Once
	img     image.Image
	mipOnce sync.Once
	mips    []*image.RGBA // mips[0] = full size; each next level is half the size
}

var (
	initOnce sync.Once
	initErr  error
	byID     map[string]*cachedEntry
	ordered  []Meta
)

func loadManifest() {
	initOnce.Do(func() {
		raw, err := assetsFS.ReadFile("manifest.json")
		if err != nil {
			initErr = err
			return
		}
		var doc manifestDoc
		if err := json.Unmarshal(raw, &doc); err != nil {
			initErr = err
			return
		}
		byID = make(map[string]*cachedEntry, len(doc.Logos))
		ordered = make([]Meta, len(doc.Logos))
		for i, m := range doc.Logos {
			ordered[i] = m
			byID[strings.ToLower(m.ID)] = &cachedEntry{meta: m}
		}
	})
}

// For returns the decoded logomark image and metadata for an exact lowercase
// os.id. It never falls back through os.idLike. Images are decoded lazily once
// and are safe for concurrent use.
func For(osID string) (image.Image, Meta, bool) {
	loadManifest()
	if initErr != nil {
		return nil, Meta{}, false
	}
	id := strings.ToLower(strings.TrimSpace(osID))
	if id == "" {
		return nil, Meta{}, false
	}
	ent, ok := byID[id]
	if !ok {
		return nil, Meta{}, false
	}
	ent.once.Do(func() {
		raw, err := assetsFS.ReadFile(ent.meta.ID + ".png")
		if err != nil {
			return
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			return
		}
		ent.img = img
	})
	if ent.img == nil {
		return nil, Meta{}, false
	}
	return ent.img, ent.meta, true
}

// Level returns the smallest cached mip level of osID that still covers
// minW x minH (the full image when no smaller level does), so callers never
// downsample by more than 2x. Levels are built once; safe for concurrent use.
func Level(osID string, minW, minH int) image.Image {
	img, _, ok := For(osID)
	if !ok {
		return nil
	}
	if b := img.Bounds(); b.Dx()/2 < minW || b.Dy()/2 < minH {
		return img // full size needed: skip building levels
	}
	ent := byID[strings.ToLower(strings.TrimSpace(osID))]
	ent.mipOnce.Do(func() {
		lvl := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
		draw.Draw(lvl, lvl.Rect, img, img.Bounds().Min, draw.Src)
		ent.mips = []*image.RGBA{lvl}
		for max(lvl.Rect.Dx(), lvl.Rect.Dy()) >= 64 {
			lvl = halve(lvl)
			ent.mips = append(ent.mips, lvl)
		}
	})
	for i := len(ent.mips) - 1; i > 0; i-- {
		if b := ent.mips[i].Rect; b.Dx() >= minW && b.Dy() >= minH {
			return ent.mips[i]
		}
	}
	return ent.mips[0]
}

// halve box-filters premultiplied RGBA 2x2 -> 1, so edges never darken.
func halve(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, src.Rect.Dx()/2, src.Rect.Dy()/2))
	for y := 0; y < dst.Rect.Dy(); y++ {
		for x := 0; x < dst.Rect.Dx(); x++ {
			i, j := src.PixOffset(src.Rect.Min.X+2*x, src.Rect.Min.Y+2*y), dst.PixOffset(x, y)
			for c := 0; c < 4; c++ {
				s := int(src.Pix[i+c]) + int(src.Pix[i+4+c]) + int(src.Pix[i+src.Stride+c]) + int(src.Pix[i+src.Stride+4+c])
				dst.Pix[j+c] = uint8((s + 2) / 4)
			}
		}
	}
	return dst
}

// All returns a copy of all embedded logo metadata entries in manifest order.
func All() []Meta {
	loadManifest()
	if initErr != nil {
		return nil
	}
	out := make([]Meta, len(ordered))
	copy(out, ordered)
	return out
}

// RawPNG returns the raw embedded PNG bytes for an exact lowercase os.id.
func RawPNG(osID string) ([]byte, bool) {
	loadManifest()
	if initErr != nil {
		return nil, false
	}
	id := strings.ToLower(strings.TrimSpace(osID))
	ent, ok := byID[id]
	if !ok {
		return nil, false
	}
	raw, err := assetsFS.ReadFile(ent.meta.ID + ".png")
	if err != nil {
		return nil, false
	}
	return raw, true
}
