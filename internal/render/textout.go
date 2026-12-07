package render

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

// emblemInnerW is the inner width (in cells) of the terminal emblem tile.
const emblemInnerW = 18

// emblemGap is the number of spaces between the emblem tile and the specs.
const emblemGap = 3

// FormatText returns a compact, fastfetch-like terminal summary: the card's
// emblem tile on the left and the spec rows on the right.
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

	head := bold(title)
	if snap.Hostname != "" {
		head += "  " + dim("("+snap.Hostname+")")
	}
	info := []string{head, dim(strings.Repeat("─", min(56, max(20, utf8.RuneCountInString(title)))))}
	for _, sp := range extractSpecs(snap, opts) {
		info = append(info, bold(fmt.Sprintf("%-16s", strings.ToLower(sp.Label)))+" "+sp.Value)
	}
	for _, m := range extractMeters(snap, opts, th, acc) {
		info = append(info, fmt.Sprintf("%s %s (%s)", bold(fmt.Sprintf("%-16s", strings.ToLower(m.Name))), m.SubText, m.RightText))
	}
	for _, ch := range extractChips(snap, opts) {
		info = append(info, bold(fmt.Sprintf("%-16s", strings.ToLower(ch.Label)))+" "+ch.Value)
	}

	logo := emblemLines(snap, acc.R, acc.G, acc.B, colorize)
	blank := strings.Repeat(" ", emblemInnerW+2)
	gap := strings.Repeat(" ", emblemGap)
	var b strings.Builder
	for i := 0; i < max(len(logo), len(info)); i++ {
		left := blank
		if i < len(logo) {
			left = logo[i]
		}
		if i < len(info) {
			b.WriteString(left + gap + info[i])
		} else {
			b.WriteString(strings.TrimRight(left, " "))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// emblemLines draws the terminal version of the card's emblem tile: the
// distro wordmark, version and architecture inside a rounded box. It is an
// original typographic mark, not distro logo art (decision D4: no
// trademarked logos). With colour, the tile is filled with the accent
// colour and the text is white, as on the PNG card. Every line is exactly
// emblemInnerW+2 cells wide.
func emblemLines(snap *snapshot.Snapshot, r, g, bl uint8, colorize bool) []string {
	word, sub := buildEmblemText(snap)
	arch := strings.ToUpper(snap.Platform)
	rows := []struct {
		text string
		bold bool
	}{
		{"", false},
		{word, true},
		{sub, false},
		{"", false},
		{strings.Repeat("─", emblemInnerW-4), false},
		{arch, false},
		{"", false},
	}
	out := make([]string, 0, len(rows)+2)
	if !colorize {
		out = append(out, "╭"+strings.Repeat("─", emblemInnerW)+"╮")
		for _, row := range rows {
			out = append(out, "│"+centerCells(row.text, emblemInnerW)+"│")
		}
		return append(out, "╰"+strings.Repeat("─", emblemInnerW)+"╯")
	}
	bg := fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r, g, bl)
	fg := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", r, g, bl)
	const reset = "\x1b[0m"
	// Half blocks round off the top and bottom edges of the filled tile.
	out = append(out, " "+fg+strings.Repeat("▄", emblemInnerW)+reset+" ")
	for _, row := range rows {
		style := bg + "\x1b[38;2;255;255;255m"
		if row.bold {
			style += "\x1b[1m"
		}
		out = append(out, style+" "+centerCells(row.text, emblemInnerW)+" "+reset)
	}
	return append(out, " "+fg+strings.Repeat("▀", emblemInnerW)+reset+" ")
}

// centerCells centres s in a field of w cells, truncating with an ellipsis
// when it does not fit. Width is counted in runes; emblem text is short
// and drawn from OS identifiers, so wide glyphs are not expected.
func centerCells(s string, w int) string {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n > w {
		s = string([]rune(s)[:w-1]) + "…"
	}
	pad := w - utf8.RuneCountInString(s)
	left := pad / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", pad-left)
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
