package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestBinary(t *testing.T) string {
	t.Helper()
	if envBin := os.Getenv("STOCKY_BIN"); envBin != "" {
		return envBin
	}
	bin := filepath.Join(t.TempDir(), "stocky")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

func runCLI(t *testing.T, bin string, env []string, stdin []byte, args ...string) (stdout, stderr []byte, code int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var outB, errB bytes.Buffer
	cmd.Stdout = &outB
	cmd.Stderr = &errB
	err := cmd.Run()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return outB.Bytes(), errB.Bytes(), ee.ExitCode()
		}
		t.Fatalf("exec %v: %v", args, err)
	}
	return outB.Bytes(), errB.Bytes(), 0
}

func TestE2ECLI(t *testing.T) {
	bin := buildTestBinary(t)
	repoRoot := filepath.Join("..", "..")
	pi5Snap := filepath.Join(repoRoot, "testdata", "snapshots", "pi5.json")
	pi5FS := filepath.Join(repoRoot, "testdata", "fs", "pi5")

	t.Run("version_and_help", func(t *testing.T) {
		out, _, code := runCLI(t, bin, nil, nil, "version")
		if code != 0 || strings.TrimSpace(string(out)) != "stocky "+version {
			t.Fatalf("version: code=%d out=%q", code, out)
		}
		out, _, code = runCLI(t, bin, nil, nil, "--version")
		if code != 0 || strings.TrimSpace(string(out)) != "stocky "+version {
			t.Fatalf("--version: code=%d out=%q", code, out)
		}
		out, _, code = runCLI(t, bin, nil, nil, "--help")
		if code != 0 || !strings.Contains(string(out), "stocky-cli is a companion to Stocky: https://github.com/hexawulf/stocky") {
			t.Fatalf("--help missing companion footer: code=%d out=%q", code, out)
		}
	})

	t.Run("reserved_commands", func(t *testing.T) {
		for _, sub := range []string{"collect", "push"} {
			_, errOut, code := runCLI(t, bin, nil, nil, sub)
			if code != 2 {
				t.Errorf("%s exit = %d, want 2", sub, code)
			}
			if !strings.Contains(string(errOut), "planned for stocky-cli 0.2; today use Stocky's tools/stocky-collect.sh") {
				t.Errorf("%s stderr = %q", sub, errOut)
			}
		}
	})

	t.Run("list_themes_and_text_no_color", func(t *testing.T) {
		out, _, code := runCLI(t, bin, []string{"NO_COLOR=1"}, nil, "--list-themes")
		if code != 0 || !strings.Contains(string(out), "midnight") || !strings.Contains(string(out), "glacier") {
			t.Fatalf("--list-themes failed: code=%d out=%q", code, out)
		}
		if strings.Contains(string(out), "\x1b[") {
			t.Errorf("--list-themes leaked ANSI under NO_COLOR=1")
		}
		out, _, code = runCLI(t, bin, []string{"NO_COLOR=1"}, nil, "--from-json", pi5Snap, "--text")
		if code != 0 || !strings.Contains(string(out), "Raspberry Pi 5") {
			t.Fatalf("--text failed: code=%d out=%q", code, out)
		}
		if strings.Contains(string(out), "\x1b[") {
			t.Errorf("--text leaked ANSI under NO_COLOR=1")
		}
	})

	t.Run("stdout_png_and_overwrite_refusal", func(t *testing.T) {
		out, _, code := runCLI(t, bin, nil, nil, "card", "--from-json", pi5Snap, "-s", "og", "--scale", "1", "-o", "-")
		if code != 0 {
			t.Fatalf("stdout PNG exit=%d", code)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(out))
		if err != nil || cfg.Width != 1200 || cfg.Height != 630 {
			t.Fatalf("bad PNG config: %+v err=%v", cfg, err)
		}

		dst := filepath.Join(t.TempDir(), "out.png")
		_, _, code = runCLI(t, bin, nil, nil, "--from-json", pi5Snap, "--scale", "1", "-o", dst)
		if code != 0 {
			t.Fatalf("initial write exit=%d", code)
		}
		// Second write without -f must refuse with exit 3.
		_, _, code = runCLI(t, bin, nil, nil, "--from-json", pi5Snap, "--scale", "1", "-o", dst)
		if code != 3 {
			t.Fatalf("overwrite without -f exit=%d, want 3", code)
		}
		// With -f must succeed.
		_, _, code = runCLI(t, bin, nil, nil, "--from-json", pi5Snap, "--scale", "1", "-f", "-o", dst)
		if code != 0 {
			t.Fatalf("overwrite with -f exit=%d, want 0", code)
		}
	})

	t.Run("terminal_summary_modes", func(t *testing.T) {
		env := []string{"NO_COLOR=1"}
		dir := t.TempDir()
		hasSummary := func(out []byte) bool {
			s := string(out)
			return strings.Contains(s, "╭") && strings.Contains(s, "UBUNTU") &&
				strings.Contains(s, "Raspberry Pi 5") && strings.Contains(s, "processor")
		}
		exists := func(p string) bool { _, err := os.Stat(p); return err == nil }

		// Default card: PNG file + summary + Wrote line.
		p := filepath.Join(dir, "default.png")
		out, _, code := runCLI(t, bin, env, nil, "--from-json", pi5Snap, "--scale", "1", "-o", p)
		if code != 0 || !exists(p) || !hasSummary(out) || !strings.Contains(string(out), "\nWrote "+p) {
			t.Fatalf("default card: code=%d file=%v out=%q", code, exists(p), out)
		}

		// -q: PNG only, nothing on stdout.
		p = filepath.Join(dir, "quiet.png")
		out, _, code = runCLI(t, bin, env, nil, "--from-json", pi5Snap, "--scale", "1", "-q", "-o", p)
		if code != 0 || !exists(p) || len(out) != 0 {
			t.Fatalf("-q: code=%d file=%v out=%q", code, exists(p), out)
		}

		// --text alone: summary, no PNG anywhere.
		out, _, code = runCLI(t, bin, env, nil, "--from-json", pi5Snap, "--text")
		if code != 0 || !hasSummary(out) || strings.Contains(string(out), "Wrote") {
			t.Fatalf("--text: code=%d out=%q", code, out)
		}

		// --text -o FILE: summary and PNG (used to drop the PNG silently).
		p = filepath.Join(dir, "text.png")
		out, _, code = runCLI(t, bin, env, nil, "--from-json", pi5Snap, "--scale", "1", "--text", "-o", p)
		if code != 0 || !exists(p) || !hasSummary(out) {
			t.Fatalf("--text -o: code=%d file=%v out=%q", code, exists(p), out)
		}

		// --text -q -o FILE: the explicit --text still prints, the Wrote line does not.
		p = filepath.Join(dir, "textq.png")
		out, _, code = runCLI(t, bin, env, nil, "--from-json", pi5Snap, "--scale", "1", "--text", "-q", "-o", p)
		if code != 0 || !exists(p) || !hasSummary(out) || strings.Contains(string(out), "Wrote") {
			t.Fatalf("--text -q -o: code=%d file=%v out=%q", code, exists(p), out)
		}

		// --json -o FILE: stdout stays pure JSON; Wrote goes to stderr.
		p = filepath.Join(dir, "json.png")
		out, errOut, code := runCLI(t, bin, env, nil, "--from-json", pi5Snap, "--scale", "1", "--json", "-o", p)
		var js map[string]any
		if code != 0 || !exists(p) || json.Unmarshal(out, &js) != nil || !strings.Contains(string(errOut), "Wrote "+p) {
			t.Fatalf("--json -o: code=%d file=%v stdout=%q stderr=%q", code, exists(p), out, errOut)
		}

		// Two writers on stdout are a usage error.
		for _, args := range [][]string{{"--text", "-o", "-"}, {"--text", "--json"}} {
			_, _, code = runCLI(t, bin, env, nil, append([]string{"--from-json", pi5Snap}, args...)...)
			if code != 2 {
				t.Errorf("%v exit=%d, want 2", args, code)
			}
		}
	})

	t.Run("round_trip_collect_json_render_byte_identical", func(t *testing.T) {
		dir := t.TempDir()
		directPath := filepath.Join(dir, "direct.png")
		rtPath := filepath.Join(dir, "roundtrip.png")

		_, errOut, code := runCLI(t, bin, nil, nil, "--root", pi5FS, "--no-probes", "--scale", "1", "-o", directPath)
		if code != 0 {
			t.Fatalf("direct render exit=%d stderr=%s", code, errOut)
		}
		jsonBytes, errOut, code := runCLI(t, bin, nil, nil, "--root", pi5FS, "--no-probes", "--json")
		if code != 0 {
			t.Fatalf("--json exit=%d stderr=%s", code, errOut)
		}
		_, errOut, code = runCLI(t, bin, nil, jsonBytes, "--from-json", "-", "--scale", "1", "-o", rtPath)
		if code != 0 {
			t.Fatalf("stdin round-trip exit=%d stderr=%s", code, errOut)
		}
		b1, _ := os.ReadFile(directPath)
		b2, _ := os.ReadFile(rtPath)
		if !bytes.Equal(b1, b2) {
			t.Fatalf("round-trip PNG differs from direct PNG (%d vs %d bytes)", len(b1), len(b2))
		}
	})

	t.Run("stocky_discovery_all_fixtures", func(t *testing.T) {
		discDir := filepath.Join(repoRoot, "testdata", "stocky-discovery")
		entries, err := os.ReadDir(discDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			p := filepath.Join(discDir, e.Name())
			if e.Name() == "invalid-json.json" {
				_, _, code := runCLI(t, bin, nil, nil, "--from-json", p, "-o", "-")
				if code != 5 {
					t.Errorf("invalid-json.json exit=%d, want 5", code)
				}
				continue
			}
			// Extract raw hostname + serials to verify none appear in drawn strings.
			raw, _ := os.ReadFile(p)
			var doc struct {
				Host struct {
					Hostname      string `json:"hostname"`
					MachineIDHash string `json:"machineIdHash"`
				} `json:"host"`
				Items []struct {
					Serial string `json:"serial"`
				} `json:"items"`
			}
			_ = json.Unmarshal(raw, &doc)

			out, errOut, code := runCLI(t, bin, nil, nil, "--from-json", p, "--scale", "1", "-v", "-o", "-")
			if code != 0 {
				t.Errorf("%s exit=%d stderr=%s", e.Name(), code, errOut)
				continue
			}
			if _, err := png.DecodeConfig(bytes.NewReader(out)); err != nil {
				t.Errorf("%s invalid PNG: %v", e.Name(), err)
			}
			drawn := string(errOut)
			if doc.Host.Hostname != "" && strings.Contains(drawn, doc.Host.Hostname) {
				t.Errorf("%s leaked hostname %q into drawn strings", e.Name(), doc.Host.Hostname)
			}
			if doc.Host.MachineIDHash != "" && strings.Contains(drawn, doc.Host.MachineIDHash) {
				t.Errorf("%s leaked machineIdHash into drawn strings", e.Name())
			}
			for _, it := range doc.Items {
				if len(it.Serial) >= 6 && strings.Contains(drawn, it.Serial) {
					t.Errorf("%s leaked serial %q into drawn strings", e.Name(), it.Serial)
				}
			}
		}
	})

	t.Run("privacy_exit_4_and_usage_exit_2", func(t *testing.T) {
		crafted := []byte(`{"schema":"stocky.card/1","collector":"stocky-cli 0.1.0","collectedAt":"2026-12-07","os":{"pretty":"Ubuntu 198.51.100.42"}}`)
		_, _, code := runCLI(t, bin, nil, crafted, "--from-json", "-", "-o", "-")
		if code != 4 {
			t.Errorf("crafted IP leak exit=%d, want 4", code)
		}

		badFlags := [][]string{
			{"--size", "badsize"},
			{"--scale", "9"},
			{"--theme", "neon"},
			{"--accent", "nothex"},
			{"--footer", strings.Repeat("x", 61)},
			{"--unknown-flag"},
		}
		for _, args := range badFlags {
			_, _, code := runCLI(t, bin, nil, nil, args...)
			if code != 2 {
				t.Errorf("args %v exit=%d, want 2", args, code)
			}
		}
	})

	t.Run("custom_logo_and_hide_only", func(t *testing.T) {
		logoPath := filepath.Join(t.TempDir(), "logo.png")
		im := image.NewRGBA(image.Rect(0, 0, 64, 64))
		for y := range 64 {
			for x := range 64 {
				im.SetRGBA(x, y, color.RGBA{R: 20, G: 184, B: 166, A: 255})
			}
		}
		var buf bytes.Buffer
		_ = png.Encode(&buf, im)
		_ = os.WriteFile(logoPath, buf.Bytes(), 0o600)

		out, errOut, code := runCLI(t, bin, nil, nil,
			"--from-json", pi5Snap, "--logo", logoPath,
			"--title", "Custom Rig", "--footer", "custom-footer",
			"--hide", "gpu,packages", "--scale", "1", "-v", "-o", "-")
		if code != 0 {
			t.Fatalf("custom logo/hide exit=%d stderr=%s", code, errOut)
		}
		if _, err := png.DecodeConfig(bytes.NewReader(out)); err != nil {
			t.Fatalf("bad PNG: %v", err)
		}
		if !strings.Contains(string(errOut), "drawn: Custom Rig") || strings.Contains(string(errOut), "drawn: GRAPHICS") {
			t.Errorf("unexpected drawn strings:\n%s", errOut)
		}
	})
}
