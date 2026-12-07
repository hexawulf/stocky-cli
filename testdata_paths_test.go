package stockycli

import (
	"io/fs"
	"os"
	"strings"
	"testing"
)

// TestRepoPathsPortable keeps every tracked file checkable-out on Windows and
// packable into a Go module zip (go install ...@latest): no ":" or other
// characters that Windows or golang.org/x/mod/module reject.
func TestRepoPathsPortable(t *testing.T) {
	const bad = `:*?"<>|\`
	err := fs.WalkDir(os.DirFS("."), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "dist") {
			return fs.SkipDir
		}
		if strings.ContainsAny(d.Name(), bad) {
			t.Errorf("non-portable path %q (contains one of %s)", p, bad)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
