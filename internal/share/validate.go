package share

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/hexawulf/stocky-cli/internal/privacy"
	"github.com/hexawulf/stocky-cli/internal/render"
	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

var (
	// reDomainToken matches a host.tld token where tld is 2-24 ASCII letters.
	reDomainToken = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_-])([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*\.([a-z]{2,24}))(?:$|[^a-z0-9_-])`)
	// reSafeFieldName validates extracted field names so rejected values can never leak.
	reSafeFieldName = regexp.MustCompile(`^[a-zA-Z0-9_.\[\]]{1,64}$`)
)

// ValidateContentType checks that the request Content-Type media type is application/json.
func ValidateContentType(header string) error {
	if strings.TrimSpace(header) == "" {
		return errors.New("missing Content-Type")
	}
	mediaType, _, err := mime.ParseMediaType(header)
	if err != nil || !strings.EqualFold(mediaType, "application/json") {
		return errors.New("Content-Type must be application/json")
	}
	return nil
}

// ValidateNoURLOrDomain rejects strings containing a URL scheme ("//"),
// "www.", or a domain-like "name.tld" token (2-24 letter TLD).
func ValidateNoURLOrDomain(s string) error {
	if s == "" {
		return nil
	}
	low := strings.ToLower(s)
	if strings.Contains(low, "://") {
		return errors.New("must not contain a URL")
	}
	if strings.Contains(low, "www.") {
		return errors.New("must not contain a web address")
	}
	if reDomainToken.MatchString(s) {
		return errors.New("must not contain a domain name")
	}
	return nil
}

// DecodeAndValidate decodes a stocky.share/1 JSON body (<= 64 KiB), drops any
// hostname, re-runs fail-closed privacy validation, and checks every option
// against strict allow-lists. Rejected user values are never echoed in errors.
func DecodeAndValidate(body []byte, version string) (*DecodedRequest, *APIError) {
	if len(body) > MaxBodyBytes {
		return nil, NewAPIError(http.StatusRequestEntityTooLarge, "too_large", "request body exceeds 64 KiB limit", "")
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, NewAPIError(http.StatusBadRequest, "bad_request", "request body must be a single JSON object", "")
	}

	var req Request
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return nil, NewAPIError(http.StatusBadRequest, "bad_request", "invalid JSON payload or unknown field", "")
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, NewAPIError(http.StatusBadRequest, "bad_request", "request body must contain a single JSON object", "")
	}

	if req.Schema != SchemaV1 {
		return nil, NewAPIError(http.StatusBadRequest, "bad_request", "unsupported share schema", "schema")
	}
	cardRaw := bytes.TrimSpace(req.Card)
	if len(cardRaw) == 0 || cardRaw[0] != '{' {
		return nil, NewAPIError(http.StatusBadRequest, "bad_request", "card must be a JSON object", "card")
	}

	var cardProbe struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(cardRaw, &cardProbe); err != nil || cardProbe.Schema != snapshot.SchemaV1 {
		return nil, NewAPIError(http.StatusBadRequest, "bad_request", "card schema must be stocky.card/1", "card.schema")
	}

	// Parse with showHostname=false so hostname is always dropped.
	snap, err := snapshot.Parse(cardRaw, false)
	if err != nil {
		var pe *snapshot.PrivacyError
		if errors.As(err, &pe) {
			field := extractPrivacyField(pe)
			return nil, NewAPIError(http.StatusUnprocessableEntity, "privacy_violation", "field failed privacy validation", field)
		}
		return nil, NewAPIError(http.StatusBadRequest, "bad_request", "invalid card snapshot", "card")
	}
	snap.Hostname = ""

	opts, renderOpts, w, h, apiErr := ValidateOptions(req.Options, version)
	if apiErr != nil {
		return nil, apiErr
	}

	return &DecodedRequest{
		Snapshot:   snap,
		Options:    opts,
		RenderOpts: renderOpts,
		Width:      w,
		Height:     h,
	}, nil
}

// ValidateOptions validates share render options against allow-lists, privacy rules,
// and URL/domain restrictions.
func ValidateOptions(in Options, version string) (Options, render.Options, int, int, *APIError) {
	out := in
	out.Theme = strings.ToLower(strings.TrimSpace(out.Theme))
	if out.Theme == "" {
		out.Theme = "midnight"
	}
	if _, ok := render.GetTheme(out.Theme); !ok {
		return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", "unsupported theme", "options.theme")
	}

	out.Size = strings.ToLower(strings.TrimSpace(out.Size))
	if out.Size == "" {
		out.Size = "og"
	}
	if !AllowedSizes[out.Size] {
		return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", "unsupported size preset", "options.size")
	}
	w, h, err := render.ParseSize(out.Size)
	if err != nil {
		return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", "unsupported size preset", "options.size")
	}

	out.Accent = strings.TrimSpace(out.Accent)
	if out.Accent == "" || strings.EqualFold(out.Accent, "auto") {
		out.Accent = "auto"
	} else {
		if !strings.HasPrefix(out.Accent, "#") {
			return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", "accent must be auto or #RRGGBB", "options.accent")
		}
		if _, err := render.ParseHexColor(out.Accent); err != nil {
			return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", "accent must be auto or #RRGGBB", "options.accent")
		}
	}

	out.Title = strings.TrimSpace(out.Title)
	if utf8.RuneCountInString(out.Title) > MaxTitleRunes {
		return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", fmt.Sprintf("title exceeds %d characters", MaxTitleRunes), "options.title")
	}
	if err := privacy.ValidateString("options.title", out.Title); err != nil {
		return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "privacy_violation", "field failed privacy validation", "options.title")
	}
	if err := ValidateNoURLOrDomain(out.Title); err != nil {
		return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", "title must not contain URLs or domain names", "options.title")
	}

	out.Footer = strings.TrimSpace(out.Footer)
	if utf8.RuneCountInString(out.Footer) > MaxFooterRunes {
		return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", fmt.Sprintf("footer exceeds %d characters", MaxFooterRunes), "options.footer")
	}
	if err := privacy.ValidateString("options.footer", out.Footer); err != nil {
		return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "privacy_violation", "field failed privacy validation", "options.footer")
	}
	if err := ValidateNoURLOrDomain(out.Footer); err != nil {
		return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", "footer must not contain URLs or domain names", "options.footer")
	}

	hideSet, hideClean, apiErr := validateFieldList("options.hide", out.Hide)
	if apiErr != nil {
		return Options{}, render.Options{}, 0, 0, apiErr
	}
	onlySet, onlyClean, apiErr := validateFieldList("options.only", out.Only)
	if apiErr != nil {
		return Options{}, render.Options{}, 0, 0, apiErr
	}
	out.Hide = hideClean
	out.Only = onlyClean

	rOpts := render.Options{
		Width:   w,
		Height:  h,
		Scale:   FixedScale,
		Theme:   out.Theme,
		Accent:  out.Accent,
		Title:   out.Title,
		Footer:  out.Footer,
		Version: version,
		Hide:    hideSet,
		Only:    onlySet,
	}
	return out, rOpts, w, h, nil
}

func validateFieldList(fieldName string, keys []string) (map[string]bool, []string, *APIError) {
	if len(keys) == 0 {
		return nil, nil, nil
	}
	if len(keys) > len(AllowedFieldKeys) {
		return nil, nil, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", "too many field keys", fieldName)
	}
	set := make(map[string]bool, len(keys))
	clean := make([]string, 0, len(keys))
	for _, raw := range keys {
		k := strings.ToLower(strings.TrimSpace(raw))
		if !AllowedFieldKeys[k] {
			return nil, nil, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", "unknown field key", fieldName)
		}
		if !set[k] {
			set[k] = true
			clean = append(clean, k)
		}
	}
	return set, clean, nil
}

// extractPrivacyField returns only the field name from a snapshot.PrivacyError,
// never echoing the rejected value.
func extractPrivacyField(err error) string {
	if err == nil {
		return "card"
	}
	msg := err.Error()
	const pfx = "privacy violation in "
	if strings.HasPrefix(msg, pfx) {
		rest := strings.TrimPrefix(msg, pfx)
		if idx := strings.IndexByte(rest, ':'); idx > 0 {
			cand := rest[:idx]
			if reSafeFieldName.MatchString(cand) {
				return "card." + cand
			}
		}
	}
	if strings.HasPrefix(msg, "collectedAt ") {
		return "card.collectedAt"
	}
	return "card"
}
