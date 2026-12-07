package share

import (
	"strings"
	"testing"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

// Owners' conditions: Gentoo requires its name/logo to hyperlink to gentoo.org
// wherever technically possible; Debian asks for ownership + no-affiliation text.
func TestSharePageCreditsBuiltInLogoOwner(t *testing.T) {
	cases := []struct {
		os   snapshot.OSInfo
		want []string // empty = no logo credit at all
	}{
		{snapshot.OSInfo{ID: "gentoo", Name: "Gentoo", Pretty: "Gentoo Linux"}, []string{
			`<a href="https://www.gentoo.org/">Gentoo</a> logo shown only to identify the operating system`,
			`Gentoo is a trademark of the Gentoo Foundation, Inc.`}},
		{snapshot.OSInfo{ID: "debian", Name: "Debian GNU/Linux", Pretty: "Debian GNU/Linux 13 (trixie)"}, []string{
			`<a href="https://www.debian.org/">Debian</a> logo`,
			`not affiliated with or endorsed by its owner`,
			`Debian is a registered trademark owned by Software in the Public Interest, Inc.`}},
		{snapshot.OSInfo{ID: "void", Name: "Void Linux", Pretty: "Void Linux"}, []string{`<a href="https://www.kernel.org/">Linux</a> logo`}},
		{snapshot.OSInfo{ID: "ubuntu", IDLike: "debian", Name: "Ubuntu", Pretty: "Ubuntu 26.04 LTS"}, nil},
		{snapshot.OSInfo{ID: "macos", Name: "macOS", Pretty: "macOS 26.1"}, nil},
	}
	for _, c := range cases {
		osInfo := c.os
		snap := &snapshot.Snapshot{Schema: snapshot.SchemaV1, Model: "Test Node", OS: &osInfo}
		raw, err := RenderPage(BuildPageData("7fKq2mXwZ9aB", snap, Options{}, "https://linux-machine.com", 2400, 1260, "2026-12-07"))
		if err != nil {
			t.Fatalf("%s: RenderPage: %v", c.os.ID, err)
		}
		html := string(raw)
		if !strings.Contains(html, `are not affiliated with or endorsed by them.`) {
			t.Errorf("%s: footer lacks the no-affiliation disclaimer", c.os.ID)
		}
		if c.want == nil && strings.Contains(html, "logo shown only to identify") {
			t.Errorf("%s: page credits a logo the card does not show", c.os.ID)
		}
		for _, w := range c.want {
			if !strings.Contains(html, w) {
				t.Errorf("%s: page lacks %q", c.os.ID, w)
			}
		}
	}
}
