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
		Schema:        SchemaV1,
		Collector:     privacy.Clean(d.Collector),
		CollectedAt:   extractDateOnly(d.CollectedAt),
		Model:         privacy.Clean(d.Host.Model),
		Platform:      normalizePlatform(d.Host.Platform),
		VirtualType:   mapDiscoveryVirt(d.Host.VirtualType, d.Host.Virtual),
		OS:            mapDiscoveryOS(d.Host.OS),
		CPUSummary:    mapDiscoveryCPU(d.Host.CPUSummary),
		MemorySummary: mapDiscoveryMemory(d.Host.MemorySummary),
		Disk:          mapDiscoveryStorage(d.Host.StorageSummary),
	}
	if showHostname {
		snap.Hostname = privacy.Clean(d.Host.Hostname)
	}
	if d.Host.UptimeSeconds > 0 {
		snap.UptimeSeconds = (d.Host.UptimeSeconds / 60) * 60
	}
	applyDiscoveryItems(snap, d.Items)

	// Clean everything through the privacy choke point and fail-closed validate.
	snap.Clean()
	if err := snap.Validate(); err != nil {
		return nil, err
	}
	return snap, nil
}

func mapDiscoveryVirt(virtualType string, virtual bool) string {
	switch vt := strings.ToLower(strings.TrimSpace(virtualType)); vt {
	case "", "bare-metal", "nas", "unknown":
		if virtual {
			return "vm"
		}
		return ""
	case "wsl":
		return "wsl2"
	default:
		return vt
	}
}

func mapDiscoveryOS(in *DiscoveryOS) *OSInfo {
	if in == nil {
		return nil
	}
	osInfo := &OSInfo{
		Name:    privacy.Clean(in.Name),
		Version: privacy.Clean(in.Version),
		Kernel:  privacy.Clean(in.Kernel),
	}
	osInfo.ID = inferOSID(osInfo.Name)
	osInfo.Pretty = strings.TrimSpace(osInfo.Name + " " + osInfo.Version)
	if *osInfo == (OSInfo{}) {
		return nil
	}
	return osInfo
}

func mapDiscoveryCPU(in *CPUInfo) *CPUInfo {
	if in == nil {
		return nil
	}
	c := *in
	c.Model = privacy.Clean(c.Model)
	if c == (CPUInfo{}) {
		return nil
	}
	return &c
}

func mapDiscoveryMemory(in *DiscoveryMemorySummary) *MemoryInfo {
	if in == nil {
		return nil
	}
	m := &MemoryInfo{
		TotalBytes:     in.TotalBytes,
		SwapTotalBytes: in.SwapBytes + in.ZramBytes,
	}
	if *m == (MemoryInfo{}) {
		return nil
	}
	return m
}

func mapDiscoveryStorage(in *DiscoveryStorageSummary) *DiskInfo {
	if in == nil || in.TotalBytes == 0 {
		return nil
	}
	return &DiskInfo{
		TotalBytes: in.TotalBytes,
		DriveCount: in.DriveCount,
	}
}

type discoveryAcc struct {
	driveBytes uint64
	driveCount int
	memSum     uint64
}

func setCleanIfEmpty(dst *string, raw string) {
	if *dst == "" {
		*dst = privacy.Clean(raw)
	}
}

func (a *discoveryAcc) apply(snap *Snapshot, it DiscoveryItem) {
	switch strings.ToLower(it.Kind) {
	case "system":
		setCleanIfEmpty(&snap.Vendor, it.Vendor)
		setCleanIfEmpty(&snap.Model, it.Model)
		if it.MemoryBytes > 0 && a.memSum == 0 {
			a.memSum = it.MemoryBytes
		}
	case "board":
		setCleanIfEmpty(&snap.Vendor, it.Vendor)
		setCleanIfEmpty(&snap.Board, it.Model)
	case "cpu":
		if snap.CPUSummary == nil {
			if m := privacy.Clean(it.Model); m != "" {
				snap.CPUSummary = &CPUInfo{Model: m}
			}
		}
	case "memory":
		a.memSum += it.SizeBytes
	case "gpu":
		if name := privacy.Clean(it.Model); name != "" {
			snap.GPUs = append(snap.GPUs, GPUInfo{
				Name:      name,
				Vendor:    privacy.Clean(it.Vendor),
				VRAMBytes: it.VRAMBytes,
			})
		}
	case "drive":
		if it.SizeBytes > 0 {
			a.driveBytes += it.SizeBytes
			a.driveCount++
		}
	}
}

func applyDiscoveryItems(snap *Snapshot, items []DiscoveryItem) {
	var acc discoveryAcc
	for _, it := range items {
		acc.apply(snap, it)
	}
	if snap.MemorySummary == nil && acc.memSum > 0 {
		snap.MemorySummary = &MemoryInfo{TotalBytes: acc.memSum}
	}
	if snap.Disk == nil && acc.driveBytes > 0 {
		snap.Disk = &DiskInfo{
			TotalBytes: acc.driveBytes,
			DriveCount: acc.driveCount,
		}
	}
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

var osIDMatchers = []struct {
	id   string
	subs []string
}{
	{id: "ubuntu"},
	{id: "raspbian", subs: []string{"raspberry pi", "raspbian"}},
	{id: "debian"},
	{id: "dsm", subs: []string{"synology", "dsm"}},
	{id: "arch"},
	{id: "fedora"},
	{id: "opensuse", subs: []string{"suse"}},
	{id: "linuxmint", subs: []string{"mint"}},
	{id: "manjaro"},
	{id: "nixos"},
	{id: "alpine"},
	{id: "gentoo"},
	{id: "pop", subs: []string{"pop!_os", "pop os"}},
	{id: "elementary"},
	{id: "kali"},
	{id: "cachyos"},
	{id: "omarchy"},
	{id: "macos", subs: []string{"macos", "darwin"}},
	{id: "windows"},
}

func inferOSID(name string) string {
	low := strings.ToLower(name)
	for _, m := range osIDMatchers {
		if len(m.subs) == 0 && strings.Contains(low, m.id) {
			return m.id
		}
		for _, sub := range m.subs {
			if strings.Contains(low, sub) {
				return m.id
			}
		}
	}
	return "linux"
}
