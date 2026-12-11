// Command stocky collects privacy-safe machine specifications and renders them
// as a shareable PNG spec card or versioned stocky.card/1 JSON snapshot.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/hexawulf/stocky-cli/internal/collect"
	"github.com/hexawulf/stocky-cli/internal/privacy"
	"github.com/hexawulf/stocky-cli/internal/render"
	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

// Single source of truth for the release version (read by Makefile and CI).
var version = "1.3.0"

const (
	exitOK        = 0
	exitRuntime   = 1
	exitUsage     = 2
	exitOverwrite = 3
	exitPrivacy   = 4
	exitInput     = 5
)

var (
	reSlug     = regexp.MustCompile(`[^a-z0-9]+`)
	isTerminal = isTTYFile
)

const shareHintLine = "Share it: stocky share --copy (asks before uploading)"

func main() {
	enableConsoleVT()
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "version", "--version":
			fmt.Fprintf(stdout, "stocky %s\n", version)
			return exitOK
		case "help", "-h", "--help":
			printUsage(stdout)
			return exitOK
		case "collect", "push":
			return fail(stderr, exitUsage, "planned for stocky-cli 0.2; today use Stocky's tools/stocky-collect.sh")
		case "share":
			return runShareCmd(args[1:], stdin, stdout, stderr)
		case "card":
			args = args[1:]
		default:
			if !strings.HasPrefix(args[0], "-") {
				return failf(stderr, exitUsage, "unknown command %q (run 'stocky help' for usage)\n", args[0])
			}
		}
	}
	return runCard(args, stdin, stdout, stderr)
}

type cardOptions struct {
	output       string
	size         string
	theme        string
	accent       string
	title        string
	footer       string
	logoPath     string
	hideList     string
	onlyList     string
	fromJSON     string
	rootDir      string
	server       string
	timeout      time.Duration
	showHostname bool
	noProbes     bool
	yes          bool
	copyURL      bool
	quiet        bool
	verbose      bool
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { printUsage(stderr) }
	return fs
}

func stringAliasVar(fs *flag.FlagSet, p *string, short, long, def string) {
	fs.StringVar(p, short, def, "")
	fs.StringVar(p, long, def, "")
}

func boolAliasVar(fs *flag.FlagSet, p *bool, short, long string) {
	fs.BoolVar(p, short, false, "")
	fs.BoolVar(p, long, false, "")
}

func registerCardFlags(fs *flag.FlagSet, o *cardOptions) {
	stringAliasVar(fs, &o.output, "o", "output", "")
	stringAliasVar(fs, &o.size, "s", "size", "og")
	stringAliasVar(fs, &o.theme, "t", "theme", render.ThemeMidnight)
	fs.StringVar(&o.accent, "accent", "auto", "")
	fs.StringVar(&o.title, "title", "", "")
	fs.StringVar(&o.footer, "footer", "", "")
	fs.StringVar(&o.logoPath, "logo", "", "")
	fs.StringVar(&o.hideList, "hide", "", "")
	fs.StringVar(&o.onlyList, "only", "", "")
	fs.StringVar(&o.fromJSON, "from-json", "", "")
	fs.StringVar(&o.rootDir, "root", "", "")
	fs.StringVar(&o.server, "server", defaultShareServer(), "")
	boolAliasVar(fs, &o.quiet, "q", "quiet")
	boolAliasVar(fs, &o.verbose, "v", "verbose")
	fs.BoolVar(&o.showHostname, "show-hostname", false, "")
	fs.BoolVar(&o.noProbes, "no-probes", false, "")
	fs.BoolVar(&o.yes, "yes", false, "")
	fs.BoolVar(&o.copyURL, "copy", false, "")
	fs.DurationVar(&o.timeout, "timeout", collect.DefaultTimeout, "")
}

func parseFlagSet(fs *flag.FlagSet, args []string, stderr io.Writer) (int, bool) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK, false
		}
		return exitUsage, false
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "unexpected argument %q\n", fs.Arg(0))
		return exitUsage, false
	}
	return exitOK, true
}

type cardRunOpts struct {
	cardOptions
	scale      int
	listThemes bool
	jsonOut    bool
	textOut    bool
	force      bool
	showVer    bool
	shareMode  bool
}

func newCardFlagSet(o *cardRunOpts, stderr io.Writer) *flag.FlagSet {
	fs := newFlagSet("stocky card", stderr)
	registerCardFlags(fs, &o.cardOptions)
	fs.BoolVar(&o.listThemes, "list-themes", false, "")
	fs.BoolVar(&o.jsonOut, "json", false, "")
	fs.BoolVar(&o.textOut, "text", false, "")
	boolAliasVar(fs, &o.force, "f", "force")
	fs.BoolVar(&o.showVer, "version", false, "")
	fs.BoolVar(&o.shareMode, "share", false, "")
	fs.IntVar(&o.scale, "scale", 2, "")
	return fs
}

func validateCardRunOpts(o *cardRunOpts, stderr io.Writer) (int, int, int) {
	w, h, err := render.ParseSize(o.size)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 0, 0, exitUsage
	}
	if o.scale < 1 || o.scale > 4 {
		fmt.Fprintf(stderr, "invalid --scale %d (must be 1..4)\n", o.scale)
		return 0, 0, exitUsage
	}
	if o.textOut && o.jsonOut {
		fmt.Fprintln(stderr, "--text and --json both write to stdout; use one of them")
		return 0, 0, exitUsage
	}
	if o.textOut && o.output == "-" {
		fmt.Fprintln(stderr, "--text cannot be combined with -o - (both write to stdout)")
		return 0, 0, exitUsage
	}
	if code := validateCommonCardFlags(o.theme, o.accent, o.title, o.footer, o.timeout, false, stderr); code != exitOK {
		return 0, 0, code
	}
	if o.shareMode {
		if o.scale != 2 {
			fmt.Fprintln(stderr, "--scale must be 2 when using --share")
			return 0, 0, exitUsage
		}
		if code := validateShareFlags(&o.cardOptions, stderr); code != exitOK {
			return 0, 0, code
		}
	}
	return w, h, exitOK
}

func runCard(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	totalStart := time.Now()
	var o cardRunOpts
	if code, ok := parseFlagSet(newCardFlagSet(&o, stderr), args, stderr); !ok {
		return code
	}
	if o.showVer {
		fmt.Fprintf(stdout, "stocky %s\n", version)
		return exitOK
	}
	colorize := shouldColorize(stdout)
	if o.listThemes {
		fmt.Fprint(stdout, render.FormatThemeList(colorize))
		return exitOK
	}

	w, h, code := validateCardRunOpts(&o, stderr)
	if code != exitOK {
		return code
	}
	logo, code := loadOptionalLogo(o.logoPath, stderr)
	if code != exitOK {
		return code
	}
	snap, code := loadOrCollectSnapshot(&o.cardOptions, o.showHostname, stdin, stderr)
	if code != exitOK {
		return code
	}
	if o.shareMode && o.output == "" {
		return executeShareUpload(snap, &o.cardOptions, stdin, stdout, stderr)
	}

	rOpts := o.toRenderOptions(w, h, o.scale, logo)
	if o.jsonOut {
		if code := writeSnapshotJSON(snap, stdout, stderr); code != exitOK {
			return code
		}
		if o.output == "" {
			return exitOK
		}
	}
	if o.textOut && o.output == "" {
		fmt.Fprint(stdout, render.FormatText(snap, rOpts, colorize))
		return exitOK
	}
	return renderAndWriteCard(snap, rOpts, &o, totalStart, colorize, stdin, stdout, stderr)
}

func (o *cardOptions) toRenderOptions(w, h, scale int, logo image.Image) render.Options {
	return render.Options{
		Width:   w,
		Height:  h,
		Scale:   scale,
		Theme:   o.theme,
		Accent:  o.accent,
		Title:   o.title,
		Footer:  o.footer,
		Version: version,
		Logo:    logo,
		Hide:    parseCSVSet(o.hideList),
		Only:    parseCSVSet(o.onlyList),
	}
}

func loadOptionalLogo(path string, stderr io.Writer) (image.Image, int) {
	if path == "" {
		return nil, exitOK
	}
	logo, err := render.LoadLogo(path)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, exitInput
	}
	return logo, exitOK
}

func writeSnapshotJSON(snap *snapshot.Snapshot, stdout, stderr io.Writer) int {
	rawJSON, err := snap.MarshalJSONIndent()
	if err != nil {
		return fail(stderr, exitCodeFor(err, exitRuntime), err)
	}
	_, _ = stdout.Write(rawJSON)
	_, _ = stdout.Write([]byte("\n"))
	return exitOK
}

func renderAndWriteCard(snap *snapshot.Snapshot, rOpts render.Options, o *cardRunOpts, totalStart time.Time, colorize bool, stdin io.Reader, stdout, stderr io.Writer) int {
	outPath := o.output
	if outPath == "" {
		outPath = defaultOutputPath(snap)
	}
	if outPath != "-" && !o.force {
		if _, err := os.Stat(outPath); err == nil {
			return failf(stderr, exitOverwrite, "refusing to overwrite existing file %q (pass -f/--force to overwrite)\n", outPath)
		}
	}

	img, pngBytes, code := renderCardPNG(snap, rOpts, o.verbose, totalStart, stderr)
	if code != exitOK {
		return code
	}
	if outPath == "-" {
		if _, err := stdout.Write(pngBytes); err != nil {
			return fail(stderr, exitRuntime, err)
		}
		return exitOK
	}
	if err := writeAtomic(outPath, pngBytes, o.force, 0o644); err != nil {
		return fail(stderr, exitCodeFor(err, exitRuntime), err)
	}
	if o.shareMode {
		if !o.quiet {
			fmt.Fprintf(stdout, "Wrote %s (%dx%d, %d bytes)\n\n", outPath, img.Bounds().Dx(), img.Bounds().Dy(), len(pngBytes))
		}
		return executeShareUpload(snap, &o.cardOptions, stdin, stdout, stderr)
	}
	emitCardSummaryAndHint(outPath, img.Bounds(), len(pngBytes), snap, rOpts, o, colorize, stdout, stderr)
	return exitOK
}

func renderCardPNG(snap *snapshot.Snapshot, rOpts render.Options, verbose bool, totalStart time.Time, stderr io.Writer) (*image.RGBA, []byte, int) {
	renderStart := time.Now()
	lay, err := render.ComputeLayout(snap, rOpts)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, nil, exitUsage
	}
	img, err := render.Draw(lay)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, nil, exitRuntime
	}
	renderDur := time.Since(renderStart)

	encStart := time.Now()
	pngBytes, err := render.EncodePNG(img)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, nil, exitRuntime
	}
	if verbose {
		logRenderVerbose(lay, renderDur, time.Since(encStart), time.Since(totalStart), stderr)
	}
	return img, pngBytes, exitOK
}

func logRenderVerbose(lay *render.Layout, renderDur, encDur, totalDur time.Duration, stderr io.Writer) {
	for _, s := range lay.DrawnStrings {
		fmt.Fprintf(stderr, "drawn: %s\n", s)
	}
	fmt.Fprintf(stderr, "stage render: %.2fms\n", float64(renderDur.Microseconds())/1000.0)
	fmt.Fprintf(stderr, "stage encode: %.2fms\n", float64(encDur.Microseconds())/1000.0)
	fmt.Fprintf(stderr, "stage total:  %.2fms\n", float64(totalDur.Microseconds())/1000.0)
	if rss := readVMHWM(); rss != "" {
		fmt.Fprintf(stderr, "peak rss:     %s\n", rss)
	}
}

func emitCardSummaryAndHint(outPath string, bounds image.Rectangle, pngLen int, snap *snapshot.Snapshot, rOpts render.Options, o *cardRunOpts, colorize bool, stdout, stderr io.Writer) {
	if o.textOut || (!o.quiet && !o.jsonOut) {
		fmt.Fprint(stdout, render.FormatText(snap, rOpts, colorize))
	}
	if !o.quiet {
		wrote := stdout
		if o.jsonOut {
			wrote = stderr
		} else {
			fmt.Fprintln(stdout)
		}
		fmt.Fprintf(wrote, "Wrote %s (%dx%d, %d bytes)\n", outPath, bounds.Dx(), bounds.Dy(), pngLen)
	}
	if shouldPrintShareHint(o, stderr) {
		fmt.Fprintln(stderr, shareHintLine)
	}
}

func shouldPrintShareHint(o *cardRunOpts, stderr io.Writer) bool {
	return !o.quiet && !o.jsonOut && !o.textOut && !o.shareMode && isTerminal(stderr)
}

func loadOrCollectSnapshot(o *cardOptions, showHostname bool, stdin io.Reader, stderr io.Writer) (*snapshot.Snapshot, int) {
	collectStart := time.Now()
	var (
		snap    *snapshot.Snapshot
		timings []collect.Timing
		err     error
	)
	if o.fromJSON != "" {
		raw, rerr := readSnapshotInput(o.fromJSON, stdin)
		if rerr != nil {
			fmt.Fprintln(stderr, rerr)
			return nil, exitCodeFor(rerr, exitInput)
		}
		snap, err = snapshot.Parse(raw, showHostname)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return nil, exitCodeFor(err, exitInput)
		}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), o.timeout)
		defer cancel()
		cOpts := collect.Options{
			Version:      version,
			NoProbes:     o.noProbes,
			ShowHostname: showHostname,
		}
		if o.rootDir != "" {
			cOpts.RootFS = os.DirFS(o.rootDir)
		}
		snap, timings, err = collect.Collect(ctx, cOpts)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return nil, exitCodeFor(err, exitRuntime)
		}
	}
	if o.verbose {
		for _, t := range timings {
			fmt.Fprintf(stderr, "collector %-14s %6.2fms found=%v\n", t.Name, float64(t.Duration.Microseconds())/1000.0, t.Found)
		}
		fmt.Fprintf(stderr, "stage collect: %.2fms\n", float64(time.Since(collectStart).Microseconds())/1000.0)
	}
	return snap, exitOK
}

func readSnapshotInput(path string, stdin io.Reader) ([]byte, error) {
	r := stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return nil, &snapshot.InputError{Err: err}
		}
		defer func() { _ = f.Close() }()
		r = f
	}
	data, err := io.ReadAll(io.LimitReader(r, snapshot.MaxInputBytes+1))
	if err != nil {
		return nil, &snapshot.InputError{Err: err}
	}
	if len(data) > snapshot.MaxInputBytes {
		return nil, &snapshot.InputError{Err: fmt.Errorf("input exceeds %d byte limit", snapshot.MaxInputBytes)}
	}
	return data, nil
}

func validateCommonCardFlags(theme, accent, title, footer string, timeout time.Duration, requireHash bool, stderr io.Writer) int {
	if _, ok := render.GetTheme(theme); !ok {
		return failf(stderr, exitUsage, "unknown --theme %q (valid: %s)\n", theme, strings.Join(render.ThemeNames(), ", "))
	}
	if accent != "" && !strings.EqualFold(accent, "auto") {
		if requireHash && !strings.HasPrefix(accent, "#") {
			return failf(stderr, exitUsage, "invalid --accent %q (expected auto or #RRGGBB)\n", accent)
		}
		if _, err := render.ParseHexColor(accent); err != nil {
			return fail(stderr, exitUsage, err)
		}
	}
	if len([]rune(strings.TrimSpace(footer))) > render.MaxFooterRunes {
		return failf(stderr, exitUsage, "--footer exceeds %d characters\n", render.MaxFooterRunes)
	}
	if timeout <= 0 {
		return fail(stderr, exitUsage, "--timeout must be positive")
	}
	for _, kv := range [][2]string{{"title", title}, {"footer", footer}} {
		if kv[1] != "" {
			if err := privacy.ValidateString(kv[0], kv[1]); err != nil {
				return fail(stderr, exitPrivacy, err)
			}
		}
	}
	return exitOK
}

// writeAtomic writes data to dst through a temp file and rename, refusing to
// replace an existing dst unless force is set.
func writeAtomic(dst string, data []byte, force bool, perm os.FileMode) error {
	if !force {
		if _, err := os.Stat(dst); err == nil {
			return errRefuseOverwrite
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".stocky-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Chmod(perm)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// fail prints msg to stderr and returns the exit code.
func fail(stderr io.Writer, code int, msg any) int {
	fmt.Fprintln(stderr, msg)
	return code
}

// failf prints a formatted message to stderr and returns the exit code.
func failf(stderr io.Writer, code int, format string, args ...any) int {
	fmt.Fprintf(stderr, format, args...)
	return code
}

var errRefuseOverwrite = errors.New("refusing to overwrite existing file")

func exitCodeFor(err error, fallback int) int {
	var pe *snapshot.PrivacyError
	if errors.As(err, &pe) {
		return exitPrivacy
	}
	var ie *snapshot.InputError
	if errors.As(err, &ie) {
		return exitInput
	}
	if errors.Is(err, errRefuseOverwrite) {
		return exitOverwrite
	}
	return fallback
}

func defaultOutputPath(snap *snapshot.Snapshot) string {
	slug := "machine"
	if snap.Model != "" {
		s := strings.Trim(reSlug.ReplaceAllString(strings.ToLower(snap.Model), "-"), "-")
		if s != "" {
			if len(s) > 36 {
				s = strings.TrimRight(s[:36], "-")
			}
			slug = s
		}
	}
	date := strings.ReplaceAll(snap.CollectedAt, "-", "")
	if len(date) != 8 {
		date = time.Now().UTC().Format("20060102")
	}
	return fmt.Sprintf("./stocky-%s-%s.png", slug, date)
}

func parseCSVSet(raw string) map[string]bool {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	m := map[string]bool{}
	for _, p := range strings.Split(raw, ",") {
		if k := strings.ToLower(strings.TrimSpace(p)); k != "" {
			m[k] = true
		}
	}
	return m
}

func shouldColorize(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	return isTTYFile(w)
}

func readVMHWM() string {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if rest, ok := strings.CutPrefix(line, "VmHWM:"); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `stocky %s — render a machine's specs as a shareable PNG card

Usage:
  stocky [card] [flags]      collect specs, render a PNG card and print them (default)
  stocky share [flags]       upload snapshot and get a public, unlisted link
  stocky version             print version
  stocky help                show this help
  stocky collect | push      reserved for stocky-cli 0.2 (Stocky ingest)

Output & Layout:
  -o, --output PATH          output PNG path ("-" for stdout; default ./stocky-<model>-<YYYYMMDD>.png)
  -s, --size PRESET|WxH      og (1200x630), hd (1920x1080), square (1080x1080), 4k (3840x2160), wide (1500x500)
      --scale N              pixel scale factor 1-4 (default 2)
  -t, --theme NAME           midnight | paper | ember | glacier (default midnight)
      --list-themes          list available themes with colour swatches
      --accent auto|#RRGGBB  distro accent or custom hex colour (default auto)
      --title TEXT           override machine title on the card
      --footer TEXT          centred footer caption (max 60 chars)
      --logo FILE            user-supplied PNG/JPEG emblem image (max 4 MB)
      --hide LIST            comma-separated fields to omit (e.g. gpu,packages,temperature)
      --only LIST            comma-separated fields to include exclusively

Data & Modes:
      --json                 print stocky.card/1 JSON to stdout (render too only if -o is set)
      --from-json FILE       render from stocky.card/1 or Stocky stocky.discovery/1|2 ("-" = stdin)
      --text                 print the terminal summary only (with -o: summary and PNG)
      --show-hostname        opt in to showing the hostname (privacy default: off)
      --no-probes            skip optional external commands (lspci, rpm, system_profiler, winget)
      --timeout DUR          global collection deadline (default 1.5s)

Sharing:
      --share                upload card after rendering (with card command)
      --yes                  skip interactive confirmation (required on non-TTY stdin)
      --copy                 copy shared link to clipboard (wl-copy/xclip/xsel/pbcopy/clip.exe/OSC 52)
      --server URL           share server URL (env STOCKY_SHARE_URL; default https://linux-machine.com)
      --list                 list locally recorded shared cards
      --delete ID|URL        delete a shared card (uses stored token or --token)
      --token TOKEN          explicit delete token for --delete

General:
  -f, --force                overwrite existing output file (default: refuse, exit 3)
  -q, --quiet                suppress the terminal summary and the "Wrote" line
  -v, --verbose              print per-collector timings and drawn strings to stderr
      --version              print version

Exit codes: 0 ok, 1 runtime, 2 usage, 3 refused overwrite, 4 privacy failed, 5 invalid input, 6 share error
stocky-cli is a companion to Stocky: https://github.com/hexawulf/stocky
stocky-cli %s · Erling Wulf Weinreich (0xWulf) · dev@0xwulf.dev
`, version, version)
}
