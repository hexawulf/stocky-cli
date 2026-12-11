// Command stocky-share serves the stocky.share/1 HTTP API, rendering
// privacy-validated stocky.card/1 snapshots into static PNGs and HTML pages.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hexawulf/stocky-cli/internal/share"
)

// Stamped from cmd/stocky/main.go via Makefile -ldflags "-X main.version=...".
var version = "1.3.0"

// Process exit codes.
const (
	exitOK      = 0
	exitRuntime = 1
	exitUsage   = 2
)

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

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return exitUsage
	}
	switch args[0] {
	case "version", "--version":
		fmt.Fprintf(stdout, "stocky-share %s\n", version)
		return exitOK
	case "help", "-h", "--help":
		printUsage(stdout)
		return exitOK
	case "serve":
		return runServe(args[1:], stdout, stderr)
	case "admin":
		return runAdmin(args[1:], stdout, stderr)
	default:
		return failf(stderr, exitUsage, "unknown command %q (run 'stocky-share help' for usage)\n", args[0])
	}
}

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("stocky-share serve", flag.ContinueOnError)
	fs.SetOutput(stderr)

	listen, dataDir := envOr("STOCKY_SHARE_LISTEN", "127.0.0.1:5061"), envOr("STOCKY_SHARE_DATA_DIR", "./data")
	publicURL, trustProxy := envOr("STOCKY_SHARE_PUBLIC_URL", share.DefaultPublicURL), envOr("STOCKY_SHARE_TRUST_PROXY", "127.0.0.1")
	minFreeStr, maxStoreStr := envOr("STOCKY_SHARE_MIN_FREE", "5GiB"), envOr("STOCKY_SHARE_MAX_STORE", "20GiB")
	devStatic := envOr("STOCKY_SHARE_DEV_STATIC", "")

	fs.StringVar(&listen, "listen", listen, "TCP address to listen on")
	fs.StringVar(&dataDir, "data-dir", dataDir, "directory for c/ and meta/ storage")
	fs.StringVar(&publicURL, "public-url", publicURL, "canonical public base URL")
	fs.StringVar(&trustProxy, "trust-proxy", trustProxy, "trusted proxy IP for X-Real-IP")
	fs.StringVar(&minFreeStr, "min-free", minFreeStr, "minimum free disk space before refusing uploads")
	fs.StringVar(&maxStoreStr, "max-store", maxStoreStr, "maximum total bytes in data-dir")
	fs.StringVar(&devStatic, "dev-static", devStatic, "dev/test only (never for production): serve /c/ and static DIR")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() > 0 {
		return failf(stderr, exitUsage, "unexpected argument %q\n", fs.Arg(0))
	}

	minFree, err := parseByteSize(minFreeStr)
	if err != nil {
		return failf(stderr, exitUsage, "invalid --min-free %q: %v\n", minFreeStr, err)
	}
	maxStore, err := parseByteSize(maxStoreStr)
	if err != nil {
		return failf(stderr, exitUsage, "invalid --max-store %q: %v\n", maxStoreStr, err)
	}

	st, code := openShareStore(share.StoreConfig{
		DataDir:  dataDir,
		MinFree:  minFree,
		MaxStore: maxStore,
	}, stderr)
	if code != 0 {
		return code
	}

	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return failf(stderr, exitRuntime, "listen %s: %v\n", listen, err)
	}

	// In --dev-static mode (or --public-url auto), default publicURL to the bound
	// loopback address so ephemeral :0 ports work out of the box in E2E tests.
	publicURLSet := os.Getenv("STOCKY_SHARE_PUBLIC_URL") != ""
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "public-url" {
			publicURLSet = true
		}
	})
	if strings.EqualFold(publicURL, "auto") || (devStatic != "" && !publicURLSet) {
		publicURL = "http://" + ln.Addr().String()
	}

	srv := NewServer(ServerConfig{
		Store:      st,
		PublicURL:  publicURL,
		TrustProxy: trustProxy,
		Version:    version,
		DevStatic:  devStatic,
		LogWriter:  stdout,
	})
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	fmt.Fprintf(stderr, "listening on %s\n", ln.Addr().String())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			return failf(stderr, exitRuntime, "serve error: %v\n", err)
		}
		return exitOK
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutCtx); err != nil {
			return failf(stderr, exitRuntime, "shutdown error: %v\n", err)
		}
		return exitOK
	}
}

func runAdmin(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("stocky-share admin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := envOr("STOCKY_SHARE_DATA_DIR", "./data")
	fs.StringVar(&dataDir, "data-dir", dataDir, "directory for c/ and meta/ storage")

	// Allow --data-dir either before or after the admin action (ls|rm|stats).
	sub, rest, err := extractAdminSubcommand(args)
	if err != nil {
		return fail(stderr, exitUsage, err)
	}
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}

	st, code := openShareStore(share.StoreConfig{DataDir: dataDir}, stderr)
	if code != 0 {
		return code
	}

	switch sub {
	case "ls":
		items, err := st.List()
		if err != nil {
			return failf(stderr, exitRuntime, "list cards: %v\n", err)
		}
		if len(items) == 0 {
			fmt.Fprintln(stdout, "no cards stored")
			return exitOK
		}
		for _, m := range items {
			fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\t%dB\n", m.ID, m.CreatedAt, m.Theme, m.Size, m.Bytes)
		}
		return exitOK
	case "rm":
		if fs.NArg() != 1 {
			return fail(stderr, exitUsage, "usage: stocky-share admin rm [--data-dir DIR] <id>")
		}
		id := fs.Arg(0)
		removed, err := st.AdminRemove(id)
		if err != nil {
			return failf(stderr, exitUsage, "remove %q: %v\n", id, err)
		}
		if !removed {
			return failf(stderr, exitRuntime, "card %s not found\n", id)
		}
		fmt.Fprintf(stdout, "removed %s\n", id)
		return exitOK
	case "stats":
		stats, err := st.Stats()
		if err != nil {
			return failf(stderr, exitRuntime, "stats: %v\n", err)
		}
		fmt.Fprintf(stdout, "cards: %d\nbytes: %d\nfree:  %d\n", stats.Cards, stats.TotalBytes, stats.FreeBytes)
		return exitOK
	default:
		return failf(stderr, exitUsage, "unknown admin subcommand %q (valid: ls, rm, stats)\n", sub)
	}
}

func extractAdminSubcommand(args []string) (sub string, rest []string, err error) {
	if len(args) == 0 {
		return "", nil, errors.New("usage: stocky-share admin <ls|rm <id>|stats> [--data-dir DIR]")
	}
	var before []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--data-dir" || a == "-data-dir" {
			if i+1 >= len(args) {
				return "", nil, errors.New("--data-dir requires a value")
			}
			before = append(before, a, args[i+1])
			i++
			continue
		}
		if strings.HasPrefix(a, "--data-dir=") || strings.HasPrefix(a, "-data-dir=") {
			before = append(before, a)
			continue
		}
		return a, append(before, args[i+1:]...), nil
	}
	return "", nil, errors.New("missing admin subcommand (ls, rm, stats)")
}

func openShareStore(cfg share.StoreConfig, stderr io.Writer) (*share.Store, int) {
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(96 << 20)
	}
	st, err := share.OpenStore(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "open store: %v\n", err)
		return nil, exitRuntime
	}
	return st, exitOK
}

func envOr(key, fallback string) string {
	return cmp.Or(strings.TrimSpace(os.Getenv(key)), fallback)
}

func parseByteSize(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return 0, nil
	}
	units := []struct {
		s string
		m uint64
	}{
		{"gib", 1 << 30}, {"mib", 1 << 20}, {"kib", 1 << 10},
		{"gb", 1_000_000_000}, {"mb", 1_000_000}, {"kb", 1_000},
		{"g", 1 << 30}, {"m", 1 << 20}, {"k", 1 << 10}, {"b", 1},
	}
	low := strings.ToLower(s)
	for _, u := range units {
		if strings.HasSuffix(low, u.s) {
			v, err := strconv.ParseUint(strings.TrimSpace(s[:len(s)-len(u.s)]), 10, 64)
			return v * u.m, err
		}
	}
	return strconv.ParseUint(s, 10, 64)
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `stocky-share %s — share card HTTP service for stocky-cli

Usage:
  stocky-share serve [flags]            run the HTTP share API server
  stocky-share admin ls [--data-dir D]  list stored cards
  stocky-share admin rm [--data-dir D] <id>   remove a card by ID
  stocky-share admin stats [--data-dir D]     show store usage and free disk space
  stocky-share version                  print version
  stocky-share help                     show this help

Serve Flags (env overrides: STOCKY_SHARE_*):
  --listen ADDR          listen address (default 127.0.0.1:5061)
  --data-dir DIR         storage directory for c/ and meta/ (default ./data)
  --public-url URL       canonical public base URL (default https://linux-machine.com)
  --trust-proxy IP       trusted proxy IP for X-Real-IP (default 127.0.0.1)
  --min-free SIZE        refuse creates below free disk space (default 5GiB)
  --max-store SIZE       refuse creates above total store size (default 20GiB)
  --dev-static DIR       dev/test ONLY (never for production): serve /c/ and static DIR

stocky-cli %s · Erling Wulf Weinreich (0xWulf) · dev@0xwulf.dev
`, version, version)
}
