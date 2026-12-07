package privacy

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSourceTreeDenyList enforces that no non-test Go source file calls
// privacy-sensitive OS APIs or reads identifying hardware files.
func TestSourceTreeDenyList(t *testing.T) {
	repoRoot := filepath.Join("..", "..")
	banned := []string{
		"host.Info(",
		"host.InfoWithContext(",
		"host.HostID(",
		"host.HostIDWithContext(",
		"host.Users(",
		"host.UsersWithContext(",
		"net.Interfaces(",
		"net.InterfaceAddrs(",
		"gopsutil/v4/net",
		"/etc/machine-id",
		"/var/lib/dbus/machine-id",
		"product_uuid",
		"product_serial",
		"board_serial",
		"chassis_serial",
		"serial-number",
		"MachineGuid",
		"boot_id",
	}

	err := filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "testdata" || name == "dist" || name == "docs" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		src := string(raw)
		for _, pat := range banned {
			if strings.Contains(src, pat) {
				t.Errorf("%s contains banned privacy source %q", path, pat)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
}
