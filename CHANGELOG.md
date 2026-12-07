# Changelog

All notable changes to `stocky-cli` are documented here. The format is
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and `stocky-cli`
follows [Semantic Versioning](https://semver.org/).

The release workflow extracts the matching `## [X.Y.Z] - <date>` section as the
GitHub Release notes.

## [Unreleased]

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
