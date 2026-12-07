package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/hexawulf/stocky-cli/internal/collect"
	"github.com/hexawulf/stocky-cli/internal/privacy"
	"github.com/hexawulf/stocky-cli/internal/render"
	"github.com/hexawulf/stocky-cli/internal/share"
	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

const exitShare = 6

type shareRecord struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Image     string `json:"image"`
	Token     string `json:"token"`
	CreatedAt string `json:"createdAt"`
	Server    string `json:"server"`
}

type shareOpts struct {
	theme, size, accent, title, footer, hideList, onlyList string
	fromJSON, rootDir, server, deleteRef, token            string
	logoPath, output                                       string
	timeout                                                time.Duration
	noProbes, yes, copyURL, listOnly, quiet, verbose       bool
	showHostname                                           bool
}

func runShareCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("stocky share", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { printUsage(stderr) }

	var o shareOpts
	strFlags := []struct {
		p    *string
		n, d string
	}{
		{&o.theme, "t", "midnight"}, {&o.theme, "theme", "midnight"},
		{&o.size, "s", "og"}, {&o.size, "size", "og"},
		{&o.accent, "accent", "auto"}, {&o.title, "title", ""}, {&o.footer, "footer", ""},
		{&o.hideList, "hide", ""}, {&o.onlyList, "only", ""}, {&o.fromJSON, "from-json", ""},
		{&o.rootDir, "root", ""}, {&o.server, "server", defaultShareServer()},
		{&o.deleteRef, "delete", ""}, {&o.token, "token", ""},
		{&o.logoPath, "logo", ""}, {&o.output, "o", ""}, {&o.output, "output", ""},
	}
	for _, f := range strFlags {
		fs.StringVar(f.p, f.n, f.d, "")
	}
	for _, f := range []struct {
		p *bool
		n string
	}{
		{&o.noProbes, "no-probes"}, {&o.yes, "yes"}, {&o.copyURL, "copy"}, {&o.listOnly, "list"},
		{&o.quiet, "q"}, {&o.quiet, "quiet"}, {&o.verbose, "v"}, {&o.verbose, "verbose"},
		{&o.showHostname, "show-hostname"},
	} {
		fs.BoolVar(f.p, f.n, false, "")
	}
	fs.DurationVar(&o.timeout, "timeout", collect.DefaultTimeout, "")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "unexpected argument %q\n", fs.Arg(0))
		return exitUsage
	}
	if o.listOnly {
		return runShareList(stdout, stderr)
	}
	if o.deleteRef != "" {
		explicit := false
		fs.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "server" })
		return runShareDelete(o.deleteRef, o.token, o.server, explicit, stdout, stderr)
	}
	if code := validateShareFlags(&o, stderr); code != exitOK {
		return code
	}
	snap, code := loadOrCollectSnapshot(o.fromJSON, o.rootDir, o.noProbes, false, o.timeout, o.verbose, stdin, stderr)
	if code != exitOK {
		return code
	}
	return executeShareUpload(snap, &o, stdin, stdout, stderr)
}

func validateShareFlags(o *shareOpts, stderr io.Writer) int {
	fail := func(code int, msg string) int {
		fmt.Fprintln(stderr, msg)
		return code
	}
	if o.showHostname {
		return fail(exitUsage, "--show-hostname cannot be used with share (hostname is never uploaded)")
	}
	if o.logoPath != "" {
		return fail(exitUsage, "--logo cannot be used with share (cards with custom logos cannot be uploaded)")
	}
	if o.output == "-" {
		return fail(exitUsage, "-o - cannot be combined with share")
	}
	if !share.AllowedSizes[strings.ToLower(strings.TrimSpace(o.size))] {
		return fail(exitUsage, fmt.Sprintf("unsupported --size %q for share (allowed: og, square, hd, wide)", o.size))
	}
	if _, ok := render.GetTheme(o.theme); !ok {
		return fail(exitUsage, fmt.Sprintf("unknown --theme %q (valid: %s)", o.theme, strings.Join(render.ThemeNames(), ", ")))
	}
	if o.accent != "" && !strings.EqualFold(o.accent, "auto") {
		if !strings.HasPrefix(o.accent, "#") {
			return fail(exitUsage, fmt.Sprintf("invalid --accent %q (expected auto or #RRGGBB)", o.accent))
		}
		if _, err := render.ParseHexColor(o.accent); err != nil {
			return fail(exitUsage, err.Error())
		}
	}
	if len([]rune(strings.TrimSpace(o.title))) > share.MaxTitleRunes {
		return fail(exitUsage, fmt.Sprintf("--title exceeds %d characters", share.MaxTitleRunes))
	}
	if len([]rune(strings.TrimSpace(o.footer))) > share.MaxFooterRunes {
		return fail(exitUsage, fmt.Sprintf("--footer exceeds %d characters", share.MaxFooterRunes))
	}
	if o.timeout <= 0 {
		return fail(exitUsage, "--timeout must be positive")
	}
	if _, err := validateServerURL(o.server); err != nil {
		return fail(exitUsage, err.Error())
	}
	for _, kv := range [][2]string{{"title", o.title}, {"footer", o.footer}} {
		if kv[1] != "" {
			if err := privacy.ValidateString(kv[0], kv[1]); err != nil {
				return fail(exitPrivacy, err.Error())
			}
		}
	}
	return exitOK
}

func executeShareUpload(snap *snapshot.Snapshot, o *shareOpts, stdin io.Reader, stdout, stderr io.Writer) int {
	srvURL, err := validateServerURL(o.server)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUsage
	}
	snap.Hostname = ""
	if err := snap.Validate(); err != nil {
		fmt.Fprintln(stderr, err)
		return exitCodeFor(err, exitPrivacy)
	}

	w, h, _ := render.ParseSize(o.size)
	rOpts := render.Options{
		Width: w, Height: h, Scale: share.FixedScale, Theme: o.theme, Accent: o.accent,
		Title: o.title, Footer: o.footer, Version: version,
		Hide: parseCSVSet(o.hideList), Only: parseCSVSet(o.onlyList),
	}
	colorize := shouldColorize(stdout)
	if !o.quiet {
		fmt.Fprint(stdout, render.FormatText(snap, rOpts, colorize))
		fmt.Fprintf(stdout, "\nThis card will be public at an unlisted link on %s. The hostname is never uploaded.\n", srvURL.Host)
	}
	if !o.yes {
		if !isTTYFile(stdin) {
			fmt.Fprintln(stderr, "refusing to share from non-interactive stdin without --yes")
			return exitUsage
		}
		fmt.Fprint(stdout, "Share this card publicly? [y/N] ")
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		if ans := strings.ToLower(strings.TrimSpace(line)); ans != "y" && ans != "yes" {
			fmt.Fprintln(stdout, "Cancelled.")
			return exitOK
		}
	}

	cardRaw, err := json.Marshal(snap)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitRuntime
	}
	reqBody, err := json.Marshal(share.Request{
		Schema: share.SchemaV1,
		Card:   cardRaw,
		Options: share.Options{
			Theme: strings.ToLower(strings.TrimSpace(o.theme)), Size: strings.ToLower(strings.TrimSpace(o.size)),
			Accent: strings.TrimSpace(o.accent), Title: strings.TrimSpace(o.title), Footer: strings.TrimSpace(o.footer),
			Hide: parseCSVSlice(o.hideList), Only: parseCSVSlice(o.onlyList),
		},
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitRuntime
	}

	endpoint := strings.TrimRight(srvURL.String(), "/") + "/api/v1/cards"
	resp, respBody, err := doShareHTTP(http.MethodPost, endpoint, reqBody, "")
	if err != nil {
		fmt.Fprintf(stderr, "share upload failed: %v\n", err)
		return exitShare
	}
	if resp.StatusCode != http.StatusCreated {
		return reportShareHTTPError(resp, respBody, stderr)
	}
	var created share.CreateResponse
	if err := json.Unmarshal(respBody, &created); err != nil {
		fmt.Fprintf(stderr, "invalid response from share server: %v\n", err)
		return exitShare
	}
	if err := saveShareRecord(shareRecord{
		ID: created.ID, URL: created.URL, Image: created.Image,
		Token: created.DeleteToken, CreatedAt: created.CreatedAt,
		Server: strings.TrimRight(srvURL.String(), "/"),
	}); err != nil {
		fmt.Fprintf(stderr, "warning: could not save delete token to state file: %v\n", err)
	}

	checkMark := "✓"
	if colorize {
		checkMark = "\x1b[32m✓\x1b[0m"
	}
	fmt.Fprintf(stdout, "%s Shared: %s\n  Image:  %s\n  Delete: stocky share --delete %s\n",
		checkMark, created.URL, created.Image, created.ID)

	if o.copyURL {
		if via := copyToClipboard(created.URL, stdout); via != "" {
			fmt.Fprintf(stdout, "  Copied: %s\n", via)
		} else {
			fmt.Fprintln(stdout, "  Copied: could not copy to clipboard (no clipboard tool available)")
		}
	}
	return exitOK
}

func runShareList(stdout, stderr io.Writer) int {
	recs, err := loadShareRecords()
	if err != nil {
		fmt.Fprintf(stderr, "read share state: %v\n", err)
		return exitRuntime
	}
	if len(recs) == 0 {
		fmt.Fprintln(stdout, "No shared cards recorded.")
		return exitOK
	}
	for _, r := range recs {
		fmt.Fprintf(stdout, "%s  %s  %s\n", r.ID, r.CreatedAt, r.URL)
	}
	return exitOK
}

func runShareDelete(ref, token, server string, serverExplicit bool, stdout, stderr io.Writer) int {
	id, refServer := parseShareRef(ref)
	if !share.ValidID(id) {
		fmt.Fprintf(stderr, "invalid card ID or URL %q\n", ref)
		return exitUsage
	}
	recs, _ := loadShareRecords()
	var matched *shareRecord
	for i := range recs {
		if recs[i].ID == id {
			matched = &recs[i]
			break
		}
	}
	if token == "" && matched != nil {
		token = matched.Token
	}
	if token == "" {
		fmt.Fprintf(stderr, "no delete token found for %s (pass --token T)\n", id)
		return exitUsage
	}
	if !serverExplicit {
		if refServer != "" {
			server = refServer
		} else if matched != nil && matched.Server != "" {
			server = matched.Server
		}
	}
	srvURL, err := validateServerURL(server)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUsage
	}
	endpoint := strings.TrimRight(srvURL.String(), "/") + "/api/v1/cards/" + id
	resp, respBody, err := doShareHTTP(http.MethodDelete, endpoint, nil, token)
	if err != nil {
		fmt.Fprintf(stderr, "share delete failed: %v\n", err)
		return exitShare
	}
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotFound {
		_ = removeShareRecord(id)
		if resp.StatusCode == http.StatusNoContent {
			fmt.Fprintf(stdout, "Deleted %s\n", id)
		} else {
			fmt.Fprintf(stdout, "Card %s was already removed (404); cleared local entry\n", id)
		}
		return exitOK
	}
	return reportShareHTTPError(resp, respBody, stderr)
}

func doShareHTTP(method, endpoint string, body []byte, bearer string) (*http.Response, []byte, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, endpoint, r)
	if err != nil {
		return nil, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("User-Agent", fmt.Sprintf("stocky/%s (+https://github.com/hexawulf/stocky-cli)", version))
	client := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp, data, nil
}

func reportShareHTTPError(resp *http.Response, body []byte, stderr io.Writer) int {
	var er share.ErrorResponse
	_ = json.Unmarshal(body, &er)
	code := er.Error.Code
	if code == "" {
		code = fmt.Sprintf("http_%d", resp.StatusCode)
	}
	msg := er.Error.Message
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	var extra string
	if er.Error.Field != "" {
		extra += " (field: " + er.Error.Field + ")"
	}
	if ra := resp.Header.Get("Retry-After"); ra != "" {
		extra += " (Retry-After: " + ra + "s)"
	}
	fmt.Fprintf(stderr, "share service error [%d %s]: %s%s\n", resp.StatusCode, code, msg, extra)
	if resp.StatusCode == http.StatusUnprocessableEntity {
		return exitPrivacy
	}
	return exitShare
}

func defaultShareServer() string {
	if v := strings.TrimSpace(os.Getenv("STOCKY_SHARE_URL")); v != "" {
		return v
	}
	return share.DefaultPublicURL
}

func validateServerURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid --server URL %q", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return u, nil
	case "http":
		if h := strings.ToLower(u.Hostname()); h == "127.0.0.1" || h == "localhost" || h == "::1" {
			return u, nil
		}
		return nil, fmt.Errorf("--server requires https:// (http:// is allowed only for 127.0.0.1 or localhost)")
	default:
		return nil, fmt.Errorf("--server scheme %q not allowed (use https://)", u.Scheme)
	}
}

func parseShareRef(ref string) (id, server string) {
	ref = strings.TrimSpace(ref)
	if u, err := url.Parse(ref); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		return strings.TrimSuffix(strings.TrimPrefix(u.Path, "/c/"), ".png"), u.Scheme + "://" + u.Host
	}
	return ref, ""
}

func shareStatePath() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("STOCKY_STATE_FILE")); custom != "" {
		return custom, nil
	}
	var base string
	var err error
	switch runtime.GOOS {
	case "darwin":
		if base, err = os.UserHomeDir(); err == nil {
			base = filepath.Join(base, "Library", "Application Support")
		}
	case "windows":
		if base = os.Getenv("LocalAppData"); base == "" {
			base, err = os.UserConfigDir()
		}
	default:
		if base = os.Getenv("XDG_STATE_HOME"); base == "" {
			if base, err = os.UserHomeDir(); err == nil {
				base = filepath.Join(base, ".local", "state")
			}
		}
	}
	return filepath.Join(base, "stocky", "shares.json"), err
}

func loadShareRecords() ([]shareRecord, error) {
	p, err := shareStatePath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var recs []shareRecord
	return recs, json.Unmarshal(raw, &recs)
}

func writeShareRecords(recs []shareRecord) error {
	p, err := shareStatePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomicMode(p, append(data, '\n'), true, 0o600)
}

func saveShareRecord(rec shareRecord) error {
	recs, _ := loadShareRecords()
	return writeShareRecords(append(recs, rec))
}

func removeShareRecord(id string) error {
	recs, err := loadShareRecords()
	if err != nil {
		return err
	}
	out := make([]shareRecord, 0, len(recs))
	for _, r := range recs {
		if r.ID != id {
			out = append(out, r)
		}
	}
	return writeShareRecords(out)
}

func copyToClipboard(text string, stdout io.Writer) string {
	for _, t := range []struct {
		name string
		args []string
	}{
		{"wl-copy", nil},
		{"xclip", []string{"-selection", "clipboard"}},
		{"xsel", []string{"--clipboard", "--input"}},
		{"pbcopy", nil},
		{"clip.exe", nil},
	} {
		bin, err := exec.LookPath(t.name)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		cmd := exec.CommandContext(ctx, bin, t.args...)
		cmd.Stdin = strings.NewReader(text)
		err = cmd.Run()
		cancel()
		if err == nil {
			return t.name
		}
	}
	if isTTYFile(stdout) {
		fmt.Fprintf(stdout, "\x1b]52;c;%s\a", base64.StdEncoding.EncodeToString([]byte(text)))
		return "OSC 52"
	}
	return ""
}

func isTTYFile(v any) bool {
	f, ok := v.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && (fi.Mode()&os.ModeCharDevice) != 0
}

func parseCSVSlice(raw string) []string {
	set := parseCSVSet(raw)
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
