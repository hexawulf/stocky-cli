//go:build windows

package collect

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

var (
	modKernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalMemoryStatus  = modKernel32.NewProc("GlobalMemoryStatusEx")
	procGetTickCount64      = modKernel32.NewProc("GetTickCount64")
	procGetSystemPowerStat  = modKernel32.NewProc("GetSystemPowerStatus")
	modUser32               = windows.NewLazySystemDLL("user32.dll")
	procEnumDisplaySettings = modUser32.NewProc("EnumDisplaySettingsW")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

type devModeW struct {
	DeviceName    [32]uint16
	SpecVersion   uint16
	DriverVersion uint16
	Size          uint16
	DriverExtra   uint16
	Fields        uint32
	Orientation   int32
	FixedOutput   int32
	Color         int16
	Duplex        int16
	YResolution   int16
	TTOption      int16
	Collate       int16
	FormName      [32]uint16
	LogPixels     uint16
	BitsPerPel    uint32
	PelsWidth     uint32
	PelsHeight    uint32
	DisplayFlags  uint32
	DisplayFreq   uint32
	ICMMethod     uint32
	ICMIntent     uint32
	MediaType     uint32
	DitherType    uint32
	Reserved1     uint32
	Reserved2     uint32
	PanningWidth  uint32
	PanningHeight uint32
}

func collectPlatform(ctx context.Context, opts Options, snap *snapshot.Snapshot) []Timing {
	if opts.ShowHostname {
		if h, err := os.Hostname(); err == nil {
			snap.Hostname = h
		}
	}

	var (
		model   string
		vendor  string
		board   string
		virt    string
		osInfo  *snapshot.OSInfo
		uptime  int64
		cpuInfo *snapshot.CPUInfo
		gpus    []snapshot.GPUInfo
		memInfo *snapshot.MemoryInfo
		dsk     *snapshot.DiskInfo
		disps   []snapshot.DisplayInfo
		batt    *snapshot.BatteryInfo
	)

	tasks := []task{
		{"machine", func(_ context.Context) bool {
			model, vendor, board, virt = readMachineWindows()
			return model != ""
		}},
		{"os", func(_ context.Context) bool {
			osInfo = readOSWindows()
			return osInfo != nil
		}},
		{"uptime", func(_ context.Context) bool {
			r, _, _ := procGetTickCount64.Call()
			sec := int64(r / 1000)
			if sec >= 60 {
				uptime = (sec / 60) * 60
				return true
			}
			return false
		}},
		{"cpu", func(_ context.Context) bool {
			cpuInfo = readCPUWindows()
			return cpuInfo != nil
		}},
		{"gpu", func(_ context.Context) bool {
			gpus = readGPUsWindows()
			return len(gpus) > 0
		}},
		{"memory", func(_ context.Context) bool {
			memInfo = readMemWindows()
			return memInfo != nil
		}},
		{"disk", func(_ context.Context) bool {
			dsk = readDiskWindows()
			return dsk != nil
		}},
		{"display", func(_ context.Context) bool {
			disps = readDisplaysWindows()
			return len(disps) > 0
		}},
		{"battery", func(_ context.Context) bool {
			batt = readBatteryWindows()
			return batt != nil
		}},
	}

	timings := runConcurrent(ctx, opts.PerCollectorTimeout, tasks)

	snap.Model = model
	snap.Vendor = vendor
	snap.Board = board
	snap.VirtualType = virt
	snap.OS = osInfo
	snap.UptimeSeconds = uptime
	snap.CPUSummary = cpuInfo
	snap.GPUs = gpus
	snap.MemorySummary = memInfo
	snap.Disk = dsk
	snap.Displays = disps
	if len(disps) > 0 {
		snap.Desktop = &snapshot.DesktopInfo{Name: "Explorer"}
	}
	snap.Shell = detectWindowsShell(opts)
	snap.Terminal = collectTerminalEnv(opts)
	snap.Battery = batt

	return timings
}

func readMachineWindows() (model, vendor, board, virt string) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, registry.QUERY_VALUE)
	if err != nil {
		return "", "", "", ""
	}
	defer func() { _ = k.Close() }()

	vendor, _, _ = k.GetStringValue("SystemManufacturer")
	prod, _, _ := k.GetStringValue("SystemProductName")
	board, _, _ = k.GetStringValue("BaseBoardProduct")

	low := strings.ToLower(vendor + " " + prod)
	switch {
	case strings.Contains(low, "qemu"), strings.Contains(low, "kvm"):
		virt = "kvm"
	case strings.Contains(low, "vmware"):
		virt = "vmware"
	case strings.Contains(low, "virtualbox"):
		virt = "virtualbox"
	case strings.Contains(low, "microsoft corporation") && strings.Contains(low, "virtual machine"):
		virt = "hyperv"
	}

	if isPlaceholderModel(vendor) {
		vendor = ""
	}
	if isPlaceholderModel(prod) {
		prod = ""
	}
	if isPlaceholderModel(board) {
		board = ""
	}
	switch {
	case prod != "" && vendor != "" && !strings.HasPrefix(strings.ToLower(prod), strings.ToLower(vendor)):
		model = vendor + " " + prod
	case prod != "":
		model = prod
	case board != "":
		model = board
	}
	return model, vendor, board, virt
}

func readOSWindows() *snapshot.OSInfo {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return &snapshot.OSInfo{Name: "Windows", ID: "windows", Pretty: "Windows"}
	}
	defer func() { _ = k.Close() }()

	prod, _, _ := k.GetStringValue("ProductName")
	dispVer, _, _ := k.GetStringValue("DisplayVersion")
	buildStr, _, _ := k.GetStringValue("CurrentBuildNumber")
	buildNum, _ := strconv.Atoi(buildStr)

	// Windows 11 still reports "Windows 10 ..." in ProductName; fix when build >= 22000.
	if buildNum >= 22000 && strings.Contains(prod, "Windows 10") {
		prod = strings.Replace(prod, "Windows 10", "Windows 11", 1)
	}
	if prod == "" {
		prod = "Windows"
	}
	pretty := prod
	if dispVer != "" {
		pretty += " " + dispVer
	}
	ver := dispVer
	if buildStr != "" {
		if ver != "" {
			ver = ver + " (build " + buildStr + ")"
		} else {
			ver = "build " + buildStr
		}
	}
	kern := ""
	if buildStr != "" {
		kern = "NT 10.0." + buildStr
	}
	return &snapshot.OSInfo{
		Name:    prod,
		Version: ver,
		ID:      "windows",
		Pretty:  pretty,
		Kernel:  kern,
	}
}

func readCPUWindows() *snapshot.CPUInfo {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE)
	if err != nil {
		return &snapshot.CPUInfo{LogicalCores: runtime.NumCPU()}
	}
	defer func() { _ = k.Close() }()
	name, _, _ := k.GetStringValue("ProcessorNameString")
	mhz, _, _ := k.GetIntegerValue("~MHz")
	return &snapshot.CPUInfo{
		Model:        strings.TrimSpace(name),
		LogicalCores: runtime.NumCPU(),
		MaxMHz:       int(mhz),
	}
}

func readGPUsWindows() []snapshot.GPUInfo {
	base := `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, base, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer func() { _ = k.Close() }()
	subs, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	var out []snapshot.GPUInfo
	for _, sub := range subs {
		if len(sub) != 4 {
			continue
		}
		sk, err := registry.OpenKey(registry.LOCAL_MACHINE, base+`\`+sub, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		desc, _, derr := sk.GetStringValue("DriverDesc")
		_ = sk.Close()
		if derr == nil && desc != "" {
			out = append(out, snapshot.GPUInfo{Name: strings.TrimSpace(desc)})
		}
	}
	return out
}

func readMemWindows() *snapshot.MemoryInfo {
	var st memoryStatusEx
	st.Length = uint32(unsafe.Sizeof(st))
	r, _, _ := procGlobalMemoryStatus.Call(uintptr(unsafe.Pointer(&st)))
	if r == 0 || st.TotalPhys == 0 {
		return nil
	}
	used := uint64(0)
	if st.TotalPhys > st.AvailPhys {
		used = st.TotalPhys - st.AvailPhys
	}
	var swapTotal, swapUsed uint64
	if st.TotalPageFile > st.TotalPhys {
		swapTotal = st.TotalPageFile - st.TotalPhys
		if st.TotalPageFile > st.AvailPageFile {
			commitUsed := st.TotalPageFile - st.AvailPageFile
			if commitUsed > used {
				swapUsed = commitUsed - used
			}
		}
	}
	return &snapshot.MemoryInfo{
		TotalBytes:     st.TotalPhys,
		UsedBytes:      used,
		SwapTotalBytes: swapTotal,
		SwapUsedBytes:  swapUsed,
	}
}

func readDiskWindows() *snapshot.DiskInfo {
	root, err := windows.UTF16PtrFromString(`C:\`)
	if err != nil {
		return nil
	}
	var avail, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(root, &avail, &total, &free); err != nil || total == 0 {
		return nil
	}
	var used uint64
	if total > free {
		used = total - free
	}
	fsBuf := make([]uint16, 64)
	_ = windows.GetVolumeInformation(root, nil, 0, nil, nil, nil, &fsBuf[0], uint32(len(fsBuf)))
	return &snapshot.DiskInfo{
		Mount:      `C:\`,
		TotalBytes: total,
		UsedBytes:  used,
		FSType:     windows.UTF16ToString(fsBuf),
	}
}

func readDisplaysWindows() []snapshot.DisplayInfo {
	const enumCurrentSettings = ^uint32(0) // (DWORD)-1
	var dm devModeW
	dm.Size = uint16(unsafe.Sizeof(dm))
	r, _, _ := procEnumDisplaySettings.Call(0, uintptr(enumCurrentSettings), uintptr(unsafe.Pointer(&dm)))
	if r == 0 || dm.PelsWidth == 0 || dm.PelsHeight == 0 {
		return nil
	}
	return []snapshot.DisplayInfo{{
		Resolution: fmt.Sprintf("%dx%d", dm.PelsWidth, dm.PelsHeight),
		RefreshHz:  int(dm.DisplayFreq),
	}}
}

func readBatteryWindows() *snapshot.BatteryInfo {
	var st systemPowerStatus
	r, _, _ := procGetSystemPowerStat.Call(uintptr(unsafe.Pointer(&st)))
	if r == 0 || st.BatteryFlag == 128 || st.BatteryLifePercent > 100 {
		return nil
	}
	status := "Discharging"
	if st.ACLineStatus == 1 {
		status = "Charging"
		if st.BatteryLifePercent == 100 {
			status = "Full"
		}
	}
	return &snapshot.BatteryInfo{Percent: int(st.BatteryLifePercent), Status: status}
}

func detectWindowsShell(opts Options) string {
	if s := collectShellEnv(opts); s != "" {
		return s
	}
	if getEnv(opts, "PSModulePath") != "" {
		return "PowerShell"
	}
	return "cmd"
}
