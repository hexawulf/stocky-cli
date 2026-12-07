package share

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

func TestSharePageContractAndNoInlineCode(t *testing.T) {
	snap := &snapshot.Snapshot{
		Schema:        snapshot.SchemaV1,
		Model:         "Raspberry Pi 5 Model B Rev 1.0",
		OS:            &snapshot.OSInfo{Pretty: "Ubuntu 26.04 LTS"},
		CPUSummary:    &snapshot.CPUInfo{Model: "ARM Cortex-A76 (BCM2712)"},
		MemorySummary: &snapshot.MemoryInfo{TotalBytes: 8317206528},
	}
	pd := BuildPageData("7fKq2mXwZ9aB", snap, Options{}, "https://linux-machine.com", 2400, 1260, "2026-12-07")
	raw, err := RenderPage(pd)
	if err != nil {
		t.Fatalf("RenderPage: %v", err)
	}
	html := string(raw)

	required := []string{
		`<title>Raspberry Pi 5 Model B Rev 1.0 — stocky card</title>`,
		`<meta name="robots" content="noindex">`,
		`<meta property="og:title" content="Raspberry Pi 5 Model B Rev 1.0 — stocky card">`,
		`<meta property="og:description" content="Ubuntu 26.04 LTS · ARM Cortex-A76 (BCM2712) · 7.7 GiB RAM">`,
		`<meta property="og:image" content="https://linux-machine.com/c/7fKq2mXwZ9aB.png">`,
		`<meta property="og:image:width" content="2400">`,
		`<meta property="og:image:height" content="1260">`,
		`<meta property="og:url" content="https://linux-machine.com/c/7fKq2mXwZ9aB">`,
		`<meta name="twitter:card" content="summary_large_image">`,
		`<link rel="stylesheet" href="/assets/site.css">`,
		`<script src="/assets/share.js" defer></script>`,
		`src="/c/7fKq2mXwZ9aB.png" width="2400" height="1260"`,
		`alt="Spec card: Raspberry Pi 5 Model B Rev 1.0, Ubuntu 26.04 LTS, ARM Cortex-A76 (BCM2712)"`,
		`readonly value="https://linux-machine.com/c/7fKq2mXwZ9aB"`,
		`data-copy="https://linux-machine.com/c/7fKq2mXwZ9aB">Copy link</button>`,
		`href="/c/7fKq2mXwZ9aB.png" download="stocky-7fKq2mXwZ9aB.png">Download PNG</a>`,
		`Created <time datetime="2026-12-07">2026-12-07</time>`,
		`curl -fsSL https://linux-machine.com/install.sh | sh`,
		`href="mailto:dev@0xwulf.dev?subject=Report%20card%207fKq2mXwZ9aB">Report this card</a>`,
		`Erling Wulf Weinreich (0xWulf)`,
		`href="/privacy/">Privacy</a>`,
		`href="/status/">Server status</a>`,
	}
	for _, want := range required {
		if !strings.Contains(html, want) {
			t.Errorf("share page missing %q", want)
		}
	}
	for _, forbidden := range []string{`footer-trademarks`, `share-credit`, `docs/LOGOS.md`} {
		if strings.Contains(html, forbidden) {
			t.Errorf("share page must not contain %q", forbidden)
		}
	}

	// Must never contain inline <style>, style= attributes, or inline <script>.
	if regexp.MustCompile(`(?i)<style\b|style=`).MatchString(html) {
		t.Error("share page must not contain inline CSS or style attributes")
	}
	scripts := regexp.MustCompile(`(?i)<script\b[^>]*>`).FindAllString(html, -1)
	if len(scripts) != 1 || scripts[0] != `<script src="/assets/share.js" defer>` {
		t.Errorf("unexpected <script> tags: %v", scripts)
	}
}

func TestSharePageEscapesAdversarialPayloads(t *testing.T) {
	payloads := []string{
		`<script>alert(1)</script>`,
		`"><img src=x onerror=alert(2)>`,
		`' onmouseover='alert(3)`,
		`</title><svg onload=alert(4)>`,
	}
	for _, p := range payloads {
		snap := &snapshot.Snapshot{
			Schema:     snapshot.SchemaV1,
			Model:      p,
			OS:         &snapshot.OSInfo{Pretty: p},
			CPUSummary: &snapshot.CPUInfo{Model: p},
		}
		raw, err := RenderPage(BuildPageData("7fKq2mXwZ9aB", snap, Options{Title: p}, "https://linux-machine.com", 2400, 1260, "2026-12-07"))
		if err != nil {
			t.Fatalf("RenderPage(%q): %v", p, err)
		}
		s := string(raw)
		for _, bad := range []string{"<script>alert", "<img src=x", "<svg onload", "</title><svg"} {
			if strings.Contains(s, bad) {
				t.Errorf("unescaped %q for payload %q", bad, p)
			}
		}
	}
}
