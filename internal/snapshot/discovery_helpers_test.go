package snapshot

import "testing"

func TestInferOSIDTable(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Ubuntu 26.04.1 LTS", "ubuntu"},
		{"Raspberry Pi OS GNU/Linux", "raspbian"},
		{"Raspbian GNU/Linux 12", "raspbian"},
		{"Debian GNU/Linux 13", "debian"},
		{"Synology DSM", "dsm"},
		{"DSM 7.2", "dsm"},
		{"Arch Linux", "arch"},
		{"Fedora Linux 41", "fedora"},
		{"openSUSE Tumbleweed", "opensuse"},
		{"SUSE Linux Enterprise", "opensuse"},
		{"Linux Mint 22", "linuxmint"},
		{"Manjaro Linux", "manjaro"},
		{"NixOS 25.05", "nixos"},
		{"Alpine Linux v3.21", "alpine"},
		{"Gentoo Linux", "gentoo"},
		{"Pop!_OS 24.04", "pop"},
		{"Pop OS", "pop"},
		{"elementary OS 8", "elementary"},
		{"Kali GNU/Linux", "kali"},
		{"CachyOS", "cachyos"},
		{"Omarchy", "arch"}, // matches v1.3.0 switch order ("arch" precedes "omarchy")
		{"macOS Sequoia", "macos"},
		{"Darwin 24.2.0", "macos"},
		{"Microsoft Windows 11 Pro", "windows"},
		{"Custom Appliance", "linux"},
		{"", "linux"},
	}
	for _, tc := range cases {
		if got := inferOSID(tc.in); got != tc.want {
			t.Errorf("inferOSID(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMapDiscoverySectionHelpers(t *testing.T) {
	virtCases := []struct {
		vt      string
		virtual bool
		want    string
	}{
		{"", false, ""},
		{"bare-metal", false, ""},
		{"nas", false, ""},
		{"unknown", true, "vm"},
		{"", true, "vm"},
		{"wsl", true, "wsl2"},
		{"KVM", true, "kvm"},
	}
	for _, tc := range virtCases {
		if got := mapDiscoveryVirt(tc.vt, tc.virtual); got != tc.want {
			t.Errorf("mapDiscoveryVirt(%q, %v) = %q, want %q", tc.vt, tc.virtual, got, tc.want)
		}
	}

	if mapDiscoveryOS(nil) != nil {
		t.Error("mapDiscoveryOS(nil) want nil")
	}
	if osInfo := mapDiscoveryOS(&DiscoveryOS{Name: "Fedora", Version: "41", Kernel: "6.12"}); osInfo == nil || osInfo.ID != "fedora" || osInfo.Pretty != "Fedora 41" {
		t.Errorf("mapDiscoveryOS = %+v", osInfo)
	}

	if mapDiscoveryCPU(nil) != nil || mapDiscoveryCPU(&CPUInfo{}) != nil {
		t.Error("mapDiscoveryCPU empty want nil")
	}
	if mapDiscoveryMemory(nil) != nil || mapDiscoveryMemory(&DiscoveryMemorySummary{}) != nil {
		t.Error("mapDiscoveryMemory empty want nil")
	}
	if m := mapDiscoveryMemory(&DiscoveryMemorySummary{TotalBytes: 8 << 30, SwapBytes: 1 << 30, ZramBytes: 2 << 30}); m == nil || m.SwapTotalBytes != 3<<30 {
		t.Errorf("mapDiscoveryMemory = %+v", m)
	}
	if mapDiscoveryStorage(nil) != nil || mapDiscoveryStorage(&DiscoveryStorageSummary{DriveCount: 1}) != nil {
		t.Error("mapDiscoveryStorage zero bytes want nil")
	}

	var snap Snapshot
	applyDiscoveryItems(&snap, []DiscoveryItem{
		{Kind: "system", Vendor: "Dell", Model: "OptiPlex", MemoryBytes: 16 << 30},
		{Kind: "board", Vendor: "IgnoredSecond", Model: "0X123"},
		{Kind: "cpu", Model: "Intel Core i5"},
		{Kind: "memory", SizeBytes: 16 << 30},
		{Kind: "gpu", Vendor: "Intel", Model: "UHD 630", VRAMBytes: 1 << 30},
		{Kind: "drive", SizeBytes: 500 << 30},
		{Kind: "drive", SizeBytes: 1000 << 30},
	})
	if snap.Vendor != "Dell" || snap.Model != "OptiPlex" || snap.Board != "0X123" {
		t.Errorf("system/board fallback mismatch: %+v", snap)
	}
	if snap.CPUSummary == nil || snap.CPUSummary.Model != "Intel Core i5" {
		t.Errorf("cpu item fallback mismatch: %+v", snap.CPUSummary)
	}
	if snap.MemorySummary == nil || snap.MemorySummary.TotalBytes != 32<<30 {
		t.Errorf("memory accumulation mismatch: %+v", snap.MemorySummary)
	}
	if snap.Disk == nil || snap.Disk.TotalBytes != 1500<<30 || snap.Disk.DriveCount != 2 {
		t.Errorf("drive accumulation mismatch: %+v", snap.Disk)
	}
	if len(snap.GPUs) != 1 || snap.GPUs[0].Name != "UHD 630" {
		t.Errorf("gpu item mismatch: %+v", snap.GPUs)
	}
}

func TestNormalizePlatformAndExtractDateOnly(t *testing.T) {
	platCases := [][2]string{
		{"amd64", "x86_64"},
		{"x64", "x86_64"},
		{"arm64", "aarch64"},
		{"armhf", "armv7l"},
		{"armv6", "armv6l"},
		{"i386", "i686"},
		{"riscv64", "riscv64"},
	}
	for _, tc := range platCases {
		if got := normalizePlatform(tc[0]); got != tc[1] {
			t.Errorf("normalizePlatform(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
	if got := extractDateOnly(" 2026-12-08T10:20:30Z "); got != "2026-12-08" {
		t.Errorf("extractDateOnly = %q", got)
	}
	if got := extractDateOnly("bad-date"); got != "" {
		t.Errorf("extractDateOnly(bad) = %q, want empty", got)
	}
}
