//go:build linux

package collect

import (
	"context"
	"testing"
	"testing/fstest"
	"time"
)

func TestCollectEmptyFS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), DefaultTimeout)
	defer cancel()

	snap, timings, err := Collect(ctx, Options{
		Version:  "0.1.0",
		RootFS:   fstest.MapFS{},
		NoProbes: true,
		Now:      func() time.Time { return time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("Collect on empty FS returned error: %v", err)
	}
	if snap.Schema != "stocky.card/1" {
		t.Errorf("schema = %q, want stocky.card/1", snap.Schema)
	}
	if snap.CollectedAt != "2026-12-07" {
		t.Errorf("collectedAt = %q, want 2026-12-07", snap.CollectedAt)
	}
	if len(timings) == 0 {
		t.Errorf("expected collector timings")
	}
}

func TestCollectLinuxFixtures(t *testing.T) {
	fixedNow := func() time.Time { return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC) }

	t.Run("raspberry_pi_5", func(t *testing.T) {
		fsys := fstest.MapFS{
			"etc/os-release":            &fstest.MapFile{Data: []byte("NAME=\"Ubuntu\"\nVERSION_ID=\"26.04\"\nVERSION_CODENAME=resolute\nID=ubuntu\nID_LIKE=debian\nPRETTY_NAME=\"Ubuntu 26.04 LTS\"\n")},
			"proc/device-tree/model":    &fstest.MapFile{Data: []byte("Raspberry Pi 5 Model B Rev 1.0\x00")},
			"proc/sys/kernel/osrelease": &fstest.MapFile{Data: []byte("6.12.20-raspi\n")},
			"proc/sys/kernel/arch":      &fstest.MapFile{Data: []byte("aarch64\n")},
			"proc/uptime":               &fstest.MapFile{Data: []byte("86455.12 300000.00\n")},
			"proc/cpuinfo":              &fstest.MapFile{Data: []byte("processor : 0\nCPU implementer : 0x41\nCPU part : 0xd0b\n\nprocessor : 1\nCPU implementer : 0x41\nCPU part : 0xd0b\n\nprocessor : 2\nCPU implementer : 0x41\nCPU part : 0xd0b\n\nprocessor : 3\nCPU implementer : 0x41\nCPU part : 0xd0b\n")},
			"sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq": &fstest.MapFile{Data: []byte("2400000\n")},
			"proc/meminfo":                         &fstest.MapFile{Data: []byte("MemTotal: 8122272 kB\nMemAvailable: 5000000 kB\nSwapTotal: 2097152 kB\nSwapFree: 1900000 kB\n")},
			"proc/mounts":                          &fstest.MapFile{Data: []byte("/dev/nvme0n1p1 / ext4 rw 0 0\n")},
			"proc/stocky_statfs":                   &fstest.MapFile{Data: []byte("/ 500000000000 125000000000\n")},
			"sys/class/thermal/thermal_zone0/type": &fstest.MapFile{Data: []byte("cpu-thermal\n")},
			"sys/class/thermal/thermal_zone0/temp": &fstest.MapFile{Data: []byte("62300\n")},
			"proc/1/comm":                          &fstest.MapFile{Data: []byte("systemd\n")},
			"proc/loadavg":                         &fstest.MapFile{Data: []byte("0.42 0.55 0.61 1/300 1234\n")},
			"var/lib/dpkg/status":                  &fstest.MapFile{Data: []byte("Package: bash\nStatus: install ok installed\n\nPackage: coreutils\nStatus: install ok installed\n")},
		}

		snap, _, err := Collect(context.Background(), Options{
			Version: "0.1.0",
			RootFS:  fsys,
			Now:     fixedNow,
			LookupEnv: func(k string) string {
				if k == "SHELL" {
					return "/usr/bin/zsh"
				}
				return ""
			},
		})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		if snap.Model != "Raspberry Pi 5 Model B Rev 1.0" {
			t.Errorf("model = %q", snap.Model)
		}
		if snap.CPUSummary == nil || snap.CPUSummary.Model != "ARM Cortex-A76 (BCM2712)" || snap.CPUSummary.MaxMHz != 2400 || snap.CPUSummary.LogicalCores != 4 {
			t.Errorf("cpu = %+v", snap.CPUSummary)
		}
		if len(snap.GPUs) != 1 || snap.GPUs[0].Name != "Broadcom VideoCore VII" {
			t.Errorf("gpus = %+v", snap.GPUs)
		}
		if snap.TemperatureC == nil || *snap.TemperatureC != 62.3 {
			t.Errorf("temp = %v", snap.TemperatureC)
		}
		if snap.UptimeSeconds != 86400 {
			t.Errorf("uptime = %d, want 86400", snap.UptimeSeconds)
		}
		if snap.Disk == nil || snap.Disk.Mount != "/" || snap.Disk.FSType != "ext4" {
			t.Errorf("disk = %+v", snap.Disk)
		}
		if snap.Shell != "zsh" || snap.Init != "systemd" {
			t.Errorf("shell=%q init=%q", snap.Shell, snap.Init)
		}
		if len(snap.Packages) != 1 || snap.Packages[0].Manager != "dpkg" || snap.Packages[0].Count != 2 {
			t.Errorf("packages = %+v", snap.Packages)
		}
	})

	t.Run("synology_dsm", func(t *testing.T) {
		fsys := fstest.MapFS{
			"etc.defaults/VERSION":       &fstest.MapFile{Data: []byte("productversion=\"7.4\"\nbuildnumber=\"80102\"\n")},
			"etc.defaults/synoinfo.conf": &fstest.MapFile{Data: []byte("upnpmodelname=\"DS423+\"\n")},
			"proc/sys/kernel/osrelease":  &fstest.MapFile{Data: []byte("4.4.302+\n")},
			"proc/mounts":                &fstest.MapFile{Data: []byte("/dev/md0 / ext4 rw 0 0\n/dev/vg1/volume_1 /volume1 btrfs rw 0 0\n")},
			"proc/stocky_statfs":         &fstest.MapFile{Data: []byte("/volume1 16000000000000 14560000000000\n")},
		}
		snap, _, err := Collect(context.Background(), Options{Version: "0.1.0", RootFS: fsys, Now: fixedNow})
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		if snap.Model != "Synology DS423+" {
			t.Errorf("model = %q", snap.Model)
		}
		if snap.OS == nil || snap.OS.ID != "dsm" || snap.OS.Pretty != "DSM 7.4-80102" {
			t.Errorf("os = %+v", snap.OS)
		}
		if snap.Disk == nil || snap.Disk.Mount != "/volume1" || snap.Disk.FSType != "btrfs" {
			t.Errorf("disk = %+v", snap.Disk)
		}
	})

	t.Run("wsl2_and_docker", func(t *testing.T) {
		wslFS := fstest.MapFS{
			"proc/sys/kernel/osrelease": &fstest.MapFile{Data: []byte("5.15.167.4-microsoft-standard-WSL2\n")},
			"etc/os-release":            &fstest.MapFile{Data: []byte("NAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nID=ubuntu\n")},
		}
		snap, _, err := Collect(context.Background(), Options{Version: "0.1.0", RootFS: wslFS, Now: fixedNow})
		if err != nil {
			t.Fatalf("Collect WSL: %v", err)
		}
		if snap.VirtualType != "Windows Subsystem for Linux 2" {
			t.Errorf("virt = %q", snap.VirtualType)
		}

		dockerFS := fstest.MapFS{
			".dockerenv":           &fstest.MapFile{Data: []byte("")},
			"etc/os-release":       &fstest.MapFile{Data: []byte("NAME=\"Alpine Linux\"\nVERSION_ID=\"3.21\"\nID=alpine\n")},
			"lib/apk/db/installed": &fstest.MapFile{Data: []byte("P:musl\nV:1.2.5\n\nP:busybox\nV:1.37\n\n")},
		}
		dsnap, _, err := Collect(context.Background(), Options{Version: "0.1.0", RootFS: dockerFS, Now: fixedNow})
		if err != nil {
			t.Fatalf("Collect Docker: %v", err)
		}
		if dsnap.VirtualType != "container (docker)" {
			t.Errorf("docker virt = %q", dsnap.VirtualType)
		}
		if len(dsnap.Packages) != 1 || dsnap.Packages[0].Manager != "apk" || dsnap.Packages[0].Count != 2 {
			t.Errorf("apk packages = %+v", dsnap.Packages)
		}
	})
}

func TestParseLspciMM(t *testing.T) {
	sample := `00:02.0 "VGA compatible controller" "Intel Corporation" "UHD Graphics 630" -r02 "Lenovo" "Device"
01:00.0 "3D controller" "NVIDIA Corporation" "AD104 [GeForce RTX 4070]" -ra1 "ASUS" "Device"
00:1f.6 "Ethernet controller" "Intel Corporation" "I219-LM" "Lenovo" "Device"`
	gpus := parseLspciMM(sample)
	if len(gpus) != 2 {
		t.Fatalf("got %d GPUs, want 2: %+v", len(gpus), gpus)
	}
	if gpus[0].Vendor != "Intel" || gpus[1].Vendor != "NVIDIA" {
		t.Errorf("unexpected GPU vendors: %+v", gpus)
	}
}
