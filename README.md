# stocky-cli

[![CI](https://github.com/hexawulf/stocky-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/hexawulf/stocky-cli/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/hexawulf/stocky-cli?color=0f766e)](https://github.com/hexawulf/stocky-cli/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-0f766e)](LICENSE)

A small companion tool to [Stocky](https://github.com/hexawulf/stocky), the self-hosted homelab hardware inventory.
Stocky tracks your fleet; `stocky-cli` turns one machine into a shareable spec card.

**Website: [linux-machine.com](https://linux-machine.com)** — one-line install, card gallery, and public share links.

![Raspberry Pi 5 spec card rendered by stocky-cli in midnight theme](docs/screenshots/hero-pi5-midnight.png)

## What it shows — and what it never shows

- **Shows:** machine model, OS & kernel, architecture, virtualization/container type, CPU model/cores/clock, GPU(s), memory & swap meters, system disk meter, displays, desktop/session, shell, terminal, init system, package counts, CPU/SoC temperature, battery, load average, and uptime (rounded to minutes).
- **Never collects or draws:** IP addresses (v4/v6), MAC addresses, Wi-Fi SSIDs, board/disk/system/Pi serial numbers, machine IDs, UUIDs, boot timestamps, usernames, home paths (`/home/*`, `/Users/*`, `C:\Users\*`), locale/timezone, process lists, or environment secrets. Hostname is **off** by default (`--show-hostname` opts in). Every string passes a fail-closed privacy validator before anything is written.

## Install

Linux and macOS, one line:

```bash
curl -fsSL https://linux-machine.com/install.sh | sh
```

(Redirects to `https://raw.githubusercontent.com/hexawulf/stocky-cli/main/install.sh`.)

The [installer](install.sh) picks the build for your OS and CPU (x86_64, arm64, armv7, armv6, 386; Apple
silicon and Intel Macs), verifies it against the release's `SHA256SUMS`, and installs `stocky` to
`~/.local/bin` (or `/usr/local/bin` as root). It runs in any POSIX `sh` (including busybox on Alpine
and Synology DSM) with `curl` or `wget`. Options go after `sh -s --`:

```bash
# See what it would do first, or read it: https://github.com/hexawulf/stocky-cli/blob/main/install.sh
curl -fsSL https://linux-machine.com/install.sh | sh -s -- --dry-run

# Pin a version, choose the directory, and also require the GitHub build attestation (needs gh)
curl -fsSL https://linux-machine.com/install.sh \
  | STOCKY_VERIFY_ATTESTATION=1 sh -s -- --version 1.0.0 --dir ~/bin
```

Run the same line again to upgrade. Uninstall with `rm ~/.local/bin/stocky`.

Windows (PowerShell 5.1 & 7, SHA-256 verified):

```powershell
irm https://linux-machine.com/install.ps1 | iex
```

Options: `.\install.ps1 -Version 1.0.0 -Dir "$env:LOCALAPPDATA\Programs\stocky" -AddToPath -DryRun`. Or download the
`windows-amd64` or `windows-arm64` zip from the [latest release](https://github.com/hexawulf/stocky-cli/releases/latest).

Or do it by hand: download a release archive, verify its checksum and GitHub build attestation:

```bash
curl -LO https://github.com/hexawulf/stocky-cli/releases/latest/download/stocky-1.0.0-linux-amd64.tar.gz
curl -LO https://github.com/hexawulf/stocky-cli/releases/latest/download/SHA256SUMS
sha256sum -c SHA256SUMS --ignore-missing
gh attestation verify stocky-1.0.0-linux-amd64.tar.gz --repo hexawulf/stocky-cli
tar -xzf stocky-1.0.0-linux-amd64.tar.gz && sudo install -m 0755 stocky-1.0.0-linux-amd64/stocky /usr/local/bin/stocky
```

Or install from source with Go 1.26.8+:

```bash
go install github.com/hexawulf/stocky-cli/cmd/stocky@latest
```

## Usage

```bash
# 1. Default 1200x630 @2x dark card for this machine; the same specs are printed to the terminal
stocky -o my-machine.png

# 2. Light theme, square social card, custom footer
stocky -t paper -s square --footer "homelab node" -o card-square.png

# 3. Emit a privacy-safe stocky.card/1 JSON snapshot (no PNG rendered)
stocky --json > machine.json

# 4. Render any saved stocky.card/1 or Stocky discovery snapshot
stocky --from-json machine.json -t ember -s hd -o card-hd.png

# 5. Terminal summary only, no PNG (honours NO_COLOR and non-TTY stdout)
stocky --text
```

Every card run prints a fastfetch-style summary next to a small emblem tile (distro wordmark,
version and architecture in the accent colour, like the card's own tile):

```text
╭──────────────────╮   Raspberry Pi 5 Model B Rev 1.1
│                  │   ──────────────────────────────
│      UBUNTU      │   processor        ARM Cortex-A76 (BCM2712) · 4C @ 2.4 GHz
│      26.04       │   graphics         Broadcom VideoCore VII
│                  │   operating system Ubuntu 26.04.1 LTS
│  ──────────────  │   kernel           7.0.0-1024-raspi
│     AARCH64      │   shell            zsh
│                  │   memory           5.5 GiB / 7.7 GiB (71%)
╰──────────────────╯   disk             133.7 GiB / 468.4 GiB · ext4 (29%)

Wrote my-machine.png (2400x1260, 319373 bytes)
```

`-q` turns the summary off, `-o -` (PNG on stdout) never prints it, and `--json` keeps stdout pure JSON.

## Share a card

Turn this machine's spec card into a public, unlisted page with a random, copyable link on [linux-machine.com](https://linux-machine.com):

```bash
# Preview in the terminal, confirm [y/N], and get an unlisted link
stocky share

# Pick a theme/size, skip the prompt, and copy the URL to your clipboard
stocky share -t paper -s square --yes --copy

# Render a local PNG and share it in one step (one confirmation)
stocky card --share -o my-machine.png

# List your shared cards and delete one later
stocky share --list
stocky share --delete 7fKq2mXwZ9aB
```

Only the privacy-validated `stocky.card/1` JSON snapshot and render options are uploaded — never a PNG, never the hostname (`--show-hostname` is rejected), and never `--logo`. The server re-validates every string, renders the PNG itself, and returns a one-time delete token stored locally in a `0600` state file.

## Gallery

All screenshots below are generated from synthetic fixtures (`make gallery`):

| Paper (OG 1200×630) | Ember (OG 1200×630) |
| :---: | :---: |
| ![ThinkPad Arch Linux paper card](docs/screenshots/laptop-paper.png) | ![Fedora Workstation ember card](docs/screenshots/desktop-ember.png) |
| **Glacier (OG 1200×630)** | **Midnight (OG 1200×630)** |
| ![Synology DSM glacier card](docs/screenshots/nas-glacier.png) | ![Windows 11 desktop midnight card](docs/screenshots/windows-midnight.png) |
| **Square (1080×1080)** | **Wide Banner (1500×500)** |
| ![MacBook Pro M4 square card](docs/screenshots/macbook-midnight-square.png) | ![Debian KVM VPS wide banner](docs/screenshots/vps-paper-wide.png) |

## Part of the Stocky family

[Stocky](https://github.com/hexawulf/stocky) is a self-hosted homelab hardware inventory and spare parts ledger ([try the live demo](https://stocky.piapps.dev/demo)).
`stocky-cli` works completely standalone with no Stocky server required, and can also render Stocky's `stocky.discovery/1` and `/2` snapshots while stripping all serials, MACs, `machineIdHash`, and hostnames:

```bash
stocky --from-json host-discovery.json -o host-card.png
```

## Platforms

One static binary (`CGO_ENABLED=0`), no runtime dependencies, embedded SIL OFL 1.1 fonts (Inter + JetBrains Mono NL):

| OS | Architectures | Notes |
|---|---|---|
| Linux | `amd64`, `arm64`, `armv7`, `armv6`, `386` | Desktops, servers, Raspberry Pi, Synology DSM, WSL2, containers |
| macOS | `amd64`, `arm64` | Apple Silicon & Intel via sysctl; no cgo |
| Windows | `amd64`, `arm64` | Native registry + Win32 APIs; VT console support |

## Stable from 1.0

Starting with `v1.0.0`, the following interfaces are stable public contracts (additive-only within v1):

- **Card snapshot schema:** `stocky.card/1` ([docs/SCHEMA.md](docs/SCHEMA.md))
- **Share upload schema & HTTP API:** `stocky.share/1` and `/api/v1/` ([docs/SHARE-API.md](docs/SHARE-API.md))
- **CLI commands, flags, and exit codes (`0`–`6`):** [docs/GUIDE.md](docs/GUIDE.md)

## Logos and trademarks

On rendered PNG cards (both local `stocky` and shared cards on `linux-machine.com`), the left emblem tile shows the operating system's **official logomark** whenever the brand owner's written trademark policy and artwork licence permit it under a fail-closed audit (`debian`, `gentoo`, `linux` / Tux, and `nixos`). All other operating systems keep the typographic wordmark tile unchanged. Matching is exact `os.id` only (`os.idLike` never selects a distro logo), unknown Linux distributions fall back to Tux, and `--logo FILE` continues to override everything locally.

Operating system logos are trademarks of their respective owners and are shown solely to identify the operating system; no affiliation or endorsement is implied. See [docs/LOGOS.md](docs/LOGOS.md) for the per-OS licence audit and [NOTICE](NOTICE) for trademark notices and attributions.

## Documentation

- [Guide](docs/GUIDE.md) — every flag, themes, accents, emblems & `--logo`, sharing, OS notes (Synology, macOS, Windows), and releasing
- [Logos & Trademarks](docs/LOGOS.md) — fail-closed licence policy, per-OS decisions, and artwork provenance ([NOTICE](NOTICE))
- [Schema](docs/SCHEMA.md) — `stocky.card/1` specification and `stocky.discovery/2` mapping table
- [Share API](docs/SHARE-API.md) — `stocky.share/1` and `/api/v1/` wire contract, limits, and curl examples
- [Self-hosting](docs/SELF-HOSTING.md) — run `stocky-share` behind nginx with a hardened systemd unit
- [Security review (1.0.0)](docs/security/SECURITY_REVIEW_1.0.0.md) · [SECURITY.md](SECURITY.md) · [CHANGELOG](CHANGELOG.md)

---

MIT licence (see [LICENSE](LICENSE)). Third-party OS logo licences and trademark notices are listed in [NOTICE](NOTICE) and [docs/LOGOS.md](docs/LOGOS.md).

**stocky-cli `1.1.0`** · Erling Wulf Weinreich (0xWulf) · dev@0xwulf.dev
