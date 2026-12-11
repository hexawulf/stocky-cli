//go:build linux

package collect

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

func collectPlatform(ctx context.Context, opts Options, snap *snapshot.Snapshot) []Timing {
	fsys := opts.RootFS
	if fsys == nil {
		fsys = os.DirFS("/")
	}

	// Hostname only on explicit opt-in.
	if opts.ShowHostname {
		if opts.RootFS != nil {
			snap.Hostname = readFSTrimmed(fsys, "etc/hostname")
		} else if h, err := os.Hostname(); err == nil {
			snap.Hostname = h
		}
	}

	// Real-host arch refinement via uname (distinguishes armv7l vs armv6l).
	if opts.RootFS == nil {
		var u unix.Utsname
		if unix.Uname(&u) == nil {
			if m := unix.ByteSliceToString(u.Machine[:]); m != "" {
				snap.Platform = normalizeArch(m)
			}
		}
	} else if archHint := readFSTrimmed(fsys, "proc/sys/kernel/arch"); archHint != "" {
		snap.Platform = normalizeArch(archHint)
	}

	// Pre-read Synology and machine model so dependent collectors (CPU, GPU, Disk) can use them.
	syno, isSyno := detectSynology(fsys)
	model, vendor, board := readMachineLinux(fsys, syno, isSyno)
	snap.Model = model
	snap.Vendor = vendor
	snap.Board = board

	tasks := []task{
		{"os", func(_ context.Context) bool {
			snap.OS = readOSLinux(fsys, syno, isSyno)
			return snap.OS != nil
		}},
		{"virtualization", func(_ context.Context) bool {
			snap.VirtualType = detectVirtLinux(fsys)
			return snap.VirtualType != ""
		}},
		{"uptime", func(_ context.Context) bool {
			snap.UptimeSeconds = readUptimeLinux(fsys)
			return snap.UptimeSeconds > 0
		}},
		{"cpu", func(_ context.Context) bool {
			snap.CPUSummary = readCPULinux(fsys, model)
			return snap.CPUSummary != nil
		}},
		{"gpu", func(cctx context.Context) bool {
			snap.GPUs = collectGPUsLinux(cctx, fsys, opts, model)
			return len(snap.GPUs) > 0
		}},
		{"memory", func(_ context.Context) bool {
			snap.MemorySummary = readMemLinux(fsys)
			return snap.MemorySummary != nil
		}},
		{"disk", func(_ context.Context) bool {
			snap.Disk = readDiskLinux(fsys, opts, isSyno)
			return snap.Disk != nil
		}},
		{"display", func(_ context.Context) bool {
			snap.Displays = readDisplaysLinux(fsys)
			return len(snap.Displays) > 0
		}},
		{"session", func(_ context.Context) bool {
			snap.Desktop = collectDesktopEnv(opts)
			snap.Shell = collectShellEnv(opts)
			snap.Terminal = collectTerminalEnv(opts)
			if snap.Terminal == "" && opts.RootFS == nil {
				snap.Terminal = detectParentTerminalLinux(fsys)
			}
			return snap.Desktop != nil || snap.Shell != "" || snap.Terminal != ""
		}},
		{"init", func(_ context.Context) bool {
			snap.Init = readInitLinux(fsys)
			return snap.Init != ""
		}},
		{"packages", func(cctx context.Context) bool {
			snap.Packages = collectPackagesLinux(cctx, fsys, opts)
			return len(snap.Packages) > 0
		}},
		{"temperature", func(_ context.Context) bool {
			snap.TemperatureC = readTempLinux(fsys)
			return snap.TemperatureC != nil
		}},
		{"battery", func(_ context.Context) bool {
			snap.Battery = readBatteryLinux(fsys)
			return snap.Battery != nil
		}},
		{"load", func(_ context.Context) bool {
			snap.Load = readLoadLinux(fsys)
			return len(snap.Load) > 0
		}},
	}
	return runConcurrent(ctx, opts.PerCollectorTimeout, tasks)
}

func readMachineLinux(fsys fs.FS, syno synoInfo, isSyno bool) (model, vendor, board string) {
	if isSyno {
		return syno.model, "Synology", ""
	}
	if dt := readFSTrimmed(fsys, "proc/device-tree/model"); dt != "" {
		if pi, ok := detectPiProfile(dt); ok {
			return dt, "Raspberry Pi Ltd", pi.soc
		}
		return dt, "", ""
	}
	return assembleModel(
		readFSTrimmed(fsys, "sys/class/dmi/id/sys_vendor"),
		readFSTrimmed(fsys, "sys/class/dmi/id/product_name"),
		readFSTrimmed(fsys, "sys/class/dmi/id/board_name"),
	)
}

func readOSLinux(fsys fs.FS, syno synoInfo, isSyno bool) *snapshot.OSInfo {
	kernel := readFSTrimmed(fsys, "proc/sys/kernel/osrelease")
	if isSyno {
		return syno.toOS(kernel)
	}
	raw := readFSTrimmed(fsys, "etc/os-release")
	if raw == "" {
		raw = readFSTrimmed(fsys, "usr/lib/os-release")
	}
	info := &snapshot.OSInfo{Kernel: kernel}
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := parseKV(line)
		if !ok {
			continue
		}
		switch k {
		case "NAME":
			info.Name = v
		case "VERSION_ID":
			info.Version = v
		case "VERSION_CODENAME":
			info.Codename = v
		case "ID":
			info.ID = strings.ToLower(v)
		case "ID_LIKE":
			info.IDLike = strings.ToLower(v)
		case "PRETTY_NAME":
			info.Pretty = v
		}
	}
	if info.Pretty == "" && info.Name != "" {
		info.Pretty = strings.TrimSpace(info.Name + " " + info.Version)
	}
	if *info == (snapshot.OSInfo{}) {
		return nil
	}
	return info
}

func detectVirtLinux(fsys fs.FS) string {
	kernel := strings.ToLower(readFSTrimmed(fsys, "proc/sys/kernel/osrelease"))
	if strings.Contains(kernel, "microsoft") || strings.Contains(kernel, "wsl") {
		return "Windows Subsystem for Linux 2"
	}
	if _, err := fs.Stat(fsys, ".dockerenv"); err == nil {
		return "container (docker)"
	}
	if _, err := fs.Stat(fsys, "run/.containerenv"); err == nil {
		return "container (podman)"
	}
	if cg := strings.ToLower(readFSTrimmed(fsys, "proc/1/cgroup")); cg != "" {
		switch {
		case strings.Contains(cg, "docker"):
			return "container (docker)"
		case strings.Contains(cg, "lxc"):
			return "container (lxc)"
		case strings.Contains(cg, "kubepods"):
			return "container (kubernetes)"
		}
	}
	if v := matchVirtDMI(readFSTrimmed(fsys, "sys/class/dmi/id/product_name") + " " + readFSTrimmed(fsys, "sys/class/dmi/id/sys_vendor")); v != "" {
		return v
	}
	return strings.ToLower(readFSTrimmed(fsys, "sys/hypervisor/type"))
}

func readUptimeLinux(fsys fs.FS) int64 {
	raw := readFSTrimmed(fsys, "proc/uptime")
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return 0
	}
	sec, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || sec < 60 {
		return 0
	}
	return (int64(sec) / 60) * 60
}

var armParts = map[string]string{
	"0x41:0xb76": "ARM1176JZF-S",
	"0x41:0xd03": "ARM Cortex-A53",
	"0x41:0xd04": "ARM Cortex-A35",
	"0x41:0xd05": "ARM Cortex-A55",
	"0x41:0xd07": "ARM Cortex-A57",
	"0x41:0xd08": "ARM Cortex-A72",
	"0x41:0xd09": "ARM Cortex-A73",
	"0x41:0xd0a": "ARM Cortex-A75",
	"0x41:0xd0b": "ARM Cortex-A76",
	"0x41:0xd0c": "ARM Neoverse-N1",
	"0x41:0xd40": "ARM Neoverse-V1",
	"0x41:0xd46": "ARM Cortex-A510",
	"0x41:0xd47": "ARM Cortex-A710",
	"0x41:0xd48": "ARM Cortex-X2",
	"0x41:0xd49": "ARM Neoverse-N2",
}

type rawProcCPU struct {
	model       string
	implementer string
	part        string
	logical     int
	physCores   int
	mhz         float64
}

func readCPULinux(fsys fs.FS, machineModel string) *snapshot.CPUInfo {
	f, err := fsys.Open("proc/cpuinfo")
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	raw := parseProcCPUInfo(f)
	model := resolveCPUModelLinux(raw, machineModel)
	if model == "" && raw.logical == 0 {
		return nil
	}
	phys := raw.physCores
	if phys == 0 {
		phys = raw.logical
	}
	return &snapshot.CPUInfo{
		Model:         model,
		PhysicalCores: phys,
		LogicalCores:  raw.logical,
		MaxMHz:        resolveCPUMaxMHzLinux(fsys, raw.mhz),
	}
}

func parseProcCPUInfo(r io.Reader) rawProcCPU {
	var c rawProcCPU
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		c.applyField(strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v))
	}
	return c
}

func (c *rawProcCPU) applyField(k, v string) {
	switch k {
	case "processor":
		c.logical++
	case "model name":
		if c.model == "" {
			c.model = v
		}
	case "cpu implementer":
		if c.implementer == "" {
			c.implementer = strings.ToLower(v)
		}
	case "cpu part":
		if c.part == "" {
			c.part = strings.ToLower(v)
		}
	case "cpu cores":
		if c.physCores == 0 {
			c.physCores = parseSimpleInt(v)
		}
	case "cpu mhz":
		if fval, err := strconv.ParseFloat(v, 64); err == nil && fval > c.mhz {
			c.mhz = fval
		}
	}
}

func resolveCPUModelLinux(c rawProcCPU, machineModel string) string {
	model := c.model
	if model == "" && c.implementer != "" && c.part != "" {
		model = armParts[c.implementer+":"+c.part]
	}
	if pi, ok := detectPiProfile(machineModel); ok && pi.soc != "" {
		if model == "" {
			model = pi.soc
		} else if !strings.Contains(model, pi.soc) {
			model += " (" + pi.soc + ")"
		}
	}
	return model
}

func resolveCPUMaxMHzLinux(fsys fs.FS, procMHz float64) int {
	if khz := parseSimpleInt(readFSTrimmed(fsys, "sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq")); khz > 0 {
		return khz / 1000
	}
	return int(math.Round(procMHz))
}

func readMemLinux(fsys fs.FS) *snapshot.MemoryInfo {
	f, err := fsys.Open("proc/meminfo")
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	vals := map[string]uint64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		idx := strings.IndexByte(line, ':')
		if idx < 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		fields := strings.Fields(line[idx+1:])
		if len(fields) == 0 {
			continue
		}
		if n, perr := strconv.ParseUint(fields[0], 10, 64); perr == nil {
			vals[k] = n * 1024 // /proc/meminfo values are KiB
		}
	}
	total := vals["MemTotal"]
	if total == 0 {
		return nil
	}
	avail, hasAvail := vals["MemAvailable"]
	if !hasAvail {
		avail = vals["MemFree"] + vals["Buffers"] + vals["Cached"]
	}
	var used uint64
	if total > avail {
		used = total - avail
	}
	swapTotal := vals["SwapTotal"]
	var swapUsed uint64
	if swapTotal > vals["SwapFree"] {
		swapUsed = swapTotal - vals["SwapFree"]
	}
	return &snapshot.MemoryInfo{
		TotalBytes:     total,
		UsedBytes:      used,
		SwapTotalBytes: swapTotal,
		SwapUsedBytes:  swapUsed,
	}
}

func readDiskLinux(fsys fs.FS, opts Options, isSyno bool) *snapshot.DiskInfo {
	mounts := parseMountsFS(fsys)
	target := "/"
	if isSyno {
		if _, ok := mounts["/volume1"]; ok {
			target = "/volume1"
		}
	}
	fsType := mounts[target]

	var total, used uint64
	switch {
	case opts.StatFS != nil:
		var err error
		total, used, err = opts.StatFS(target)
		if err != nil {
			return nil
		}
	case opts.RootFS != nil:
		// Synthetic fixture support: optional proc/stocky_statfs ("<mount> <total> <used>").
		t, u, ok := readSyntheticStatfs(fsys, target)
		if !ok {
			return nil
		}
		total, used = t, u
	default:
		var st unix.Statfs_t
		if err := unix.Statfs(target, &st); err != nil {
			return nil
		}
		bsize := uint64(st.Bsize)
		total = st.Blocks * bsize
		free := st.Bfree * bsize
		if total > free {
			used = total - free
		}
	}
	if total == 0 {
		return nil
	}
	return &snapshot.DiskInfo{
		Mount:      target,
		TotalBytes: total,
		UsedBytes:  used,
		FSType:     fsType,
	}
}

func parseMountsFS(fsys fs.FS) map[string]string {
	res := map[string]string{}
	f, err := fsys.Open("proc/mounts")
	if err != nil {
		return res
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 3 {
			res[fields[1]] = fields[2]
		}
	}
	return res
}

func readSyntheticStatfs(fsys fs.FS, target string) (total, used uint64, ok bool) {
	raw := readFSTrimmed(fsys, "proc/stocky_statfs")
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) == 3 && f[0] == target {
			t, e1 := strconv.ParseUint(f[1], 10, 64)
			u, e2 := strconv.ParseUint(f[2], 10, 64)
			if e1 == nil && e2 == nil {
				return t, u, true
			}
		}
	}
	return 0, 0, false
}

func readDisplaysLinux(fsys fs.FS) []snapshot.DisplayInfo {
	entries, err := fs.ReadDir(fsys, "sys/class/drm")
	if err != nil {
		return nil
	}
	var out []snapshot.DisplayInfo
	for _, e := range entries {
		if !strings.Contains(e.Name(), "-") {
			continue
		}
		dir := path.Join("sys/class/drm", e.Name())
		if readFSTrimmed(fsys, path.Join(dir, "status")) != "connected" {
			continue
		}
		modes := readFSTrimmed(fsys, path.Join(dir, "modes"))
		first := strings.SplitN(modes, "\n", 2)[0]
		first = strings.TrimSpace(first)
		if first == "" {
			continue
		}
		res, hz := parseModeLine(first)
		if res != "" {
			out = append(out, snapshot.DisplayInfo{Resolution: res, RefreshHz: hz})
		}
	}
	return out
}

func parseModeLine(s string) (string, int) {
	// Handles "2560x1440", "2560x1440@60", "3840x2160p60".
	if res, hzStr, ok := strings.Cut(s, "@"); ok {
		return strings.TrimRight(res, "pi"), parseSimpleInt(hzStr)
	}
	if res, hzStr, ok := strings.Cut(s, "p"); ok && strings.Contains(res, "x") {
		return res, parseSimpleInt(hzStr)
	}
	return strings.TrimRight(s, "pi"), 0
}

func readTempLinux(fsys fs.FS) *float64 {
	entries, err := fs.ReadDir(fsys, "sys/class/thermal")
	if err != nil {
		return nil
	}
	priority := map[string]int{
		"cpu-thermal":  1,
		"x86_pkg_temp": 2,
		"k10temp":      3,
		"coretemp":     4,
		"soc_thermal":  5,
		"soc-thermal":  5,
		"acpitz":       6,
	}
	bestPrio := 999
	var bestVal float64
	found := false

	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "thermal_zone") {
			continue
		}
		dir := path.Join("sys/class/thermal", e.Name())
		ztype := strings.ToLower(readFSTrimmed(fsys, path.Join(dir, "type")))
		raw := readFSTrimmed(fsys, path.Join(dir, "temp"))
		milli, err := strconv.Atoi(raw)
		if err != nil {
			continue
		}
		c := float64(milli) / 1000.0
		if c <= 0 || c > 130 {
			continue
		}
		p, ok := priority[ztype]
		if !ok {
			p = 50
		}
		if p < bestPrio {
			bestPrio = p
			bestVal = math.Round(c*10) / 10
			found = true
		}
	}
	if !found {
		return nil
	}
	return &bestVal
}

func readBatteryLinux(fsys fs.FS) *snapshot.BatteryInfo {
	entries, err := fs.ReadDir(fsys, "sys/class/power_supply")
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "BAT") {
			continue
		}
		dir := path.Join("sys/class/power_supply", e.Name())
		capStr := readFSTrimmed(fsys, path.Join(dir, "capacity"))
		if capStr == "" {
			continue
		}
		pct, err := strconv.Atoi(capStr)
		if err != nil || pct < 0 || pct > 100 {
			continue
		}
		status := readFSTrimmed(fsys, path.Join(dir, "status"))
		return &snapshot.BatteryInfo{Percent: pct, Status: status}
	}
	return nil
}

func readLoadLinux(fsys fs.FS) []float64 {
	raw := readFSTrimmed(fsys, "proc/loadavg")
	fields := strings.Fields(raw)
	if len(fields) < 3 {
		return nil
	}
	out := make([]float64, 3)
	for i := range 3 {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return nil
		}
		out[i] = math.Round(v*100) / 100
	}
	return out
}

func readInitLinux(fsys fs.FS) string {
	comm := strings.ToLower(readFSTrimmed(fsys, "proc/1/comm"))
	switch comm {
	case "":
		return ""
	case "openrc-init":
		return "openrc"
	case "s6-svscan":
		return "s6"
	default:
		return comm
	}
}

func detectParentTerminalLinux(fsys fs.FS) string {
	known := map[string]string{
		"kitty": "kitty", "alacritty": "Alacritty", "wezterm-gui": "WezTerm",
		"foot": "foot", "ghostty": "Ghostty", "gnome-terminal-": "GNOME Terminal",
		"konsole": "Konsole", "tmux": "tmux", "xterm": "xterm", "tilix": "Tilix",
	}
	ppid := os.Getppid()
	for range 4 {
		if ppid <= 1 {
			break
		}
		comm := strings.ToLower(readFSTrimmed(fsys, fmt.Sprintf("proc/%d/comm", ppid)))
		if name, ok := known[comm]; ok {
			return name
		}
		stat := readFSTrimmed(fsys, fmt.Sprintf("proc/%d/stat", ppid))
		if rp := strings.LastIndexByte(stat, ')'); rp > 0 && rp+2 < len(stat) {
			f := strings.Fields(stat[rp+2:])
			if len(f) >= 2 {
				ppid = parseSimpleInt(f[1])
				continue
			}
		}
		break
	}
	return ""
}

func parseKV(line string) (string, string, bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	k, v, ok := strings.Cut(line, "=")
	if !ok {
		return "", "", false
	}
	v = strings.Trim(strings.TrimSpace(v), `"'`)
	return strings.TrimSpace(k), v, true
}

func parseSimpleInt(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}
