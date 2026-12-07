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

	var (
		osInfo  *snapshot.OSInfo
		model   string
		virt    string
		uptime  int64
		cpuInfo *snapshot.CPUInfo
		gpus    []snapshot.GPUInfo
		memInfo *snapshot.MemoryInfo
		dsk     *snapshot.DiskInfo
		disps   []snapshot.DisplayInfo
		pkgs    []snapshot.PackageCount
		loadAvg []float64
	)

	tasks := []task{
		{"machine", func(_ context.Context) bool {
			model, _ = unix.Sysctl("hw.model")
			return model != ""
		}},
		{"os", func(_ context.Context) bool {
			ver, _ := unix.Sysctl("kern.osproductversion")
			kern, _ := unix.Sysctl("kern.osrelease")
			pretty := "macOS"
			if ver != "" {
				pretty = "macOS " + ver
			}
			osInfo = &snapshot.OSInfo{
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
				virt = "vm"
				return true
			}
			return false
		}},
		{"uptime", func(_ context.Context) bool {
			if tv, err := unix.SysctlTimeval("kern.boottime"); err == nil && tv.Sec > 0 {
				elapsed := time.Since(time.Unix(tv.Sec, 0))
				if elapsed >= time.Minute {
					uptime = (int64(elapsed.Seconds()) / 60) * 60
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
			cpuInfo = &snapshot.CPUInfo{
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
				gpus = append(gpus, snapshot.GPUInfo{Name: brand + " GPU", Vendor: "Apple"})
			}
			if out, ok := runProbe(cctx, opts, "system_profiler", "SPDisplaysDataType", "-json"); ok {
				g, d := parseMacDisplaysJSON(out)
				if len(g) > 0 {
					gpus = g
				}
				disps = d
			}
			return len(gpus) > 0 || len(disps) > 0
		}},
		{"memory", func(cctx context.Context) bool {
			vm, err := mem.VirtualMemoryWithContext(cctx)
			total := uint64(0)
			used := uint64(0)
			if err == nil && vm != nil {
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
			memInfo = mi
			return true
		}},
		{"disk", func(cctx context.Context) bool {
			u, err := disk.UsageWithContext(cctx, "/")
			if err != nil || u == nil || u.Total == 0 {
				return false
			}
			dsk = &snapshot.DiskInfo{
				Mount:      "/",
				TotalBytes: u.Total,
				UsedBytes:  u.Used,
				FSType:     u.Fstype,
			}
			return true
		}},
		{"packages", func(_ context.Context) bool {
			pkgs = countHomebrew()
			return len(pkgs) > 0
		}},
		{"load", func(cctx context.Context) bool {
			if avg, err := load.AvgWithContext(cctx); err == nil && avg != nil {
				loadAvg = []float64{
					math.Round(avg.Load1*100) / 100,
					math.Round(avg.Load5*100) / 100,
					math.Round(avg.Load15*100) / 100,
				}
				return true
			}
			return false
		}},
	}

	timings := runConcurrent(ctx, opts.PerCollectorTimeout, tasks)

	snap.Model = model
	snap.Vendor = "Apple"
	snap.OS = osInfo
	snap.VirtualType = virt
	snap.UptimeSeconds = uptime
	snap.CPUSummary = cpuInfo
	snap.GPUs = gpus
	snap.MemorySummary = memInfo
	snap.Disk = dsk
	snap.Displays = disps
	snap.Desktop = &snapshot.DesktopInfo{Name: "Aqua"}
	snap.Shell = collectShellEnv(opts)
	snap.Terminal = collectTerminalEnv(opts)
	snap.Init = "launchd"
	snap.Packages = pkgs
	snap.Load = loadAvg

	return timings
}

func countHomebrew() []snapshot.PackageCount {
	var out []snapshot.PackageCount
	formulae := 0
	for _, p := range []string{"/opt/homebrew/Cellar", "/usr/local/Cellar"} {
		if ents, err := os.ReadDir(p); err == nil {
			for _, e := range ents {
				if e.IsDir() {
					formulae++
				}
			}
		}
	}
	if formulae > 0 {
		out = append(out, snapshot.PackageCount{Manager: "brew", Count: formulae})
	}
	casks := 0
	for _, p := range []string{"/opt/homebrew/Caskroom", "/usr/local/Caskroom"} {
		if ents, err := os.ReadDir(p); err == nil {
			for _, e := range ents {
				if e.IsDir() {
					casks++
				}
			}
		}
	}
	if casks > 0 {
		out = append(out, snapshot.PackageCount{Manager: "brew-cask", Count: casks})
	}
	return out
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
