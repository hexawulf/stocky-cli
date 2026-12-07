//go:build linux

package collect

import (
	"context"
	"io/fs"
	"path"
	"strings"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

var pciVendors = map[string]string{
	"0x10de": "NVIDIA",
	"0x1002": "AMD",
	"0x8086": "Intel",
	"0x1af4": "VirtIO",
	"0x1234": "QEMU",
	"0x15ad": "VMware",
	"0x14e4": "Broadcom",
	"0x1a03": "ASPEED",
	"0x102b": "Matrox",
	"0x1414": "Microsoft",
}

func collectGPUsLinux(ctx context.Context, fsys fs.FS, opts Options, model string) []snapshot.GPUInfo {
	var gpus []snapshot.GPUInfo

	// Check optional lspci -mm probe first on real hosts for full device names.
	if out, ok := runProbe(ctx, opts, "lspci", "-mm"); ok {
		gpus = parseLspciMM(string(out))
	}

	// Fall back to /sys/bus/pci/devices class 0x03xxxx if lspci found nothing or wasn't run.
	if len(gpus) == 0 {
		gpus = readSysfsPCIGPUs(fsys)
	}

	// Raspberry Pi VideoCore GPU from model profile when no PCI GPU was found.
	if len(gpus) == 0 {
		if pi, ok := detectPiProfile(model); ok && pi.gpu != "" {
			gpus = append(gpus, snapshot.GPUInfo{Name: pi.gpu, Vendor: "Broadcom"})
		}
	}
	return gpus
}

func readSysfsPCIGPUs(fsys fs.FS) []snapshot.GPUInfo {
	entries, err := fs.ReadDir(fsys, "sys/bus/pci/devices")
	if err != nil {
		return nil
	}
	var gpus []snapshot.GPUInfo
	for _, e := range entries {
		dir := path.Join("sys/bus/pci/devices", e.Name())
		cls := strings.ToLower(readFSTrimmed(fsys, path.Join(dir, "class")))
		if !strings.HasPrefix(cls, "0x03") {
			continue
		}
		vendID := strings.ToLower(readFSTrimmed(fsys, path.Join(dir, "vendor")))
		devID := strings.ToLower(readFSTrimmed(fsys, path.Join(dir, "device")))
		vendor := pciVendors[vendID]
		// Optional friendly label in synthetic fixtures or kernel-provided label.
		label := readFSTrimmed(fsys, path.Join(dir, "label"))
		name := label
		if name == "" {
			if vendor != "" {
				name = vendor + " Graphics"
				if devID != "" {
					name = vendor + " GPU (" + strings.TrimPrefix(devID, "0x") + ")"
				}
			} else if vendID != "" {
				name = "PCI Display " + strings.TrimPrefix(vendID, "0x") + ":" + strings.TrimPrefix(devID, "0x")
			}
		}
		if name != "" {
			gpus = append(gpus, snapshot.GPUInfo{Name: name, Vendor: vendor})
		}
	}
	return gpus
}

func parseLspciMM(out string) []snapshot.GPUInfo {
	var gpus []snapshot.GPUInfo
	for _, line := range strings.Split(out, "\n") {
		fields := splitQuotedFields(line)
		if len(fields) < 4 {
			continue
		}
		cls := strings.ToLower(fields[1])
		if !strings.Contains(cls, "vga") && !strings.Contains(cls, "3d controller") && !strings.Contains(cls, "display controller") {
			continue
		}
		vendor := shortenGPUVendor(fields[2])
		device := fields[3]
		name := device
		if vendor != "" && !strings.Contains(strings.ToLower(device), strings.ToLower(vendor)) {
			name = vendor + " " + device
		}
		gpus = append(gpus, snapshot.GPUInfo{Name: name, Vendor: vendor})
	}
	return gpus
}

func splitQuotedFields(line string) []string {
	var fields []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '"':
			inQuote = !inQuote
		case c == ' ' && !inQuote:
			if cur.Len() > 0 {
				fields = append(fields, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		fields = append(fields, cur.String())
	}
	return fields
}

func shortenGPUVendor(v string) string {
	low := strings.ToLower(v)
	switch {
	case strings.Contains(low, "nvidia"):
		return "NVIDIA"
	case strings.Contains(low, "intel"):
		return "Intel"
	case strings.Contains(low, "advanced micro devices"), strings.Contains(low, "amd"), strings.Contains(low, "ati technologies"):
		return "AMD"
	default:
		return strings.TrimSpace(v)
	}
}
