// Package logos embeds licence-verified official OS logomarks as RGBA PNGs
// together with their provenance manifest and decodes them lazily on demand.
package logos

import (
	"bytes"
	"embed"
	"encoding/json"
	"image"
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
	meta Meta
	once sync.Once
	img  image.Image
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
