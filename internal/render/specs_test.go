package render

import (
	"testing"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

func TestSpecFormatterHelpers(t *testing.T) {
	cpuCases := []struct {
		name string
		in   *snapshot.CPUInfo
		want string
	}{
		{"nil", nil, ""},
		{"empty_model", &snapshot.CPUInfo{LogicalCores: 4}, ""},
		{"model_only", &snapshot.CPUInfo{Model: "Apple M4"}, "Apple M4"},
		{"equal_cores_and_clock", &snapshot.CPUInfo{Model: "ARM Cortex-A76", PhysicalCores: 4, LogicalCores: 4, MaxMHz: 2400}, "ARM Cortex-A76 · 4C @ 2.4 GHz"},
		{"smt_cores_and_fractional_ghz", &snapshot.CPUInfo{Model: "Ryzen 7", PhysicalCores: 8, LogicalCores: 16, MaxMHz: 5150}, "Ryzen 7 · 8C/16T @ 5.15 GHz"},
		{"whole_ghz", &snapshot.CPUInfo{Model: "Xeon", LogicalCores: 2, MaxMHz: 3000}, "Xeon · 2C @ 3 GHz"},
	}
	for _, tc := range cpuCases {
		t.Run("cpu_"+tc.name, func(t *testing.T) {
			if got := formatCPUSpec(tc.in); got != tc.want {
				t.Errorf("formatCPUSpec = %q, want %q", got, tc.want)
			}
		})
	}

	if got := formatGPUSpec(nil); got != "" {
		t.Errorf("formatGPUSpec(nil) = %q", got)
	}
	if got := formatGPUSpec([]snapshot.GPUInfo{
		{Name: "RTX 4070", VRAMBytes: 12 << 30},
		{Name: "iGPU"},
	}); got != "RTX 4070 (12 GiB) +1" {
		t.Errorf("formatGPUSpec = %q", got)
	}

	if got := formatDisplaySpec([]snapshot.DisplayInfo{
		{Resolution: "3840x2160", RefreshHz: 144},
		{Resolution: "1920x1080"},
	}); got != "3840x2160 @ 144 Hz (+1)" {
		t.Errorf("formatDisplaySpec = %q", got)
	}

	if got := formatDesktopSpec(&snapshot.DesktopInfo{Name: "GNOME", Session: "wayland"}); got != "GNOME (wayland)" {
		t.Errorf("formatDesktopSpec = %q", got)
	}
	if got := formatDesktopSpec(&snapshot.DesktopInfo{Name: "Aqua"}); got != "Aqua" {
		t.Errorf("formatDesktopSpec(no session) = %q", got)
	}

	if got := formatPackagesSpec([]snapshot.PackageCount{
		{Manager: "dpkg", Count: 1200},
		{Manager: "flatpak", Count: 14},
		{Manager: "snap", Count: 3},
		{Manager: "apk", Count: 50},
	}); got != "1200 dpkg, 14 flatpak, 3 snap, +1 more" {
		t.Errorf("formatPackagesSpec = %q", got)
	}
}
