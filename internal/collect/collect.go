// Package collect gathers privacy-safe system specifications concurrently
// across Linux, macOS, and Windows with per-collector deadlines.
package collect

import (
	"cmp"
	"context"
	"io/fs"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

const (
	// DefaultTimeout is the global deadline for a collection run.
	DefaultTimeout = 1500 * time.Millisecond
	// DefaultCollectorTimeout is the per-collector deadline.
	DefaultCollectorTimeout = 250 * time.Millisecond
)

// Options controls collection behaviour and enables fixture injection in tests.
type Options struct {
	Version             string
	RootFS              fs.FS
	NoProbes            bool
	ShowHostname        bool
	PerCollectorTimeout time.Duration
	Now                 func() time.Time
	LookupEnv           func(string) string
	StatFS              func(path string) (total, used uint64, err error)
}

// Timing records one collector's wall-clock duration for --verbose output.
type Timing struct {
	Name     string
	Duration time.Duration
	Found    bool
}

// Collect gathers a complete, privacy-cleaned, validated stocky.card/1 Snapshot.
func Collect(ctx context.Context, opts Options) (*snapshot.Snapshot, []Timing, error) {
	if opts.PerCollectorTimeout <= 0 {
		opts.PerCollectorTimeout = DefaultCollectorTimeout
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	opts.Version = cmp.Or(opts.Version, "dev")

	snap := &snapshot.Snapshot{
		Schema:      snapshot.SchemaV1,
		Collector:   "stocky-cli " + opts.Version,
		CollectedAt: opts.Now().UTC().Format("2006-01-02"),
		Platform:    normalizeArch(runtime.GOARCH),
	}

	timings := collectPlatform(ctx, opts, snap)

	// Privacy choke point: clean every string, then fail-closed validate.
	if !opts.ShowHostname {
		snap.Hostname = ""
	}
	snap.Clean()
	if err := snap.Validate(); err != nil {
		return nil, timings, err
	}
	return snap, timings, nil
}

type task struct {
	name string
	fn   func(ctx context.Context) bool
}

func runConcurrent(ctx context.Context, perTimeout time.Duration, tasks []task) []Timing {
	timings := make([]Timing, len(tasks))
	var wg sync.WaitGroup
	for i, t := range tasks {
		wg.Add(1)
		go func(idx int, tk task) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, perTimeout)
			defer cancel()
			start := time.Now()
			found := tk.fn(cctx)
			timings[idx] = Timing{
				Name:     tk.name,
				Duration: time.Since(start),
				Found:    found,
			}
		}(i, t)
	}
	wg.Wait()
	return timings
}

// runProbe runs an optional external command with fixed argv, no shell, and ctx deadline.
func runProbe(ctx context.Context, opts Options, bin string, args ...string) ([]byte, bool) {
	if opts.NoProbes || opts.RootFS != nil {
		return nil, false
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return nil, false
	}
	cmd := exec.CommandContext(ctx, path, args...)
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return nil, false
	}
	return out, true
}

func readFSTrimmed(fsys fs.FS, name string) string {
	b, err := fs.ReadFile(fsys, strings.TrimPrefix(name, "/"))
	if err != nil {
		return ""
	}
	// Device-tree files often carry trailing NUL bytes.
	return strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", ""))
}

func normalizeArch(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "amd64", "x86_64":
		return "x86_64"
	case "arm64", "aarch64":
		return "aarch64"
	case "arm", "armv7l", "armv7":
		return "armv7l"
	case "armv6l", "armv6":
		return "armv6l"
	case "386", "i386", "i686":
		return "i686"
	default:
		return arch
	}
}

func isPlaceholderModel(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "default string", "to be filled by o.e.m.", "not specified",
		"system product name", "system manufacturer", "none", "unknown",
		"standard pc (i440fx + piix, 1996)", "standard pc (q35 + ich9, 2009)":
		return true
	default:
		return false
	}
}

func clearPlaceholder(s string) string {
	if isPlaceholderModel(s) {
		return ""
	}
	return s
}

func assembleModel(vendor, prod, board string) (model, cleanVendor, cleanBoard string) {
	vendor = clearPlaceholder(vendor)
	prod = clearPlaceholder(prod)
	board = clearPlaceholder(board)
	switch {
	case prod != "" && vendor != "" && !strings.HasPrefix(strings.ToLower(prod), strings.ToLower(vendor)):
		model = vendor + " " + prod
	case prod != "":
		model = prod
	case board != "":
		model = board
	}
	return model, vendor, board
}

func roundUptime(sec int64) int64 {
	if sec < 60 {
		return 0
	}
	return (sec / 60) * 60
}

func subFloor(total, sub uint64) uint64 {
	if total > sub {
		return total - sub
	}
	return 0
}

func matchVirtDMI(raw string) string {
	s := strings.ToLower(raw)
	switch {
	case strings.Contains(s, "kvm"), strings.Contains(s, "qemu"):
		return "kvm"
	case strings.Contains(s, "vmware"):
		return "vmware"
	case strings.Contains(s, "virtualbox"):
		return "virtualbox"
	case strings.Contains(s, "hyper-v"), strings.Contains(s, "virtual machine"):
		return "hyperv"
	case strings.Contains(s, "xen"):
		return "xen"
	default:
		return ""
	}
}
