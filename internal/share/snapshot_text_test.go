package share

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shareBody wraps a stocky.card/1 object (as a generic map) in a stocky.share/1 request.
func shareBody(t *testing.T, card map[string]any) []byte {
	t.Helper()
	raw, err := json.Marshal(card)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(Request{Schema: SchemaV1, Card: raw})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func loadFixture(t *testing.T, name string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "snapshots", name))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// Every real-world fixture must still be accepted: the domain check may not
// reject genuine hardware, OS or desktop strings.
func TestSnapshotTextFixturesAccepted(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "snapshots", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures found: %v", err)
	}
	for _, f := range files {
		if _, apiErr := DecodeAndValidate(shareBody(t, loadFixture(t, filepath.Base(f))), "1.0.0"); apiErr != nil {
			t.Errorf("%s: rejected: %+v", filepath.Base(f), apiErr.Detail)
		}
	}
}

// The share page uses snapshot strings (model, OS, CPU) as its <title>,
// og:title and description, and the card PNG shows every displayed field, so
// URLs and domain names must be rejected there exactly like options.title.
func TestSnapshotTextRejectsURLsAndDomains(t *testing.T) {
	const spam = "Buy now at evil-pills.com"
	cases := []struct {
		field string
		set   func(m map[string]any)
	}{
		{"card.model", func(m map[string]any) { m["model"] = spam }},
		{"card.vendor", func(m map[string]any) { m["vendor"] = "see https://evil.example" }},
		{"card.os.pretty", func(m map[string]any) { m["os"].(map[string]any)["pretty"] = spam }},
		{"card.cpuSummary.model", func(m map[string]any) { m["cpuSummary"].(map[string]any)["model"] = "www.evil-pills" }},
		{"card.gpus[0].name", func(m map[string]any) { m["gpus"] = []any{map[string]any{"name": spam}} }},
		{"card.terminal", func(m map[string]any) { m["terminal"] = "evil-pills.com.app" }},
		{"card.packages[0].manager", func(m map[string]any) {
			m["packages"] = []any{map[string]any{"manager": "evil-pills.shop", "count": 1}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.field, func(t *testing.T) {
			m := loadFixture(t, "desktop.json")
			tc.set(m)
			_, apiErr := DecodeAndValidate(shareBody(t, m), "1.0.0")
			if apiErr == nil {
				t.Fatalf("accepted a URL/domain in %s", tc.field)
			}
			if apiErr.Status != http.StatusUnprocessableEntity || apiErr.Detail.Field != tc.field {
				t.Fatalf("got %d field=%q, want 422 field=%q", apiErr.Status, apiErr.Detail.Field, tc.field)
			}
			if strings.Contains(apiErr.Detail.Message, "evil") {
				t.Fatalf("error echoes the rejected value: %q", apiErr.Detail.Message)
			}
		})
	}
}

// macOS reports TERM_PROGRAM=iTerm.app; that is a terminal, not a domain.
func TestSnapshotTextTerminalAppSuffix(t *testing.T) {
	m := loadFixture(t, "macbook.json")
	m["terminal"] = "iTerm.app"
	dec, apiErr := DecodeAndValidate(shareBody(t, m), "1.0.0")
	if apiErr != nil {
		t.Fatalf("iTerm.app rejected: %+v", apiErr.Detail)
	}
	if dec.Snapshot.Terminal != "iTerm" {
		t.Fatalf("terminal = %q, want iTerm", dec.Snapshot.Terminal)
	}
}
