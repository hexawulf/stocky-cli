package render

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

func TestFormatTextEmblemTile(t *testing.T) {
	snap := &snapshot.Snapshot{
		Model:    "Raspberry Pi 5 Model B Rev 1.1",
		Platform: "aarch64",
		OS:       &snapshot.OSInfo{ID: "ubuntu", Name: "Ubuntu", Version: "26.04", Pretty: "Ubuntu 26.04.1 LTS"},
		Shell:    "zsh",
	}
	out := FormatText(snap, Options{Theme: "midnight", Accent: "auto"}, false)
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 9 {
		t.Fatalf("want at least 9 lines (tile height), got %d:\n%s", len(lines), out)
	}
	tileW := emblemInnerW + 2
	for i, l := range lines[:9] {
		left := string([]rune(l)[:min(tileW, utf8.RuneCountInString(l))])
		if utf8.RuneCountInString(left) != tileW {
			t.Errorf("line %d: tile column is %d cells, want %d: %q", i, utf8.RuneCountInString(left), tileW, l)
		}
	}
	if !strings.HasPrefix(lines[0], "╭") || !strings.HasPrefix(lines[8], "╰") {
		t.Errorf("tile is not boxed:\n%s", out)
	}
	for _, want := range []string{"UBUNTU", "26.04", "AARCH64", "Raspberry Pi 5 Model B Rev 1.1", "zsh"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary missing %q:\n%s", want, out)
		}
	}
	// The specs start right of the tile, on the same line as its top edge.
	if !strings.HasSuffix(lines[0], strings.Repeat(" ", emblemGap)+"Raspberry Pi 5 Model B Rev 1.1") {
		t.Errorf("title is not beside the tile: %q", lines[0])
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("colorize=false leaked ANSI")
	}
	for i, l := range lines {
		if strings.HasSuffix(l, " ") {
			t.Errorf("line %d has trailing spaces: %q", i, l)
		}
	}
}

func TestFormatTextEmblemColourAndEdgeCases(t *testing.T) {
	// No OS info: falls back to LINUX; long values are truncated with an ellipsis.
	snap := &snapshot.Snapshot{Platform: "a-very-long-platform-name-x86_64"}
	out := FormatText(snap, Options{Theme: "midnight", Accent: "#336699"}, false)
	if !strings.Contains(out, "LINUX") {
		t.Errorf("no-OS tile should read LINUX:\n%s", out)
	}
	if !strings.Contains(out, "…") {
		t.Errorf("over-long arch was not truncated:\n%s", out)
	}

	col := FormatText(snap, Options{Theme: "midnight", Accent: "#336699"}, true)
	if !strings.Contains(col, "\x1b[48;2;51;102;153m") {
		t.Errorf("coloured tile does not use the accent as background:\n%q", col)
	}
	if !strings.Contains(col, "▄") || !strings.Contains(col, "▀") {
		t.Errorf("coloured tile is missing its half-block edges")
	}
}

func TestCenterCells(t *testing.T) {
	cases := map[string]string{
		"":           "      ",
		"ab":         "  ab  ",
		"abc":        " abc  ",
		"abcdefgh":   "abcde…",
		"  padded  ": "padded",
	}
	for in, want := range cases {
		if got := centerCells(in, 6); got != want {
			t.Errorf("centerCells(%q, 6) = %q, want %q", in, got, want)
		}
	}
}
