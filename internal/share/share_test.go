package share

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

func loadFixtureCard(t *testing.T, name string) json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "snapshots", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return json.RawMessage(raw)
}

func TestIDsAndTokens(t *testing.T) {
	seen := make(map[string]bool, 200)
	for range 200 {
		id, err := GenerateID()
		if err != nil {
			t.Fatalf("GenerateID: %v", err)
		}
		if !ValidID(id) {
			t.Fatalf("generated invalid id %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}

	validCases := []struct {
		id   string
		want bool
	}{
		{"7fKq2mXwZ9aB", true},
		{"111111111111", true},
		{"zzzzzzzzzzzz", true},
		{"", false},
		{"short", false},
		{"7fKq2mXwZ9aB1", false},
		{"7fKq2mXwZ9a0", false}, // '0' not in base58
		{"7fKq2mXwZ9aO", false}, // 'O' not in base58
		{"7fKq2mXwZ9aI", false}, // 'I' not in base58
		{"7fKq2mXwZ9al", false}, // 'l' not in base58
		{"../etc/passw", false},
		{"7fKq2mXwZ9a/", false},
		{"7fKq2mXwZ9a.", false},
	}
	for _, tc := range validCases {
		if got := ValidID(tc.id); got != tc.want {
			t.Errorf("ValidID(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}

	// Rejection sampling must skip bytes >= 232 without panic or bias.
	biased := append(bytes.Repeat([]byte{232, 255, 240}, 4), bytes.Repeat([]byte{0, 1, 57}, 4)...)
	id, err := generateIDFrom(bytes.NewReader(biased))
	if err != nil || !ValidID(id) || id != "12z12z12z12z" {
		t.Fatalf("rejection sampling got id=%q err=%v", id, err)
	}

	tok, hash, err := GenerateDeleteToken()
	if err != nil {
		t.Fatalf("GenerateDeleteToken: %v", err)
	}
	if len(tok) != 43 {
		t.Errorf("token len = %d, want 43", len(tok))
	}
	if len(hash) != 64 {
		t.Errorf("hash len = %d, want 64", len(hash))
	}
	if !VerifyToken(tok, hash) {
		t.Error("VerifyToken rejected valid token")
	}
	if VerifyToken(tok+"x", hash) || VerifyToken("", hash) || VerifyToken(tok, "short") {
		t.Error("VerifyToken accepted invalid token")
	}
}

func TestValidateNoURLOrDomain(t *testing.T) {
	cases := []struct {
		in      string
		wantErr bool
	}{
		{"", false},
		{"Ubuntu 26.04.1 LTS", false},
		{"BCM2712", false},
		{"7.0.0-1024-raspi", false},
		{"Node 24.1", false},
		{"v1.0.0", false},
		{"macOS 15.2 · M4 Pro", false},
		{"ARM Cortex-A76 @ 2.4 GHz", false},
		{"homelab box #3 (2.5G)", false},
		{"example.com", true},
		{"visit www.x.io", true},
		{"http://a", true},
		{"https://example.org/foo", true},
		{"ftp://files", true},
		{"linux-machine.com", true},
		{"sub.domain.dev", true},
		{"check (my-site.io) now", true},
		{"WWW.UPPER.NET", true},
		{"site.museum", true},
		{"a.co/path", true},
	}
	for _, tc := range cases {
		err := ValidateNoURLOrDomain(tc.in)
		if (err != nil) != tc.wantErr {
			t.Errorf("ValidateNoURLOrDomain(%q) err=%v, wantErr=%v", tc.in, err, tc.wantErr)
		}
	}
}

func TestValidateContentType(t *testing.T) {
	if err := ValidateContentType("application/json"); err != nil {
		t.Errorf("application/json rejected: %v", err)
	}
	if err := ValidateContentType("application/json; charset=utf-8"); err != nil {
		t.Errorf("application/json; charset=utf-8 rejected: %v", err)
	}
	for _, bad := range []string{"", "text/plain", "multipart/form-data", "image/png", "invalid/;;"} {
		if err := ValidateContentType(bad); err == nil {
			t.Errorf("ValidateContentType(%q) expected error", bad)
		}
	}
}

func TestDecodeAndValidate(t *testing.T) {
	pi5 := loadFixtureCard(t, "pi5.json")

	makeBody := func(t *testing.T, v any) []byte {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	t.Run("valid_request_drops_hostname", func(t *testing.T) {
		var card map[string]any
		_ = json.Unmarshal(pi5, &card)
		card["hostname"] = "secret-box"
		body := makeBody(t, map[string]any{
			"schema": SchemaV1,
			"card":   card,
			"options": map[string]any{
				"theme":  "paper",
				"size":   "square",
				"accent": "#0F766E",
				"title":  "Ubuntu 26.04.1 LTS",
				"footer": "BCM2712 · 7.0.0-1024-raspi",
				"hide":   []string{"gpu", "packages"},
			},
		})
		dec, apiErr := DecodeAndValidate(body, "1.0.0")
		if apiErr != nil {
			t.Fatalf("unexpected error: %+v", apiErr)
		}
		if dec.Snapshot.Hostname != "" {
			t.Errorf("hostname was not stripped: %q", dec.Snapshot.Hostname)
		}
		if dec.RenderOpts.Scale != FixedScale || dec.RenderOpts.Width != 1080 || dec.RenderOpts.Height != 1080 {
			t.Errorf("unexpected render dims: %dx%d @%dx", dec.RenderOpts.Width, dec.RenderOpts.Height, dec.RenderOpts.Scale)
		}
	})

	t.Run("oversized_body_413", func(t *testing.T) {
		big := bytes.Repeat([]byte(" "), MaxBodyBytes+1)
		_, apiErr := DecodeAndValidate(big, "1.0.0")
		if apiErr == nil || apiErr.Status != http.StatusRequestEntityTooLarge || apiErr.Detail.Code != "too_large" {
			t.Fatalf("want 413 too_large, got %+v", apiErr)
		}
	})

	t.Run("unknown_field_and_trailing_json_400", func(t *testing.T) {
		_, apiErr := DecodeAndValidate([]byte(`{"schema":"stocky.share/1","card":{},"extra":1}`), "1.0.0")
		if apiErr == nil || apiErr.Status != http.StatusBadRequest {
			t.Fatalf("unknown field want 400, got %+v", apiErr)
		}
		valid := makeBody(t, Request{Schema: SchemaV1, Card: pi5})
		_, apiErr = DecodeAndValidate(append(valid, []byte("{}")...), "1.0.0")
		if apiErr == nil || apiErr.Status != http.StatusBadRequest {
			t.Fatalf("trailing JSON want 400, got %+v", apiErr)
		}
		_, apiErr = DecodeAndValidate([]byte(`[]`), "1.0.0")
		if apiErr == nil || apiErr.Status != http.StatusBadRequest {
			t.Fatalf("array want 400, got %+v", apiErr)
		}
	})

	t.Run("privacy_violation_422_never_echoes_value", func(t *testing.T) {
		const secretIP = "198.51.100.77"
		var card map[string]any
		_ = json.Unmarshal(pi5, &card)
		card["model"] = "Box " + secretIP
		body := makeBody(t, map[string]any{"schema": SchemaV1, "card": card})
		_, apiErr := DecodeAndValidate(body, "1.0.0")
		if apiErr == nil || apiErr.Status != http.StatusUnprocessableEntity || apiErr.Detail.Code != "privacy_violation" {
			t.Fatalf("want 422 privacy_violation, got %+v", apiErr)
		}
		if apiErr.Detail.Field != "card.model" {
			t.Errorf("field = %q, want card.model", apiErr.Detail.Field)
		}
		if strings.Contains(apiErr.Error(), secretIP) || strings.Contains(apiErr.Detail.Message, secretIP) {
			t.Errorf("error echoed rejected value: %+v", apiErr)
		}

		// collectedAt with timestamp must not echo the timestamp.
		delete(card, "model")
		const badDate = "2026-12-07T14:33:12+08:00"
		card["collectedAt"] = badDate
		body = makeBody(t, map[string]any{"schema": SchemaV1, "card": card})
		_, apiErr = DecodeAndValidate(body, "1.0.0")
		if apiErr == nil || apiErr.Status != http.StatusUnprocessableEntity || apiErr.Detail.Field != "card.collectedAt" {
			t.Fatalf("want 422 card.collectedAt, got %+v", apiErr)
		}
		if strings.Contains(apiErr.Error(), badDate) {
			t.Errorf("error echoed rejected collectedAt: %+v", apiErr)
		}
	})

	t.Run("invalid_options_422", func(t *testing.T) {
		cases := []struct {
			name      string
			opts      Options
			wantCode  string
			wantField string
		}{
			{"bad theme", Options{Theme: "neon"}, "invalid_option", "options.theme"},
			{"4k disallowed", Options{Size: "4k"}, "invalid_option", "options.size"},
			{"custom WxH disallowed", Options{Size: "1200x630"}, "invalid_option", "options.size"},
			{"bad accent", Options{Accent: "14B8A6"}, "invalid_option", "options.accent"},
			{"title too long", Options{Title: strings.Repeat("a", MaxTitleRunes+1)}, "invalid_option", "options.title"},
			{"title with url", Options{Title: "visit https://example.com"}, "invalid_option", "options.title"},
			{"title with domain", Options{Title: "my box example.com"}, "invalid_option", "options.title"},
			{"title with IP", Options{Title: "box 198.51.100.1"}, "privacy_violation", "options.title"},
			{"footer too long", Options{Footer: strings.Repeat("b", MaxFooterRunes+1)}, "invalid_option", "options.footer"},
			{"footer with domain", Options{Footer: "linux-machine.com"}, "invalid_option", "options.footer"},
			{"footer with email", Options{Footer: "user@example.org"}, "privacy_violation", "options.footer"},
			{"bad hide key", Options{Hide: []string{"secret"}}, "invalid_option", "options.hide"},
			{"bad only key", Options{Only: []string{"../etc"}}, "invalid_option", "options.only"},
		}
		for _, tc := range cases {
			body := makeBody(t, Request{Schema: SchemaV1, Card: pi5, Options: tc.opts})
			_, apiErr := DecodeAndValidate(body, "1.0.0")
			if apiErr == nil || apiErr.Status != http.StatusUnprocessableEntity {
				t.Errorf("%s: want 422, got %+v", tc.name, apiErr)
				continue
			}
			if apiErr.Detail.Code != tc.wantCode || apiErr.Detail.Field != tc.wantField {
				t.Errorf("%s: got (%s, %s), want (%s, %s)", tc.name, apiErr.Detail.Code, apiErr.Detail.Field, tc.wantCode, tc.wantField)
			}
		}
	})
}

func TestStoreLifecycleAndGuard(t *testing.T) {
	dir := t.TempDir()
	freeBytes := uint64(10 << 30)
	st, err := OpenStore(StoreConfig{
		DataDir:     dir,
		MinFree:     5 << 30,
		MaxStore:    1 << 20,
		FreeBytesFn: func(string) (uint64, error) { return freeBytes, nil },
	})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	id, _ := GenerateID()
	tok, hash, _ := GenerateDeleteToken()
	meta := CardMeta{
		ID:          id,
		CreatedAt:   "2026-12-07T08:00:00Z",
		TokenSHA256: hash,
		Theme:       "midnight",
		Size:        "og",
		Version:     "1.0.0",
	}
	pngData := []byte("\x89PNG\r\n\x1a\nfake")
	htmlData := []byte("<!DOCTYPE html><title>test</title>")

	if err := st.Save(meta, pngData, htmlData); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// O_EXCL collision detection.
	if err := st.Save(meta, pngData, htmlData); !errors.Is(err, ErrIDExists) {
		t.Fatalf("duplicate Save got %v, want ErrIDExists", err)
	}

	// File permissions check on Unix.
	if runtime.GOOS != "windows" {
		for _, tc := range []struct {
			path string
			want os.FileMode
		}{
			{filepath.Join(dir, "c", id+".png"), 0o644},
			{filepath.Join(dir, "c", id+".html"), 0o644},
			{filepath.Join(dir, "meta", id+".json"), 0o600},
		} {
			fi, err := os.Stat(tc.path)
			if err != nil {
				t.Fatalf("stat %s: %v", tc.path, err)
			}
			if fi.Mode().Perm() != tc.want {
				t.Errorf("%s perm = %o, want %o", tc.path, fi.Mode().Perm(), tc.want)
			}
		}
	}

	stats, err := st.Stats()
	if err != nil || stats.Cards != 1 || stats.TotalBytes <= 0 {
		t.Fatalf("Stats = %+v err=%v", stats, err)
	}

	list, err := st.List()
	if err != nil || len(list) != 1 || list[0].ID != id {
		t.Fatalf("List = %+v err=%v", list, err)
	}

	// Wrong token and invalid ID both return false, nil.
	if ok, err := st.Delete(id, "wrong-token"); err != nil || ok {
		t.Fatalf("Delete wrong token: ok=%v err=%v", ok, err)
	}
	if ok, err := st.Delete("../escape", tok); err != nil || ok {
		t.Fatalf("Delete bad id: ok=%v err=%v", ok, err)
	}

	// Storage guard: low free disk -> ErrStorageFull.
	freeBytes = 1 << 30
	id2, _ := GenerateID()
	meta2 := meta
	meta2.ID = id2
	if err := st.Save(meta2, pngData, htmlData); !errors.Is(err, ErrStorageFull) {
		t.Fatalf("low free space got %v, want ErrStorageFull", err)
	}
	freeBytes = 10 << 30

	// Storage guard: exceeding MaxStore -> ErrStorageFull.
	bigPNG := make([]byte, 2<<20)
	if err := st.Save(meta2, bigPNG, htmlData); !errors.Is(err, ErrStorageFull) {
		t.Fatalf("maxStore exceeded got %v, want ErrStorageFull", err)
	}

	// Valid delete removes all 3 files.
	if ok, err := st.Delete(id, tok); err != nil || !ok {
		t.Fatalf("Delete valid: ok=%v err=%v", ok, err)
	}
	for _, p := range []string{
		filepath.Join(dir, "c", id+".png"),
		filepath.Join(dir, "c", id+".html"),
		filepath.Join(dir, "meta", id+".json"),
	} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("file %s still exists after Delete", p)
		}
	}
	stats, _ = st.Stats()
	if stats.Cards != 0 {
		t.Errorf("Cards after delete = %d, want 0", stats.Cards)
	}
}

func TestLimiterAndClientIP(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	lim := NewLimiterWithClock(func() time.Time { return now })

	// Burst of 3 allowed immediately, 4th rejected.
	for i := range 3 {
		if ok, _ := lim.AllowCreate("203.0.113.10"); !ok {
			t.Fatalf("create %d unexpectedly denied", i+1)
		}
	}
	ok, wait := lim.AllowCreate("203.0.113.10")
	if ok || wait <= 0 {
		t.Fatalf("4th create: ok=%v wait=%v, want denied with wait>0", ok, wait)
	}

	// Advance 6 minutes -> 1 token refilled (10/hour = 1 per 6m).
	now = now.Add(6 * time.Minute)
	if ok, _ := lim.AllowCreate("203.0.113.10"); !ok {
		t.Fatal("create after 6m refill denied")
	}

	// Idle cleanup after 2 hours evicts the entry.
	now = now.Add(idleEvictAge + time.Minute)
	if n := lim.cleanupLocked(now); n != 1 {
		t.Errorf("cleanupLocked evicted %d, want 1", n)
	}

	// ClientIP trusts X-Real-IP only from loopback/trusted proxy.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/cards", nil)
	req.RemoteAddr = "127.0.0.1:45678"
	req.Header.Set("X-Real-IP", "203.0.113.42")
	if got := ClientIP(req, "127.0.0.1"); got != "203.0.113.42" {
		t.Errorf("trusted proxy ClientIP = %q, want 203.0.113.42", got)
	}

	reqSpoof := httptest.NewRequest(http.MethodPost, "/api/v1/cards", nil)
	reqSpoof.RemoteAddr = "198.51.100.9:55555"
	reqSpoof.Header.Set("X-Real-IP", "203.0.113.99")
	if got := ClientIP(reqSpoof, "127.0.0.1"); got != "198.51.100.9" {
		t.Errorf("untrusted peer ClientIP = %q, want 198.51.100.9", got)
	}
}

func TestRenderPageEscapesXSS(t *testing.T) {
	snap := &snapshot.Snapshot{
		Schema:        snapshot.SchemaV1,
		Model:         `<script>alert(1)</script>`,
		OS:            &snapshot.OSInfo{Pretty: `"><img src=x onerror=alert(2)>`},
		CPUSummary:    &snapshot.CPUInfo{Model: "ARM Cortex-A76"},
		MemorySummary: &snapshot.MemoryInfo{TotalBytes: 8 << 30},
	}
	pd := BuildPageData("7fKq2mXwZ9aB", snap, Options{Title: `<script>alert(1)</script>`}, "https://linux-machine.com", 2400, 1260, "2026-12-07")
	html, err := RenderPage(pd)
	if err != nil {
		t.Fatalf("RenderPage: %v", err)
	}
	s := string(html)
	if strings.Contains(s, "<script>alert(1)</script>") || strings.Contains(s, "<img src=x") {
		t.Fatalf("unescaped XSS in rendered page:\n%s", s)
	}
	if !strings.Contains(s, "&lt;script&gt;alert(1)&lt;/script&gt;") || !strings.Contains(s, "&#34;&gt;&lt;img src=x") {
		t.Fatalf("expected escaped XSS entities in rendered page:\n%s", s)
	}
	if !strings.Contains(s, `mailto:dev@0xwulf.dev?subject=Report%20card%207fKq2mXwZ9aB`) {
		t.Errorf("mailto link mangled or missing:\n%s", s)
	}
	if !strings.Contains(s, `<meta name="robots" content="noindex">`) {
		t.Errorf("noindex meta missing")
	}
	if !strings.Contains(s, `href="/assets/site.css"`) || !strings.Contains(s, `src="/assets/share.js"`) {
		t.Errorf("shared asset links missing")
	}
}

func FuzzValidID(f *testing.F) {
	for _, s := range []string{"7fKq2mXwZ9aB", "", "../etc/passwd", "000000000000", "111111111111"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, id string) {
		if ValidID(id) {
			if len(id) != IDLength {
				t.Fatalf("ValidID accepted len %d", len(id))
			}
			if strings.ContainsAny(id, `/\..0OIl`) {
				t.Fatalf("ValidID accepted forbidden char in %q", id)
			}
		}
	})
}

func FuzzDecodeShareRequest(f *testing.F) {
	f.Add([]byte(`{"schema":"stocky.share/1","card":{"schema":"stocky.card/1","model":"Pi 5"}}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`not json`))
	f.Add([]byte(`{"schema":"stocky.share/1","card":{"schema":"stocky.card/1","hostname":"leaked","os":{"pretty":"198.51.100.1"}}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		dec, apiErr := DecodeAndValidate(data, "1.0.0")
		if apiErr == nil && dec != nil {
			if dec.Snapshot.Hostname != "" {
				t.Fatalf("DecodeAndValidate kept hostname %q", dec.Snapshot.Hostname)
			}
		}
	})
}
