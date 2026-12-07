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
	var out []snapshot.PackageCount

	if n := countDpkg(fsys); n > 0 {
		out = append(out, snapshot.PackageCount{Manager: "dpkg", Count: n})
	}
	if n := countPacman(fsys); n > 0 {
		out = append(out, snapshot.PackageCount{Manager: "pacman", Count: n})
	}
	if n := countAPK(fsys); n > 0 {
		out = append(out, snapshot.PackageCount{Manager: "apk", Count: n})
	}
	if n := countFlatpak(fsys); n > 0 {
		out = append(out, snapshot.PackageCount{Manager: "flatpak", Count: n})
	}
	if n := countSnap(fsys); n > 0 {
		out = append(out, snapshot.PackageCount{Manager: "snap", Count: n})
	}
	if n := countRPM(ctx, fsys, opts); n > 0 {
		out = append(out, snapshot.PackageCount{Manager: "rpm", Count: n})
	}
	return out
}

func countDpkg(fsys fs.FS) int {
	f, err := fsys.Open("var/lib/dpkg/status")
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	n := 0
	for sc.Scan() {
		if sc.Text() == "Status: install ok installed" {
			n++
		}
	}
	return n
}

func countPacman(fsys fs.FS) int {
	entries, err := fs.ReadDir(fsys, "var/lib/pacman/local")
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() {
			n++
		}
	}
	return n
}

func countAPK(fsys fs.FS) int {
	f, err := fsys.Open("lib/apk/db/installed")
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "P:") {
			n++
		}
	}
	return n
}

func countFlatpak(fsys fs.FS) int {
	entries, err := fs.ReadDir(fsys, "var/lib/flatpak/app")
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() {
			n++
		}
	}
	return n
}

func countSnap(fsys fs.FS) int {
	entries, err := fs.ReadDir(fsys, "snap")
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() && e.Name() != "bin" {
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
