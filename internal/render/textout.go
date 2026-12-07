package render

import (
	"fmt"
	"strings"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

// FormatText returns a compact, fastfetch-like terminal summary.
// Honours NO_COLOR / non-TTY when colorize is false.
func FormatText(snap *snapshot.Snapshot, opts Options, colorize bool) string {
	th, ok := GetTheme(opts.Theme)
	if !ok {
		th = themes["midnight"]
	}
	osID, osIDLike := "", ""
	if snap.OS != nil {
		osID, osIDLike = snap.OS.ID, snap.OS.IDLike
	}
	acc, err := ResolveAccent(opts.Accent, osID, osIDLike, th)
	if err != nil {
		acc = th.DefaultAccent
	}

	bold := func(s string) string {
		if !colorize {
			return s
		}
		return fmt.Sprintf("\x1b[1;38;2;%d;%d;%dm%s\x1b[0m", acc.R, acc.G, acc.B, s)
	}
	dim := func(s string) string {
		if !colorize {
			return s
		}
		return "\x1b[2m" + s + "\x1b[0m"
	}

	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = snap.Model
	}
	if title == "" && snap.OS != nil {
		title = snap.OS.Pretty
	}
	if title == "" {
		title = "Linux Machine"
	}

	var b strings.Builder
	b.WriteString(bold(title))
	if snap.Hostname != "" {
		b.WriteString("  " + dim("("+snap.Hostname+")"))
	}
	b.WriteByte('\n')
	b.WriteString(dim(strings.Repeat("─", min(56, max(20, len(title))))))
	b.WriteByte('\n')

	for _, sp := range extractSpecs(snap, opts) {
		fmt.Fprintf(&b, "%s %s\n", bold(fmt.Sprintf("%-16s", strings.ToLower(sp.Label))), sp.Value)
	}
	for _, m := range extractMeters(snap, opts, th, acc) {
		fmt.Fprintf(&b, "%s %s (%s)\n", bold(fmt.Sprintf("%-16s", strings.ToLower(m.Name))), m.SubText, m.RightText)
	}
	for _, ch := range extractChips(snap, opts) {
		fmt.Fprintf(&b, "%s %s\n", bold(fmt.Sprintf("%-16s", strings.ToLower(ch.Label))), ch.Value)
	}
	return b.String()
}

// FormatThemeList prints available themes with ANSI colour swatches (when colorize is true).
func FormatThemeList(colorize bool) string {
	var b strings.Builder
	for _, name := range ThemeNames() {
		th := themes[name]
		if colorize {
			sw := func(c [3]uint8) string {
				return fmt.Sprintf("\x1b[48;2;%d;%d;%dm  \x1b[0m", c[0], c[1], c[2])
			}
			fmt.Fprintf(&b, "%-10s %s%s%s  %s\n",
				name,
				sw([3]uint8{th.Bg.R, th.Bg.G, th.Bg.B}),
				sw([3]uint8{th.Surface.R, th.Surface.G, th.Surface.B}),
				sw([3]uint8{th.DefaultAccent.R, th.DefaultAccent.G, th.DefaultAccent.B}),
				th.Description,
			)
		} else {
			fmt.Fprintf(&b, "%-10s #%02x%02x%02x #%02x%02x%02x #%02x%02x%02x  %s\n",
				name,
				th.Bg.R, th.Bg.G, th.Bg.B,
				th.Surface.R, th.Surface.G, th.Surface.B,
				th.DefaultAccent.R, th.DefaultAccent.G, th.DefaultAccent.B,
				th.Description,
			)
		}
	}
	return b.String()
}
