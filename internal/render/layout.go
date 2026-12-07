package render

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/hexawulf/stocky-cli/internal/render/logos"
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

// Overlaps reports whether two rectangles overlap strictly in area.
func (r Rect) Overlaps(o Rect) bool {
	const eps = 0.01
	return r.X+eps < o.Right() && o.X+eps < r.Right() && r.Y+eps < o.Bottom() && o.Y+eps < r.Bottom()
}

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
	Width            int
	Height           int
	Scale            int
	Zoom             float64
	Margin           float64
	Theme            Theme
	Accent           color.RGBA
	AccentText       color.RGBA
	OnAccent         color.RGBA
	Seed             string
	Logo             image.Image
	BuiltInLogo      image.Image
	BuiltInLogoBadge string
	BuiltInLogoID    string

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

	// Emblem copy & optional built-in official OS logomark (never via idLike).
	if opts.Logo == nil {
		if img, meta, ok := resolveBuiltInLogo(snap); ok {
			lay.BuiltInLogo = img
			lay.BuiltInLogoBadge = meta.Badge
			lay.BuiltInLogoID = meta.ID
			lay.EmblemSub = buildLogoPillText(snap, meta)
		}
	}
	if lay.BuiltInLogo == nil {
		lay.EmblemWord, lay.EmblemSub = buildEmblemText(snap)
	}
	lay.EmblemArch = strings.ToUpper(snap.Platform)

	// Header copy.
	eyebrow := "SYSTEM SPECIFICATION"
	if snap.Hostname != "" {
		eyebrow = "HOST · " + snap.Hostname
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
	lay.EmblemWordSz = 30 * lay.Zoom
	lay.EmblemSubSz = 13.5 * lay.Zoom
	lay.EmblemArchSz = 11 * lay.Zoom
	// Fit emblem wordmark inside tile width.
	maxEmblemW := leftW - z(36)
	for lay.EmblemWordSz > 16*lay.Zoom && measureWidth(FontSansBold, lay.EmblemWordSz, lay.EmblemWord) > maxEmblemW {
		lay.EmblemWordSz -= 1.5 * lay.Zoom
	}
	lay.EmblemWord = ellipsize(FontSansBold, lay.EmblemWordSz, lay.EmblemWord, maxEmblemW)
	subMaxW := maxEmblemW
	if lay.BuiltInLogo != nil {
		subMaxW = leftW - z(56)
	}
	lay.EmblemSub = ellipsize(FontMonoRegular, lay.EmblemSubSz, lay.EmblemSub, subMaxW)

	cy := lay.EmblemBox.Bottom() + z(12)
	for i := 0; i < maxChips; i++ {
		ch := chips[i]
		ch.Rect = Rect{X: lay.Margin, Y: cy, W: leftW, H: chipH}
		ch.FontSize = 12 * lay.Zoom
		ch.MaxTextW = leftW - z(44)
		ch.Text = ellipsize(FontMonoMedium, ch.FontSize, ch.Label+": "+ch.Value, ch.MaxTextW)
		ch.MeasW = measureWidth(FontMonoMedium, ch.FontSize, ch.Text)
		lay.Chips = append(lay.Chips, ch)
		cy += chipH + chipGap
	}

	// Right column: Header -> Spec Grid -> Meters.
	headerH := z(82)
	lay.HeaderBox = Rect{X: rightX, Y: top, W: rightW, H: headerH}
	lay.EyebrowSz = 10.5 * lay.Zoom
	lay.TitleSz = 27 * lay.Zoom
	lay.SubtitleSz = 13.5 * lay.Zoom
	lay.TitleMaxW = rightW
	lay.SubtitleMaxW = rightW
	lay.EyebrowText = ellipsize(FontSansBold, lay.EyebrowSz, eyebrow, rightW)
	lay.TitleText = ellipsize(FontSansBold, lay.TitleSz, title, lay.TitleMaxW)
	lay.TitleMeasW = measureWidth(FontSansBold, lay.TitleSz, lay.TitleText)
	lay.SubtitleText = ellipsize(FontMonoRegular, lay.SubtitleSz, sub, lay.SubtitleMaxW)
	lay.SubtitleMeasW = measureWidth(FontMonoRegular, lay.SubtitleSz, lay.SubtitleText)

	meterH := 0.0
	meterGap := z(12)
	if len(meters) > 0 {
		meterH = z(78)
	}
	specTop := lay.HeaderBox.Bottom() + z(12)
	specBottom := top + contentH
	if meterH > 0 {
		specBottom = top + contentH - meterH - z(14)
	}
	lay.SpecPanelBox = Rect{X: rightX, Y: specTop, W: rightW, H: math.Max(z(80), specBottom-specTop)}

	// Lay out specs in 2 columns inside SpecPanelBox.
	placeSpecsInPanel(lay, specs, 2, z)

	// Lay out meters side-by-side below SpecPanelBox.
	if len(meters) > 0 {
		my := lay.SpecPanelBox.Bottom() + z(14)
		mw := (rightW - float64(len(meters)-1)*meterGap) / float64(len(meters))
		for i := range meters {
			m := meters[i]
			m.Rect = Rect{X: rightX + float64(i)*(mw+meterGap), Y: my, W: mw, H: meterH}
			m.LabelSize = 11 * lay.Zoom
			m.SubSize = 11 * lay.Zoom
			m.SubText = ellipsize(FontMonoRegular, m.SubSize, m.SubText, mw-z(24))
			m.RightText = ellipsize(FontMonoMedium, m.LabelSize, m.RightText, mw*0.52)
			lay.Meters = append(lay.Meters, m)
		}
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
	topBandH := z(210)
	embW := z(260)
	lay.EmblemBox = Rect{X: lay.Margin, Y: top, W: embW, H: topBandH}
	lay.EmblemWordSz = 28 * lay.Zoom
	lay.EmblemSubSz = 13 * lay.Zoom
	lay.EmblemArchSz = 11 * lay.Zoom
	maxEW := embW - z(32)
	for lay.EmblemWordSz > 16*lay.Zoom && measureWidth(FontSansBold, lay.EmblemWordSz, lay.EmblemWord) > maxEW {
		lay.EmblemWordSz -= 1.5 * lay.Zoom
	}
	lay.EmblemWord = ellipsize(FontSansBold, lay.EmblemWordSz, lay.EmblemWord, maxEW)
	subMaxEW := maxEW
	if lay.BuiltInLogo != nil {
		subMaxEW = embW - z(52)
	}
	lay.EmblemSub = ellipsize(FontMonoRegular, lay.EmblemSubSz, lay.EmblemSub, subMaxEW)

	rx := lay.EmblemBox.Right() + gap
	rw := contentW - embW - gap
	lay.HeaderBox = Rect{X: rx, Y: top, W: rw, H: z(104)}
	lay.EyebrowSz = 11 * lay.Zoom
	lay.TitleSz = 28 * lay.Zoom
	lay.SubtitleSz = 14 * lay.Zoom
	lay.TitleMaxW = rw
	lay.SubtitleMaxW = rw
	lay.EyebrowText = ellipsize(FontSansBold, lay.EyebrowSz, eyebrow, rw)
	lay.TitleText = ellipsize(FontSansBold, lay.TitleSz, title, rw)
	lay.TitleMeasW = measureWidth(FontSansBold, lay.TitleSz, lay.TitleText)
	lay.SubtitleText = ellipsize(FontMonoRegular, lay.SubtitleSz, sub, rw)
	lay.SubtitleMeasW = measureWidth(FontMonoRegular, lay.SubtitleSz, lay.SubtitleText)

	// Chips in a 2x2 grid under header inside the top band.
	chipCols := 2
	chipGap := z(10)
	chipW := (rw - chipGap) / 2
	chipH := z(40)
	maxChips := min(len(chips), 4)
	for i := 0; i < maxChips; i++ {
		col := i % chipCols
		row := i / chipCols
		ch := chips[i]
		ch.Rect = Rect{
			X: rx + float64(col)*(chipW+chipGap),
			Y: lay.HeaderBox.Bottom() + z(12) + float64(row)*(chipH+chipGap),
			W: chipW,
			H: chipH,
		}
		ch.FontSize = 12 * lay.Zoom
		ch.MaxTextW = chipW - z(40)
		ch.Text = ellipsize(FontMonoMedium, ch.FontSize, ch.Label+": "+ch.Value, ch.MaxTextW)
		ch.MeasW = measureWidth(FontMonoMedium, ch.FontSize, ch.Text)
		lay.Chips = append(lay.Chips, ch)
	}

	// Bottom meters band.
	meterH := 0.0
	if len(meters) > 0 {
		meterH = z(92)
	}
	specTop := top + topBandH + gap
	specBottom := top + contentH
	if meterH > 0 {
		specBottom = top + contentH - meterH - gap
	}
	lay.SpecPanelBox = Rect{X: lay.Margin, Y: specTop, W: contentW, H: math.Max(z(160), specBottom-specTop)}
	placeSpecsInPanel(lay, specs, 2, z)

	if len(meters) > 0 {
		my := lay.SpecPanelBox.Bottom() + gap
		mGap := z(14)
		mw := (contentW - float64(len(meters)-1)*mGap) / float64(len(meters))
		for i := range meters {
			m := meters[i]
			m.Rect = Rect{X: lay.Margin + float64(i)*(mw+mGap), Y: my, W: mw, H: meterH}
			m.LabelSize = 12 * lay.Zoom
			m.SubSize = 11.5 * lay.Zoom
			m.SubText = ellipsize(FontMonoRegular, m.SubSize, m.SubText, mw-z(24))
			m.RightText = ellipsize(FontMonoMedium, m.LabelSize, m.RightText, mw*0.52)
			lay.Meters = append(lay.Meters, m)
		}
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
	add := func(s string) {
		if s != "" {
			l.DrawnStrings = append(l.DrawnStrings, s)
		}
	}
	add(l.EmblemWord)
	add(l.EmblemSub)
	add(l.EmblemArch)
	add(l.EyebrowText)
	add(l.TitleText)
	add(l.SubtitleText)
	for _, s := range l.Specs {
		add(s.Label)
		add(s.Value)
	}
	for _, m := range l.Meters {
		add(m.Label)
		add(m.RightText)
		add(m.SubText)
	}
	for _, c := range l.Chips {
		add(c.Text)
	}
	add(l.FooterLeft)
	add(l.FooterCenter)
	add(l.FooterRight)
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
	if snap.CPUSummary != nil && snap.CPUSummary.Model != "" {
		v := snap.CPUSummary.Model
		var extra []string
		if snap.CPUSummary.LogicalCores > 0 {
			if snap.CPUSummary.PhysicalCores > 0 && snap.CPUSummary.PhysicalCores != snap.CPUSummary.LogicalCores {
				extra = append(extra, fmt.Sprintf("%dC/%dT", snap.CPUSummary.PhysicalCores, snap.CPUSummary.LogicalCores))
			} else {
				extra = append(extra, fmt.Sprintf("%dC", snap.CPUSummary.LogicalCores))
			}
		}
		if snap.CPUSummary.MaxMHz > 0 {
			ghz := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", float64(snap.CPUSummary.MaxMHz)/1000.0), "0"), ".")
			extra = append(extra, ghz+" GHz")
		}
		if len(extra) > 0 {
			v += " · " + strings.Join(extra, " @ ")
		}
		add("cpu", "cpu", "PROCESSOR", v)
	}
	if len(snap.GPUs) > 0 {
		v := snap.GPUs[0].Name
		if snap.GPUs[0].VRAMBytes > 0 {
			v += " (" + formatBytesShort(snap.GPUs[0].VRAMBytes) + ")"
		}
		if len(snap.GPUs) > 1 {
			v += fmt.Sprintf(" +%d", len(snap.GPUs)-1)
		}
		add("gpu", "gpu", "GRAPHICS", v)
	}
	if snap.OS != nil && snap.OS.Pretty != "" {
		add("os", "os", "OPERATING SYSTEM", snap.OS.Pretty)
	}
	if snap.OS != nil && snap.OS.Kernel != "" {
		add("kernel", "kernel", "KERNEL", snap.OS.Kernel)
	}
	if len(snap.Displays) > 0 {
		d := snap.Displays[0]
		v := d.Resolution
		if d.RefreshHz > 0 {
			v += fmt.Sprintf(" @ %d Hz", d.RefreshHz)
		}
		if len(snap.Displays) > 1 {
			v += fmt.Sprintf(" (+%d)", len(snap.Displays)-1)
		}
		add("display", "display", "DISPLAY", v)
	}
	if snap.Desktop != nil && snap.Desktop.Name != "" {
		v := snap.Desktop.Name
		if snap.Desktop.Session != "" {
			v += " (" + snap.Desktop.Session + ")"
		}
		add("desktop", "desktop", "DESKTOP", v)
	}
	if snap.Shell != "" {
		add("shell", "shell", "SHELL", snap.Shell)
	}
	if snap.Terminal != "" {
		add("terminal", "terminal", "TERMINAL", snap.Terminal)
	}
	if len(snap.Packages) > 0 {
		parts := make([]string, 0, min(len(snap.Packages), 3))
		for i, p := range snap.Packages {
			if i >= 3 {
				parts = append(parts, fmt.Sprintf("+%d more", len(snap.Packages)-3))
				break
			}
			parts = append(parts, fmt.Sprintf("%d %s", p.Count, p.Manager))
		}
		add("packages", "packages", "PACKAGES", strings.Join(parts, ", "))
	}
	if snap.Init != "" {
		add("init", "init", "INIT SYSTEM", snap.Init)
	}
	if snap.Board != "" && !strings.Contains(snap.Model, snap.Board) {
		add("board", "board", "BOARD / SOC", snap.Board)
	}
	if len(snap.Load) == 3 {
		add("load", "load", "LOAD AVERAGE", fmt.Sprintf("%.2f · %.2f · %.2f", snap.Load[0], snap.Load[1], snap.Load[2]))
	}
	if len(out) < 4 && snap.Platform != "" {
		add("arch", "cpu", "ARCHITECTURE", snap.Platform)
	}
	return out
}

func extractMeters(snap *snapshot.Snapshot, opts Options, th Theme, accent color.RGBA) []MeterItem {
	var out []MeterItem
	pickColor := func(pct float64) color.RGBA {
		switch {
		case pct >= 90:
			return th.Danger
		case pct >= 80:
			return th.Warn
		default:
			return accent
		}
	}
	if snap.MemorySummary != nil && snap.MemorySummary.TotalBytes > 0 && fieldAllowed("memory", opts) {
		m := snap.MemorySummary
		if m.UsedBytes > 0 {
			pct := math.Min(100, float64(m.UsedBytes)/float64(m.TotalBytes)*100)
			out = append(out, MeterItem{
				Name:      "memory",
				Label:     "MEMORY",
				Percent:   pct,
				RightText: fmt.Sprintf("%.0f%%", pct),
				SubText:   formatBytes(m.UsedBytes) + " / " + formatBytes(m.TotalBytes),
				FillColor: pickColor(pct),
			})
		} else {
			out = append(out, MeterItem{
				Name:      "memory",
				Label:     "MEMORY",
				Percent:   -1,
				RightText: formatBytes(m.TotalBytes),
				SubText:   "Total installed RAM",
				FillColor: accent,
			})
		}
	}
	if snap.MemorySummary != nil && snap.MemorySummary.SwapTotalBytes > 0 && fieldAllowed("swap", opts) {
		m := snap.MemorySummary
		if m.SwapUsedBytes > 0 || m.UsedBytes > 0 {
			pct := math.Min(100, float64(m.SwapUsedBytes)/float64(m.SwapTotalBytes)*100)
			out = append(out, MeterItem{
				Name:      "swap",
				Label:     "SWAP",
				Percent:   pct,
				RightText: fmt.Sprintf("%.0f%%", pct),
				SubText:   formatBytes(m.SwapUsedBytes) + " / " + formatBytes(m.SwapTotalBytes),
				FillColor: pickColor(pct),
			})
		} else {
			out = append(out, MeterItem{
				Name:      "swap",
				Label:     "SWAP",
				Percent:   -1,
				RightText: formatBytes(m.SwapTotalBytes),
				SubText:   "Configured swap / zram",
				FillColor: accent,
			})
		}
	}
	if snap.Disk != nil && snap.Disk.TotalBytes > 0 && fieldAllowed("disk", opts) {
		d := snap.Disk
		lbl := "DISK"
		if d.Mount != "" {
			lbl = "DISK (" + d.Mount + ")"
		}
		if d.UsedBytes > 0 {
			pct := math.Min(100, float64(d.UsedBytes)/float64(d.TotalBytes)*100)
			sub := formatBytes(d.UsedBytes) + " / " + formatBytes(d.TotalBytes)
			if d.FSType != "" {
				sub += " · " + d.FSType
			}
			out = append(out, MeterItem{
				Name:      "disk",
				Label:     lbl,
				Percent:   pct,
				RightText: fmt.Sprintf("%.0f%%", pct),
				SubText:   sub,
				FillColor: pickColor(pct),
			})
		} else {
			sub := "Total storage"
			if d.DriveCount > 0 {
				sub = fmt.Sprintf("%d drives detected", d.DriveCount)
			}
			out = append(out, MeterItem{
				Name:      "disk",
				Label:     lbl,
				Percent:   -1,
				RightText: formatBytes(d.TotalBytes),
				SubText:   sub,
				FillColor: accent,
			})
		}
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

func resolveBuiltInLogo(snap *snapshot.Snapshot) (image.Image, logos.Meta, bool) {
	if snap == nil || snap.OS == nil {
		return nil, logos.Meta{}, false
	}
	id := strings.ToLower(strings.TrimSpace(snap.OS.ID))
	if id != "" {
		if img, meta, ok := logos.For(id); ok {
			return img, meta, true
		}
		// Known excluded OS IDs keep the typographic text tile and never fall
		// back through idLike or Tux.
		if _, known := distroAccents[id]; known {
			return nil, logos.Meta{}, false
		}
	}
	if isUnknownLinux(snap.OS) {
		return logos.For("linux")
	}
	return nil, logos.Meta{}, false
}

// BuiltInLogoMeta reports which built-in OS mark, if any, a card for snap shows
// (share pages credit its owner). User --logo files are never involved here.
func BuiltInLogoMeta(snap *snapshot.Snapshot) (logos.Meta, bool) {
	_, meta, ok := resolveBuiltInLogo(snap)
	return meta, ok
}

func isUnknownLinux(osInfo *snapshot.OSInfo) bool {
	if osInfo == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(osInfo.ID)) {
	case "macos", "darwin", "windows", "dsm", "freebsd", "openbsd", "netbsd", "dragonfly", "solaris", "illumos":
		return false
	}
	if strings.TrimSpace(osInfo.IDLike) != "" {
		return true
	}
	text := strings.ToLower(osInfo.Name + " " + osInfo.Pretty + " " + osInfo.Kernel)
	return strings.Contains(text, "linux")
}

func buildLogoPillText(snap *snapshot.Snapshot, meta logos.Meta) string {
	brand := meta.Brand
	if snap.OS != nil && !strings.EqualFold(strings.TrimSpace(snap.OS.ID), meta.ID) {
		if n := strings.TrimSpace(snap.OS.Name); n != "" {
			brand = n
		}
	}
	ver := ""
	if snap.OS != nil {
		ver = strings.TrimSpace(snap.OS.Version)
		if ver == "" {
			ver = strings.TrimSpace(snap.OS.Codename)
		}
	}
	if ver == "" {
		ver = "rolling"
	}
	return strings.TrimSpace(brand + " " + ver)
}

func buildEmblemText(snap *snapshot.Snapshot) (word, sub string) {
	if snap.OS == nil {
		return "LINUX", snap.Platform
	}
	id := strings.ToLower(snap.OS.ID)
	switch id {
	case "ubuntu":
		word = "UBUNTU"
	case "debian":
		word = "DEBIAN"
	case "raspbian":
		word = "RPI OS"
	case "arch":
		word = "ARCH"
	case "fedora":
		word = "FEDORA"
	case "dsm":
		word = "DSM"
	case "macos":
		word = "macOS"
	case "windows":
		word = "WINDOWS"
	case "alpine":
		word = "ALPINE"
	case "nixos":
		word = "NixOS"
	case "opensuse":
		word = "openSUSE"
	case "linuxmint":
		word = "MINT"
	case "manjaro":
		word = "MANJARO"
	case "gentoo":
		word = "GENTOO"
	case "kali":
		word = "KALI"
	case "omarchy":
		word = "OMARCHY"
	default:
		if snap.OS.Name != "" {
			word = strings.ToUpper(strings.Fields(snap.OS.Name)[0])
		} else {
			word = "LINUX"
		}
	}
	sub = snap.OS.Version
	if sub == "" && snap.OS.Codename != "" {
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
