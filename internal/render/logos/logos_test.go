package logos

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
)

const (
	maxPNGBytes   = 64 * 1024
	maxTotalBytes = 700 * 1024
	maxLongEdge   = 1024
)

// verifyManifestIntegrity validates a logos directory against its manifest.json,
// source SVG directory, and docs/LOGOS.md. Extracted as a helper so tests can
// also verify mutation detection (e.g., swapping a PNG fails the check).
func verifyManifestIntegrity(t *testing.T, logosDir, srcDir, docsPath string) error {
	t.Helper()
	rawManifest, err := os.ReadFile(filepath.Join(logosDir, "manifest.json"))
	if err != nil {
		return err
	}
	var doc manifestDoc
	if err := json.Unmarshal(rawManifest, &doc); err != nil {
		return err
	}
	if len(doc.Logos) == 0 {
		t.Fatalf("manifest has zero logos")
	}

	manifestIDs := map[string]Meta{}
	totalPNG := 0
	for _, m := range doc.Logos {
		if m.ID == "" || m.ID != strings.ToLower(m.ID) {
			t.Errorf("manifest id %q must be non-empty lowercase", m.ID)
		}
		if _, dup := manifestIDs[m.ID]; dup {
			t.Errorf("duplicate manifest id %q", m.ID)
		}
		manifestIDs[m.ID] = m

		if !strings.HasPrefix(m.Homepage, "https://") || m.Trademark == "" {
			t.Errorf("%s: manifest needs an https homepage (share pages link the brand name to it) and a trademark line", m.ID)
		}
		if m.Brand == "" || m.Owner == "" || m.ArtworkURL == "" || m.PolicyURL == "" || m.Licence == "" || m.Retrieved == "" {
			t.Errorf("manifest %q has empty required metadata field: %+v", m.ID, m)
		}
		if m.Badge != "none" && m.Badge != "light" && m.Badge != "dark" {
			t.Errorf("manifest %q has invalid badge %q", m.ID, m.Badge)
		}

		// Verify PNG exists, fits size budget, and matches pngSHA256.
		pngPath := filepath.Join(logosDir, m.ID+".png")
		pngRaw, err := os.ReadFile(pngPath)
		if err != nil {
			return err
		}
		if len(pngRaw) > maxPNGBytes {
			t.Errorf("%s exceeds %d byte per-PNG budget: %d", pngPath, maxPNGBytes, len(pngRaw))
		}
		totalPNG += len(pngRaw)
		gotPNGSHA := sha256Hex(pngRaw)
		if gotPNGSHA != m.PNGSHA256 {
			return &mismatchError{what: m.ID + ".png", got: gotPNGSHA, want: m.PNGSHA256}
		}

		// Verify source SVG exists and matches srcSHA256.
		svgPath := filepath.Join(srcDir, m.ID+".svg")
		svgRaw, err := os.ReadFile(svgPath)
		if err != nil {
			return err
		}
		gotSrcSHA := sha256Hex(svgRaw)
		if gotSrcSHA != m.SrcSHA256 {
			return &mismatchError{what: m.ID + ".svg", got: gotSrcSHA, want: m.SrcSHA256}
		}
	}

	if totalPNG > maxTotalBytes {
		t.Errorf("total PNG bytes %d exceeds %d budget", totalPNG, maxTotalBytes)
	}

	// Ensure no extra PNGs in logosDir and no extra SVGs in srcDir.
	pngEntries, err := os.ReadDir(logosDir)
	if err != nil {
		return err
	}
	for _, e := range pngEntries {
		if strings.HasSuffix(e.Name(), ".png") {
			id := strings.TrimSuffix(e.Name(), ".png")
			if _, ok := manifestIDs[id]; !ok {
				t.Errorf("extra PNG %q not listed in manifest.json", e.Name())
			}
		}
	}
	srcEntries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	for _, e := range srcEntries {
		if strings.HasSuffix(e.Name(), ".svg") {
			id := strings.TrimSuffix(e.Name(), ".svg")
			if _, ok := manifestIDs[id]; !ok {
				t.Errorf("extra source SVG %q not listed in manifest.json", e.Name())
			}
		}
	}

	// Cross-check docs/LOGOS.md: every INCLUDED row must match manifest.json exactly.
	if docsPath != "" {
		rawDocs, err := os.ReadFile(docsPath)
		if err != nil {
			return err
		}
		includedInDocs, allInDocs := parseLogosMarkdown(string(rawDocs))
		if len(allInDocs) != 20 {
			t.Errorf("docs/LOGOS.md should list all 20 OS IDs, found %d: %v", len(allInDocs), allInDocs)
		}
		for id := range manifestIDs {
			if !includedInDocs[id] {
				t.Errorf("manifest id %q is not marked INCLUDED in docs/LOGOS.md", id)
			}
		}
		for id := range includedInDocs {
			if _, ok := manifestIDs[id]; !ok {
				t.Errorf("docs/LOGOS.md marks %q INCLUDED but it is missing from manifest.json", id)
			}
		}
	}
	return nil
}

type mismatchError struct {
	what, got, want string
}

func (e *mismatchError) Error() string {
	return e.what + " sha256 mismatch: got " + e.got + ", want " + e.want
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

var reDocRow = regexp.MustCompile(`(?m)^\|\s*` + "`" + `([a-z0-9_-]+)` + "`" + `\s*\|[^|]+\|[^|]+\|\s*(INCLUDED|EXCLUDED)\s*\|`)

func parseLogosMarkdown(s string) (included map[string]bool, all []string) {
	included = map[string]bool{}
	for _, m := range reDocRow.FindAllStringSubmatch(s, -1) {
		id, dec := m[1], m[2]
		all = append(all, id)
		if dec == "INCLUDED" {
			included[id] = true
		}
	}
	sort.Strings(all)
	return included, all
}

func TestManifestMatchesFilesAndDocs(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	logosDir := "."
	srcDir := filepath.Join(repoRoot, "assets", "logos", "src")
	docsPath := filepath.Join(repoRoot, "docs", "LOGOS.md")
	if err := verifyManifestIntegrity(t, logosDir, srcDir, docsPath); err != nil {
		t.Fatalf("manifest integrity check failed: %v", err)
	}
}

func TestManifestDetectsSwappedPNG(t *testing.T) {
	all := All()
	if len(all) < 2 {
		t.Skip("need at least 2 logos to test swap detection")
	}
	tmp := t.TempDir()
	logosDir := filepath.Join(tmp, "logos")
	srcDir := filepath.Join(tmp, "src")
	if err := os.MkdirAll(logosDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(srcDir, 0o750); err != nil {
		t.Fatal(err)
	}
	// Copy manifest, PNGs, and SVGs into temp dir.
	repoRoot := filepath.Join("..", "..", "..")
	rawManifest, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logosDir, "manifest.json"), rawManifest, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, m := range all {
		pb, err := os.ReadFile(m.ID + ".png")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(logosDir, m.ID+".png"), pb, 0o600); err != nil {
			t.Fatal(err)
		}
		sb, err := os.ReadFile(filepath.Join(repoRoot, "assets", "logos", "src", m.ID+".svg"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(srcDir, m.ID+".svg"), sb, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Baseline temp copy passes.
	if err := verifyManifestIntegrity(t, logosDir, srcDir, ""); err != nil {
		t.Fatalf("unmodified temp copy failed: %v", err)
	}
	// Swap PNG 0 with PNG 1 -> must fail SHA-256 check.
	otherBytes, err := os.ReadFile(all[1].ID + ".png")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logosDir, all[0].ID+".png"), otherBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyManifestIntegrity(t, logosDir, srcDir, ""); err == nil {
		t.Fatal("expected manifest verification to fail when a PNG is swapped")
	}
}

func TestEmbeddedLogosDecodeAndBounds(t *testing.T) {
	all := All()
	if len(all) == 0 {
		t.Fatal("no embedded logos")
	}
	for _, m := range all {
		img, meta, ok := For(m.ID)
		if !ok {
			t.Fatalf("For(%q) returned ok=false", m.ID)
		}
		if meta.ID != m.ID {
			t.Errorf("For(%q) meta.ID = %q", m.ID, meta.ID)
		}
		b := img.Bounds()
		if b.Dx() != m.Width || b.Dy() != m.Height {
			t.Errorf("%s decoded bounds %dx%d != manifest %dx%d", m.ID, b.Dx(), b.Dy(), m.Width, m.Height)
		}
		if max(b.Dx(), b.Dy()) > maxLongEdge {
			t.Errorf("%s long edge %d > %d", m.ID, max(b.Dx(), b.Dy()), maxLongEdge)
		}
		// Must have at least some non-transparent pixels.
		opaque := 0
		for y := b.Min.Y; y < b.Max.Y; y += 2 {
			for x := b.Min.X; x < b.Max.X; x += 2 {
				_, _, _, a := img.At(x, y).RGBA()
				if a > 0x2000 {
					opaque++
				}
			}
		}
		if opaque == 0 {
			t.Errorf("%s has zero visible (non-transparent) pixels", m.ID)
		}
		// Embedded RawPNG SHA must match manifest.
		raw, ok := RawPNG(m.ID)
		if !ok || sha256Hex(raw) != m.PNGSHA256 {
			t.Errorf("%s embedded PNG SHA-256 mismatch", m.ID)
		}
	}

	// Unknown / excluded IDs must return false.
	for _, excluded := range []string{"", "zzz", "macos", "windows", "dsm", "ubuntu", "ubuntu debian", "pop"} {
		if img, _, ok := For(excluded); ok || img != nil {
			t.Errorf("For(%q) unexpectedly matched", excluded)
		}
	}
}

func TestForConcurrentAccess(t *testing.T) {
	all := All()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				for _, m := range all {
					img, meta, ok := For(m.ID)
					if !ok || img == nil || meta.ID != m.ID {
						t.Errorf("concurrent For(%q) failed", m.ID)
					}
				}
			}
		}()
	}
	wg.Wait()
}
