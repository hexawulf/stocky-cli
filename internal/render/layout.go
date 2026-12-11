package render

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

const (
	// MaxOutputPixels caps width*scale * height*scale to prevent OOM/integer overflow.
	MaxOutputPixels = 64_000_000
	// MaxFooterRunes limits --footer length.
	MaxFooterRunes = 60
)

// Options configures card layout and rendering.
type Options struct {
	Width   int
	Height  int
	Scale   int
	Theme   string
	Accent  string
	Title   string
	Footer  string
	Version string
	Logo    image.Image
	Hide    map[string]bool
	Only    map[string]bool
}

// Rect is a logical-coordinate rectangle.
type Rect struct {
	X, Y, W, H float64
}

// Right returns X + W.
func (r Rect) Right() float64 { return r.X + r.W }

// Bottom returns Y + H.
func (r Rect) Bottom() float64 { return r.Y + r.H }

// SpecItem is one key/value cell in the spec grid.
type SpecItem struct {
	Key        string
	Icon       string
	Label      string
	Value      string
	Rect       Rect
	LabelSize  float64
	ValueSize  float64
	MaxValW    float64
	MeasuredVW float64
}

// MeterItem is one rounded capacity/usage meter card.
type MeterItem struct {
	Name      string
	Label     string
	Percent   float64 // -1 means capacity-only (unknown usage)
	RightText string
	SubText   string
	Rect      Rect
	LabelSize float64
	SubSize   float64
	FillColor color.RGBA
}

// ChipItem is a compact status badge under the emblem or in the header.
type ChipItem struct {
	Icon     string
	Label    string
	Value    string
	Text     string
	Rect     Rect
	FontSize float64
	MaxTextW float64
	MeasW    float64
}

// Layout holds all pure-geometry computed boxes for a card.
type Layout struct {
	Width      int
	Height     int
	Scale      int
	Zoom       float64
	Margin     float64
	Theme      Theme
	Accent     color.RGBA
	AccentText color.RGBA
	OnAccent   color.RGBA
	Seed       string
	Logo       image.Image

	// Named regions (all mutually non-overlapping and inside [Margin, W-Margin]).
	EmblemBox    Rect
	EmblemWord   string
	EmblemSub    string
	EmblemArch   string
	EmblemWordSz float64
	EmblemSubSz  float64
	EmblemArchSz float64

	HeaderBox     Rect
	EyebrowText   string
	EyebrowSz     float64
	TitleText     string
	TitleSz       float64
	TitleMaxW     float64
	TitleMeasW    float64
	SubtitleText  string
	SubtitleSz    float64
	SubtitleMaxW  float64
	SubtitleMeasW float64

	SpecPanelBox Rect
	Specs        []SpecItem
	Meters       []MeterItem
	Chips        []ChipItem

	FooterBox    Rect
	FooterLeft   string
	FooterCenter string
	FooterRight  string
	FooterSz     float64

	DrawnStrings []string

	// Test-only hooks for panel art swap and no-change zone verification.
	panelArtOverride *image.Gray
	noPanelDecor     bool
}

// ParseSize parses a preset name (og, hd, square, 4k, wide) or "WxH".
func ParseSize(s string) (int, int, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "og":
		return 1200, 630, nil
	case "hd":
		return 1920, 1080, nil
	case "square":
		return 1080, 1080, nil
	case "4k":
		return 3840, 2160, nil
	case "wide":
		return 1500, 500, nil
	}
	parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "x")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid size %q (use og|hd|square|4k|wide or WxH)", s)
	}
	var w, h int
	if _, err := fmt.Sscanf(parts[0]+" "+parts[1], "%d %d", &w, &h); err != nil {
		return 0, 0, fmt.Errorf("invalid size %q", s)
	}
	if w < 600 || w > 7680 || h < 300 || h > 4320 {
		return 0, 0, fmt.Errorf("size %dx%d out of bounds (600..7680 x 300..4320)", w, h)
	}
	return w, h, nil
}

// ComputeLayout computes every named box and ellipsized string without touching pixels.
func ComputeLayout(snap *snapshot.Snapshot, opts Options) (*Layout, error) {
	if snap == nil {
		return nil, fmt.Errorf("nil snapshot")
	}
	if opts.Width <= 0 || opts.Height <= 0 {
		opts.Width, opts.Height = 1200, 630
	}
	if opts.Scale <= 0 {
		opts.Scale = 2
	}
	if opts.Scale < 1 || opts.Scale > 4 {
		return nil, fmt.Errorf("scale %d out of range (1..4)", opts.Scale)
	}
	outW := int64(opts.Width) * int64(opts.Scale)
	outH := int64(opts.Height) * int64(opts.Scale)
	if outW <= 0 || outH <= 0 || outW*outH > MaxOutputPixels {
		return nil, fmt.Errorf("output dimensions %dx%d exceed %d pixel safety cap", outW, outH, MaxOutputPixels)
	}
	th, ok := GetTheme(opts.Theme)
	if !ok {
		return nil, fmt.Errorf("unknown theme %q (valid: %s)", opts.Theme, strings.Join(ThemeNames(), ", "))
	}
	osID, osIDLike := "", ""
	if snap.OS != nil {
		osID, osIDLike = snap.OS.ID, snap.OS.IDLike
	}
	accent, err := ResolveAccent(opts.Accent, osID, osIDLike, th)
	if err != nil {
		return nil, err
	}
	footerCenter := strings.TrimSpace(opts.Footer)
	if runes := []rune(footerCenter); len(runes) > MaxFooterRunes {
		footerCenter = string(runes[:MaxFooterRunes])
	}

	aspect := float64(opts.Width) / float64(opts.Height)
	var zoom float64
	if aspect < 1.35 {
		zoom = math.Min(float64(opts.Width)/1080.0, float64(opts.Height)/1080.0)
	} else {
		zoom = math.Min(float64(opts.Width)/1200.0, float64(opts.Height)/630.0)
	}
	if zoom < 0.72 {
		zoom = 0.72
	}

	z := func(v float64) float64 { return math.Round(v * zoom) }
	margin := z(28)
	gap := z(22)

	lay := &Layout{
		Width:      opts.Width,
		Height:     opts.Height,
		Scale:      opts.Scale,
		Zoom:       zoom,
		Margin:     margin,
		Theme:      th,
		Accent:     accent,
		AccentText: EnsureAccentText(accent, th.Surface),
		OnAccent:   PickOnAccent(accent),
		Seed:       buildSeed(snap),
		Logo:       opts.Logo,
	}

	// Build content fields (filtered by --hide / --only).
	specs := extractSpecs(snap, opts)
	meters := extractMeters(snap, opts, th, accent)
	chips := extractChips(snap, opts)

	// Footer band at bottom.
	footerH := z(30)
	lay.FooterBox = Rect{
		X: margin,
		Y: float64(opts.Height) - margin - footerH,
		W: float64(opts.Width) - 2*margin,
		H: footerH,
	}
	ver := opts.Version
	if ver == "" {
		ver = "0.1.0"
	}
	lay.FooterLeft = "stocky-cli " + ver
	lay.FooterCenter = footerCenter
	lay.FooterRight = snap.CollectedAt
	lay.FooterSz = 11.5 * zoom

	// Emblem copy.
	lay.EmblemWord, lay.EmblemSub = buildEmblemText(snap)
	lay.EmblemArch = strings.ToUpper(snap.Platform)

	// Header copy.
	eyebrow := "SYSTEM SPECIFICATION"
	if snap.Hostname != "" {
		eyebrow = "HOST · " + snap.Hostname
	}
	title := resolveCardTitle(snap, opts.Title)
	sub := buildSubtitle(snap)

	contentTop := margin
	contentBottom := lay.FooterBox.Y - z(14)
	contentH := contentBottom - contentTop
	contentW := float64(opts.Width) - 2*margin

	if aspect < 1.35 {
		// SQUARE layout (e.g., 1080x1080)
		layoutSquare(lay, contentTop, contentW, contentH, gap, z, eyebrow, title, sub, specs, meters, chips)
	} else {
		// LANDSCAPE / WIDE layout (og, hd, 4k, wide)
		layoutLandscape(lay, contentTop, contentW, contentH, gap, z, eyebrow, title, sub, specs, meters, chips)
	}

	// Collect all drawn strings for verification & --verbose audit.
	lay.collectDrawnStrings()
	return lay, nil
}

func layoutLandscape(
	lay *Layout,
	top, contentW, contentH, gap float64,
	z func(float64) float64,
	eyebrow, title, sub string,
	specs []SpecItem, meters []MeterItem, chips []ChipItem,
) {
	aspect := float64(lay.Width) / float64(lay.Height)
	leftFrac := 0.285
	if aspect > 2.2 {
		leftFrac = 0.23
	}
	leftW := math.Round(contentW * leftFrac)
	rightX := lay.Margin + leftW + gap
	rightW := contentW - leftW - gap

	// Left column: Emblem tile on top, Status chips neatly stacked underneath.
	chipH := z(36)
	chipGap := z(8)
	maxChips := len(chips)
	if maxChips > 4 {
		maxChips = 4
	}
	chipsTotalH := 0.0
	if maxChips > 0 {
		chipsTotalH = float64(maxChips)*chipH + float64(maxChips-1)*chipGap + z(12)
	}
	emblemH := contentH - chipsTotalH
	if emblemH < z(180) && maxChips > 0 {
		// Tighten chips if vertical height is compact (e.g. wide 1500x500).
		maxChips = min(maxChips, 2)
		chipsTotalH = float64(maxChips)*chipH + float64(maxChips-1)*chipGap + z(10)
		emblemH = contentH - chipsTotalH
	}
	lay.EmblemBox = Rect{X: lay.Margin, Y: top, W: leftW, H: emblemH}
	fitEmblemText(lay, 30, 13.5, leftW-z(36))

	cy := lay.EmblemBox.Bottom() + z(12)
	for i := 0; i < maxChips; i++ {
		lay.Chips = append(lay.Chips, makeChip(chips[i], Rect{X: lay.Margin, Y: cy, W: leftW, H: chipH}, 12*lay.Zoom, leftW-z(44)))
		cy += chipH + chipGap
	}

	// Right column: Header -> Spec Grid -> Meters.
	layoutHeader(lay, Rect{X: rightX, Y: top, W: rightW, H: z(82)}, 10.5, 27, 13.5, eyebrow, title, sub)

	meterH, meterGap := 0.0, z(12)
	if len(meters) > 0 {
		meterH = z(78)
	}
	specTop := lay.HeaderBox.Bottom() + z(12)
	specBottom := top + contentH
	if meterH > 0 {
		specBottom -= meterH + z(14)
	}
	lay.SpecPanelBox = Rect{X: rightX, Y: specTop, W: rightW, H: math.Max(z(80), specBottom-specTop)}
	placeSpecsInPanel(lay, specs, 2, z)

	if len(meters) > 0 {
		layoutMetersRow(lay, meters, rightX, lay.SpecPanelBox.Bottom()+z(14), rightW, meterGap, meterH, 11, 11, z)
	}
}

func layoutSquare(
	lay *Layout,
	top, contentW, contentH, gap float64,
	z func(float64) float64,
	eyebrow, title, sub string,
	specs []SpecItem, meters []MeterItem, chips []ChipItem,
) {
	// Top band: Emblem left (260x210), Header + Chips right.
	topBandH, embW := z(210), z(260)
	lay.EmblemBox = Rect{X: lay.Margin, Y: top, W: embW, H: topBandH}
	fitEmblemText(lay, 28, 13, embW-z(32))

	rx, rw := lay.EmblemBox.Right()+gap, contentW-embW-gap
	layoutHeader(lay, Rect{X: rx, Y: top, W: rw, H: z(104)}, 11, 28, 14, eyebrow, title, sub)

	// Chips in a 2x2 grid under header inside the top band.
	chipGap, chipH := z(10), z(40)
	chipW := (rw - chipGap) / 2
	for i := 0; i < min(len(chips), 4); i++ {
		r := Rect{
			X: rx + float64(i%2)*(chipW+chipGap),
			Y: lay.HeaderBox.Bottom() + z(12) + float64(i/2)*(chipH+chipGap),
			W: chipW, H: chipH,
		}
		lay.Chips = append(lay.Chips, makeChip(chips[i], r, 12*lay.Zoom, chipW-z(40)))
	}

	meterH := 0.0
	if len(meters) > 0 {
		meterH = z(92)
	}
	specTop, specBottom := top+topBandH+gap, top+contentH
	if meterH > 0 {
		specBottom -= meterH + gap
	}
	lay.SpecPanelBox = Rect{X: lay.Margin, Y: specTop, W: contentW, H: math.Max(z(160), specBottom-specTop)}
	placeSpecsInPanel(lay, specs, 2, z)

	if len(meters) > 0 {
		layoutMetersRow(lay, meters, lay.Margin, lay.SpecPanelBox.Bottom()+gap, contentW, z(14), meterH, 12, 11.5, z)
	}
}

func fitEmblemText(lay *Layout, wordBase, subBase, maxW float64) {
	lay.EmblemWordSz = wordBase * lay.Zoom
	lay.EmblemSubSz = subBase * lay.Zoom
	lay.EmblemArchSz = 11 * lay.Zoom
	for lay.EmblemWordSz > 16*lay.Zoom && measureWidth(FontSansBold, lay.EmblemWordSz, lay.EmblemWord) > maxW {
		lay.EmblemWordSz -= 1.5 * lay.Zoom
	}
	lay.EmblemWord = ellipsize(FontSansBold, lay.EmblemWordSz, lay.EmblemWord, maxW)
	lay.EmblemSub = ellipsize(FontMonoRegular, lay.EmblemSubSz, lay.EmblemSub, maxW)
}

func layoutHeader(lay *Layout, box Rect, eyebrowBase, titleBase, subBase float64, eyebrow, title, sub string) {
	lay.HeaderBox = box
	lay.EyebrowSz = eyebrowBase * lay.Zoom
	lay.TitleSz = titleBase * lay.Zoom
	lay.SubtitleSz = subBase * lay.Zoom
	lay.TitleMaxW, lay.SubtitleMaxW = box.W, box.W
	lay.EyebrowText = ellipsize(FontSansBold, lay.EyebrowSz, eyebrow, box.W)
	lay.TitleText = ellipsize(FontSansBold, lay.TitleSz, title, box.W)
	lay.TitleMeasW = measureWidth(FontSansBold, lay.TitleSz, lay.TitleText)
	lay.SubtitleText = ellipsize(FontMonoRegular, lay.SubtitleSz, sub, box.W)
	lay.SubtitleMeasW = measureWidth(FontMonoRegular, lay.SubtitleSz, lay.SubtitleText)
}

func makeChip(ch ChipItem, rect Rect, fontSz, maxTextW float64) ChipItem {
	ch.Rect, ch.FontSize, ch.MaxTextW = rect, fontSz, maxTextW
	ch.Text = ellipsize(FontMonoMedium, fontSz, ch.Label+": "+ch.Value, maxTextW)
	ch.MeasW = measureWidth(FontMonoMedium, fontSz, ch.Text)
	return ch
}

func layoutMetersRow(lay *Layout, meters []MeterItem, x, y, totalW, gap, h, labelBase, subBase float64, z func(float64) float64) {
	mw := (totalW - float64(len(meters)-1)*gap) / float64(len(meters))
	for i, m := range meters {
		m.Rect = Rect{X: x + float64(i)*(mw+gap), Y: y, W: mw, H: h}
		m.LabelSize = labelBase * lay.Zoom
		m.SubSize = subBase * lay.Zoom
		m.SubText = ellipsize(FontMonoRegular, m.SubSize, m.SubText, mw-z(24))
		m.RightText = ellipsize(FontMonoMedium, m.LabelSize, m.RightText, mw*0.52)
		lay.Meters = append(lay.Meters, m)
	}
}

func placeSpecsInPanel(lay *Layout, specs []SpecItem, cols int, z func(float64) float64) {
	if len(specs) == 0 {
		return
	}
	padX := z(18)
	padY := z(14)
	colGap := z(20)
	rowGap := z(8)
	innerW := lay.SpecPanelBox.W - 2*padX
	innerH := lay.SpecPanelBox.H - 2*padY

	minRowH := z(42)
	maxRows := int(math.Floor((innerH + rowGap) / (minRowH + rowGap)))
	if maxRows < 1 {
		maxRows = 1
	}
	maxItems := min(len(specs), maxRows*cols)
	rows := (maxItems + cols - 1) / cols
	maxRowCap := z(62)
	if float64(lay.Width)/float64(lay.Height) < 1.35 {
		maxRowCap = z(84)
	}
	rowH := math.Min(maxRowCap, (innerH-float64(rows-1)*rowGap)/float64(rows))
	gridH := float64(rows)*rowH + float64(rows-1)*rowGap
	startY := lay.SpecPanelBox.Y + padY
	if spare := innerH - gridH; spare > z(16) && rows <= 4 {
		startY += math.Round(spare * 0.35)
	}
	cellW := (innerW - float64(cols-1)*colGap) / float64(cols)

	for i := 0; i < maxItems; i++ {
		c := i % cols
		r := i / cols
		sp := specs[i]
		sp.Rect = Rect{
			X: lay.SpecPanelBox.X + padX + float64(c)*(cellW+colGap),
			Y: startY + float64(r)*(rowH+rowGap),
			W: cellW,
			H: rowH,
		}
		sp.LabelSize = 10.2 * lay.Zoom
		sp.ValueSize = 13.0 * lay.Zoom
		sp.MaxValW = cellW - z(28)
		sp.Value = ellipsize(FontMonoMedium, sp.ValueSize, sp.Value, sp.MaxValW)
		sp.MeasuredVW = measureWidth(FontMonoMedium, sp.ValueSize, sp.Value)
		lay.Specs = append(lay.Specs, sp)
	}
}

func (l *Layout) collectDrawnStrings() {
	add := func(vals ...string) {
		for _, s := range vals {
			if s != "" {
				l.DrawnStrings = append(l.DrawnStrings, s)
			}
		}
	}
	add(l.EmblemWord, l.EmblemSub, l.EmblemArch, l.EyebrowText, l.TitleText, l.SubtitleText, l.FooterLeft, l.FooterCenter, l.FooterRight)
	for _, s := range l.Specs {
		add(s.Label, s.Value)
	}
	for _, m := range l.Meters {
		add(m.Label, m.RightText, m.SubText)
	}
	for _, c := range l.Chips {
		add(c.Text)
	}
}

func fieldAllowed(key string, opts Options) bool {
	if len(opts.Only) > 0 && !opts.Only[key] {
		return false
	}
	if opts.Hide[key] {
		return false
	}
	return true
}

func extractSpecs(snap *snapshot.Snapshot, opts Options) []SpecItem {
	var out []SpecItem
	add := func(key, icon, label, val string) {
		if val == "" || !fieldAllowed(key, opts) {
			return
		}
		out = append(out, SpecItem{Key: key, Icon: icon, Label: label, Value: val})
	}
	var osPretty, osKernel, loadStr string
	if snap.OS != nil {
		osPretty, osKernel = snap.OS.Pretty, snap.OS.Kernel
	}
	board := snap.Board
	if board != "" && strings.Contains(snap.Model, board) {
		board = ""
	}
	if len(snap.Load) == 3 {
		loadStr = fmt.Sprintf("%.2f · %.2f · %.2f", snap.Load[0], snap.Load[1], snap.Load[2])
	}
	for _, r := range []struct {
		key, icon, label, val string
	}{
		{"cpu", "cpu", "PROCESSOR", formatCPUSpec(snap.CPUSummary)},
		{"gpu", "gpu", "GRAPHICS", formatGPUSpec(snap.GPUs)},
		{"os", "os", "OPERATING SYSTEM", osPretty},
		{"kernel", "kernel", "KERNEL", osKernel},
		{"display", "display", "DISPLAY", formatDisplaySpec(snap.Displays)},
		{"desktop", "desktop", "DESKTOP", formatDesktopSpec(snap.Desktop)},
		{"shell", "shell", "SHELL", snap.Shell},
		{"terminal", "terminal", "TERMINAL", snap.Terminal},
		{"packages", "packages", "PACKAGES", formatPackagesSpec(snap.Packages)},
		{"init", "init", "INIT SYSTEM", snap.Init},
		{"board", "board", "BOARD / SOC", board},
		{"load", "load", "LOAD AVERAGE", loadStr},
	} {
		add(r.key, r.icon, r.label, r.val)
	}
	if len(out) < 4 && snap.Platform != "" {
		add("arch", "cpu", "ARCHITECTURE", snap.Platform)
	}
	return out
}

func formatCPUSpec(c *snapshot.CPUInfo) string {
	if c == nil || c.Model == "" {
		return ""
	}
	var extra []string
	if c.LogicalCores > 0 {
		if c.PhysicalCores > 0 && c.PhysicalCores != c.LogicalCores {
			extra = append(extra, fmt.Sprintf("%dC/%dT", c.PhysicalCores, c.LogicalCores))
		} else {
			extra = append(extra, fmt.Sprintf("%dC", c.LogicalCores))
		}
	}
	if c.MaxMHz > 0 {
		ghz := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", float64(c.MaxMHz)/1000.0), "0"), ".")
		extra = append(extra, ghz+" GHz")
	}
	if len(extra) == 0 {
		return c.Model
	}
	return c.Model + " · " + strings.Join(extra, " @ ")
}

func formatGPUSpec(gpus []snapshot.GPUInfo) string {
	if len(gpus) == 0 {
		return ""
	}
	v := gpus[0].Name
	if gpus[0].VRAMBytes > 0 {
		v += " (" + formatBytesShort(gpus[0].VRAMBytes) + ")"
	}
	if len(gpus) > 1 {
		v += fmt.Sprintf(" +%d", len(gpus)-1)
	}
	return v
}

func formatDisplaySpec(displays []snapshot.DisplayInfo) string {
	if len(displays) == 0 {
		return ""
	}
	v := displays[0].Resolution
	if displays[0].RefreshHz > 0 {
		v += fmt.Sprintf(" @ %d Hz", displays[0].RefreshHz)
	}
	if len(displays) > 1 {
		v += fmt.Sprintf(" (+%d)", len(displays)-1)
	}
	return v
}

func formatDesktopSpec(d *snapshot.DesktopInfo) string {
	if d == nil || d.Name == "" {
		return ""
	}
	if d.Session != "" {
		return d.Name + " (" + d.Session + ")"
	}
	return d.Name
}

func formatPackagesSpec(pkgs []snapshot.PackageCount) string {
	if len(pkgs) == 0 {
		return ""
	}
	parts := make([]string, 0, min(len(pkgs), 4))
	for _, p := range pkgs[:min(len(pkgs), 3)] {
		parts = append(parts, fmt.Sprintf("%d %s", p.Count, p.Manager))
	}
	if len(pkgs) > 3 {
		parts = append(parts, fmt.Sprintf("+%d more", len(pkgs)-3))
	}
	return strings.Join(parts, ", ")
}

func extractMeters(snap *snapshot.Snapshot, opts Options, th Theme, accent color.RGBA) []MeterItem {
	var out []MeterItem
	makeMeter := func(name, label string, used, total uint64, hasUsage bool, usedSub, capSub string) MeterItem {
		if !hasUsage {
			return MeterItem{
				Name:      name,
				Label:     label,
				Percent:   -1,
				RightText: formatBytes(total),
				SubText:   capSub,
				FillColor: accent,
			}
		}
		pct := math.Min(100, float64(used)/float64(total)*100)
		fill := accent
		if pct >= 90 {
			fill = th.Danger
		} else if pct >= 80 {
			fill = th.Warn
		}
		return MeterItem{
			Name:      name,
			Label:     label,
			Percent:   pct,
			RightText: fmt.Sprintf("%.0f%%", pct),
			SubText:   usedSub,
			FillColor: fill,
		}
	}
	if m := snap.MemorySummary; m != nil && m.TotalBytes > 0 && fieldAllowed("memory", opts) {
		out = append(out, makeMeter("memory", "MEMORY", m.UsedBytes, m.TotalBytes, m.UsedBytes > 0,
			formatBytes(m.UsedBytes)+" / "+formatBytes(m.TotalBytes), "Total installed RAM"))
	}
	if m := snap.MemorySummary; m != nil && m.SwapTotalBytes > 0 && fieldAllowed("swap", opts) {
		out = append(out, makeMeter("swap", "SWAP", m.SwapUsedBytes, m.SwapTotalBytes, m.SwapUsedBytes > 0 || m.UsedBytes > 0,
			formatBytes(m.SwapUsedBytes)+" / "+formatBytes(m.SwapTotalBytes), "Configured swap / zram"))
	}
	if d := snap.Disk; d != nil && d.TotalBytes > 0 && fieldAllowed("disk", opts) {
		lbl := "DISK"
		usedSub := formatBytes(d.UsedBytes) + " / " + formatBytes(d.TotalBytes)
		capSub := "Total storage"
		if d.Mount != "" {
			lbl = "DISK (" + d.Mount + ")"
		}
		if d.FSType != "" {
			usedSub += " · " + d.FSType
		}
		if d.DriveCount > 0 {
			capSub = fmt.Sprintf("%d drives detected", d.DriveCount)
		}
		out = append(out, makeMeter("disk", lbl, d.UsedBytes, d.TotalBytes, d.UsedBytes > 0, usedSub, capSub))
	}
	return out
}

func extractChips(snap *snapshot.Snapshot, opts Options) []ChipItem {
	var out []ChipItem
	if snap.TemperatureC != nil && fieldAllowed("temperature", opts) {
		out = append(out, ChipItem{Icon: "temp", Label: "TEMP", Value: fmt.Sprintf("%.1f°C", *snap.TemperatureC)})
	}
	if snap.Battery != nil && fieldAllowed("battery", opts) {
		val := fmt.Sprintf("%d%%", snap.Battery.Percent)
		if snap.Battery.Status != "" {
			val += " " + snap.Battery.Status
		}
		out = append(out, ChipItem{Icon: "battery", Label: "BATTERY", Value: val})
	}
	if snap.UptimeSeconds > 0 && fieldAllowed("uptime", opts) {
		out = append(out, ChipItem{Icon: "uptime", Label: "UPTIME", Value: formatUptime(snap.UptimeSeconds)})
	}
	if snap.VirtualType != "" && fieldAllowed("virtualization", opts) {
		out = append(out, ChipItem{Icon: "init", Label: "ENV", Value: snap.VirtualType})
	}
	return out
}

var emblemWords = map[string]string{
	"ubuntu": "UBUNTU", "debian": "DEBIAN", "raspbian": "RPI OS", "arch": "ARCH",
	"fedora": "FEDORA", "dsm": "DSM", "macos": "macOS", "windows": "WINDOWS",
	"alpine": "ALPINE", "nixos": "NixOS", "opensuse": "openSUSE", "linuxmint": "MINT",
	"manjaro": "MANJARO", "gentoo": "GENTOO", "kali": "KALI", "omarchy": "OMARCHY",
}

func resolveCardTitle(snap *snapshot.Snapshot, override string) string {
	if t := strings.TrimSpace(override); t != "" {
		return t
	}
	if snap.Model != "" {
		return snap.Model
	}
	if snap.OS != nil && snap.OS.Pretty != "" {
		return snap.OS.Pretty
	}
	return "Linux Machine"
}

func buildEmblemText(snap *snapshot.Snapshot) (word, sub string) {
	if snap.OS == nil {
		return "LINUX", snap.Platform
	}
	if w, ok := emblemWords[strings.ToLower(snap.OS.ID)]; ok {
		word = w
	} else if snap.OS.Name != "" {
		word = strings.ToUpper(strings.Fields(snap.OS.Name)[0])
	} else {
		word = "LINUX"
	}
	sub = snap.OS.Version
	if sub == "" {
		sub = snap.OS.Codename
	}
	if sub == "" {
		sub = "rolling"
	}
	return word, sub
}

func buildSubtitle(snap *snapshot.Snapshot) string {
	var parts []string
	if snap.OS != nil && snap.OS.Pretty != "" {
		parts = append(parts, snap.OS.Pretty)
	}
	if snap.OS != nil && snap.OS.Kernel != "" {
		parts = append(parts, snap.OS.Kernel)
	}
	if snap.Platform != "" {
		parts = append(parts, snap.Platform)
	}
	return strings.Join(parts, "  ·  ")
}

func buildSeed(snap *snapshot.Snapshot) string {
	var b strings.Builder
	b.WriteString(snap.Model)
	b.WriteByte('|')
	if snap.CPUSummary != nil {
		b.WriteString(snap.CPUSummary.Model)
	}
	b.WriteByte('|')
	if snap.OS != nil {
		b.WriteString(snap.OS.ID)
		b.WriteByte('|')
		b.WriteString(snap.OS.Name)
	}
	return b.String()
}

func formatBytes(b uint64) string {
	if b == 0 {
		return "0 B"
	}
	const (
		kib = 1024.0
		mib = kib * 1024
		gib = mib * 1024
		tib = gib * 1024
	)
	fb := float64(b)
	switch {
	case fb >= tib:
		return fmt.Sprintf("%.1f TiB", fb/tib)
	case fb >= gib:
		return fmt.Sprintf("%.1f GiB", fb/gib)
	case fb >= mib:
		return fmt.Sprintf("%.0f MiB", fb/mib)
	default:
		return fmt.Sprintf("%.0f KiB", fb/kib)
	}
}

func formatBytesShort(b uint64) string {
	gib := float64(b) / (1024 * 1024 * 1024)
	if gib >= 1 {
		return fmt.Sprintf("%.0f GiB", math.Round(gib))
	}
	return fmt.Sprintf("%.0f MiB", float64(b)/(1024*1024))
}

func formatUptime(sec int64) string {
	mins := sec / 60
	days := mins / (60 * 24)
	hours := (mins % (60 * 24)) / 60
	remM := mins % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, remM)
	default:
		return fmt.Sprintf("%dm", remM)
	}
}
