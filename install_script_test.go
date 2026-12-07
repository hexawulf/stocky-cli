//go:build linux || darwin

package stockycli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// installTarget mirrors detect_target in install.sh for the CI runners.
func installTarget(t *testing.T) string {
	t.Helper()
	switch runtime.GOARCH {
	case "amd64", "arm64":
		return runtime.GOOS + "-" + runtime.GOARCH
	default:
		t.Fatalf("add %s to installTarget", runtime.GOARCH)
		return ""
	}
}

// fakeRelease writes a file:// mirror with one archive (holding a stub
// `stocky` script) and a SHA256SUMS, laid out like a GitHub release.
func fakeRelease(t *testing.T, version string, tamper bool) (baseURL string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "v"+version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("stocky-%s-%s", version, installTarget(t))
	stub := fmt.Sprintf("#!/bin/sh\necho \"stocky %s\"\n", version)

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, h := range []*tar.Header{
		{Name: name + "/", Mode: 0o755, Typeflag: tar.TypeDir},
		{Name: name + "/stocky", Mode: 0o755, Size: int64(len(stub)), Typeflag: tar.TypeReg},
	} {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(stub)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	archive := name + ".tar.gz"
	if err := os.WriteFile(filepath.Join(dir, archive), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	hexSum := hex.EncodeToString(sum[:])
	if tamper {
		hexSum = strings.Repeat("0", 64)
	}
	sums := fmt.Sprintf(
		"%s  stocky-share-%s-%s.tar.gz\n%s  %s\n%s  stocky-%s-other-arch.tar.gz\n",
		strings.Repeat("2", 64), version, installTarget(t),
		hexSum, archive,
		strings.Repeat("1", 64), version,
	)
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums), 0o644); err != nil {
		t.Fatal(err)
	}
	return "file://" + root
}

func runInstall(t *testing.T, baseURL string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{"install.sh"}, args...)...)
	cmd.Env = append(os.Environ(), "STOCKY_BASE_URL="+baseURL, "NO_COLOR=1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallScript(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		if _, err := exec.LookPath("wget"); err != nil {
			t.Fatal("install.sh test needs curl or wget on the runner")
		}
	}

	t.Run("installs_and_verifies", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "bin")
		out, err := runInstall(t, fakeRelease(t, "9.8.7", false), "--version", "v9.8.7", "--dir", dir)
		if err != nil {
			t.Fatalf("install failed: %v\n%s", err, out)
		}
		if !strings.Contains(out, "SHA-256 verified") || !strings.Contains(out, "Installed stocky 9.8.7") {
			t.Errorf("unexpected output:\n%s", out)
		}
		fi, err := os.Stat(filepath.Join(dir, "stocky"))
		if err != nil || fi.Mode().Perm()&0o111 == 0 {
			t.Fatalf("binary missing or not executable: %v", err)
		}
		// A second run reports an upgrade from the installed version.
		out, err = runInstall(t, fakeRelease(t, "9.8.8", false), "--version", "9.8.8", "--dir", dir)
		if err != nil || !strings.Contains(out, "Upgraded stocky 9.8.7 -> 9.8.8") {
			t.Fatalf("upgrade: %v\n%s", err, out)
		}
	})

	t.Run("checksum_mismatch_installs_nothing", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "bin")
		out, err := runInstall(t, fakeRelease(t, "9.8.7", true), "--version", "9.8.7", "--dir", dir)
		if err == nil || !strings.Contains(out, "checksum mismatch") {
			t.Fatalf("want checksum failure, got err=%v\n%s", err, out)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("install dir was created despite the failed checksum")
		}
	})

	t.Run("dry_run_downloads_nothing", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "bin")
		out, err := runInstall(t, "file:///nonexistent", "--version", "9.8.7", "--dir", dir, "--dry-run")
		if err != nil || !strings.Contains(out, "Dry run") {
			t.Fatalf("dry run: %v\n%s", err, out)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("dry run created the install dir")
		}
	})

	t.Run("rejects_bad_input", func(t *testing.T) {
		for _, args := range [][]string{
			{"--version", "9.8.7/../../evil"},
			{"--version", "1.2"},
			{"--version", "9.8.7", "--bogus"},
			{}, // STOCKY_BASE_URL without --version
		} {
			if out, err := runInstall(t, "file:///nonexistent", append(args, "--dry-run")...); err == nil {
				t.Errorf("%v: want failure, got success\n%s", args, out)
			}
		}
	})
}
