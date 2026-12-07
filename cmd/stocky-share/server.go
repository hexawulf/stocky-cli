package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hexawulf/stocky-cli/internal/render"
	"github.com/hexawulf/stocky-cli/internal/share"
)

const (
	requestTimeout = 10 * time.Second
	devCSP         = "default-src 'none'; img-src 'self'; style-src 'self'; script-src 'self'; font-src 'self'; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

// ServerConfig configures a Server instance.
type ServerConfig struct {
	Store       *share.Store
	Limiter     *share.Limiter
	PublicURL   string
	TrustProxy  string
	Version     string
	DevStatic   string
	LogWriter   io.Writer
	Concurrency int
}

// Server serves the /api/v1/ endpoints (and optional --dev-static routes for local tests).
type Server struct {
	store      *share.Store
	limiter    *share.Limiter
	publicURL  string
	trustProxy string
	version    string
	devStatic  string
	renderSem  chan struct{}

	logMu sync.Mutex
	logW  io.Writer
}

// NewServer constructs a configured Server.
func NewServer(cfg ServerConfig) *Server {
	lim := cfg.Limiter
	if lim == nil {
		lim = share.NewLimiter()
	}
	conc := cfg.Concurrency
	if conc <= 0 {
		conc = max(1, runtime.NumCPU())
	}
	logW := cfg.LogWriter
	if logW == nil {
		logW = io.Discard
	}
	pub := strings.TrimRight(cfg.PublicURL, "/")
	if pub == "" {
		pub = share.DefaultPublicURL
	}
	ver := cfg.Version
	if ver == "" {
		ver = version
	}
	return &Server{
		store:      cfg.Store,
		limiter:    lim,
		publicURL:  pub,
		trustProxy: cfg.TrustProxy,
		version:    ver,
		devStatic:  cfg.DevStatic,
		renderSem:  make(chan struct{}, conc),
		logW:       logW,
	}
}

// Handler returns the HTTP handler for all API (and optional dev-static) routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/health", s.handleHealth)
	mux.HandleFunc("/api/v1/cards", s.handleCreateCard)
	mux.HandleFunc("/api/v1/cards/", s.handleCardByID)
	if s.devStatic != "" {
		mux.HandleFunc("/c/", s.handleDevCard)
		fs := http.FileServer(http.Dir(s.devStatic))
		mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", devCSP)
			fs.ServeHTTP(w, r)
		}))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := strings.ToLower(r.URL.EscapedPath())
		if strings.Contains(raw, "..") || strings.Contains(raw, "%2e") {
			if strings.HasPrefix(raw, "/api/") {
				share.WriteError(w, share.NewAPIError(http.StatusNotFound, "not_found", "card not found", ""))
				return
			}
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

type logEntry struct {
	TS         string `json:"ts"`
	Event      string `json:"event"`
	ID         string `json:"id,omitempty"`
	Status     int    `json:"status"`
	DurationMS int64  `json:"duration_ms"`
	RenderMS   int64  `json:"render_ms,omitempty"`
}

func (s *Server) log(event, id string, status int, dur, renderDur time.Duration) {
	rec := logEntry{
		TS:         time.Now().UTC().Format(time.RFC3339),
		Event:      event,
		ID:         id,
		Status:     status,
		DurationMS: dur.Milliseconds(),
		RenderMS:   renderDur.Milliseconds(),
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	b = append(b, '\n')
	s.logMu.Lock()
	_, _ = s.logW.Write(b)
	s.logMu.Unlock()
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		share.WriteError(w, share.NewAPIError(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", ""))
		s.log("health", "", http.StatusMethodNotAllowed, time.Since(start), 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"version": s.version,
	})
	s.log("health", "", http.StatusOK, time.Since(start), 0)
}

func (s *Server) handleCreateCard(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		share.WriteError(w, share.NewAPIError(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", ""))
		s.log("card_create", "", http.StatusMethodNotAllowed, time.Since(start), 0)
		return
	}

	if err := share.ValidateContentType(r.Header.Get("Content-Type")); err != nil {
		share.WriteError(w, share.NewAPIError(http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json", ""))
		s.log("card_create", "", http.StatusUnsupportedMediaType, time.Since(start), 0)
		return
	}

	ip := share.ClientIP(r, s.trustProxy)
	if ok, retry := s.limiter.AllowCreate(ip); !ok {
		secs := max(1, int(retry.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		share.WriteError(w, share.NewAPIError(http.StatusTooManyRequests, "rate_limited", "rate limit exceeded; retry later", ""))
		s.log("card_create", "", http.StatusTooManyRequests, time.Since(start), 0)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, share.MaxBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			share.WriteError(w, share.NewAPIError(http.StatusRequestEntityTooLarge, "too_large", "request body exceeds 64 KiB limit", ""))
			s.log("card_create", "", http.StatusRequestEntityTooLarge, time.Since(start), 0)
			return
		}
		share.WriteError(w, share.NewAPIError(http.StatusBadRequest, "bad_request", "could not read request body", ""))
		s.log("card_create", "", http.StatusBadRequest, time.Since(start), 0)
		return
	}

	dec, apiErr := share.DecodeAndValidate(body, s.version)
	if apiErr != nil {
		share.WriteError(w, apiErr)
		s.log("card_create", "", apiErr.Status, time.Since(start), 0)
		return
	}

	if err := s.store.CheckStorage(0); err != nil {
		status, code, msg := http.StatusInternalServerError, "internal", "storage check failed"
		if errors.Is(err, share.ErrStorageFull) {
			status, code, msg = http.StatusServiceUnavailable, "storage_full", "share storage is currently full"
		}
		share.WriteError(w, share.NewAPIError(status, code, msg, ""))
		s.log("card_create", "", status, time.Since(start), 0)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()

	select {
	case s.renderSem <- struct{}{}:
		defer func() { <-s.renderSem }()
	case <-ctx.Done():
		share.WriteError(w, share.NewAPIError(http.StatusServiceUnavailable, "internal", "server busy; try again", ""))
		s.log("card_create", "", http.StatusServiceUnavailable, time.Since(start), 0)
		return
	}

	renderStart := time.Now()
	img, _, err := render.Card(dec.Snapshot, dec.RenderOpts)
	if err != nil {
		share.WriteError(w, share.NewAPIError(http.StatusInternalServerError, "internal", "failed to render card", ""))
		s.log("card_create", "", http.StatusInternalServerError, time.Since(start), time.Since(renderStart))
		return
	}
	pngBytes, err := render.EncodePNG(img)
	renderDur := time.Since(renderStart)
	if err != nil {
		share.WriteError(w, share.NewAPIError(http.StatusInternalServerError, "internal", "failed to encode PNG", ""))
		s.log("card_create", "", http.StatusInternalServerError, time.Since(start), renderDur)
		return
	}
	if ctx.Err() != nil {
		share.WriteError(w, share.NewAPIError(http.StatusServiceUnavailable, "internal", "request timed out", ""))
		s.log("card_create", "", http.StatusServiceUnavailable, time.Since(start), renderDur)
		return
	}

	now := time.Now().UTC()
	createdAt := now.Format(time.RFC3339)
	createdDate := now.Format("2006-01-02")

	tok, tokHash, err := share.GenerateDeleteToken()
	if err != nil {
		share.WriteError(w, share.NewAPIError(http.StatusInternalServerError, "internal", "failed to generate token", ""))
		s.log("card_create", "", http.StatusInternalServerError, time.Since(start), renderDur)
		return
	}

	var id string
	for attempt := range 5 {
		_ = attempt
		cand, gerr := share.GenerateID()
		if gerr != nil {
			share.WriteError(w, share.NewAPIError(http.StatusInternalServerError, "internal", "failed to generate id", ""))
			s.log("card_create", "", http.StatusInternalServerError, time.Since(start), renderDur)
			return
		}
		pageData := share.BuildPageData(cand, dec.Snapshot, dec.Options, s.publicURL, img.Bounds().Dx(), img.Bounds().Dy(), createdDate)
		htmlBytes, perr := share.RenderPage(pageData)
		if perr != nil {
			share.WriteError(w, share.NewAPIError(http.StatusInternalServerError, "internal", "failed to render page", ""))
			s.log("card_create", "", http.StatusInternalServerError, time.Since(start), renderDur)
			return
		}
		meta := share.CardMeta{
			ID:          cand,
			CreatedAt:   createdAt,
			TokenSHA256: tokHash,
			Theme:       dec.Options.Theme,
			Size:        dec.Options.Size,
			Version:     s.version,
		}
		serr := s.store.Save(meta, pngBytes, htmlBytes)
		if errors.Is(serr, share.ErrIDExists) {
			continue
		}
		if errors.Is(serr, share.ErrStorageFull) {
			share.WriteError(w, share.NewAPIError(http.StatusServiceUnavailable, "storage_full", "share storage is currently full", ""))
			s.log("card_create", "", http.StatusServiceUnavailable, time.Since(start), renderDur)
			return
		}
		if serr != nil {
			share.WriteError(w, share.NewAPIError(http.StatusInternalServerError, "internal", "failed to save card", ""))
			s.log("card_create", "", http.StatusInternalServerError, time.Since(start), renderDur)
			return
		}
		id = cand
		break
	}
	if id == "" {
		share.WriteError(w, share.NewAPIError(http.StatusInternalServerError, "internal", "could not allocate card id", ""))
		s.log("card_create", "", http.StatusInternalServerError, time.Since(start), renderDur)
		return
	}

	resp := share.CreateResponse{
		ID:          id,
		URL:         s.publicURL + "/c/" + id,
		Image:       s.publicURL + "/c/" + id + ".png",
		DeleteToken: tok,
		CreatedAt:   createdAt,
	}
	writeJSON(w, http.StatusCreated, resp)
	s.log("card_create", id, http.StatusCreated, time.Since(start), renderDur)
}

func (s *Server) handleCardByID(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if r.Method != http.MethodDelete {
		w.Header().Set("Allow", http.MethodDelete)
		share.WriteError(w, share.NewAPIError(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", ""))
		s.log("card_delete", "", http.StatusMethodNotAllowed, time.Since(start), 0)
		return
	}

	ip := share.ClientIP(r, s.trustProxy)
	if ok, retry := s.limiter.AllowDelete(ip); !ok {
		secs := max(1, int(retry.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		share.WriteError(w, share.NewAPIError(http.StatusTooManyRequests, "rate_limited", "rate limit exceeded; retry later", ""))
		s.log("card_delete", "", http.StatusTooManyRequests, time.Since(start), 0)
		return
	}

	// Reject raw traversal attempts and anything other than exact /api/v1/cards/<valid-id>.
	rawPath := r.URL.EscapedPath()
	id := strings.TrimPrefix(rawPath, "/api/v1/cards/")
	if !share.ValidID(id) {
		share.WriteError(w, share.NewAPIError(http.StatusNotFound, "not_found", "card not found", ""))
		s.log("card_delete", "", http.StatusNotFound, time.Since(start), 0)
		return
	}

	tok := bearerToken(r.Header.Get("Authorization"))
	deleted, err := s.store.Delete(id, tok)
	if err != nil {
		share.WriteError(w, share.NewAPIError(http.StatusInternalServerError, "internal", "failed to delete card", ""))
		s.log("card_delete", id, http.StatusInternalServerError, time.Since(start), 0)
		return
	}
	if !deleted {
		share.WriteError(w, share.NewAPIError(http.StatusNotFound, "not_found", "card not found", ""))
		s.log("card_delete", id, http.StatusNotFound, time.Since(start), 0)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
	s.log("card_delete", id, http.StatusNoContent, time.Since(start), 0)
}

func (s *Server) handleDevCard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.EscapedPath(), "/c/")
	isPNG := strings.HasSuffix(name, ".png")
	id := strings.TrimSuffix(name, ".png")
	if !share.ValidID(id) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Security-Policy", devCSP)
	if isPNG {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("Content-Type", "image/png")
		serveFileOr404(w, r, s.store.CDir(), id+".png")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	serveFileOr404(w, r, s.store.CDir(), id+".html")
}

func serveFileOr404(w http.ResponseWriter, r *http.Request, rootDir, name string) {
	f, err := os.OpenInRoot(rootDir, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}

func bearerToken(hdr string) string {
	fields := strings.Fields(hdr)
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
		return ""
	}
	return fields[1]
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
