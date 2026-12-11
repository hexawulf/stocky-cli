# Changelog

All notable changes to `stocky-cli` are documented here. The format is
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and `stocky-cli`
follows [Semantic Versioning](https://semver.org/).

The release workflow extracts the matching `## [X.Y.Z] - <date>` section as the
GitHub Release notes.

## [Unreleased]

## [1.4.0] - 2026-12-11

Internal refactor, no behaviour change. Flags, help text, exit codes, error messages, JSON, the share API and PNG bytes are identical to 1.3.0.

### Changed
- **Internal refactor, no behaviour change:** proved against the 1.3.0 binary built with the same version string: 234 CLI cases (stdout, stderr and exit code), 280 PNG cards (10 fixtures × 4 themes × og/square/wide/hd × scale 1/2) and 1,370 privacy-corpus runs are byte-identical.
- **Card and share flags defined once:** `stocky card` and `stocky share` register their 19 common flags from one `cardOptions` struct and one function.
- **Smaller, simpler functions (gocyclo / gocognit, before → after):**
  - `runCard`: 53 / 63 → 14 / 15
  - `FromDiscovery`: 37 / 54 → 4 / 3
  - `extractSpecs`: 34 / 48 → 10 / 10
  - `(*Snapshot).Validate`: 29 / 45 → 6 / 5 (checks run in the same order, so the first error is unchanged)
  - `(*Snapshot).Clean`: 27 / 42 → 2 / 1
  - `readCPULinux`: 29 / 37 → 5 / 4
- **Lines (non-test Go):** code `7,560` → `7,536`; physical `8,535` → `8,534`. Repeated literals are named constants (`goconst` 16 → 0, `unparam` 1 → 0).
- **Lint gate tightened:** `.golangci.yml` enables `gocyclo` (20) and `gocognit` (25) for production code. Only the four hot pixel loops from 1.2.0/1.3.0 carry a `//nolint` with a reason.
- **Gallery:** regenerated `docs/screenshots/` for `1.4.0`.

### Security
- **Go 1.26.12:** the `go` directive moves from `1.26.11` to `1.26.12`, which fixes `net/http` advisories GO-2026-7049, GO-2026-7051 and GO-2026-7052. `govulncheck` reports 0 vulnerabilities reachable from the code.

## [1.3.0] - 2026-12-08

Adds tinted background art and a contrast-checked bottom gradient underlay to the left OS emblem tile, and fixes Windows display resolution and refresh-rate detection.

### Added
- **OS panel background art:** Embeds an 84.3 KiB (`1044×640`) 8-bit grayscale mask (`internal/render/assets/panel-art.png`) drawn behind the typographic OS emblem tile, tinted toward the tile's text colour (`mix(accent, OnAccent, 0.70)` at `0.22` opacity), anchored to the panel bottom below the version pill (`+8 px` clearance), clipped to the rounded corners, and omitted when `--logo FILE` is supplied or remaining height is under 15 %. Uses integer-only scaling and blending for arm64/amd64 parity. Panel background art: AI-generated with Google Gemini for this project.
- **Swappable art converter (`internal/render/cmd/panelart`):** Deterministic Go tool that crops an RGBA PNG to its content bounding box, maps pixels to `round(A × luma / 255)`, and downscales with exact integer area resampling; swap steps are documented in [docs/GUIDE.md](docs/GUIDE.md).

### Changed
- **Emblem footer underlay:** Replaced the horizontal divider rule above the architecture label with a vertical gradient over the bottom 16 % of the panel (`0% → 60%` alpha), shaded away from `OnAccent` so the architecture caption keeps ≥ 4.5:1 WCAG contrast over the art on dark and light accents alike.
- **Binary size:** The embedded mask and renderer changes add 64–128 KiB per release binary (e.g. `+64 KiB` on `linux/arm64`, `+96 KiB` on `linux/amd64`, `+128 KiB` for `stocky-share` on `linux/arm64`).
- **Render time (`og` 1200×630 @2x, `n = 20` interleaved on a Raspberry Pi 5 vs `v1.2.0`):** about 15 ms slower per card, `+3.6 %` to `+10.6 %` across the `pi5`, `vps`, `long` and `windows` fixtures (`187.5 ms` → `201.5 ms` for `pi5.json`). Rendering stays about 40 % faster than `v1.0.0`.
- **Golden cards & gallery:** Regenerated `testdata/golden/` (adding `windows-midnight-og-2x`) and `docs/screenshots/` for `1.3.0`.

### Fixed
- **Windows `DISPLAY` field:** The `DEVMODEW` layout in `internal/collect/os_windows.go` omitted the 8-byte `POINTL dmPosition` union member (making `dmSize` 212 instead of 220 bytes and shifting every subsequent field 8 bytes early), causing `EnumDisplaySettingsW` to read width/height/refresh from the wrong offsets (e.g. `9437184x32 @ 2160 Hz` on a `3840x2160 @ 160 Hz` display). Replaced with explicit 220-byte Win32 `DEVMODEW` offset decoding, `dmFields` bit checks (`DM_PELSWIDTH`, `DM_PELSHEIGHT`, `DM_DISPLAYFREQUENCY`), and sanity bounds (`1..16384` px, `2..1000` Hz).

## [1.2.0] - 2026-12-07

Removes the built-in OS logomarks added in 1.1.0, cleans up the codebase below 1.0.0 size, speeds up card rendering by over 40%, and adds a subtle interactive share hint.

### Removed
- **Built-in OS logomarks:** Removed `internal/render/logos`, `assets/logos`, `scripts/build-logos.{sh,py}`, `NOTICE`, and the share-page logo credit/trademark footer. Under a fail-closed trademark and artwork licence review, only 4 of 20 operating system owners (`debian`, `gentoo`, `nixos`, and `linux` / Tux) allow third-party redistribution and display, so most machines never showed a logo. Every OS now renders the original `v1.0.0` typographic text emblem tile (`--logo FILE` remains available for local user-supplied images). Release archives return to the `v1.0.0` layout (`README.md`, `LICENSE`, font licences; `stocky-share`: `LICENSE`, `docs/SELF-HOSTING.md`). `docs/LOGOS.md` stays as a short archival attribution note for `v1.1.0` releases and share pages.

### Performance
- **Faster card rendering (measured on Raspberry Pi 5, `og` 1200×630 @2x, `n = 20` interleaved vs `v1.0.0`):**
  - `pi5.json`: `337.3 ms` → `184.6 ms` (`−45.3%`)
  - `vps.json`: `333.2 ms` → `178.6 ms` (`−46.4%`)
  - `long.json`: `323.2 ms` → `189.8 ms` (`−41.3%`)
- **Draw stage (`BenchmarkDrawOG2x`, `count = 10` on Raspberry Pi 5):** `170.9 ms/op` → `23.4 ms/op` (`−86%`), `58.1 MB/op` → `13.0 MB/op`, and `1,713,776 allocs/op` → `327 allocs/op` (`−99.98%`) via alpha-mask gradient compositing, 9-slice corner-only rounded-rectangle rasterization, and packed 1D contour tables in `fillBackground`, while keeping all six `v1.0.0` golden cards passing unchanged.

### Changed
- **Anti-aliased edges:** cards keep the `v1.0.0` design, but the faster rounded-rectangle path rounds anti-aliased edge pixels slightly differently: up to 3 of 255 colour levels on about 0.01 % of pixels (the edges of panels and the emblem tile). This is not visible. A new golden card (`og` at the default scale 2) pins the 1.2.0 output.
- **Windows virtualisation detection** now uses the same DMI rules as Linux: a VM whose manufacturer or product name contains "Virtual Machine" or "Hyper-V" shows as `hyperv` (before, the manufacturer also had to be Microsoft Corporation), and Xen guests show as `xen` (before, empty).

### Added
- **Interactive share hint:** After a plain PNG render writes a file on an interactive terminal (`stderr` is a TTY), `stocky` prints `Share it: stocky share --copy (asks before uploading)` to `stderr`. Omitted on non-TTY `stderr`, under `-q`, and with `--json`, `--text`, `-o -`, `--share`, or `stocky share`.

## [1.1.0] - 2026-12-07

Official operating system logomarks in the card's left emblem tile for every brand cleared by a fail-closed trademark and artwork licence audit, plus reproducible landing-page gallery generation.

### Added
- **Licence-verified OS logomarks (`internal/render/logos`):** Embeds verified official RGBA PNG logomarks (`debian`, `gentoo`, `linux` / Tux, and `nixos`) with a provenance `manifest.json` and lazy concurrent-safe decoding (`For(osID)`). Exact `os.id` match only (`os.idLike` never selects a distro logo); unknown Linux falls back to Tux; excluded and unknown non-Linux OSes keep the typographic text tile unchanged; `--logo FILE` continues to override everything locally.
- **Emblem layout & WCAG 1.4.11 contrast:** Renders built-in marks unmodified in the upper ~60 % of the tile (using neutral light/dark badges where needed so every mark achieves ≥ 3:1 contrast across all 4 themes without recolouring) with a `<Brand> <version>` pill below and the unchanged architecture caption at the bottom.
- **Deterministic asset pipeline (`scripts/build-logos.sh`, `assets/logos/`):** Commits unmodified upstream SVG sources (byte-preserved via `.gitattributes`), full artwork licence texts (`assets/logos/LICENSES/`), and a digest-pinned Alpine rasteriser with pinned `rsvg-convert`, `cairo` and `oxipng` versions, verified byte-identical across repeated runs.
- **Compliance & attribution:** Added [docs/LOGOS.md](docs/LOGOS.md) (per-OS licence audit for all 20 known IDs) and [NOTICE](NOTICE) (trademark disclaimers and artwork attributions), packaged into every `stocky` and `stocky-share` release archive and pinned in `TestReleaseContract`.
- **Reproducible site gallery (`gallery -site DIR`):** Extended `internal/render/cmd/gallery` to generate the 1200 px hero and 640 px thumbnails deterministically alongside `docs/screenshots/`, updating card footers to `stocky-cli 1.1.0`.

### Changed
- Shared card HTML pages rendered by `stocky-share` now include a footer line (logos are trademarks of their owners; stocky-cli and linux-machine.com are not affiliated with or endorsed by them) linking to `docs/LOGOS.md`. When the card shows a built-in mark, the page also links the brand name to the owner's website (as Gentoo's logo guidelines require) with the owner's trademark statement.
- Built-in marks are drawn from a cached, premultiplied mip chain with a BiLinear filter, which keeps the `og` render-time growth of a logo card within 15 % of 1.0.0.
- Regenerated `testdata/golden/vps-paper-wide.png` (Debian fixture) and `docs/screenshots/` for `1.1.0`.

## [1.0.0] - 2026-12-07

First stable release of `stocky-cli`, locking the public contracts (`stocky.card/1`, `stocky.share/1`, `/api/v1/`, and CLI flags/exit codes) and adding unlisted link sharing on `linux-machine.com`.

### Added
- **Card sharing (`stocky share` & `stocky card --share`):** Upload a privacy-validated `stocky.card/1` snapshot (never a PNG, never hostname, never `--logo`) to receive a public, unlisted `https://linux-machine.com/c/<id>` link with Open Graph previews, "Copy link", and "Download PNG". Includes interactive `[y/N]` consent (`--yes` required on non-TTY), `--copy` clipboard support (`wl-copy`, `xclip`, `xsel`, `pbcopy`, `clip.exe`, OSC 52), local `0600` share state (`--list`, `--delete <id|url> [--token T]`), and exit code `6` for share service errors.
- **Self-hostable share server (`cmd/stocky-share`, `internal/share`):** Stdlib-only HTTP service implementing `/api/v1/cards`, `/api/v1/cards/{id}`, `/api/v1/health`, and `admin ls|rm|stats`. Re-validates privacy fail-closed, drops hostnames, rejects URLs/domains in titles, footers and every displayed card string, enforces 64 KiB body caps, per-IP/global token-bucket rate limits, `min(NumCPU, 2)` render concurrency, 10 s request timeouts, storage guards (`--min-free`, `--max-store`), constant-time SHA-256 delete token verification, atomic `O_EXCL` file storage, zero-PII JSONL logs, and `html/template` share pages with zero inline CSS/JS.
- **`install.sh` & `install.ps1`:** `curl -fsSL https://linux-machine.com/install.sh | sh` (Linux/macOS POSIX `sh`) and `irm https://linux-machine.com/install.ps1 | iex` (Windows PowerShell 5.1 & 7) install the latest release, always verifying `SHA256SUMS` and optionally the GitHub build attestation (`STOCKY_VERIFY_ATTESTATION=1`).
- **Release & supply chain:** `make dist` and `release.yml` now build, package, SBOM-scan, checksum, and attest reproducible `stocky-share-<v>-linux-{amd64,arm64}.tar.gz` archives alongside the 9 `stocky` CLI targets.
- **Documentation:** Added [docs/SHARE-API.md](docs/SHARE-API.md), [docs/SELF-HOSTING.md](docs/SELF-HOSTING.md), [docs/security/SECURITY_REVIEW_1.0.0.md](docs/security/SECURITY_REVIEW_1.0.0.md), and expanded [SECURITY.md](SECURITY.md) with the share-service threat model.

## [0.1.0] - 2026-12-07

First release of `stocky-cli`, a small companion tool to [Stocky](https://github.com/hexawulf/stocky).

### Added
- Single static Go binary (`CGO_ENABLED=0`) for Linux (`amd64`, `arm64`, `armv7`, `armv6`, `386`), macOS (`amd64`, `arm64`), and Windows (`amd64`, `arm64`).
- Concurrent, deadline-bounded system collectors across Linux (bare-metal, Raspberry Pi, Synology DSM, WSL2, containers), macOS, and Windows.
- Versioned, privacy-safe `stocky.card/1` JSON snapshot (`--json`) and `--from-json` renderer supporting both `stocky.card/1` and Stocky's `stocky.discovery/1|2` snapshots (stripping hostnames by default, `machineIdHash`, serials, MACs, NIC/USB/HAT entries, and timestamps).
- Pure-Go vector PNG card renderer with embedded SIL OFL 1.1 fonts (Inter + JetBrains Mono NL), 4 WCAG AA themes (`midnight`, `paper`, `ember`, `glacier`), 20 distro accents, deterministic generative contour backgrounds, and `--logo` support with image-bomb bounds.
- Fastfetch-style terminal summary with an emblem tile (distro wordmark, version, architecture; no trademarked logo art), printed after every PNG card and on its own with `--text` (`NO_COLOR` and non-TTY aware). `-q` silences it; `--text -o FILE` prints it and writes the PNG.
- Fail-closed privacy choke point (`internal/privacy`) with fuzzing and source-tree deny-list enforcement.
- Tag-driven CI/release supply chain with 4-OS runner smoke tests, reproducible builds, CycloneDX SBOMs, `SHA256SUMS`, and GitHub build-provenance attestations.
