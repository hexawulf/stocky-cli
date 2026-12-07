// Package share implements the stocky.share/1 protocol, validation, storage,
// rate limiting, and HTML page generation for shared spec cards.
package share

import (
	"encoding/json"
	"net/http"

	"github.com/hexawulf/stocky-cli/internal/render"
	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

const (
	// SchemaV1 is the versioned identifier for share upload requests.
	SchemaV1 = "stocky.share/1"
	// MaxBodyBytes caps POST /api/v1/cards request bodies at 64 KiB.
	MaxBodyBytes = 64 << 10
	// MaxTitleRunes caps custom card titles on shared cards.
	MaxTitleRunes = 80
	// MaxFooterRunes caps custom card footers on shared cards.
	MaxFooterRunes = render.MaxFooterRunes
	// FixedScale is the HiDPI scale factor enforced by the share server.
	FixedScale = 2
	// DefaultMinFreeBytes is the default minimum free disk space (5 GiB).
	DefaultMinFreeBytes uint64 = 5 << 30
	// DefaultMaxStoreBytes is the default maximum total store size (20 GiB).
	DefaultMaxStoreBytes uint64 = 20 << 30
	// DefaultPublicURL is the default canonical public base URL.
	DefaultPublicURL = "https://linux-machine.com"
)

// AllowedSizes lists the card size presets accepted by the share service.
var AllowedSizes = map[string]bool{
	"og":     true,
	"square": true,
	"hd":     true,
	"wide":   true,
}

// AllowedFieldKeys lists the documented --hide / --only field keys.
var AllowedFieldKeys = map[string]bool{
	"cpu":            true,
	"gpu":            true,
	"os":             true,
	"kernel":         true,
	"display":        true,
	"desktop":        true,
	"shell":          true,
	"terminal":       true,
	"packages":       true,
	"init":           true,
	"board":          true,
	"load":           true,
	"memory":         true,
	"swap":           true,
	"disk":           true,
	"temperature":    true,
	"battery":        true,
	"uptime":         true,
	"virtualization": true,
}

// Request is the POST /api/v1/cards JSON payload (stocky.share/1).
type Request struct {
	Schema  string          `json:"schema"`
	Card    json.RawMessage `json:"card"`
	Options Options         `json:"options"`
}

// Options holds the client-selected rendering options for a shared card.
type Options struct {
	Theme  string   `json:"theme,omitempty"`
	Size   string   `json:"size,omitempty"`
	Accent string   `json:"accent,omitempty"`
	Title  string   `json:"title,omitempty"`
	Footer string   `json:"footer,omitempty"`
	Hide   []string `json:"hide,omitempty"`
	Only   []string `json:"only,omitempty"`
}

// CreateResponse is returned on HTTP 201 from POST /api/v1/cards.
type CreateResponse struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Image       string `json:"image"`
	DeleteToken string `json:"deleteToken"`
	CreatedAt   string `json:"createdAt"`
}

// ErrorResponse wraps a structured API error.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail carries the machine-readable code, message, and optional field name.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

// APIError is an error carrying an HTTP status code and structured ErrorDetail.
type APIError struct {
	Status int
	Detail ErrorDetail
}

// Error implements error without exposing rejected user values.
func (e *APIError) Error() string {
	if e.Detail.Field != "" {
		return e.Detail.Code + " (" + e.Detail.Field + "): " + e.Detail.Message
	}
	return e.Detail.Code + ": " + e.Detail.Message
}

// NewAPIError constructs an APIError.
func NewAPIError(status int, code, message, field string) *APIError {
	return &APIError{
		Status: status,
		Detail: ErrorDetail{Code: code, Message: message, Field: field},
	}
}

// WriteError writes an ErrorResponse JSON payload with no CORS headers.
func WriteError(w http.ResponseWriter, err *APIError) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(err.Status)
	_ = json.NewEncoder(w).Encode(ErrorResponse{Error: err.Detail})
}

// DecodedRequest is a validated share request ready for rendering.
type DecodedRequest struct {
	Snapshot   *snapshot.Snapshot
	Options    Options
	RenderOpts render.Options
	Width      int
	Height     int
}

// CardMeta is the on-disk metadata stored in meta/<id>.json (0600).
type CardMeta struct {
	ID          string `json:"id"`
	CreatedAt   string `json:"createdAt"`
	TokenSHA256 string `json:"tokenSha256"`
	Theme       string `json:"theme"`
	Size        string `json:"size"`
	Version     string `json:"version"`
	Bytes       int64  `json:"bytes"`
}
