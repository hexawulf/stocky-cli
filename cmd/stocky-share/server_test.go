package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hexawulf/stocky-cli/internal/share"
)

func loadPi5Fixture(t *testing.T) json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "snapshots", "pi5.json"))
	if err != nil {
		t.Fatalf("read pi5 fixture: %v", err)
	}
	return json.RawMessage(raw)
}

func newTestServer(t *testing.T, freeBytes uint64, maxStore uint64, devStatic string) (*Server, *bytes.Buffer, *uint64) {
	t.Helper()
	fb := freeBytes
	st, err := share.OpenStore(share.StoreConfig{
		DataDir:     t.TempDir(),
		MinFree:     5 << 30,
		MaxStore:    maxStore,
		FreeBytesFn: func(string) (uint64, error) { return fb, nil },
	})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	var logs bytes.Buffer
	srv := NewServer(ServerConfig{
		Store:      st,
		PublicURL:  "https://linux-machine.com",
		TrustProxy: "127.0.0.1",
		Version:    "1.0.0",
		DevStatic:  devStatic,
		LogWriter:  &logs,
	})
	return srv, &logs, &fb
}

func TestHandlersEndToEndAndAllStatusCodes(t *testing.T) {
	devDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(devDir, "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(devDir, "assets", "site.css"), []byte("body{margin:0}\n"), 0o644)

	srv, logs, freeBytes := newTestServer(t, 20<<30, 50<<20, devDir)
	h := srv.Handler()
	pi5 := loadPi5Fixture(t)

	// 200 GET /api/v1/health
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("health: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("unexpected CORS header on health")
	}

	// 405 on wrong method
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/health", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST health = %d, want 405", rec.Code)
	}

	// 415 wrong Content-Type
	req := httptest.NewRequest(http.MethodPost, "/api/v1/cards", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType || !strings.Contains(rec.Body.String(), "unsupported_media_type") {
		t.Errorf("415 got %d %s", rec.Code, rec.Body.String())
	}

	// 413 > 64 KiB body
	oversized := bytes.Repeat([]byte("a"), share.MaxBodyBytes+1024)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cards", bytes.NewReader(oversized))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:10001"
	req.Header.Set("X-Real-IP", "203.0.113.2")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "too_large") {
		t.Errorf("413 got %d %s", rec.Code, rec.Body.String())
	}

	// 400 unknown field
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cards", strings.NewReader(`{"schema":"stocky.share/1","card":{},"unknown":1}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:10002"
	req.Header.Set("X-Real-IP", "203.0.113.3")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bad_request") {
		t.Errorf("400 got %d %s", rec.Code, rec.Body.String())
	}

	// 422 privacy violation: never echo value, never log IP/UA/value
	const secretIP = "198.51.100.88"
	var badCard map[string]any
	_ = json.Unmarshal(pi5, &badCard)
	badCard["model"] = "Host " + secretIP
	badPayload, _ := json.Marshal(map[string]any{"schema": share.SchemaV1, "card": badCard})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cards", bytes.NewReader(badPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "SecretUA/9.9")
	req.RemoteAddr = "127.0.0.1:10003"
	req.Header.Set("X-Real-IP", "203.0.113.4")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "privacy_violation") || !strings.Contains(rec.Body.String(), "card.model") {
		t.Errorf("422 privacy got %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secretIP) {
		t.Errorf("422 response echoed rejected secret value")
	}

	// 422 URL in title
	urlPayload, _ := json.Marshal(share.Request{
		Schema:  share.SchemaV1,
		Card:    pi5,
		Options: share.Options{Title: "visit example.com"},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cards", bytes.NewReader(urlPayload))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:10004"
	req.Header.Set("X-Real-IP", "203.0.113.5")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "options.title") {
		t.Errorf("422 URL title got %d %s", rec.Code, rec.Body.String())
	}

	// 201 Create with XSS title -> stored HTML escapes it cleanly
	xssTitle := `<script>alert(1)</script> "><img src=x onerror=alert(2)>`
	createPayload, _ := json.Marshal(share.Request{
		Schema:  share.SchemaV1,
		Card:    pi5,
		Options: share.Options{Theme: "midnight", Size: "og", Title: xssTitle},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cards", bytes.NewReader(createPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "stocky/1.0.0")
	req.RemoteAddr = "127.0.0.1:10005"
	req.Header.Set("X-Real-IP", "203.0.113.6")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("201 create got %d %s", rec.Code, rec.Body.String())
	}
	var created share.CreateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if !share.ValidID(created.ID) || len(created.DeleteToken) != 43 {
		t.Fatalf("unexpected create response: %+v", created)
	}

	// Fetch via --dev-static: HTML has CSP, noindex, escaped XSS; PNG decodes at 2400x1260.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/c/"+created.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /c/%s = %d", created.ID, rec.Code)
	}
	if rec.Header().Get("X-Robots-Tag") != "noindex" || rec.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("missing security headers on /c/ HTML: %v", rec.Header())
	}
	if strings.Contains(rec.Body.String(), "<script>alert(1)</script>") || strings.Contains(rec.Body.String(), "<img src=x") {
		t.Errorf("unescaped XSS in served HTML")
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/c/"+created.ID+".png", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /c/%s.png = %d", created.ID, rec.Code)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || cfg.Width != 2400 || cfg.Height != 1260 {
		t.Fatalf("unexpected PNG dims: %+v err=%v", cfg, err)
	}

	// Path traversal attempts on DELETE and /c/ -> 404.
	for _, badPath := range []string{
		"/api/v1/cards/..%2f..%2fetc%2fpasswd",
		"/api/v1/cards/../../etc/passwd",
		"/api/v1/cards/" + strings.Repeat("a", 200),
		"/c/..%2fmeta%2f" + created.ID + ".json",
	} {
		method := http.MethodDelete
		if strings.HasPrefix(badPath, "/c/") {
			method = http.MethodGet
		}
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, badPath, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d, want 404", method, badPath, rec.Code)
		}
	}

	// DELETE with wrong token vs unknown ID must return identical 404 body.
	reqWrong := httptest.NewRequest(http.MethodDelete, "/api/v1/cards/"+created.ID, nil)
	reqWrong.Header.Set("Authorization", "Bearer wrong-token")
	recWrong := httptest.NewRecorder()
	h.ServeHTTP(recWrong, reqWrong)

	reqUnknown := httptest.NewRequest(http.MethodDelete, "/api/v1/cards/111111111111", nil)
	reqUnknown.Header.Set("Authorization", "Bearer "+created.DeleteToken)
	recUnknown := httptest.NewRecorder()
	h.ServeHTTP(recUnknown, reqUnknown)

	if recWrong.Code != http.StatusNotFound || recUnknown.Code != http.StatusNotFound || recWrong.Body.String() != recUnknown.Body.String() {
		t.Errorf("404 bodies differ: wrong=(%d %q) unknown=(%d %q)", recWrong.Code, recWrong.Body.String(), recUnknown.Code, recUnknown.Body.String())
	}

	// 503 storage guard trips when free disk drops below minFree.
	*freeBytes = 1 << 30
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cards", bytes.NewReader(createPayload))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:10006"
	req.Header.Set("X-Real-IP", "203.0.113.7")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "storage_full") {
		t.Errorf("503 storage_full got %d %s", rec.Code, rec.Body.String())
	}
	*freeBytes = 20 << 30

	// 204 valid DELETE, then /c/ HTML and PNG both 404.
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/cards/"+created.ID, nil)
	reqDel.Header.Set("Authorization", "Bearer "+created.DeleteToken)
	recDel := httptest.NewRecorder()
	h.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusNoContent {
		t.Fatalf("DELETE valid = %d %s", recDel.Code, recDel.Body.String())
	}
	for _, p := range []string{"/c/" + created.ID, "/c/" + created.ID + ".png"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("after delete GET %s = %d, want 404", p, rec.Code)
		}
	}

	// Logs must be valid JSON lines with zero IP, UA, token, or rejected value.
	logText := logs.String()
	for _, forbidden := range []string{"203.0.113.", "127.0.0.1", "SecretUA", secretIP, created.DeleteToken} {
		if strings.Contains(logText, forbidden) {
			t.Errorf("log leaked forbidden string %q:\n%s", forbidden, logText)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(logText), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Errorf("log line not valid JSON: %q (%v)", line, err)
		}
	}
}

func TestRateLimit429FreshServer(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	st, err := share.OpenStore(share.StoreConfig{
		DataDir:     t.TempDir(),
		MinFree:     0,
		MaxStore:    0,
		FreeBytesFn: func(string) (uint64, error) { return 50 << 30, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(ServerConfig{
		Store:      st,
		Limiter:    share.NewLimiterWithClock(func() time.Time { return now }),
		PublicURL:  "http://127.0.0.1:9999",
		TrustProxy: "127.0.0.1",
		LogWriter:  io.Discard,
	})
	h := srv.Handler()
	body, _ := json.Marshal(share.Request{Schema: share.SchemaV1, Card: loadPi5Fixture(t)})

	// 3 burst creates succeed; 4th returns 429 with Retry-After.
	for i := range 3 {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/cards", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "127.0.0.1:40000"
		req.Header.Set("X-Real-IP", "203.0.113.55")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("burst %d got %d", i+1, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/cards", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:40000"
	req.Header.Set("X-Real-IP", "203.0.113.55")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("4th create want 429 + Retry-After, got %d hdr=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
}

func TestCLIAdminVersionHelpAndByteSize(t *testing.T) {
	var out, errB bytes.Buffer
	if code := run([]string{"version"}, &out, &errB); code != 0 || !strings.HasPrefix(out.String(), "stocky-share ") {
		t.Fatalf("version: code=%d out=%q", code, out.String())
	}
	out.Reset()
	if code := run([]string{"--help"}, &out, &errB); code != 0 || !strings.Contains(out.String(), "Erling Wulf Weinreich (0xWulf) · dev@0xwulf.dev") {
		t.Fatalf("help missing attribution: code=%d out=%q", code, out.String())
	}

	// Admin ls / stats / rm against a temp data-dir.
	dir := t.TempDir()
	st, err := share.OpenStore(share.StoreConfig{
		DataDir:     dir,
		FreeBytesFn: func(string) (uint64, error) { return 10 << 30, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := share.GenerateID()
	_, hash, _ := share.GenerateDeleteToken()
	if err := st.Save(share.CardMeta{ID: id, CreatedAt: "2026-12-07T00:00:00Z", TokenSHA256: hash, Theme: "midnight", Size: "og", Version: "1.0.0"}, []byte("png"), []byte("html")); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errB.Reset()
	if code := run([]string{"admin", "ls", "--data-dir", dir}, &out, &errB); code != 0 || !strings.Contains(out.String(), id) {
		t.Fatalf("admin ls: code=%d out=%q err=%q", code, out.String(), errB.String())
	}
	out.Reset()
	if code := run([]string{"admin", "stats", "--data-dir", dir}, &out, &errB); code != 0 || !strings.Contains(out.String(), "cards: 1") {
		t.Fatalf("admin stats: code=%d out=%q", code, out.String())
	}
	out.Reset()
	if code := run([]string{"admin", "rm", "--data-dir", dir, id}, &out, &errB); code != 0 || !strings.Contains(out.String(), "removed "+id) {
		t.Fatalf("admin rm: code=%d out=%q err=%q", code, out.String(), errB.String())
	}

	if v, err := parseByteSize("5GiB"); err != nil || v != 5<<30 {
		t.Errorf("parseByteSize(5GiB) = %d, %v", v, err)
	}
	if v, err := parseByteSize("20GiB"); err != nil || v != 20<<30 {
		t.Errorf("parseByteSize(20GiB) = %d, %v", v, err)
	}
	if _, err := parseByteSize("bogus"); err == nil {
		t.Error("parseByteSize(bogus) expected error")
	}
}
