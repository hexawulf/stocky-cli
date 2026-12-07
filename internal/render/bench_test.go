package render

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

func loadBenchSnap(b *testing.B) *snapshot.Snapshot {
	b.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "snapshots", "pi5.json"))
	if err != nil {
		b.Fatal(err)
	}
	snap, err := snapshot.Parse(raw, false)
	if err != nil {
		b.Fatal(err)
	}
	return snap
}

func BenchmarkLayoutOG2x(b *testing.B) {
	snap := loadBenchSnap(b)
	opts := Options{Width: 1200, Height: 630, Scale: 2, Theme: "midnight", Accent: "auto", Version: "0.1.0"}
	b.ResetTimer()
	for b.Loop() {
		if _, err := ComputeLayout(snap, opts); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDrawOG2x(b *testing.B) {
	snap := loadBenchSnap(b)
	lay, err := ComputeLayout(snap, Options{Width: 1200, Height: 630, Scale: 2, Theme: "midnight", Accent: "auto", Version: "0.1.0"})
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		if _, err := Draw(lay); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkEncodeOG2x(b *testing.B) {
	snap := loadBenchSnap(b)
	img, _, err := Card(snap, Options{Width: 1200, Height: 630, Scale: 2, Theme: "midnight", Accent: "auto", Version: "0.1.0"})
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		if _, err := EncodePNG(img); err != nil {
			b.Fatal(err)
		}
	}
}
