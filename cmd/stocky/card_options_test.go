package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hexawulf/stocky-cli/internal/collect"
	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

func TestRegisterAndParseCardArgs(t *testing.T) {
	cases := []struct {
		name      string
		args      []string
		wantOK    bool
		wantCode  int
		wantTheme string
		wantSize  string
		wantScale int
	}{
		{
			name:      "defaults",
			args:      nil,
			wantOK:    true,
			wantCode:  exitOK,
			wantTheme: "midnight",
			wantSize:  "og",
			wantScale: 2,
		},
		{
			name:      "short_aliases",
			args:      []string{"-t", "paper", "-s", "square", "-o", "out.png", "-q", "-v", "-f", "--scale", "1"},
			wantOK:    true,
			wantCode:  exitOK,
			wantTheme: "paper",
			wantSize:  "square",
			wantScale: 1,
		},
		{
			name:     "help_flag_exits_0",
			args:     []string{"--help"},
			wantOK:   false,
			wantCode: exitOK,
		},
		{
			name:     "unknown_flag_exits_2",
			args:     []string{"--no-such-flag"},
			wantOK:   false,
			wantCode: exitUsage,
		},
		{
			name:     "unexpected_positional_exits_2",
			args:     []string{"--text", "positional"},
			wantOK:   false,
			wantCode: exitUsage,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var errBuf bytes.Buffer
			var got cardRunOpts
			code, ok := parseFlagSet(newCardFlagSet(&got, &errBuf), tc.args, &errBuf)
			if ok != tc.wantOK || code != tc.wantCode {
				t.Fatalf("ok=%v code=%d, want ok=%v code=%d (stderr=%q)", ok, code, tc.wantOK, tc.wantCode, errBuf.String())
			}
			if !ok {
				return
			}
			if got.theme != tc.wantTheme || got.size != tc.wantSize || got.scale != tc.wantScale {
				t.Errorf("parsed (%q, %q, %d), want (%q, %q, %d)", got.theme, got.size, got.scale, tc.wantTheme, tc.wantSize, tc.wantScale)
			}
		})
	}
}

func TestValidateCardRunOptsOrder(t *testing.T) {
	base := cardRunOpts{
		cardOptions: cardOptions{
			size:    "og",
			theme:   "midnight",
			accent:  "auto",
			server:  "https://example.invalid",
			timeout: collect.DefaultTimeout,
		},
		scale: 2,
	}

	cases := []struct {
		name     string
		mutate   func(*cardRunOpts)
		wantCode int
		wantErr  string
	}{
		{
			name:     "valid_defaults",
			mutate:   func(*cardRunOpts) {},
			wantCode: exitOK,
		},
		{
			name: "size_checked_before_scale",
			mutate: func(o *cardRunOpts) {
				o.size = "badsize"
				o.scale = 9
			},
			wantCode: exitUsage,
			wantErr:  "invalid size",
		},
		{
			name: "scale_checked_before_text_json",
			mutate: func(o *cardRunOpts) {
				o.scale = 0
				o.textOut = true
				o.jsonOut = true
			},
			wantCode: exitUsage,
			wantErr:  "invalid --scale",
		},
		{
			name: "text_and_json_conflict",
			mutate: func(o *cardRunOpts) {
				o.textOut = true
				o.jsonOut = true
			},
			wantCode: exitUsage,
			wantErr:  "--text and --json",
		},
		{
			name: "text_and_stdout_png_conflict",
			mutate: func(o *cardRunOpts) {
				o.textOut = true
				o.output = "-"
			},
			wantCode: exitUsage,
			wantErr:  "--text cannot be combined with -o -",
		},
		{
			name: "privacy_title_returns_exit_4",
			mutate: func(o *cardRunOpts) {
				o.title = "node 198.51.100.42"
			},
			wantCode: exitPrivacy,
			wantErr:  "privacy violation",
		},
		{
			name: "share_requires_scale_2",
			mutate: func(o *cardRunOpts) {
				o.shareMode = true
				o.scale = 1
			},
			wantCode: exitUsage,
			wantErr:  "--scale must be 2 when using --share",
		},
		{
			name: "share_validates_share_constraints",
			mutate: func(o *cardRunOpts) {
				o.shareMode = true
				o.showHostname = true
			},
			wantCode: exitUsage,
			wantErr:  "--show-hostname cannot be used with share",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := base
			tc.mutate(&o)
			var errBuf bytes.Buffer
			w, h, code := validateCardRunOpts(&o, &errBuf)
			if code != tc.wantCode {
				t.Fatalf("code=%d, want %d (stderr=%q)", code, tc.wantCode, errBuf.String())
			}
			if tc.wantCode == exitOK && (w != 1200 || h != 630) {
				t.Errorf("dims=%dx%d, want 1200x630", w, h)
			}
			if tc.wantErr != "" && !strings.Contains(errBuf.String(), tc.wantErr) {
				t.Errorf("stderr=%q, want substring %q", errBuf.String(), tc.wantErr)
			}
		})
	}
}

func TestValidateShareFlagsTable(t *testing.T) {
	base := cardOptions{
		size:    "og",
		theme:   "midnight",
		accent:  "auto",
		server:  "https://example.invalid",
		timeout: time.Second,
	}
	cases := []struct {
		name     string
		mutate   func(*cardOptions)
		wantCode int
		wantErr  string
	}{
		{"ok", func(*cardOptions) {}, exitOK, ""},
		{"hostname_rejected", func(o *cardOptions) { o.showHostname = true }, exitUsage, "--show-hostname"},
		{"logo_rejected", func(o *cardOptions) { o.logoPath = "a.png" }, exitUsage, "--logo"},
		{"stdout_rejected", func(o *cardOptions) { o.output = "-" }, exitUsage, "-o -"},
		{"size_4k_rejected", func(o *cardOptions) { o.size = "4k" }, exitUsage, "unsupported --size"},
		{"title_too_long", func(o *cardOptions) { o.title = strings.Repeat("t", 81) }, exitUsage, "--title exceeds"},
		{"http_remote_rejected", func(o *cardOptions) { o.server = "http://example.invalid" }, exitUsage, "requires https://"},
		{"accent_without_hash_rejected", func(o *cardOptions) { o.accent = "14B8A6" }, exitUsage, "invalid --accent"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := base
			tc.mutate(&o)
			var errBuf bytes.Buffer
			code := validateShareFlags(&o, &errBuf)
			if code != tc.wantCode {
				t.Fatalf("code=%d, want %d (stderr=%q)", code, tc.wantCode, errBuf.String())
			}
			if tc.wantErr != "" && !strings.Contains(errBuf.String(), tc.wantErr) {
				t.Errorf("stderr=%q, want %q", errBuf.String(), tc.wantErr)
			}
		})
	}
}

func TestShouldPrintShareHintTable(t *testing.T) {
	orig := isTerminal
	t.Cleanup(func() { isTerminal = orig })

	cases := []struct {
		name string
		tty  bool
		opts cardRunOpts
		want bool
	}{
		{"plain_tty", true, cardRunOpts{}, true},
		{"plain_nontty", false, cardRunOpts{}, false},
		{"quiet_tty", true, cardRunOpts{cardOptions: cardOptions{quiet: true}}, false},
		{"json_tty", true, cardRunOpts{jsonOut: true}, false},
		{"text_tty", true, cardRunOpts{textOut: true}, false},
		{"share_tty", true, cardRunOpts{shareMode: true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isTerminal = func(any) bool { return tc.tty }
			if got := shouldPrintShareHint(&tc.opts, &bytes.Buffer{}); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCardHelpersAndInProcessRun(t *testing.T) {
	// defaultOutputPath table
	pathCases := []struct {
		name string
		snap snapshot.Snapshot
		want string
	}{
		{
			name: "slug_and_date",
			snap: snapshot.Snapshot{Model: "Raspberry Pi 5 Model B!", CollectedAt: "2026-12-08"},
			want: "./stocky-raspberry-pi-5-model-b-20261208.png",
		},
		{
			name: "long_model_truncated",
			snap: snapshot.Snapshot{Model: strings.Repeat("alpha-", 10), CollectedAt: "2026-12-08"},
			want: "./stocky-alpha-alpha-alpha-alpha-alpha-alpha-20261208.png",
		},
		{
			name: "empty_model_fallback",
			snap: snapshot.Snapshot{CollectedAt: "2026-12-08"},
			want: "./stocky-machine-20261208.png",
		},
	}
	for _, tc := range pathCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := defaultOutputPath(&tc.snap); got != tc.want {
				t.Errorf("defaultOutputPath = %q, want %q", got, tc.want)
			}
		})
	}

	// parseCSVSlice & parseShareRef & validateServerURL
	if got := parseCSVSlice(" GPU, cpu , gpu, "); len(got) != 2 || got[0] != "cpu" || got[1] != "gpu" {
		t.Errorf("parseCSVSlice = %v, want [cpu gpu]", got)
	}
	if parseCSVSlice("   ") != nil {
		t.Error("parseCSVSlice(blank) want nil")
	}
	id, srv := parseShareRef("https://example.invalid/c/7fKq2mXwZ9aB.png")
	if id != "7fKq2mXwZ9aB" || srv != "https://example.invalid" {
		t.Errorf("parseShareRef URL = (%q, %q)", id, srv)
	}
	id, srv = parseShareRef("7fKq2mXwZ9aB")
	if id != "7fKq2mXwZ9aB" || srv != "" {
		t.Errorf("parseShareRef ID = (%q, %q)", id, srv)
	}
	for _, okURL := range []string{"https://example.invalid", "http://127.0.0.1:8080", "http://localhost:5061"} {
		if _, err := validateServerURL(okURL); err != nil {
			t.Errorf("validateServerURL(%q) unexpected err: %v", okURL, err)
		}
	}
	for _, badURL := range []string{"", "ftp://example.invalid", "http://example.invalid"} {
		if _, err := validateServerURL(badURL); err == nil {
			t.Errorf("validateServerURL(%q) expected error", badURL)
		}
	}

	// In-process run() paths for coverage of subcommands, --root, --logo, --verbose, and overwrite refusal.
	repoRoot := filepath.Join("..", "..")
	pi5FS := filepath.Join(repoRoot, "testdata", "fs", "pi5")
	dir := t.TempDir()

	logoPath := filepath.Join(dir, "logo.png")
	im := image.NewRGBA(image.Rect(0, 0, 8, 8))
	im.SetRGBA(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	f, err := os.Create(logoPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, im)
	_ = f.Close()

	outPNG := filepath.Join(dir, "card.png")
	var outB, errB bytes.Buffer
	if code := run([]string{"--root", pi5FS, "--no-probes", "--logo", logoPath, "--scale", "1", "-v", "-o", outPNG}, strings.NewReader(""), &outB, &errB); code != exitOK {
		t.Fatalf("in-process root+logo+verbose exit=%d stderr=%s", code, errB.String())
	}
	if code := run([]string{"--root", pi5FS, "--no-probes", "--scale", "1", "-o", outPNG}, strings.NewReader(""), &outB, &errB); code != exitOverwrite {
		t.Errorf("overwrite refusal exit=%d, want %d", code, exitOverwrite)
	}
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"version"}, exitOK},
		{[]string{"card", "--version"}, exitOK},
		{[]string{"--list-themes"}, exitOK},
		{[]string{"collect"}, exitUsage},
		{[]string{"bogus-subcommand"}, exitUsage},
	} {
		outB.Reset()
		errB.Reset()
		if got := run(tc.args, strings.NewReader(""), &outB, &errB); got != tc.want {
			t.Errorf("run(%v) = %d, want %d", tc.args, got, tc.want)
		}
	}
}
