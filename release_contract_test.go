package stockycli

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestReleaseContract pins the CI and release workflow supply-chain invariants
// with stdlib-only checks so plain `go test ./...` keeps them honest.
func TestReleaseContract(t *testing.T) {
	rel, err := os.ReadFile(".github/workflows/release.yml")
	if err != nil {
		t.Fatalf("release.yml missing: %v", err)
	}
	ci, err := os.ReadFile(".github/workflows/ci.yml")
	if err != nil {
		t.Fatalf("ci.yml missing: %v", err)
	}
	r := string(rel)
	c := string(ci)

	must := func(what, in, re string) {
		t.Helper()
		if !regexp.MustCompile(re).MatchString(in) {
			t.Errorf("%s: /%s/ not found", what, re)
		}
	}

	// Trigger: v* tags only.
	must("release trigger", r, `tags:\s*\["v\*"\]`)
	must("gate job", r, `(?m)^  gate:`)
	must("publish job", r, `(?m)^  publish:`)
	must("publish needs gate", r, `needs:\s*gate`)
	must("top-level permissions read-only (release)", r, `(?m)^permissions:\n  contents: read$`)
	must("top-level permissions read-only (ci)", c, `(?m)^permissions:\n  contents: read$`)

	pubIdx := strings.Index(r, "  publish:")
	if pubIdx < 0 {
		t.Fatal("no publish job in release.yml")
	}
	gate := r[:pubIdx]
	pub := r[pubIdx:]
	for _, p := range []string{"contents: write", "id-token: write", "attestations: write"} {
		if !strings.Contains(pub, p) {
			t.Errorf("publish job lacks %q", p)
		}
	}
	if strings.Contains(gate, "id-token: write") || strings.Contains(gate, "attestations: write") {
		t.Error("gate job must not hold write permissions")
	}

	// Every action in BOTH ci.yml and release.yml must be 40-hex SHA-pinned with persist-credentials: false.
	for name, body := range map[string]string{"release.yml": r, "ci.yml": c} {
		uses := regexp.MustCompile(`(?m)^\s*- uses: (\S+)@(\S+)`).FindAllStringSubmatch(body, -1)
		if len(uses) == 0 {
			t.Fatalf("%s has no actions", name)
		}
		for _, u := range uses {
			if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(u[2]) {
				t.Errorf("%s: action %s not SHA-pinned (ref %q)", name, u[1], u[2])
			}
		}
		if strings.Contains(body, "persist-credentials: true") {
			t.Errorf("%s: persist-credentials: true found", name)
		}
		if strings.Count(body, "persist-credentials: false") < strings.Count(body, "actions/checkout@") {
			t.Errorf("%s: every checkout must set persist-credentials: false", name)
		}
		must(name+" concurrency", body, `concurrency:`)
		must(name+" timeouts", body, `timeout-minutes:`)
	}

	// Gate checks in release.yml.
	must("gofmt in gate", gate, `gofmt -l \.`)
	must("golangci-lint in gate", gate, `golangci-lint-action@`)
	must("race tests", gate, `go test -race -count=1 \./\.\.\.`)
	must("govulncheck pinned in release", gate, `govulncheck@v[0-9.]+ \./\.\.\.`)
	must("tag vs source version", gate, `cmd/stocky/main\.go`)
	must("tag vs Makefile VERSION", gate, `make -s print-version`)
	must("dist build in gate", gate, `make dist`)
	must("reproducible build diff", gate, `(?s)SHA256SUMS.*diff`)
	must("E2E with STOCKY_BIN", gate, `STOCKY_BIN=.*stocky-linux-amd64`)
	must("E2E with STOCKY_SHARE_BIN", gate, `STOCKY_SHARE_BIN=.*stocky-share-linux-amd64`)
	must("stocky-share version check", gate, `stocky-share-linux-amd64 version`)

	// Publish checks in release.yml (v1.0.0 archive layout; no NOTICE or LOGOS.md).
	must("rebuild in publish", pub, `make dist`)
	must("stocky-share archive packaging", pub, `stocky-share-\$\{ver\}-\$\{target\}\.tar\.gz`)
	must("stocky archive README and LICENSE", pub, `cp README\.md LICENSE "\$dir/"`)
	must("stocky archive font licences", pub, `cp internal/render/fonts/OFL\.txt internal/render/fonts/OFL-Inter\.txt internal/render/fonts/SOURCES\.md "\$dir/fonts/"`)
	must("stocky-share archive LICENSE and SELF-HOSTING doc", pub, `cp LICENSE docs/SELF-HOSTING\.md "\$dir/"`)
	if strings.Count(pub, `cp README.md LICENSE "$dir/"`) != 2 {
		t.Error("release.yml publish must ship README.md and LICENSE in both unix and windows stocky archives")
	}
	for _, forbidden := range []string{"NOTICE", "LOGOS.md", "logos-licenses", "assets/logos"} {
		if strings.Contains(pub, forbidden) {
			t.Errorf("release.yml publish must not package %q", forbidden)
		}
	}
	must("syft pinned", pub, `anchore/syft/cmd/syft@v[0-9.]+`)
	must("cyclonedx output", pub, `cyclonedx-json=`)
	must("SHA256SUMS", pub, `sha256sum .* > SHA256SUMS`)
	must("attest-build-provenance v4", pub, `actions/attest-build-provenance@[0-9a-f]{40} # v4\.`)
	must("release notes from CHANGELOG", pub, `CHANGELOG\.md`)
	must("gh release create --verify-tag", pub, `(?s)gh release create .*--verify-tag`)

	// Required check job names on main (renaming any blocks PRs).
	for _, jobName := range []string{
		"name: Lint, Format & Cross-OS Vet",
		"name: Race Tests, Fuzz Smoke, Cross-Build & SBOM Dry Run",
		"name: Vulnerability Scan (govulncheck, pinned)",
		"name: Real Runner Smoke (${{ matrix.os }})",
	} {
		if !strings.Contains(c, jobName) {
			t.Errorf("ci.yml missing required job name %q", jobName)
		}
	}

	// Makefile must build stocky-share for linux/amd64 and linux/arm64.
	mk, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"dist/stocky-share-linux-amd64", "dist/stocky-share-linux-arm64"} {
		if !strings.Contains(string(mk), target) {
			t.Errorf("Makefile dist missing %s", target)
		}
	}

	// CI parity: 4-OS run matrix + matching govulncheck and syft versions.
	for _, runner := range []string{"ubuntu-24.04", "ubuntu-24.04-arm", "macos-latest", "windows-latest"} {
		if !strings.Contains(c, runner) {
			t.Errorf("ci.yml run-matrix missing %s", runner)
		}
	}
	v := regexp.MustCompile(`govulncheck@v([0-9.]+)`).FindStringSubmatch(r)
	cv := regexp.MustCompile(`govulncheck@v([0-9.]+)`).FindStringSubmatch(c)
	if v == nil || cv == nil || v[1] != cv[1] {
		t.Errorf("govulncheck versions differ between release (%v) and ci (%v)", v, cv)
	}
	sv := regexp.MustCompile(`anchore/syft/cmd/syft@v([0-9.]+)`).FindStringSubmatch(r)
	csv := regexp.MustCompile(`anchore/syft/cmd/syft@v([0-9.]+)`).FindStringSubmatch(c)
	if sv == nil || csv == nil || sv[1] != csv[1] {
		t.Errorf("syft versions differ between release (%v) and ci (%v)", sv, csv)
	}

	// Single source of truth for version: cmd/stocky/main.go, cmd/stocky-share/main.go, and Makefile.
	mainSrc, err := os.ReadFile("cmd/stocky/main.go")
	if err != nil {
		t.Fatal(err)
	}
	reVer := regexp.MustCompile(`(?m)^var version = "([0-9]+\.[0-9]+\.[0-9]+)"$`)
	vm := reVer.FindSubmatch(mainSrc)
	if vm == nil {
		t.Error("cmd/stocky/main.go missing semver var version")
	}
	shareSrc, err := os.ReadFile("cmd/stocky-share/main.go")
	if err != nil {
		t.Fatal(err)
	}
	svm := reVer.FindSubmatch(shareSrc)
	if svm == nil {
		t.Error("cmd/stocky-share/main.go missing semver var version")
	} else if vm != nil && string(vm[1]) != string(svm[1]) {
		t.Errorf("version mismatch: cmd/stocky (%s) != cmd/stocky-share (%s)", vm[1], svm[1])
	}

	// go.mod Go toolchain >= 1.26.8.
	gomod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^go 1\.(\d+)\.(\d+)$`).FindStringSubmatch(string(gomod))
	if m == nil {
		t.Fatal("go.mod has no full go 1.x.y line")
	}
	minor, _ := strconv.Atoi(m[1])
	patch, _ := strconv.Atoi(m[2])
	if minor < 26 || (minor == 26 && patch < 8) {
		t.Errorf("go.mod go 1.%d.%d: need >= 1.26.8", minor, patch)
	}
}
