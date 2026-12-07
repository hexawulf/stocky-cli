# Changelog

All notable changes to `stocky-cli` are documented here. The format is
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and `stocky-cli`
follows [Semantic Versioning](https://semver.org/).

The release workflow extracts the matching `## [X.Y.Z] - <date>` section as the
GitHub Release notes.

## [Unreleased]

### Added
- `install.sh`: `curl -fsSL https://raw.githubusercontent.com/hexawulf/stocky-cli/main/install.sh | sh` installs the latest release for Linux and macOS. POSIX `sh` with `curl` or `wget`; always verifies `SHA256SUMS`, optionally the GitHub build attestation (`STOCKY_VERIFY_ATTESTATION=1`); `--version`, `--dir`, `--dry-run`. Tested offline in CI on Linux and macOS runners and linted with shellcheck.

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
