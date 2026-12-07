package snapshot

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyntheticSnapshotsAllValidAndClean(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "snapshots")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	if len(entries) < 10 {
		t.Fatalf("expected >= 10 synthetic snapshots, got %d", len(entries))
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		t.Run(e.Name(), func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			snap, err := Parse(raw, false)
			if err != nil {
				t.Fatalf("Parse(%s): %v", e.Name(), err)
			}
			if snap.Hostname != "" {
				t.Errorf("fixture %s has non-empty hostname %q", e.Name(), snap.Hostname)
			}
		})
	}
}

func TestStockyDiscoveryFixturesImportAndRedaction(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "stocky-discovery")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}

	validCount := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		t.Run(e.Name(), func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if e.Name() == "invalid-json.json" {
				_, err := Parse(raw, false)
				var ie *InputError
				if !errors.As(err, &ie) {
					t.Fatalf("expected InputError for invalid-json.json, got %T (%v)", err, err)
				}
				return
			}

			// Extract every sensitive field from raw discovery fixture to verify NONE leak.
			var rawDoc struct {
				Host struct {
					Hostname      string `json:"hostname"`
					MachineIDHash string `json:"machineIdHash"`
				} `json:"host"`
				Items []struct {
					Serial string `json:"serial"`
				} `json:"items"`
			}
			if err := json.Unmarshal(raw, &rawDoc); err != nil {
				t.Fatalf("unmarshal raw discovery: %v", err)
			}

			snap, err := Parse(raw, false)
			if err != nil {
				t.Fatalf("Parse(%s) failed: %v", e.Name(), err)
			}
			validCount++
			out, err := snap.MarshalJSONIndent()
			if err != nil {
				t.Fatalf("MarshalJSONIndent(%s): %v", e.Name(), err)
			}
			outStr := string(out)

			// Verify hostname, machineIdHash, and every item serial never reach stocky.card/1.
			if rawDoc.Host.Hostname != "" && strings.Contains(outStr, rawDoc.Host.Hostname) {
				t.Errorf("%s leaked hostname %q into output", e.Name(), rawDoc.Host.Hostname)
			}
			if rawDoc.Host.MachineIDHash != "" && strings.Contains(outStr, rawDoc.Host.MachineIDHash) {
				t.Errorf("%s leaked machineIdHash into output", e.Name())
			}
			for _, it := range rawDoc.Items {
				if len(it.Serial) >= 6 && strings.Contains(outStr, it.Serial) {
					t.Errorf("%s leaked serial/MAC %q into output", e.Name(), it.Serial)
				}
			}
		})
	}
	if validCount != 11 {
		t.Fatalf("expected 11 valid Stocky discovery fixtures, got %d", validCount)
	}
}
