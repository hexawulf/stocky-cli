package share

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"

	"github.com/hexawulf/stocky-cli/internal/render"
	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

// PageData contains the escaped values passed to the static card page template.
type PageData struct {
	ID           string
	Title        string
	PageTitle    string
	Description  string
	AltText      string
	CardURL      string
	ImageURL     string
	ImagePath    string
	DownloadName string
	Width        int
	Height       int
	CreatedDate  string
	ReportMailto string
	InstallCmd   string
	LogoBrand    string // set only when the card shows a built-in OS mark
	LogoHomepage string
	LogoTM       string
}

var cardPageTmpl = template.Must(template.New("card").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.PageTitle}}</title>
  <meta name="robots" content="noindex">
  <meta name="description" content="{{.Description}}">
  <meta property="og:type" content="website">
  <meta property="og:title" content="{{.PageTitle}}">
  <meta property="og:description" content="{{.Description}}">
  <meta property="og:image" content="{{.ImageURL}}">
  <meta property="og:image:width" content="{{.Width}}">
  <meta property="og:image:height" content="{{.Height}}">
  <meta property="og:url" content="{{.CardURL}}">
  <meta name="twitter:card" content="summary_large_image">
  <meta name="twitter:title" content="{{.PageTitle}}">
  <meta name="twitter:description" content="{{.Description}}">
  <meta name="twitter:image" content="{{.ImageURL}}">
  <link rel="icon" href="/favicon.ico" sizes="any">
  <link rel="icon" type="image/png" sizes="32x32" href="/favicon-32.png">
  <link rel="stylesheet" href="/assets/site.css">
</head>
<body>
  <header class="site-header">
    <div class="container header-inner">
      <a class="brand" href="/"><span class="brand-dot" aria-hidden="true"></span>stocky-cli</a>
      <nav aria-label="Primary">
        <a href="/">Home</a>
        <a href="/privacy/">Privacy</a>
        <a href="https://github.com/hexawulf/stocky-cli">GitHub</a>
      </nav>
    </div>
  </header>

  <main class="container share-main">
    <h1 class="share-title">{{.Title}}</h1>
    <figure class="card-frame">
      <img class="card-image" src="{{.ImagePath}}" width="{{.Width}}" height="{{.Height}}" alt="{{.AltText}}">
    </figure>

    <section class="share-actions" aria-label="Card actions">
      <div class="copy-row">
        <label class="sr-only" for="card-link">Share link</label>
        <input id="card-link" class="link-input" type="text" readonly value="{{.CardURL}}">
        <button class="btn btn-primary" type="button" data-copy="{{.CardURL}}">Copy link</button>
        <a class="btn btn-secondary" href="{{.ImagePath}}" download="{{.DownloadName}}">Download PNG</a>
      </div>
      <p class="share-meta">
        Created <time datetime="{{.CreatedDate}}">{{.CreatedDate}}</time>
        <span aria-hidden="true">·</span>
        Unlisted link
        <span aria-hidden="true">·</span>
        <a href="{{.ReportMailto}}">Report this card</a>
      </p>
      {{- if .LogoBrand}}
      <p class="share-credit"><a href="{{.LogoHomepage}}">{{.LogoBrand}}</a> logo shown only to identify the operating system; this site is not affiliated with or endorsed by its owner. {{.LogoTM}}</p>
      {{- end}}
    </section>

    <section class="make-own" aria-labelledby="make-own-heading">
      <h2 id="make-own-heading">Make your own</h2>
      <p>Turn any Linux, macOS, or Windows machine into a privacy-safe spec card in one command.</p>
      <div class="code-box">
        <code>{{.InstallCmd}}</code>
        <button class="btn btn-copy" type="button" data-copy="{{.InstallCmd}}">Copy</button>
      </div>
    </section>
  </main>

  <footer class="site-footer">
    <div class="container footer-inner">
      <p>Erling Wulf Weinreich (0xWulf) · <a href="mailto:dev@0xwulf.dev">dev@0xwulf.dev</a></p>
      <nav aria-label="Footer">
        <a href="https://github.com/hexawulf/stocky-cli/blob/main/LICENSE">MIT</a>
        <a href="/privacy/">Privacy</a>
        <a href="https://github.com/hexawulf/stocky-cli">GitHub</a>
        <a href="/status/">Server status</a>
      </nav>
      <p class="footer-trademarks">Operating system logos are trademarks of their owners, shown only to identify the system; stocky-cli and linux-machine.com are not affiliated with or endorsed by them. Details: <a href="https://github.com/hexawulf/stocky-cli/blob/main/docs/LOGOS.md">docs/LOGOS.md</a>.</p>
    </div>
  </footer>

  <script src="/assets/share.js" defer></script>
</body>
</html>
`))

// BuildPageData constructs template data from a validated snapshot, options, and URLs.
func BuildPageData(id string, snap *snapshot.Snapshot, opts Options, publicURL string, pxW, pxH int, createdDate string) PageData {
	base := strings.TrimRight(publicURL, "/")
	title := strings.TrimSpace(opts.Title)
	var osStr, cpuStr, memStr string
	if snap != nil {
		if title == "" {
			title = strings.TrimSpace(snap.Model)
		}
		if snap.OS != nil {
			if osStr = strings.TrimSpace(snap.OS.Pretty); osStr == "" {
				osStr = strings.TrimSpace(snap.OS.Name)
			}
			if title == "" {
				title = osStr
			}
		}
		if snap.CPUSummary != nil {
			cpuStr = strings.TrimSpace(snap.CPUSummary.Model)
		}
		if snap.MemorySummary != nil && snap.MemorySummary.TotalBytes > 0 {
			memStr = formatMemSummary(snap.MemorySummary.TotalBytes)
		}
	}
	if title == "" {
		title = "Linux Machine"
	}
	desc := joinNonEmpty(" · ", osStr, cpuStr, memStr)
	if desc == "" {
		desc = "Machine spec card generated with stocky-cli"
	}
	pd := PageData{
		ID: id, Title: title, PageTitle: title + " — stocky card",
		Description: desc, AltText: "Spec card: " + joinNonEmpty(", ", title, osStr, cpuStr),
		CardURL: base + "/c/" + id, ImageURL: base + "/c/" + id + ".png",
		ImagePath: "/c/" + id + ".png", DownloadName: "stocky-" + id + ".png",
		Width: pxW, Height: pxH, CreatedDate: createdDate,
		ReportMailto: "mailto:dev@0xwulf.dev?subject=Report%20card%20" + id,
		InstallCmd:   "curl -fsSL https://linux-machine.com/install.sh | sh",
	}
	if m, ok := render.BuiltInLogoMeta(snap); ok {
		pd.LogoBrand, pd.LogoHomepage, pd.LogoTM = m.Brand, m.Homepage, m.Trademark
	}
	return pd
}

func joinNonEmpty(sep string, vals ...string) string {
	var out []string
	for _, v := range vals {
		if v != "" {
			out = append(out, v)
		}
	}
	return strings.Join(out, sep)
}

// RenderPage renders the static HTML page for a shared card via html/template.
func RenderPage(data PageData) ([]byte, error) {
	var buf bytes.Buffer
	if err := cardPageTmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("render card page: %w", err)
	}
	return buf.Bytes(), nil
}

func formatMemSummary(totalBytes uint64) string {
	const gib = 1024.0 * 1024.0 * 1024.0
	const mib = 1024.0 * 1024.0
	if float64(totalBytes) >= gib {
		return fmt.Sprintf("%.1f GiB RAM", float64(totalBytes)/gib)
	}
	return fmt.Sprintf("%.0f MiB RAM", float64(totalBytes)/mib)
}
