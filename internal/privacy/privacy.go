// Package privacy is the single choke point for sanitizing and validating
// every string collected or imported by stocky-cli.
package privacy

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"unicode"
)

var (
	reANSI     = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	reIPv4Cand = regexp.MustCompile(`(?i)\b(\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3})\b`)
	reIPv6Cand = regexp.MustCompile(`(?i)(?:[0-9a-f]{0,4}:){2,7}[0-9a-f]{0,4}`)
	reMAC      = regexp.MustCompile(`(?i)\b[0-9a-f]{2}(?:[:-][0-9a-f]{2}){5}\b`)
	reUUID     = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	reHexID    = regexp.MustCompile(`(?i)\b(?:sha256:)?[0-9a-f]{32,64}\b`)
	reHomePath = regexp.MustCompile(`(?i)(?:/home/[^\s/]+(?:/[^\s]*)?|/Users/[^\s/]+(?:/[^\s]*)?|[A-Za-z]:\\Users\\[^\s\\]+(?:\\[^\s]*)?|/root(?:/[^\s]*)?)`)
	reUserAt   = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}|[A-Za-z0-9._-]+@[A-Za-z0-9][A-Za-z0-9-]{1,62}\b`)
	reSerialKV = regexp.MustCompile(`(?i)\b(?:serial(?:\s*number)?|s/n|ssid|machine[-_]?id)\s*[:=]\s*\S+`)
	reSpace    = regexp.MustCompile(`\s+`)
)

// Clean strips control characters and ANSI escapes, collapses whitespace, and
// drops any value that matches a forbidden privacy pattern. It returns "" if
// the string cannot be made safe.
func Clean(s string) string {
	if s == "" {
		return ""
	}
	s = reANSI.ReplaceAllString(s, "")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			b.WriteByte(' ')
		case unicode.IsControl(r) || r == 0x7f:
			continue
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(reSpace.ReplaceAllString(b.String(), " "))
	if out == "" {
		return ""
	}
	if err := ValidateString("value", out); err != nil {
		return ""
	}
	return out
}

// CleanSlice cleans every string in xs, dropping entries that become empty.
func CleanSlice(xs []string) []string {
	if len(xs) == 0 {
		return nil
	}
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		if c := Clean(x); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// ValidateString fails closed if val contains any disallowed privacy pattern
// or raw control characters.
func ValidateString(field, val string) error {
	if val == "" {
		return nil
	}
	if reANSI.MatchString(val) {
		return fmt.Errorf("privacy violation in %s: contains ANSI escape", field)
	}
	for _, r := range val {
		if unicode.IsControl(r) || r == 0x7f {
			return fmt.Errorf("privacy violation in %s: contains control character", field)
		}
	}
	if hasIPv4(val) {
		return fmt.Errorf("privacy violation in %s: contains IPv4 address", field)
	}
	if hasIPv6(val) {
		return fmt.Errorf("privacy violation in %s: contains IPv6 address", field)
	}
	if reMAC.MatchString(val) {
		return fmt.Errorf("privacy violation in %s: contains MAC address", field)
	}
	if reUUID.MatchString(val) {
		return fmt.Errorf("privacy violation in %s: contains UUID", field)
	}
	if reHexID.MatchString(val) {
		return fmt.Errorf("privacy violation in %s: contains machine/hex ID", field)
	}
	if reHomePath.MatchString(val) {
		return fmt.Errorf("privacy violation in %s: contains user/home path", field)
	}
	if reUserAt.MatchString(val) {
		return fmt.Errorf("privacy violation in %s: contains user@host or email", field)
	}
	if reSerialKV.MatchString(val) {
		return fmt.Errorf("privacy violation in %s: contains serial/SSID/machine-id label", field)
	}
	return nil
}

// ValidateMount verifies a mount path is not under a user home directory.
func ValidateMount(mount string) error {
	if mount == "" {
		return nil
	}
	if err := ValidateString("disk.mount", mount); err != nil {
		return err
	}
	low := strings.ToLower(mount)
	for _, pfx := range []string{"/home", "/users", `c:\users`, "/root"} {
		if low == pfx || strings.HasPrefix(low, pfx+"/") || strings.HasPrefix(low, pfx+`\`) {
			return fmt.Errorf("privacy violation in disk.mount: user directory mount")
		}
	}
	return nil
}

func hasIPv4(s string) bool {
	for _, m := range reIPv4Cand.FindAllString(s, -1) {
		if addr, err := netip.ParseAddr(m); err == nil && addr.Is4() {
			return true
		}
	}
	return false
}

func hasIPv6(s string) bool {
	for _, m := range reIPv6Cand.FindAllString(s, -1) {
		// Require "::" or at least 7 colons so timestamps/PCI IDs do not false-positive.
		if !strings.Contains(m, "::") && strings.Count(m, ":") < 7 {
			continue
		}
		if addr, err := netip.ParseAddr(m); err == nil && addr.Is6() {
			return true
		}
	}
	return false
}
