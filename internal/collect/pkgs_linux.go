//go:build linux

package collect

import (
	"bufio"
	"context"
	"io/fs"
	"strings"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

func collectPackagesLinux(ctx context.Context, fsys fs.FS, opts Options) []snapshot.PackageCount {
	counts := []struct {
		manager string
		count   int
	}{
		{"dpkg", countMatchingLines(fsys, "var/lib/dpkg/status", func(s string) bool { return s == "Status: install ok installed" })},
		{"pacman", countSubdirs(fsys, "var/lib/pacman/local", "")},
		{"apk", countMatchingLines(fsys, "lib/apk/db/installed", func(s string) bool { return strings.HasPrefix(s, "P:") })},
		{"flatpak", countSubdirs(fsys, "var/lib/flatpak/app", "")},
		{"snap", countSubdirs(fsys, "snap", "bin")},
		{"rpm", countRPM(ctx, fsys, opts)},
	}
	var out []snapshot.PackageCount
	for _, c := range counts {
		if c.count > 0 {
			out = append(out, snapshot.PackageCount{Manager: c.manager, Count: c.count})
		}
	}
	return out
}

func countMatchingLines(fsys fs.FS, name string, match func(string) bool) int {
	f, err := fsys.Open(name)
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	n := 0
	for sc.Scan() {
		if match(sc.Text()) {
			n++
		}
	}
	return n
}

func countSubdirs(fsys fs.FS, dir, skip string) int {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() && (skip == "" || e.Name() != skip) {
			n++
		}
	}
	return n
}

func countRPM(ctx context.Context, fsys fs.FS, opts Options) int {
	// Support fixture file var/lib/rpm/stocky_count when running against synthetic fs trees.
	if opts.RootFS != nil {
		if raw := readFSTrimmed(fsys, "var/lib/rpm/stocky_count"); raw != "" {
			if n := parseSimpleInt(raw); n > 0 {
				return n
			}
		}
		return 0
	}
	out, ok := runProbe(ctx, opts, "rpm", "-qa")
	if !ok {
		return 0
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line != "" {
			n++
		}
	}
	return n
}
