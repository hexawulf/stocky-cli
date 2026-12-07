//go:build darwin

package collect

import (
	"context"
	"testing"
)

func TestParseMacDisplaysJSON(t *testing.T) {
	sample := []byte(`{"SPDisplaysDataType":[{"sppci_model":"Apple M4 Pro","spdisplays_ndrvs":[{"_spdisplays_pixels":"3024 x 1964"}]}]}`)
	gpus, disps := parseMacDisplaysJSON(sample)
	if len(gpus) != 1 || gpus[0].Name != "Apple M4 Pro" {
		t.Fatalf("gpus = %+v", gpus)
	}
	if len(disps) != 1 || disps[0].Resolution != "3024x1964" {
		t.Fatalf("displays = %+v", disps)
	}
}

func TestCollectDarwinSmoke(t *testing.T) {
	snap, _, err := Collect(context.Background(), Options{Version: "0.1.0", NoProbes: true})
	if err != nil {
		t.Fatalf("Collect darwin: %v", err)
	}
	if snap.OS == nil || snap.OS.ID != "macos" {
		t.Errorf("os = %+v", snap.OS)
	}
}
