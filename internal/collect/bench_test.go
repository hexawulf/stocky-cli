//go:build linux

package collect

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkCollectPi5Fixture(b *testing.B) {
	fsys := os.DirFS(filepath.Join("..", "..", "testdata", "fs", "pi5"))
	opts := Options{Version: "0.1.0", RootFS: fsys, NoProbes: true}
	b.ResetTimer()
	for b.Loop() {
		if _, _, err := Collect(context.Background(), opts); err != nil {
			b.Fatal(err)
		}
	}
}
