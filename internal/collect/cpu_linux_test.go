//go:build linux

package collect

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestParseAndResolveCPULinuxHelpers(t *testing.T) {
	armCPUInfo := strings.Join([]string{
		"processor\t: 0",
		"CPU implementer\t: 0x41",
		"CPU part\t: 0xd0b",
		"processor\t: 1",
		"CPU implementer\t: 0x41",
		"CPU part\t: 0xd0b",
	}, "\n")
	raw := parseProcCPUInfo(strings.NewReader(armCPUInfo))
	if raw.logical != 2 || raw.implementer != "0x41" || raw.part != "0xd0b" {
		t.Fatalf("parseProcCPUInfo(arm) = %+v", raw)
	}
	if got := resolveCPUModelLinux(raw, "Raspberry Pi 5 Model B Rev 1.0"); got != "ARM Cortex-A76 (BCM2712)" {
		t.Errorf("resolveCPUModelLinux(pi5) = %q", got)
	}
	if got := resolveCPUModelLinux(rawProcCPU{}, "Raspberry Pi Zero 2 W Rev 1.0"); got != "RP3A0" {
		t.Errorf("resolveCPUModelLinux(pi zero 2 empty proc) = %q", got)
	}

	x86CPUInfo := strings.Join([]string{
		"processor : 0",
		"model name : AMD Ryzen 9 7950X",
		"cpu cores : 16",
		"cpu MHz : 4499.8",
		"processor : 1",
		"cpu MHz : 5200.4",
	}, "\n")
	rx := parseProcCPUInfo(strings.NewReader(x86CPUInfo))
	if rx.model != "AMD Ryzen 9 7950X" || rx.physCores != 16 || rx.logical != 2 {
		t.Fatalf("parseProcCPUInfo(x86) = %+v", rx)
	}

	fsWithFreq := fstest.MapFS{
		"sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq": {Data: []byte("2400000\n")},
	}
	if got := resolveCPUMaxMHzLinux(fsWithFreq, 1800.0); got != 2400 {
		t.Errorf("resolveCPUMaxMHzLinux(cpufreq) = %d, want 2400", got)
	}
	if got := resolveCPUMaxMHzLinux(fstest.MapFS{}, 5200.4); got != 5200 {
		t.Errorf("resolveCPUMaxMHzLinux(proc fallback) = %d, want 5200", got)
	}
}
