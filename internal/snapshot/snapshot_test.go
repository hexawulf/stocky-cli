package snapshot

import (
	"errors"
	"strings"
	"testing"
)

func TestParseCardV1PrivacyFailClosed(t *testing.T) {
	valid := `{"schema":"stocky.card/1","collector":"stocky-cli 0.1.0","collectedAt":"2026-12-07","model":"ThinkPad X1","os":{"name":"Arch Linux","pretty":"Arch Linux","kernel":"6.12.1"},"platform":"x86_64"}`
	snap, err := Parse([]byte(valid), false)
	if err != nil {
		t.Fatalf("Parse valid failed: %v", err)
	}
	if snap.Model != "ThinkPad X1" || snap.OS.Name != "Arch Linux" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// Crafted leak in os.pretty must fail closed with PrivacyError.
	leak := `{"schema":"stocky.card/1","collector":"stocky-cli 0.1.0","collectedAt":"2026-12-07","os":{"pretty":"Ubuntu 198.51.100.10"}}`
	_, err = Parse([]byte(leak), false)
	var pe *PrivacyError
	if !errors.As(err, &pe) {
		t.Fatalf("expected PrivacyError for IP leak, got %T (%v)", err, err)
	}

	// Time-of-day in collectedAt must fail closed with PrivacyError.
	tsLeak := `{"schema":"stocky.card/1","collector":"stocky-cli 0.1.0","collectedAt":"2026-12-07T08:00:00+08:00"}`
	_, err = Parse([]byte(tsLeak), false)
	if !errors.As(err, &pe) {
		t.Fatalf("expected PrivacyError for timestamp collectedAt, got %T (%v)", err, err)
	}

	// Unknown schema must fail with InputError.
	badSchema := `{"schema":"other/1"}`
	_, err = Parse([]byte(badSchema), false)
	var ie *InputError
	if !errors.As(err, &ie) {
		t.Fatalf("expected InputError for unknown schema, got %T (%v)", err, err)
	}

	// Malformed JSON must fail with InputError.
	_, err = Parse([]byte(`{not json`), false)
	if !errors.As(err, &ie) {
		t.Fatalf("expected InputError for bad JSON, got %T (%v)", err, err)
	}

	// Oversized input must fail with InputError.
	big := make([]byte, MaxInputBytes+1)
	_, err = Parse(big, false)
	if !errors.As(err, &ie) {
		t.Fatalf("expected InputError for oversized input, got %T (%v)", err, err)
	}
}

func TestFromDiscoveryDropsPrivateFields(t *testing.T) {
	raw := `{
		"schema": "stocky.discovery/2",
		"collector": "stocky-collect 2.2.0",
		"collectedAt": "2026-10-05T09:00:00+08:00",
		"host": {
			"hostname": "secret-box",
			"machineIdHash": "sha256:3eb1bd439947eb762998e566ccc2e099c791118b2f40579cc4f7da2b5061b7f9",
			"platform": "aarch64",
			"virtual": false,
			"virtualType": "bare-metal",
			"model": "Raspberry Pi 5 Model B Rev 1.0",
			"os": {"name": "Ubuntu", "version": "26.04", "kernel": "6.12.0"},
			"uptimeSeconds": 86445,
			"cpuSummary": {"model": "Cortex-A76", "physicalCores": 4, "logicalCores": 4, "maxMhz": 2400},
			"memorySummary": {"totalBytes": 8589934592, "swapBytes": 0, "zramBytes": 2147483648},
			"storageSummary": {"totalBytes": 1000204886016, "driveCount": 2}
		},
		"items": [
			{"kind": "system", "vendor": "Raspberry Pi Ltd", "model": "Raspberry Pi 5", "serial": "e4a1b2c3d4e5f607"},
			{"kind": "gpu", "vendor": "NVIDIA", "model": "RTX 4070", "serial": "GPU-1a2b3c4d-5e6f-7a8b-9c0d-1e2f3a4b5c6d", "vramBytes": 12878610432},
			{"kind": "nic", "model": "eth0", "serial": "2c:cf:67:00:00:01"},
			{"kind": "hat", "vendor": "Pimoroni", "model": "NVMe Base", "serial": "3f2504e0-4f89-11d3-9a0c-0305e82c3301"}
		]
	}`

	snap, err := Parse([]byte(raw), false)
	if err != nil {
		t.Fatalf("Parse discovery failed: %v", err)
	}
	if snap.Hostname != "" {
		t.Errorf("hostname leaked without --show-hostname: %q", snap.Hostname)
	}
	if snap.CollectedAt != "2026-10-05" {
		t.Errorf("collectedAt = %q, want 2026-10-05", snap.CollectedAt)
	}
	if snap.UptimeSeconds != 86400 {
		t.Errorf("uptimeSeconds = %d, want 86400 (rounded to minutes)", snap.UptimeSeconds)
	}
	if len(snap.GPUs) != 1 || snap.GPUs[0].Name != "RTX 4070" {
		t.Errorf("gpus = %+v, want 1 RTX 4070", snap.GPUs)
	}
	out, err := snap.MarshalJSONIndent()
	if err != nil {
		t.Fatalf("MarshalJSONIndent: %v", err)
	}
	s := string(out)
	for _, secret := range []string{"secret-box", "3eb1bd43", "e4a1b2c3", "2c:cf:67", "3f2504e0", "GPU-1a2b"} {
		if strings.Contains(s, secret) {
			t.Errorf("output JSON leaked %q:\n%s", secret, s)
		}
	}

	// With showHostname=true, hostname is included.
	snapHost, err := Parse([]byte(raw), true)
	if err != nil {
		t.Fatalf("Parse with showHostname failed: %v", err)
	}
	if snapHost.Hostname != "secret-box" {
		t.Errorf("hostname = %q, want secret-box", snapHost.Hostname)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"schema":"stocky.card/1","collector":"stocky-cli 0.1.0","collectedAt":"2026-12-07"}`))
	f.Add([]byte(`{"schema":"stocky.discovery/1","host":{"platform":"x86_64","virtual":true}}`))
	f.Add([]byte(`{"schema":"stocky.card/1","os":{"pretty":"198.51.100.1"}}`))
	f.Add([]byte(`{invalid`))
	f.Fuzz(func(t *testing.T, data []byte) {
		snap, err := Parse(data, false)
		if err == nil && snap != nil {
			if verr := snap.Validate(); verr != nil {
				t.Fatalf("Parse succeeded but Validate failed: %v", verr)
			}
		}
	})
}
