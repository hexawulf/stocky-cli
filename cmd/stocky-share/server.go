package main

import (
	"cmp"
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
	logMu      sync.Mutex
	logW       io.Writer
}

// NewServer constructs a configured Server.
func NewServer(cfg ServerConfig) *Server {
	if cfg.Limiter == nil {
		cfg.Limiter = share.NewLimiter()
	}
	conc := cfg.Concurrency
	if conc <= 0 {
		conc = min(max(1, runtime.NumCPU()), 2)
	}
	if cfg.LogWriter == nil {
		cfg.LogWriter = io.Discard
	}
	return &Server{
		store:      cfg.Store,
		limiter:    cfg.Limiter,
		publicURL:  cmp.Or(strings.TrimRight(cfg.PublicURL, "/"), share.DefaultPublicURL),
		trustProxy: cfg.TrustProxy,
		version:    cmp.Or(cfg.Version, version),
		devStatic:  cfg.DevStatic,
		renderSem:  make(chan struct{}, conc),
		logW:       cfg.LogWriter,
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
	b, err := json.Marshal(logEntry{
		TS: time.Now().UTC().Format(time.RFC3339), Event: event, ID: id,
		Status: status, DurationMS: dur.Milliseconds(), RenderMS: renderDur.Milliseconds(),
	})
	if err != nil {
		return
	}
	s.logMu.Lock()
	_, _ = s.logW.Write(append(b, '\n'))
	s.logMu.Unlock()
}

func (s *Server) fail(w http.ResponseWriter, event, id string, apiErr *share.APIError, start time.Time, renderDur time.Duration) {
	share.WriteError(w, apiErr)
	s.log(event, id, apiErr.Status, time.Since(start), renderDur)
}

func (s *Server) failMsg(w http.ResponseWriter, event, id string, status int, code, msg string, start time.Time, renderDur time.Duration) {
	s.fail(w, event, id, share.NewAPIError(status, code, msg, ""), start, renderDur)
}

func (s *Server) rejectMethod(w http.ResponseWriter, allow, event string, start time.Time) {
	w.Header().Set("Allow", allow)
	s.failMsg(w, event, "", http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", start, 0)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if r.Method != http.MethodGet {
		s.rejectMethod(w, http.MethodGet, "health", start)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.version})
	s.log("health", "", http.StatusOK, time.Since(start), 0)
}

func (s *Server) handleCreateCard(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if r.Method != http.MethodPost {
		s.rejectMethod(w, http.MethodPost, "card_create", start)
		return
	}
	if err := share.ValidateContentType(r.Header.Get("Content-Type")); err != nil {
		s.failMsg(w, "card_create", "", http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json", start, 0)
		return
	}
	if ok, retry := s.limiter.AllowCreate(share.ClientIP(r, s.trustProxy)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(retry.Seconds()))))
		s.failMsg(w, "card_create", "", http.StatusTooManyRequests, "rate_limited", "rate limit exceeded; retry later", start, 0)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, share.MaxBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			s.failMsg(w, "card_create", "", http.StatusRequestEntityTooLarge, "too_large", "request body exceeds 64 KiB limit", start, 0)
			return
		}
		s.failMsg(w, "card_create", "", http.StatusBadRequest, "bad_request", "could not read request body", start, 0)
		return
	}
	dec, apiErr := share.DecodeAndValidate(body, s.version)
	if apiErr != nil {
		s.fail(w, "card_create", "", apiErr, start, 0)
		return
	}
	if err := s.store.CheckStorage(0); err != nil {
		if errors.Is(err, share.ErrStorageFull) {
			s.failMsg(w, "card_create", "", http.StatusServiceUnavailable, "storage_full", "share storage is currently full", start, 0)
			return
		}
		s.failMsg(w, "card_create", "", http.StatusInternalServerError, "internal", "storage check failed", start, 0)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	select {
	case s.renderSem <- struct{}{}:
		defer func() { <-s.renderSem }()
	case <-ctx.Done():
		s.failMsg(w, "card_create", "", http.StatusServiceUnavailable, "internal", "server busy; try again", start, 0)
		return
	}

	renderStart := time.Now()
	img, _, err := render.Card(dec.Snapshot, dec.RenderOpts)
	if err != nil {
		s.failMsg(w, "card_create", "", http.StatusInternalServerError, "internal", "failed to render card", start, time.Since(renderStart))
		return
	}
	pngBytes, err := render.EncodePNG(img)
	renderDur := time.Since(renderStart)
	if err != nil {
		s.failMsg(w, "card_create", "", http.StatusInternalServerError, "internal", "failed to encode PNG", start, renderDur)
		return
	}
	if ctx.Err() != nil {
		s.failMsg(w, "card_create", "", http.StatusServiceUnavailable, "internal", "request timed out", start, renderDur)
		return
	}

	resp, saveErr := s.persistCard(dec, pngBytes, img.Bounds().Dx(), img.Bounds().Dy())
	if saveErr != nil {
		s.fail(w, "card_create", "", saveErr, start, renderDur)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
	s.log("card_create", resp.ID, http.StatusCreated, time.Since(start), renderDur)
}

func (s *Server) persistCard(dec *share.DecodedRequest, pngBytes []byte, pxW, pxH int) (share.CreateResponse, *share.APIError) {
	now := time.Now().UTC()
	createdAt, createdDate := now.Format(time.RFC3339), now.Format("2006-01-02")
	tok, tokHash, err := share.GenerateDeleteToken()
	if err != nil {
		return share.CreateResponse{}, share.NewAPIError(http.StatusInternalServerError, "internal", "failed to generate token", "")
	}
	for range 5 {
		cand, err := share.GenerateID()
		if err != nil {
			return share.CreateResponse{}, share.NewAPIError(http.StatusInternalServerError, "internal", "failed to generate id", "")
		}
		htmlBytes, err := share.RenderPage(share.BuildPageData(cand, dec.Snapshot, dec.Options, s.publicURL, pxW, pxH, createdDate))
		if err != nil {
			return share.CreateResponse{}, share.NewAPIError(http.StatusInternalServerError, "internal", "failed to render page", "")
		}
		meta := share.CardMeta{
			ID: cand, CreatedAt: createdAt, TokenSHA256: tokHash,
			Theme: dec.Options.Theme, Size: dec.Options.Size, Version: s.version,
		}
		err = s.store.Save(meta, pngBytes, htmlBytes)
		if errors.Is(err, share.ErrIDExists) {
			continue
		}
		if errors.Is(err, share.ErrStorageFull) {
			return share.CreateResponse{}, share.NewAPIError(http.StatusServiceUnavailable, "storage_full", "share storage is currently full", "")
		}
		if err != nil {
			return share.CreateResponse{}, share.NewAPIError(http.StatusInternalServerError, "internal", "failed to save card", "")
		}
		return share.CreateResponse{
			ID: cand, URL: s.publicURL + "/c/" + cand, Image: s.publicURL + "/c/" + cand + ".png",
			DeleteToken: tok, CreatedAt: createdAt,
		}, nil
	}
	return share.CreateResponse{}, share.NewAPIError(http.StatusInternalServerError, "internal", "could not allocate card id", "")
}

func (s *Server) handleCardByID(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if r.Method != http.MethodDelete {
		s.rejectMethod(w, http.MethodDelete, "card_delete", start)
		return
	}
	if ok, retry := s.limiter.AllowDelete(share.ClientIP(r, s.trustProxy)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(retry.Seconds()))))
		s.failMsg(w, "card_delete", "", http.StatusTooManyRequests, "rate_limited", "rate limit exceeded; retry later", start, 0)
		return
	}
	id := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v1/cards/")
	if !share.ValidID(id) {
		s.failMsg(w, "card_delete", "", http.StatusNotFound, "not_found", "card not found", start, 0)
		return
	}
	deleted, err := s.store.Delete(id, bearerToken(r.Header.Get("Authorization")))
	if err != nil {
		s.failMsg(w, "card_delete", id, http.StatusInternalServerError, "internal", "failed to delete card", start, 0)
		return
	}
	if !deleted {
		s.failMsg(w, "card_delete", id, http.StatusNotFound, "not_found", "card not found", start, 0)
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
	id, isPNG := strings.CutSuffix(name, ".png")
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
