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
	s.Collector = privacy.Clean(s.Collector)
	s.Hostname = privacy.Clean(s.Hostname)
	s.Model = privacy.Clean(s.Model)
	s.Vendor = privacy.Clean(s.Vendor)
	s.Board = privacy.Clean(s.Board)
	s.Platform = privacy.Clean(s.Platform)
	s.VirtualType = privacy.Clean(s.VirtualType)
	s.Terminal = privacy.Clean(s.Terminal)
	s.Shell = privacy.Clean(s.Shell)
	s.Init = privacy.Clean(s.Init)

	if s.UptimeSeconds > 0 {
		s.UptimeSeconds = (s.UptimeSeconds / 60) * 60
	} else {
		s.UptimeSeconds = 0
	}

	if s.OS != nil {
		s.OS.Name = privacy.Clean(s.OS.Name)
		s.OS.Version = privacy.Clean(s.OS.Version)
		s.OS.Codename = privacy.Clean(s.OS.Codename)
		s.OS.ID = strings.ToLower(privacy.Clean(s.OS.ID))
		s.OS.IDLike = strings.ToLower(privacy.Clean(s.OS.IDLike))
		s.OS.Pretty = privacy.Clean(s.OS.Pretty)
		s.OS.Kernel = privacy.Clean(s.OS.Kernel)
		if *s.OS == (OSInfo{}) {
			s.OS = nil
		}
	}

	if s.CPUSummary != nil {
		s.CPUSummary.Model = privacy.Clean(s.CPUSummary.Model)
		if *s.CPUSummary == (CPUInfo{}) {
			s.CPUSummary = nil
		}
	}

	if len(s.GPUs) > 0 {
		cleanGPUs := make([]GPUInfo, 0, len(s.GPUs))
		for _, g := range s.GPUs {
			g.Name = privacy.Clean(g.Name)
			g.Vendor = privacy.Clean(g.Vendor)
			if g.Name != "" {
				cleanGPUs = append(cleanGPUs, g)
			}
		}
		s.GPUs = cleanGPUs
	}

	if s.MemorySummary != nil && *s.MemorySummary == (MemoryInfo{}) {
		s.MemorySummary = nil
	}

	if s.Disk != nil {
		s.Disk.Mount = privacy.Clean(s.Disk.Mount)
		if privacy.ValidateMount(s.Disk.Mount) != nil {
			s.Disk.Mount = ""
		}
		s.Disk.FSType = privacy.Clean(s.Disk.FSType)
		if *s.Disk == (DiskInfo{}) {
			s.Disk = nil
		}
	}

	if len(s.Displays) > 0 {
		cleanDisp := make([]DisplayInfo, 0, len(s.Displays))
		for _, d := range s.Displays {
			d.Resolution = privacy.Clean(d.Resolution)
			if d.Resolution != "" {
				cleanDisp = append(cleanDisp, d)
			}
		}
		s.Displays = cleanDisp
	}

	if s.Desktop != nil {
		s.Desktop.Name = privacy.Clean(s.Desktop.Name)
		s.Desktop.Session = privacy.Clean(s.Desktop.Session)
		if *s.Desktop == (DesktopInfo{}) {
			s.Desktop = nil
		}
	}

	if len(s.Packages) > 0 {
		cleanPkgs := make([]PackageCount, 0, len(s.Packages))
		for _, p := range s.Packages {
			p.Manager = privacy.Clean(p.Manager)
			if p.Manager != "" && p.Count > 0 {
				cleanPkgs = append(cleanPkgs, p)
			}
		}
		s.Packages = cleanPkgs
	}

	if s.Battery != nil {
		s.Battery.Status = privacy.Clean(s.Battery.Status)
		if s.Battery.Percent < 0 || s.Battery.Percent > 100 {
			s.Battery = nil
		}
	}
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
	if s.CollectedAt != "" {
		if !reDateOnly.MatchString(s.CollectedAt) {
			return &PrivacyError{Err: fmt.Errorf("collectedAt must be YYYY-MM-DD date only, got %q", s.CollectedAt)}
		}
		if _, err := time.Parse("2006-01-02", s.CollectedAt); err != nil {
			return &InputError{Err: fmt.Errorf("invalid collectedAt date %q: %w", s.CollectedAt, err)}
		}
	}

	check := func(field, val string) error {
		if err := privacy.ValidateString(field, val); err != nil {
			return &PrivacyError{Err: err}
		}
		return nil
	}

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
	for _, p := range pairs {
		if err := check(p[0], p[1]); err != nil {
			return err
		}
	}
	if s.OS != nil {
		for _, p := range [][2]string{
			{"os.name", s.OS.Name},
			{"os.version", s.OS.Version},
			{"os.codename", s.OS.Codename},
			{"os.id", s.OS.ID},
			{"os.idLike", s.OS.IDLike},
			{"os.pretty", s.OS.Pretty},
			{"os.kernel", s.OS.Kernel},
		} {
			if err := check(p[0], p[1]); err != nil {
				return err
			}
		}
	}
	if s.CPUSummary != nil {
		if err := check("cpuSummary.model", s.CPUSummary.Model); err != nil {
			return err
		}
	}
	for i, g := range s.GPUs {
		if err := check(fmt.Sprintf("gpus[%d].name", i), g.Name); err != nil {
			return err
		}
		if err := check(fmt.Sprintf("gpus[%d].vendor", i), g.Vendor); err != nil {
			return err
		}
	}
	if s.Disk != nil {
		if err := privacy.ValidateMount(s.Disk.Mount); err != nil {
			return &PrivacyError{Err: err}
		}
		if err := check("disk.fsType", s.Disk.FSType); err != nil {
			return err
		}
	}
	for i, d := range s.Displays {
		if err := check(fmt.Sprintf("displays[%d].resolution", i), d.Resolution); err != nil {
			return err
		}
	}
	if s.Desktop != nil {
		if err := check("desktop.name", s.Desktop.Name); err != nil {
			return err
		}
		if err := check("desktop.session", s.Desktop.Session); err != nil {
			return err
		}
	}
	for i, p := range s.Packages {
		if err := check(fmt.Sprintf("packages[%d].manager", i), p.Manager); err != nil {
			return err
		}
	}
	if s.Battery != nil {
		if err := check("battery.status", s.Battery.Status); err != nil {
			return err
		}
	}
	return nil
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
