package collect

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

// getEnv reads only explicitly allowlisted environment variables.
func getEnv(opts Options, key string) string {
	if opts.LookupEnv != nil {
		return opts.LookupEnv(key)
	}
	if opts.RootFS != nil {
		return ""
	}
	return os.Getenv(key)
}

func collectDesktopEnv(opts Options) *snapshot.DesktopInfo {
	name := strings.TrimSpace(getEnv(opts, "XDG_CURRENT_DESKTOP"))
	sess := strings.TrimSpace(getEnv(opts, "XDG_SESSION_TYPE"))
	if name == "" && sess == "" {
		return nil
	}
	// Take first segment if colon-separated (e.g. "ubuntu:GNOME" -> "GNOME").
	if idx := strings.LastIndex(name, ":"); idx >= 0 && idx+1 < len(name) {
		name = name[idx+1:]
	}
	return &snapshot.DesktopInfo{
		Name:    name,
		Session: strings.ToLower(sess),
	}
}

func collectShellEnv(opts Options) string {
	raw := strings.TrimSpace(getEnv(opts, "SHELL"))
	if raw == "" {
		return ""
	}
	base := filepath.Base(raw)
	if base == "." || base == "/" || base == `\` {
		return ""
	}
	return base
}

func collectTerminalEnv(opts Options) string {
	if tp := strings.TrimSpace(getEnv(opts, "TERM_PROGRAM")); tp != "" {
		return tp
	}
	if getEnv(opts, "WT_SESSION") != "" {
		return "Windows Terminal"
	}
	return ""
}
