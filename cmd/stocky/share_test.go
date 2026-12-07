package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hexawulf/stocky-cli/internal/share"
)

func TestShareFlagRulesAndHelpAttribution(t *testing.T) {
	pi5Snap := filepath.Join("..", "..", "testdata", "snapshots", "pi5.json")
	t.Setenv("STOCKY_STATE_FILE", filepath.Join(t.TempDir(), "shares.json"))

	// Help attribution line.
	var out, errB bytes.Buffer
	if code := run([]string{"help"}, &bytes.Buffer{}, &out, &errB); code != exitOK {
		t.Fatalf("help exit=%d", code)
	}
	wantAttr := "stocky-cli " + version + " · Erling Wulf Weinreich (0xWulf) · dev@0xwulf.dev"
	if !strings.Contains(out.String(), wantAttr) {
		t.Errorf("help missing attribution %q", wantAttr)
	}

	usageErrCases := [][]string{
		{"share", "--show-hostname", "--from-json", pi5Snap, "--yes"},
		{"share", "--logo", "x.png", "--from-json", pi5Snap, "--yes"},
		{"share", "-o", "-", "--from-json", pi5Snap, "--yes"},
		{"share", "-s", "4k", "--from-json", pi5Snap, "--yes"},
		{"share", "--server", "http://example.com", "--from-json", pi5Snap, "--yes"},
		{"share", "--from-json", pi5Snap}, // non-TTY stdin without --yes
		{"card", "--share", "--show-hostname", "--from-json", pi5Snap, "--yes"},
		{"card", "--share", "--logo", "x.png", "--from-json", pi5Snap, "--yes"},
		{"card", "--share", "-o", "-", "--from-json", pi5Snap, "--yes"},
		{"card", "--share", "--scale", "1", "--from-json", pi5Snap, "--yes"},
	}
	for _, args := range usageErrCases {
		out.Reset()
		errB.Reset()
		code := run(args, &bytes.Buffer{}, &out, &errB)
		if code != exitUsage {
			t.Errorf("args %v: exit=%d, want %d (stderr=%q)", args, code, exitUsage, errB.String())
		}
	}

	// Non-TTY error must explicitly name --yes.
	out.Reset()
	errB.Reset()
	_ = run([]string{"share", "--from-json", pi5Snap}, &bytes.Buffer{}, &out, &errB)
	if !strings.Contains(errB.String(), "--yes") {
		t.Errorf("non-TTY stderr did not name --yes: %q", errB.String())
	}
}

func TestShareStateFileAndList(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state", "shares.json")
	t.Setenv("STOCKY_STATE_FILE", statePath)

	rec := shareRecord{
		ID:        "7fKq2mXwZ9aB",
		URL:       "https://linux-machine.com/c/7fKq2mXwZ9aB",
		Image:     "https://linux-machine.com/c/7fKq2mXwZ9aB.png",
		Token:     "secret-delete-token-value-1234567890",
		CreatedAt: "2026-12-07T08:00:00Z",
		Server:    "https://linux-machine.com",
	}
	if err := saveShareRecord(rec); err != nil {
		t.Fatalf("saveShareRecord: %v", err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(statePath)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("state file perm = %o err=%v, want 0600", fi.Mode().Perm(), err)
		}
		di, err := os.Stat(filepath.Dir(statePath))
		if err != nil || di.Mode().Perm() != 0o700 {
			t.Fatalf("state dir perm = %o err=%v, want 0700", di.Mode().Perm(), err)
		}
	}

	var out, errB bytes.Buffer
	if code := run([]string{"share", "--list"}, &bytes.Buffer{}, &out, &errB); code != exitOK {
		t.Fatalf("--list exit=%d stderr=%q", code, errB.String())
	}
	if !strings.Contains(out.String(), rec.ID) || strings.Contains(out.String(), rec.Token) {
		t.Errorf("--list output bad (must show ID, never token): %q", out.String())
	}

	if err := removeShareRecord(rec.ID); err != nil {
		t.Fatalf("removeShareRecord: %v", err)
	}
	recs, err := loadShareRecords()
	if err != nil || len(recs) != 0 {
		t.Fatalf("after remove: recs=%+v err=%v", recs, err)
	}
}

func TestShareClientHTTPErrors(t *testing.T) {
	pi5Snap := filepath.Join("..", "..", "testdata", "snapshots", "pi5.json")
	t.Setenv("STOCKY_STATE_FILE", filepath.Join(t.TempDir(), "shares.json"))

	cases := []struct {
		name     string
		status   int
		retry    string
		body     share.ErrorResponse
		wantExit int
		wantText string
	}{
		{
			name:     "422_maps_to_exit_4_with_field",
			status:   http.StatusUnprocessableEntity,
			body:     share.ErrorResponse{Error: share.ErrorDetail{Code: "invalid_option", Message: "no urls", Field: "options.title"}},
			wantExit: exitPrivacy,
			wantText: "options.title",
		},
		{
			name:     "429_maps_to_exit_6_with_retry_after",
			status:   http.StatusTooManyRequests,
			retry:    "360",
			body:     share.ErrorResponse{Error: share.ErrorDetail{Code: "rate_limited", Message: "slow down"}},
			wantExit: exitShare,
			wantText: "360",
		},
		{
			name:     "503_maps_to_exit_6",
			status:   http.StatusServiceUnavailable,
			body:     share.ErrorResponse{Error: share.ErrorDetail{Code: "storage_full", Message: "full"}},
			wantExit: exitShare,
			wantText: "storage_full",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasPrefix(r.Header.Get("User-Agent"), "stocky/") {
					t.Errorf("unexpected User-Agent: %q", r.Header.Get("User-Agent"))
				}
				if tc.retry != "" {
					w.Header().Set("Retry-After", tc.retry)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(tc.body)
			}))
			defer ts.Close()

			var out, errB bytes.Buffer
			code := run([]string{"share", "--from-json", pi5Snap, "--yes", "--server", ts.URL}, &bytes.Buffer{}, &out, &errB)
			if code != tc.wantExit || !strings.Contains(errB.String(), tc.wantText) {
				t.Errorf("got exit=%d stderr=%q, want exit=%d containing %q", code, errB.String(), tc.wantExit, tc.wantText)
			}
		})
	}
}

func TestE2EShare(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("stocky-share server E2E runs on linux/darwin; Windows client paths covered by unit tests")
	}
	stockyBin := buildTestBinary(t)
	shareBin := os.Getenv("STOCKY_SHARE_BIN")
	if shareBin == "" {
		shareBin = filepath.Join(t.TempDir(), "stocky-share")
		buildCmd := exec.Command("go", "build", "-o", shareBin, filepath.Join("..", "stocky-share"))
		if out, err := buildCmd.CombinedOutput(); err != nil {
			t.Fatalf("build stocky-share: %v\n%s", err, out)
		}
	}

	dataDir := t.TempDir()
	staticDir := t.TempDir()
	stateFile := filepath.Join(t.TempDir(), "shares.json")
	pi5Snap := filepath.Join("..", "..", "testdata", "snapshots", "pi5.json")

	srvCmd := exec.Command(shareBin, "serve",
		"--listen", "127.0.0.1:0",
		"--data-dir", dataDir,
		"--min-free", "0",
		"--dev-static", staticDir,
	)
	stderrPipe, err := srvCmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := srvCmd.Start(); err != nil {
		t.Fatalf("start stocky-share: %v", err)
	}
	t.Cleanup(func() {
		_ = srvCmd.Process.Kill()
		_ = srvCmd.Wait()
	})

	addrCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stderrPipe)
		for sc.Scan() {
			line := sc.Text()
			if rest, ok := strings.CutPrefix(line, "listening on "); ok {
				addrCh <- strings.TrimSpace(rest)
				return
			}
		}
	}()

	var addr string
	select {
	case addr = <-addrCh:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for stocky-share listening line")
	}
	baseURL := "http://" + addr

	env := []string{"NO_COLOR=1", "STOCKY_STATE_FILE=" + stateFile}
	out, errOut, code := runCLI(t, stockyBin, env, nil,
		"share", "--from-json", pi5Snap, "--yes", "--server", baseURL)
	if code != 0 {
		t.Fatalf("stocky share exit=%d stderr=%s stdout=%s", code, errOut, out)
	}
	stdoutStr := string(out)
	var shareURL, imgURL, cardID string
	for _, line := range strings.Split(stdoutStr, "\n") {
		if v, ok := strings.CutPrefix(line, "✓ Shared: "); ok {
			shareURL = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "  Image:  "); ok {
			imgURL = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "  Delete: stocky share --delete "); ok {
			cardID = strings.TrimSpace(v)
		}
	}
	if !share.ValidID(cardID) || shareURL != baseURL+"/c/"+cardID || imgURL != baseURL+"/c/"+cardID+".png" {
		t.Fatalf("unexpected share output:\n%s", stdoutStr)
	}

	// Fetch page and PNG via --dev-static.
	resp, err := http.Get(shareURL)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status=%v err=%v", shareURL, resp, err)
	}
	pageBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	pageStr := string(pageBytes)
	if !strings.Contains(pageStr, `property="og:image" content="`+imgURL+`"`) {
		t.Errorf("page missing absolute og:image %q", imgURL)
	}
	if !strings.Contains(pageStr, `<meta name="robots" content="noindex">`) {
		t.Errorf("page missing noindex")
	}

	pngResp, err := http.Get(imgURL)
	if err != nil || pngResp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status=%v err=%v", imgURL, pngResp, err)
	}
	pngBytes, _ := io.ReadAll(pngResp.Body)
	_ = pngResp.Body.Close()
	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil || cfg.Width != 2400 || cfg.Height != 1260 {
		t.Fatalf("unexpected PNG dims: %+v err=%v", cfg, err)
	}

	// card --share -o local.png writes local PNG and shares in one step.
	localPNG := filepath.Join(t.TempDir(), "local.png")
	out2, errOut2, code2 := runCLI(t, stockyBin, env, nil,
		"card", "--share", "--from-json", pi5Snap, "-o", localPNG, "--yes", "--server", baseURL)
	if code2 != 0 {
		t.Fatalf("card --share exit=%d stderr=%s stdout=%s", code2, errOut2, out2)
	}
	if _, err := os.Stat(localPNG); err != nil {
		t.Errorf("local PNG not written: %v", err)
	}

	// Delete first card and verify both HTML and PNG return 404.
	_, errOut, code = runCLI(t, stockyBin, env, nil, "share", "--delete", cardID)
	if code != 0 {
		t.Fatalf("stocky share --delete exit=%d stderr=%s", code, errOut)
	}
	for _, u := range []string{shareURL, imgURL} {
		r, err := http.Get(u)
		if err != nil {
			t.Fatalf("GET %s after delete: %v", u, err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s after delete = %d, want 404", u, r.StatusCode)
		}
	}
}
