package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShareHint(t *testing.T) {
	pi5Snap := filepath.Join("..", "..", "testdata", "snapshots", "pi5.json")
	origIsTerm := isTerminal
	t.Cleanup(func() { isTerminal = origIsTerm })

	runWith := func(tty bool, args ...string) (int, string, string) {
		isTerminal = func(any) bool { return tty }
		var out, errBuf bytes.Buffer
		code := run(args, strings.NewReader(""), &out, &errBuf)
		return code, out.String(), errBuf.String()
	}

	dir := t.TempDir()
	outTTY := filepath.Join(dir, "tty.png")
	codeTTY, stdoutTTY, stderrTTY := runWith(true, "--from-json", pi5Snap, "--scale", "1", "-o", outTTY)
	if codeTTY != exitOK {
		t.Fatalf("plain TTY render exit=%d stderr=%s", codeTTY, stderrTTY)
	}
	if !strings.Contains(stderrTTY, shareHintLine) {
		t.Errorf("plain TTY render missing share hint on stderr: %q", stderrTTY)
	}
	if strings.Contains(stdoutTTY, shareHintLine) {
		t.Errorf("share hint must not appear on stdout: %q", stdoutTTY)
	}

	outPipe := filepath.Join(dir, "pipe.png")
	codePipe, stdoutPipe, stderrPipe := runWith(false, "--from-json", pi5Snap, "--scale", "1", "-o", outPipe)
	if codePipe != exitOK {
		t.Fatalf("plain non-TTY render exit=%d stderr=%s", codePipe, stderrPipe)
	}
	if strings.Contains(stderrPipe, shareHintLine) {
		t.Errorf("non-TTY render unexpectedly printed share hint: %q", stderrPipe)
	}
	// Stdout must be identical (modulo output filename in the Wrote line).
	if strings.ReplaceAll(stdoutTTY, outTTY, "OUT") != strings.ReplaceAll(stdoutPipe, outPipe, "OUT") {
		t.Errorf("stdout differed between TTY and non-TTY renders:\nTTY:\n%s\nnon-TTY:\n%s", stdoutTTY, stdoutPipe)
	}

	// Quiet mode suppresses hint even on a TTY.
	codeQ, stdoutQ, stderrQ := runWith(true, "--from-json", pi5Snap, "--scale", "1", "-q", "-o", filepath.Join(dir, "quiet.png"))
	if codeQ != exitOK || stdoutQ != "" || strings.Contains(stderrQ, shareHintLine) {
		t.Errorf("quiet render: code=%d stdout=%q stderr=%q", codeQ, stdoutQ, stderrQ)
	}

	// --json (alone and with -o) must never emit the hint and keeps stdout valid JSON.
	for _, args := range [][]string{
		{"--from-json", pi5Snap, "--json"},
		{"--from-json", pi5Snap, "--json", "--scale", "1", "-o", filepath.Join(dir, "json.png")},
	} {
		code, out, errOut := runWith(true, args...)
		if code != exitOK {
			t.Fatalf("args %v exit=%d stderr=%s", args, code, errOut)
		}
		if strings.Contains(errOut, shareHintLine) || strings.Contains(out, shareHintLine) {
			t.Errorf("args %v emitted share hint (stderr=%q)", args, errOut)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Errorf("args %v stdout not valid JSON: %v", args, err)
		}
	}

	// --text (alone and with -o) must never emit the hint.
	for _, args := range [][]string{
		{"--from-json", pi5Snap, "--text"},
		{"--from-json", pi5Snap, "--text", "--scale", "1", "-o", filepath.Join(dir, "text.png")},
	} {
		code, out, errOut := runWith(true, args...)
		if code != exitOK {
			t.Fatalf("args %v exit=%d stderr=%s", args, code, errOut)
		}
		if strings.Contains(errOut, shareHintLine) || strings.Contains(out, shareHintLine) {
			t.Errorf("args %v emitted share hint (stderr=%q)", args, errOut)
		}
	}

	// -o - writes raw PNG to stdout and must never emit the hint.
	codeStd, outStd, errStd := runWith(true, "--from-json", pi5Snap, "--scale", "1", "-o", "-")
	if codeStd != exitOK {
		t.Fatalf("-o - exit=%d stderr=%s", codeStd, errStd)
	}
	if strings.Contains(errStd, shareHintLine) {
		t.Errorf("-o - emitted share hint: %q", errStd)
	}
	if _, err := png.DecodeConfig(strings.NewReader(outStd)); err != nil {
		t.Errorf("-o - stdout is not valid PNG: %v", err)
	}

	// --share and `stocky share` must never emit the hint even when stderr is a TTY.
	t.Setenv("STOCKY_STATE_FILE", filepath.Join(dir, "shares.json"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"id":          "7fKq2mXwZ9aB",
			"url":         "https://linux-machine.com/c/7fKq2mXwZ9aB",
			"image":       "https://linux-machine.com/c/7fKq2mXwZ9aB.png",
			"deleteToken": "tok_test_1234567890",
			"createdAt":   "2026-12-07T00:00:00Z",
		})
	}))
	defer srv.Close()

	for _, args := range [][]string{
		{"card", "--share", "--yes", "--server", srv.URL, "--from-json", pi5Snap, "-o", filepath.Join(dir, "shared.png")},
		{"share", "--yes", "--server", srv.URL, "--from-json", pi5Snap},
	} {
		code, out, errOut := runWith(true, args...)
		if code != exitOK {
			t.Fatalf("args %v exit=%d stderr=%s", args, code, errOut)
		}
		if strings.Contains(errOut, shareHintLine) || strings.Contains(out, shareHintLine) {
			t.Errorf("args %v emitted share hint (stderr=%q)", args, errOut)
		}
	}
}

func TestValidateCommonCardFlags(t *testing.T) {
	cases := []struct {
		name        string
		theme       string
		accent      string
		title       string
		footer      string
		timeout     time.Duration
		requireHash bool
		want        int
	}{
		{"ok", "midnight", "auto", "Box", "note", time.Second, false, exitOK},
		{"bad_theme", "neon", "auto", "", "", time.Second, false, exitUsage},
		{"bad_accent_hash", "midnight", "14B8A6", "", "", time.Second, true, exitUsage},
		{"bad_accent_hex", "midnight", "#zzzzzz", "", "", time.Second, false, exitUsage},
		{"long_footer", "midnight", "auto", "", strings.Repeat("a", 61), time.Second, false, exitUsage},
		{"zero_timeout", "midnight", "auto", "", "", 0, false, exitUsage},
		{"privacy_title", "midnight", "auto", "host 198.51.100.1", "", time.Second, false, exitPrivacy},
		{"privacy_footer", "midnight", "auto", "", "user@example.com", time.Second, false, exitPrivacy},
	}
	for _, tc := range cases {
		var errBuf bytes.Buffer
		if got := validateCommonCardFlags(tc.theme, tc.accent, tc.title, tc.footer, tc.timeout, tc.requireHash, &errBuf); got != tc.want {
			t.Errorf("%s: got exit %d, want %d (stderr=%q)", tc.name, got, tc.want, errBuf.String())
		}
	}
}
