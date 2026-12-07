package snapshot

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hexawulf/stocky-cli/internal/privacy"
)

// Discovery represents the safe subset of Stocky's stocky.discovery/1 and /2 JSON.
// Sensitive fields (machineIdHash, serials, NICs, USBs, HAT UUIDs, raw maps) are
// intentionally ignored during unmarshaling and never mapped into Snapshot.
type Discovery struct {
	Schema      string          `json:"schema"`
	Collector   string          `json:"collector"`
	CollectedAt string          `json:"collectedAt"`
	Host        DiscoveryHost   `json:"host"`
	Items       []DiscoveryItem `json:"items"`
}

// DiscoveryHost maps the safe host metadata from stocky.discovery/1|2.
type DiscoveryHost struct {
	Hostname       string                   `json:"hostname"`
	Platform       string                   `json:"platform"`
	Virtual        bool                     `json:"virtual"`
	VirtualType    string                   `json:"virtualType"`
	Model          string                   `json:"model"`
	OS             *DiscoveryOS             `json:"os"`
	UptimeSeconds  int64                    `json:"uptimeSeconds"`
	CPUSummary     *CPUInfo                 `json:"cpuSummary"`
	MemorySummary  *DiscoveryMemorySummary  `json:"memorySummary"`
	StorageSummary *DiscoveryStorageSummary `json:"storageSummary"`
}

// DiscoveryOS maps host.os from stocky.discovery/2.
type DiscoveryOS struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Kernel  string `json:"kernel"`
}

// DiscoveryMemorySummary maps host.memorySummary from stocky.discovery/2.
type DiscoveryMemorySummary struct {
	TotalBytes uint64 `json:"totalBytes"`
	SwapBytes  uint64 `json:"swapBytes"`
	ZramBytes  uint64 `json:"zramBytes"`
}

// DiscoveryStorageSummary maps host.storageSummary from stocky.discovery/2.
type DiscoveryStorageSummary struct {
	TotalBytes uint64 `json:"totalBytes"`
	DriveCount int    `json:"driveCount"`
}

// DiscoveryItem captures only non-identifying fields from items[].
// Serial, slot, raw, nic, usb, and hat entries are never transferred.
type DiscoveryItem struct {
	Kind        string `json:"kind"`
	Vendor      string `json:"vendor"`
	Model       string `json:"model"`
	SizeBytes   uint64 `json:"sizeBytes"`
	MemoryBytes uint64 `json:"memoryBytes"`
	VRAMBytes   uint64 `json:"vramBytes"`
}

// FromDiscoveryJSON parses stocky.discovery/1 or /2 bytes into a privacy-clean Snapshot.
func FromDiscoveryJSON(data []byte, showHostname bool) (*Snapshot, error) {
	if len(data) > MaxInputBytes {
		return nil, &InputError{Err: fmt.Errorf("input exceeds %d byte limit", MaxInputBytes)}
	}
	var disc Discovery
	if err := json.Unmarshal(data, &disc); err != nil {
		return nil, &InputError{Err: fmt.Errorf("invalid discovery JSON: %w", err)}
	}
	if disc.Schema != "stocky.discovery/1" && disc.Schema != "stocky.discovery/2" {
		return nil, &InputError{Err: fmt.Errorf("unsupported discovery schema %q", disc.Schema)}
	}
	return FromDiscovery(&disc, showHostname)
}

// FromDiscovery converts a Stocky discovery snapshot to a privacy-safe stocky.card/1 Snapshot.
func FromDiscovery(d *Discovery, showHostname bool) (*Snapshot, error) {
	if d == nil {
		return nil, &InputError{Err: fmt.Errorf("nil discovery snapshot")}
	}
	snap := &Snapshot{
		Schema:      SchemaV1,
		Collector:   privacy.Clean(d.Collector),
		CollectedAt: extractDateOnly(d.CollectedAt),
		Model:       privacy.Clean(d.Host.Model),
		Platform:    normalizePlatform(d.Host.Platform),
	}
	if showHostname {
		snap.Hostname = privacy.Clean(d.Host.Hostname)
	}
	if d.Host.UptimeSeconds > 0 {
		snap.UptimeSeconds = (d.Host.UptimeSeconds / 60) * 60
	}

	// Virtualization: drop "bare-metal", "nas", "unknown"; map known types.
	vt := strings.ToLower(strings.TrimSpace(d.Host.VirtualType))
	switch vt {
	case "", "bare-metal", "nas", "unknown":
		if d.Host.Virtual {
			snap.VirtualType = "vm"
		}
	case "wsl":
		snap.VirtualType = "wsl2"
	default:
		snap.VirtualType = vt
	}

	// OS mapping.
	if d.Host.OS != nil {
		osInfo := &OSInfo{
			Name:    privacy.Clean(d.Host.OS.Name),
			Version: privacy.Clean(d.Host.OS.Version),
			Kernel:  privacy.Clean(d.Host.OS.Kernel),
		}
		osInfo.ID = inferOSID(osInfo.Name)
		osInfo.Pretty = strings.TrimSpace(osInfo.Name + " " + osInfo.Version)
		if *osInfo != (OSInfo{}) {
			snap.OS = osInfo
		}
	}

	// CPU mapping (host.cpuSummary, fallback to items[kind=cpu]).
	if d.Host.CPUSummary != nil {
		c := *d.Host.CPUSummary
		c.Model = privacy.Clean(c.Model)
		if c != (CPUInfo{}) {
			snap.CPUSummary = &c
		}
	}

	// Memory mapping (total + swap/zram).
	if d.Host.MemorySummary != nil {
		m := &MemoryInfo{
			TotalBytes:     d.Host.MemorySummary.TotalBytes,
			SwapTotalBytes: d.Host.MemorySummary.SwapBytes + d.Host.MemorySummary.ZramBytes,
		}
		if *m != (MemoryInfo{}) {
			snap.MemorySummary = m
		}
	}

	// Storage mapping (storageSummary, fallback to sum of drive items).
	if d.Host.StorageSummary != nil && d.Host.StorageSummary.TotalBytes > 0 {
		snap.Disk = &DiskInfo{
			TotalBytes: d.Host.StorageSummary.TotalBytes,
			DriveCount: d.Host.StorageSummary.DriveCount,
		}
	}

	// Selective item extraction: only system/board/cpu/gpu/drive totals.
	// NIC, USB, HAT, raw maps, and all serials are ignored completely.
	var driveBytes uint64
	var driveCount int
	var memSum uint64
	for _, it := range d.Items {
		switch strings.ToLower(it.Kind) {
		case "system":
			if snap.Vendor == "" {
				snap.Vendor = privacy.Clean(it.Vendor)
			}
			if snap.Model == "" {
				snap.Model = privacy.Clean(it.Model)
			}
			if it.MemoryBytes > 0 && memSum == 0 {
				memSum = it.MemoryBytes
			}
		case "board":
			if snap.Vendor == "" {
				snap.Vendor = privacy.Clean(it.Vendor)
			}
			if snap.Board == "" {
				snap.Board = privacy.Clean(it.Model)
			}
		case "cpu":
			if snap.CPUSummary == nil {
				if m := privacy.Clean(it.Model); m != "" {
					snap.CPUSummary = &CPUInfo{Model: m}
				}
			}
		case "memory":
			memSum += it.SizeBytes
		case "gpu":
			name := privacy.Clean(it.Model)
			vendor := privacy.Clean(it.Vendor)
			if name != "" {
				snap.GPUs = append(snap.GPUs, GPUInfo{
					Name:      name,
					Vendor:    vendor,
					VRAMBytes: it.VRAMBytes,
				})
			}
		case "drive":
			if it.SizeBytes > 0 {
				driveBytes += it.SizeBytes
				driveCount++
			}
		}
	}

	if snap.MemorySummary == nil && memSum > 0 {
		snap.MemorySummary = &MemoryInfo{TotalBytes: memSum}
	}
	if snap.Disk == nil && driveBytes > 0 {
		snap.Disk = &DiskInfo{TotalBytes: driveBytes, DriveCount: driveCount}
	}

	// Clean everything through the privacy choke point and fail-closed validate.
	snap.Clean()
	if err := snap.Validate(); err != nil {
		return nil, err
	}
	return snap, nil
}

func extractDateOnly(ts string) string {
	ts = strings.TrimSpace(ts)
	if len(ts) >= 10 && reDateOnly.MatchString(ts[:10]) {
		return ts[:10]
	}
	return ""
}

func normalizePlatform(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "amd64", "x86_64", "x64":
		return "x86_64"
	case "arm64", "aarch64":
		return "aarch64"
	case "armv7l", "armv7", "armhf":
		return "armv7l"
	case "armv6l", "armv6":
		return "armv6l"
	case "386", "i386", "i686", "x86":
		return "i686"
	default:
		return privacy.Clean(p)
	}
}

func inferOSID(name string) string {
	low := strings.ToLower(name)
	switch {
	case strings.Contains(low, "ubuntu"):
		return "ubuntu"
	case strings.Contains(low, "raspberry pi"), strings.Contains(low, "raspbian"):
		return "raspbian"
	case strings.Contains(low, "debian"):
		return "debian"
	case strings.Contains(low, "synology"), strings.Contains(low, "dsm"):
		return "dsm"
	case strings.Contains(low, "arch"):
		return "arch"
	case strings.Contains(low, "fedora"):
		return "fedora"
	case strings.Contains(low, "opensuse"), strings.Contains(low, "suse"):
		return "opensuse"
	case strings.Contains(low, "mint"):
		return "linuxmint"
	case strings.Contains(low, "manjaro"):
		return "manjaro"
	case strings.Contains(low, "nixos"):
		return "nixos"
	case strings.Contains(low, "alpine"):
		return "alpine"
	case strings.Contains(low, "gentoo"):
		return "gentoo"
	case strings.Contains(low, "pop!_os"), strings.Contains(low, "pop os"):
		return "pop"
	case strings.Contains(low, "elementary"):
		return "elementary"
	case strings.Contains(low, "kali"):
		return "kali"
	case strings.Contains(low, "cachyos"):
		return "cachyos"
	case strings.Contains(low, "omarchy"):
		return "omarchy"
	case strings.Contains(low, "macos"), strings.Contains(low, "darwin"):
		return "macos"
	case strings.Contains(low, "windows"):
		return "windows"
	default:
		return "linux"
	}
}
