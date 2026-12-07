//go:build linux

package collect

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSyntheticFleetFSTrees(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "fs")
	cases := []struct {
		name      string
		wantOSID  string
		wantArch  string
		wantModel string
		minFields int
	}{
		{"pi5", "ubuntu", "aarch64", "Raspberry Pi 5", 10},
		{"pizero", "raspbian", "armv7l", "Raspberry Pi Zero 2 W", 10},
		{"nas", "dsm", "x86_64", "Synology DS423+", 9},
		{"laptop", "arch", "x86_64", "ThinkPad", 12},
		{"desktop", "fedora", "x86_64", "MS-7D75", 11},
		{"vps", "debian", "x86_64", "", 8},
	}

	fixedNow := func() time.Time { return time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC) }
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(base, tc.name)
			snap, _, err := Collect(context.Background(), Options{
				Version:  "0.1.0",
				RootFS:   os.DirFS(dir),
				NoProbes: true,
				Now:      fixedNow,
				LookupEnv: func(k string) string {
					if tc.name == "laptop" {
						switch k {
						case "XDG_CURRENT_DESKTOP":
							return "Hyprland"
						case "XDG_SESSION_TYPE":
							return "wayland"
						case "SHELL":
							return "/usr/bin/zsh"
						case "TERM_PROGRAM":
							return "Ghostty"
						}
					}
					if tc.name == "desktop" {
						switch k {
						case "XDG_CURRENT_DESKTOP":
							return "GNOME"
						case "XDG_SESSION_TYPE":
							return "wayland"
						}
					}
					return ""
				},
			})
			if err != nil {
				t.Fatalf("Collect(%s): %v", tc.name, err)
			}
			if snap.OS == nil || snap.OS.ID != tc.wantOSID {
				t.Errorf("os = %+v, want id %q", snap.OS, tc.wantOSID)
			}
			if snap.Platform != tc.wantArch {
				t.Errorf("platform = %q, want %q", snap.Platform, tc.wantArch)
			}
			if tc.wantModel != "" && !strings.Contains(snap.Model, tc.wantModel) {
				t.Errorf("model = %q, want substring %q", snap.Model, tc.wantModel)
			}
			if err := snap.Validate(); err != nil {
				t.Errorf("Validate failed: %v", err)
			}

			// Count populated fields.
			fields := 0
			if snap.Model != "" {
				fields++
			}
			if snap.OS != nil {
				fields++
				if snap.OS.Kernel != "" {
					fields++
				}
			}
			if snap.Platform != "" {
				fields++
			}
			if snap.UptimeSeconds > 0 {
				fields++
			}
			if snap.CPUSummary != nil {
				fields++
			}
			if len(snap.GPUs) > 0 {
				fields++
			}
			if snap.MemorySummary != nil {
				fields++
			}
			if snap.Disk != nil {
				fields++
			}
			if len(snap.Displays) > 0 {
				fields++
			}
			if snap.Desktop != nil {
				fields++
			}
			if snap.Init != "" {
				fields++
			}
			if len(snap.Packages) > 0 {
				fields++
			}
			if snap.TemperatureC != nil {
				fields++
			}
			if snap.Battery != nil {
				fields++
			}
			if len(snap.Load) > 0 {
				fields++
			}
			if fields < tc.minFields {
				t.Errorf("%s populated %d fields, want >= %d", tc.name, fields, tc.minFields)
			}
		})
	}
}
