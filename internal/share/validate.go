package share

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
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

	// Snapshot strings become the share page <title>, og:title and description
	// and are drawn on the PNG, so they follow the same no-URL/domain rule as
	// options.title. macOS TERM_PROGRAM values end in ".app" (iTerm.app).
	if t := snap.Terminal; len(t) > 4 && strings.EqualFold(t[len(t)-4:], ".app") {
		snap.Terminal = t[:len(t)-4]
	}
	if field := urlOrDomainField(reflect.ValueOf(snap), "card"); field != "" {
		return nil, NewAPIError(http.StatusUnprocessableEntity, "invalid_card", "must not contain URLs or domain names", field)
	}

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
		out.Theme = render.ThemeMidnight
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

	for _, tf := range []struct {
		name, val string
		maxRunes  int
	}{
		{"options.title", strings.TrimSpace(out.Title), MaxTitleRunes},
		{"options.footer", strings.TrimSpace(out.Footer), MaxFooterRunes},
	} {
		if utf8.RuneCountInString(tf.val) > tf.maxRunes {
			return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", fmt.Sprintf("%s exceeds %d characters", tf.name, tf.maxRunes), tf.name)
		}
		if err := privacy.ValidateString(tf.name, tf.val); err != nil {
			return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "privacy_violation", "field failed privacy validation", tf.name)
		}
		if err := ValidateNoURLOrDomain(tf.val); err != nil {
			return Options{}, render.Options{}, 0, 0, NewAPIError(http.StatusUnprocessableEntity, "invalid_option", "must not contain URLs or domain names", tf.name)
		}
	}
	out.Title, out.Footer = strings.TrimSpace(out.Title), strings.TrimSpace(out.Footer)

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

// snapshotMetaFields are never drawn as card text (schema, collector), are
// format-checked by snapshot.Parse (collectedAt) or are always dropped (hostname).
var snapshotMetaFields = map[string]bool{
	"card.schema": true, "card.collector": true, "card.collectedAt": true, "card.hostname": true,
}

// urlOrDomainField walks every string in v and returns the JSON path of the
// first one that fails ValidateNoURLOrDomain, or "". The path is built from
// struct tags and indexes only, so it never contains a user value.
func urlOrDomainField(v reflect.Value, path string) string {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			return urlOrDomainField(v.Elem(), path)
		}
	case reflect.String:
		if !snapshotMetaFields[path] && ValidateNoURLOrDomain(v.String()) != nil {
			return path
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			if f := urlOrDomainField(v.Index(i), fmt.Sprintf("%s[%d]", path, i)); f != "" {
				return f
			}
		}
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
			if name == "" || name == "-" {
				continue
			}
			if f := urlOrDomainField(v.Field(i), path+"."+name); f != "" {
				return f
			}
		}
	}
	return ""
}
