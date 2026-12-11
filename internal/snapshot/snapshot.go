// Package snapshot defines the stocky.card/1 schema, JSON codec, privacy
// validation, and import from Stocky's stocky.discovery/1 and /2 formats.
package snapshot

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hexawulf/stocky-cli/internal/privacy"
)

const (
	// SchemaV1 is the versioned identifier for stocky-cli card snapshots.
	SchemaV1 = "stocky.card/1"
	// MaxInputBytes caps --from-json inputs at 4 MiB.
	MaxInputBytes = 4 << 20
)

var reDateOnly = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// PrivacyError indicates a snapshot failed fail-closed privacy validation (CLI exit 4).
type PrivacyError struct{ Err error }

func (e *PrivacyError) Error() string { return e.Err.Error() }
func (e *PrivacyError) Unwrap() error { return e.Err }

// InputError indicates invalid JSON, unsupported schema, or oversized input (CLI exit 5).
type InputError struct{ Err error }

func (e *InputError) Error() string { return e.Err.Error() }
func (e *InputError) Unwrap() error { return e.Err }

// Snapshot is the privacy-safe stocky.card/1 payload.
// Field names shared with Stocky's stocky.discovery/2 reuse its exact keys and units.
type Snapshot struct {
	Schema        string         `json:"schema"`
	Collector     string         `json:"collector"`
	CollectedAt   string         `json:"collectedAt,omitempty"`
	Hostname      string         `json:"hostname,omitempty"`
	Model         string         `json:"model,omitempty"`
	Vendor        string         `json:"vendor,omitempty"`
	Board         string         `json:"board,omitempty"`
	OS            *OSInfo        `json:"os,omitempty"`
	Platform      string         `json:"platform,omitempty"`
	VirtualType   string         `json:"virtualType,omitempty"`
	UptimeSeconds int64          `json:"uptimeSeconds,omitempty"`
	CPUSummary    *CPUInfo       `json:"cpuSummary,omitempty"`
	GPUs          []GPUInfo      `json:"gpus,omitempty"`
	MemorySummary *MemoryInfo    `json:"memorySummary,omitempty"`
	Disk          *DiskInfo      `json:"disk,omitempty"`
	Displays      []DisplayInfo  `json:"displays,omitempty"`
	Desktop       *DesktopInfo   `json:"desktop,omitempty"`
	Terminal      string         `json:"terminal,omitempty"`
	Shell         string         `json:"shell,omitempty"`
	Init          string         `json:"init,omitempty"`
	Packages      []PackageCount `json:"packages,omitempty"`
	TemperatureC  *float64       `json:"temperatureC,omitempty"`
	Battery       *BatteryInfo   `json:"battery,omitempty"`
	Load          []float64      `json:"load,omitempty"`
}

// OSInfo holds operating system and kernel metadata.
type OSInfo struct {
	Name     string `json:"name,omitempty"`
	Version  string `json:"version,omitempty"`
	Codename string `json:"codename,omitempty"`
	ID       string `json:"id,omitempty"`
	IDLike   string `json:"idLike,omitempty"`
	Pretty   string `json:"pretty,omitempty"`
	Kernel   string `json:"kernel,omitempty"`
}

// CPUInfo holds processor summary using Stocky's cpuSummary field names.
type CPUInfo struct {
	Model         string `json:"model,omitempty"`
	PhysicalCores int    `json:"physicalCores,omitempty"`
	LogicalCores  int    `json:"logicalCores,omitempty"`
	MaxMHz        int    `json:"maxMhz,omitempty"`
}

// GPUInfo describes one graphics adapter (never serials or PCI bus addresses).
type GPUInfo struct {
	Name      string `json:"name"`
	Vendor    string `json:"vendor,omitempty"`
	VRAMBytes uint64 `json:"vramBytes,omitempty"`
}

// MemoryInfo holds RAM and swap usage in bytes.
type MemoryInfo struct {
	TotalBytes     uint64 `json:"totalBytes,omitempty"`
	UsedBytes      uint64 `json:"usedBytes,omitempty"`
	SwapTotalBytes uint64 `json:"swapTotalBytes,omitempty"`
	SwapUsedBytes  uint64 `json:"swapUsedBytes,omitempty"`
}

// DiskInfo holds system volume (or discovery aggregate) capacity in bytes.
type DiskInfo struct {
	Mount      string `json:"mount,omitempty"`
	TotalBytes uint64 `json:"totalBytes,omitempty"`
	UsedBytes  uint64 `json:"usedBytes,omitempty"`
	FSType     string `json:"fsType,omitempty"`
	DriveCount int    `json:"driveCount,omitempty"`
}

// DisplayInfo describes a connected monitor.
type DisplayInfo struct {
	Resolution string `json:"resolution"`
	RefreshHz  int    `json:"refreshHz,omitempty"`
}

// DesktopInfo describes the graphical desktop environment and session type.
type DesktopInfo struct {
	Name    string `json:"name,omitempty"`
	Session string `json:"session,omitempty"`
}

// PackageCount holds package count for one package manager.
type PackageCount struct {
	Manager string `json:"manager"`
	Count   int    `json:"count"`
}

// BatteryInfo holds battery charge percentage and status.
type BatteryInfo struct {
	Percent int    `json:"percent"`
	Status  string `json:"status,omitempty"`
}

// Clean runs every string field in s through privacy.Clean and prunes empty nested structs.
func (s *Snapshot) Clean() {
	if s == nil {
		return
	}
	cleanStrings(
		&s.Collector,
		&s.Hostname,
		&s.Model,
		&s.Vendor,
		&s.Board,
		&s.Platform,
		&s.VirtualType,
		&s.Terminal,
		&s.Shell,
		&s.Init,
	)
	s.UptimeSeconds = max(0, (s.UptimeSeconds/60)*60)
	s.OS = cleanOSInfo(s.OS)
	s.CPUSummary = cleanCPUInfo(s.CPUSummary)
	s.GPUs = filterClean(s.GPUs, cleanGPU)
	s.MemorySummary = nilIfZero(s.MemorySummary)
	s.Disk = cleanDiskInfo(s.Disk)
	s.Displays = filterClean(s.Displays, cleanDisplay)
	s.Desktop = cleanDesktopInfo(s.Desktop)
	s.Packages = filterClean(s.Packages, cleanPackage)
	s.Battery = cleanBatteryInfo(s.Battery)
}

func cleanStrings(ptrs ...*string) {
	for _, p := range ptrs {
		*p = privacy.Clean(*p)
	}
}

func nilIfZero[T comparable](p *T) *T {
	var zero T
	if p == nil || *p == zero {
		return nil
	}
	return p
}

func filterClean[T any](items []T, clean func(T) (T, bool)) []T {
	if len(items) == 0 {
		return items
	}
	out := make([]T, 0, len(items))
	for _, it := range items {
		if c, ok := clean(it); ok {
			out = append(out, c)
		}
	}
	return out
}

func cleanOSInfo(in *OSInfo) *OSInfo {
	if in == nil {
		return nil
	}
	cleanStrings(&in.Name, &in.Version, &in.Codename, &in.Pretty, &in.Kernel)
	in.ID = strings.ToLower(privacy.Clean(in.ID))
	in.IDLike = strings.ToLower(privacy.Clean(in.IDLike))
	return nilIfZero(in)
}

func cleanCPUInfo(in *CPUInfo) *CPUInfo {
	if in != nil {
		in.Model = privacy.Clean(in.Model)
	}
	return nilIfZero(in)
}

func cleanGPU(g GPUInfo) (GPUInfo, bool) {
	g.Name = privacy.Clean(g.Name)
	g.Vendor = privacy.Clean(g.Vendor)
	return g, g.Name != ""
}

func cleanDiskInfo(in *DiskInfo) *DiskInfo {
	if in == nil {
		return nil
	}
	cleanStrings(&in.Mount, &in.FSType)
	if privacy.ValidateMount(in.Mount) != nil {
		in.Mount = ""
	}
	return nilIfZero(in)
}

func cleanDisplay(d DisplayInfo) (DisplayInfo, bool) {
	d.Resolution = privacy.Clean(d.Resolution)
	return d, d.Resolution != ""
}

func cleanDesktopInfo(in *DesktopInfo) *DesktopInfo {
	if in != nil {
		cleanStrings(&in.Name, &in.Session)
	}
	return nilIfZero(in)
}

func cleanPackage(p PackageCount) (PackageCount, bool) {
	p.Manager = privacy.Clean(p.Manager)
	return p, p.Manager != "" && p.Count > 0
}

func cleanBatteryInfo(in *BatteryInfo) *BatteryInfo {
	if in == nil || in.Percent < 0 || in.Percent > 100 {
		return nil
	}
	in.Status = privacy.Clean(in.Status)
	return in
}

// Validate enforces schema invariants and fail-closed privacy rules across all fields.
// Returns *PrivacyError if any string violates privacy rules, or *InputError for schema errors.
func (s *Snapshot) Validate() error {
	if s == nil {
		return &InputError{Err: errors.New("nil snapshot")}
	}
	if s.Schema != SchemaV1 {
		return &InputError{Err: fmt.Errorf("unsupported schema %q (expected %q)", s.Schema, SchemaV1)}
	}
	if err := validateCollectedAt(s.CollectedAt); err != nil {
		return err
	}
	if err := checkPrivacyPairs(s.fieldsBeforeDisk()); err != nil {
		return err
	}
	if err := validateDiskInfo(s.Disk); err != nil {
		return err
	}
	return checkPrivacyPairs(s.fieldsAfterDisk())
}

func checkPrivacyField(field, val string) error {
	if err := privacy.ValidateString(field, val); err != nil {
		return &PrivacyError{Err: err}
	}
	return nil
}

func checkPrivacyPairs(pairs [][2]string) error {
	for _, p := range pairs {
		if err := checkPrivacyField(p[0], p[1]); err != nil {
			return err
		}
	}
	return nil
}

func validateCollectedAt(ts string) error {
	if ts == "" {
		return nil
	}
	if !reDateOnly.MatchString(ts) {
		return &PrivacyError{Err: fmt.Errorf("collectedAt must be YYYY-MM-DD date only, got %q", ts)}
	}
	if _, err := time.Parse("2006-01-02", ts); err != nil {
		return &InputError{Err: fmt.Errorf("invalid collectedAt date %q: %w", ts, err)}
	}
	return nil
}

func (s *Snapshot) fieldsBeforeDisk() [][2]string {
	pairs := [][2]string{
		{"collector", s.Collector},
		{"hostname", s.Hostname},
		{"model", s.Model},
		{"vendor", s.Vendor},
		{"board", s.Board},
		{"platform", s.Platform},
		{"virtualType", s.VirtualType},
		{"terminal", s.Terminal},
		{"shell", s.Shell},
		{"init", s.Init},
	}
	if s.OS != nil {
		pairs = append(pairs,
			[2]string{"os.name", s.OS.Name},
			[2]string{"os.version", s.OS.Version},
			[2]string{"os.codename", s.OS.Codename},
			[2]string{"os.id", s.OS.ID},
			[2]string{"os.idLike", s.OS.IDLike},
			[2]string{"os.pretty", s.OS.Pretty},
			[2]string{"os.kernel", s.OS.Kernel},
		)
	}
	if s.CPUSummary != nil {
		pairs = append(pairs, [2]string{"cpuSummary.model", s.CPUSummary.Model})
	}
	for i, g := range s.GPUs {
		pairs = append(pairs,
			[2]string{fmt.Sprintf("gpus[%d].name", i), g.Name},
			[2]string{fmt.Sprintf("gpus[%d].vendor", i), g.Vendor},
		)
	}
	return pairs
}

func validateDiskInfo(d *DiskInfo) error {
	if d == nil {
		return nil
	}
	if err := privacy.ValidateMount(d.Mount); err != nil {
		return &PrivacyError{Err: err}
	}
	return checkPrivacyField("disk.fsType", d.FSType)
}

func (s *Snapshot) fieldsAfterDisk() [][2]string {
	var pairs [][2]string
	for i, d := range s.Displays {
		pairs = append(pairs, [2]string{fmt.Sprintf("displays[%d].resolution", i), d.Resolution})
	}
	if s.Desktop != nil {
		pairs = append(pairs,
			[2]string{"desktop.name", s.Desktop.Name},
			[2]string{"desktop.session", s.Desktop.Session},
		)
	}
	for i, p := range s.Packages {
		pairs = append(pairs, [2]string{fmt.Sprintf("packages[%d].manager", i), p.Manager})
	}
	if s.Battery != nil {
		pairs = append(pairs, [2]string{"battery.status", s.Battery.Status})
	}
	return pairs
}

// MarshalJSONIndent serializes a validated snapshot as deterministic indented JSON.
func (s *Snapshot) MarshalJSONIndent() ([]byte, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return json.MarshalIndent(s, "", "  ")
}

// Parse decodes either stocky.card/1 or stocky.discovery/1|2 from raw JSON bytes.
// Input is capped at MaxInputBytes (4 MiB). Hostname is omitted unless showHostname is true.
func Parse(data []byte, showHostname bool) (*Snapshot, error) {
	if len(data) == 0 {
		return nil, &InputError{Err: errors.New("empty snapshot input")}
	}
	if len(data) > MaxInputBytes {
		return nil, &InputError{Err: fmt.Errorf("input exceeds %d byte limit", MaxInputBytes)}
	}
	var probe struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, &InputError{Err: fmt.Errorf("invalid JSON: %w", err)}
	}
	switch probe.Schema {
	case SchemaV1:
		var snap Snapshot
		if err := json.Unmarshal(data, &snap); err != nil {
			return nil, &InputError{Err: fmt.Errorf("invalid %s JSON: %w", SchemaV1, err)}
		}
		if !showHostname {
			snap.Hostname = ""
		}
		if err := snap.Validate(); err != nil {
			return nil, err
		}
		return &snap, nil
	case "stocky.discovery/1", "stocky.discovery/2":
		return FromDiscoveryJSON(data, showHostname)
	default:
		return nil, &InputError{Err: fmt.Errorf("unknown schema %q", probe.Schema)}
	}
}
