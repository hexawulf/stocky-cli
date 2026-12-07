package collect

import (
	"testing"
	"testing/fstest"
)

// The testdata/fs trees spell PCI addresses with "_" (0000_00_02.0) because
// ":" is not a legal file name on Windows or in Go module zips. Real sysfs
// uses colons; the collector must not care about the entry name.
func TestReadSysfsPCIGPUsRealColonNames(t *testing.T) {
	fsys := fstest.MapFS{
		"sys/bus/pci/devices/0000:00:02.0/class":  {Data: []byte("0x030000\n")},
		"sys/bus/pci/devices/0000:00:02.0/vendor": {Data: []byte("0x8086\n")},
		"sys/bus/pci/devices/0000:00:02.0/device": {Data: []byte("0xa780\n")},
		"sys/bus/pci/devices/0000:01:00.0/class":  {Data: []byte("0x030000\n")},
		"sys/bus/pci/devices/0000:01:00.0/vendor": {Data: []byte("0x10de\n")},
		"sys/bus/pci/devices/0000:01:00.0/label":  {Data: []byte("NVIDIA GeForce RTX 4070\n")},
		"sys/bus/pci/devices/0000:00:1f.3/class":  {Data: []byte("0x040300\n")}, // audio: skipped
	}
	gpus := readSysfsPCIGPUs(fsys)
	if len(gpus) != 2 {
		t.Fatalf("got %d GPUs, want 2: %+v", len(gpus), gpus)
	}
	if gpus[1].Name != "NVIDIA GeForce RTX 4070" {
		t.Errorf("label not used: %+v", gpus[1])
	}
	if gpus[0].Name == "" {
		t.Errorf("unlabelled GPU has no name: %+v", gpus[0])
	}
}
