//go:build darwin

package collect

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"golang.org/x/sys/unix"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

func collectPlatform(ctx context.Context, opts Options, snap *snapshot.Snapshot) []Timing {
	if opts.ShowHostname {
		if h, err := os.Hostname(); err == nil {
			snap.Hostname = h
		}
	}

	snap.Vendor = "Apple"
	snap.Desktop = &snapshot.DesktopInfo{Name: "Aqua"}
	snap.Shell = collectShellEnv(opts)
	snap.Terminal = collectTerminalEnv(opts)
	snap.Init = "launchd"

	tasks := []task{
		{"machine", func(_ context.Context) bool {
			snap.Model, _ = unix.Sysctl("hw.model")
			return snap.Model != ""
		}},
		{"os", func(_ context.Context) bool {
			ver, _ := unix.Sysctl("kern.osproductversion")
			kern, _ := unix.Sysctl("kern.osrelease")
			pretty := "macOS"
			if ver != "" {
				pretty = "macOS " + ver
			}
			snap.OS = &snapshot.OSInfo{
				Name:    "macOS",
				Version: ver,
				ID:      "macos",
				Pretty:  pretty,
				Kernel:  kern,
			}
			return true
		}},
		{"virtualization", func(_ context.Context) bool {
			if v, err := unix.SysctlUint32("kern.hv_vmm_present"); err == nil && v == 1 {
				snap.VirtualType = "vm"
				return true
			}
			return false
		}},
		{"uptime", func(_ context.Context) bool {
			if tv, err := unix.SysctlTimeval("kern.boottime"); err == nil && tv.Sec > 0 {
				if elapsed := time.Since(time.Unix(tv.Sec, 0)); elapsed >= time.Minute {
					snap.UptimeSeconds = (int64(elapsed.Seconds()) / 60) * 60
					return true
				}
			}
			return false
		}},
		{"cpu", func(_ context.Context) bool {
			brand, _ := unix.Sysctl("machdep.cpu.brand_string")
			phys, _ := unix.SysctlUint32("hw.physicalcpu")
			logi, _ := unix.SysctlUint32("hw.logicalcpu")
			freq, _ := unix.SysctlUint64("hw.cpufrequency_max")
			if brand == "" && logi == 0 {
				return false
			}
			snap.CPUSummary = &snapshot.CPUInfo{
				Model:         brand,
				PhysicalCores: int(phys),
				LogicalCores:  int(logi),
				MaxMHz:        int(freq / 1_000_000),
			}
			return true
		}},
		{"gpu+display", func(cctx context.Context) bool {
			brand, _ := unix.Sysctl("machdep.cpu.brand_string")
			if strings.Contains(brand, "Apple ") {
				snap.GPUs = append(snap.GPUs, snapshot.GPUInfo{Name: brand + " GPU", Vendor: "Apple"})
			}
			if out, ok := runProbe(cctx, opts, "system_profiler", "SPDisplaysDataType", "-json"); ok {
				g, d := parseMacDisplaysJSON(out)
				if len(g) > 0 {
					snap.GPUs = g
				}
				snap.Displays = d
			}
			return len(snap.GPUs) > 0 || len(snap.Displays) > 0
		}},
		{"memory", func(cctx context.Context) bool {
			var total, used uint64
			if vm, err := mem.VirtualMemoryWithContext(cctx); err == nil && vm != nil {
				total, used = vm.Total, vm.Used
			} else if hw, serr := unix.SysctlUint64("hw.memsize"); serr == nil {
				total = hw
			}
			if total == 0 {
				return false
			}
			mi := &snapshot.MemoryInfo{TotalBytes: total, UsedBytes: used}
			if sw, serr := mem.SwapMemoryWithContext(cctx); serr == nil && sw != nil {
				mi.SwapTotalBytes = sw.Total
				mi.SwapUsedBytes = sw.Used
			}
			snap.MemorySummary = mi
			return true
		}},
		{"disk", func(cctx context.Context) bool {
			u, err := disk.UsageWithContext(cctx, "/")
			if err != nil || u == nil || u.Total == 0 {
				return false
			}
			snap.Disk = &snapshot.DiskInfo{
				Mount:      "/",
				TotalBytes: u.Total,
				UsedBytes:  u.Used,
				FSType:     u.Fstype,
			}
			return true
		}},
		{"packages", func(_ context.Context) bool {
			snap.Packages = countHomebrew()
			return len(snap.Packages) > 0
		}},
		{"load", func(cctx context.Context) bool {
			if avg, err := load.AvgWithContext(cctx); err == nil && avg != nil {
				snap.Load = []float64{
					math.Round(avg.Load1*100) / 100,
					math.Round(avg.Load5*100) / 100,
					math.Round(avg.Load15*100) / 100,
				}
				return true
			}
			return false
		}},
	}
	return runConcurrent(ctx, opts.PerCollectorTimeout, tasks)
}

func countHomebrew() []snapshot.PackageCount {
	var out []snapshot.PackageCount
	if n := countDirs("/opt/homebrew/Cellar", "/usr/local/Cellar"); n > 0 {
		out = append(out, snapshot.PackageCount{Manager: "brew", Count: n})
	}
	if n := countDirs("/opt/homebrew/Caskroom", "/usr/local/Caskroom"); n > 0 {
		out = append(out, snapshot.PackageCount{Manager: "brew-cask", Count: n})
	}
	return out
}

func countDirs(paths ...string) int {
	n := 0
	for _, p := range paths {
		if ents, err := os.ReadDir(p); err == nil {
			for _, e := range ents {
				if e.IsDir() {
					n++
				}
			}
		}
	}
	return n
}

func parseMacDisplaysJSON(raw []byte) ([]snapshot.GPUInfo, []snapshot.DisplayInfo) {
	var doc struct {
		Displays []struct {
			Name     string `json:"sppci_model"`
			Displays []struct {
				Pixels string `json:"_spdisplays_pixels"`
			} `json:"spdisplays_ndrvs"`
		} `json:"SPDisplaysDataType"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, nil
	}
	var gpus []snapshot.GPUInfo
	var disps []snapshot.DisplayInfo
	for _, card := range doc.Displays {
		if card.Name != "" {
			gpus = append(gpus, snapshot.GPUInfo{Name: card.Name})
		}
		for _, d := range card.Displays {
			fields := strings.Fields(d.Pixels)
			if len(fields) >= 3 && fields[1] == "x" {
				if _, e1 := strconv.Atoi(fields[0]); e1 == nil {
					if _, e2 := strconv.Atoi(fields[2]); e2 == nil {
						disps = append(disps, snapshot.DisplayInfo{Resolution: fields[0] + "x" + fields[2]})
					}
				}
			}
		}
	}
	return gpus, disps
}
