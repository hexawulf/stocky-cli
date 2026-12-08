# stocky-cli User & Operator Guide

## Commands

| Command | Purpose |
|---|---|
| `stocky [card] [flags]` | Collect specs from the local machine (or `--from-json`) and render a PNG card (default command) |
| `stocky share [flags]` | Upload a privacy-validated `stocky.card/1` snapshot to get an unlisted public link on `linux-machine.com` |
| `stocky version` | Print `stocky <version>` |
| `stocky help` | Print grouped flag help |
| `stocky collect` | Reserved for `stocky-cli 0.2` (Stocky discovery ingest); exits `2` |
| `stocky push` | Reserved for `stocky-cli 0.2` (Stocky API push); exits `2` |

## Flags

### Output & Visuals
- `-o, --output PATH`: Output PNG file path. Default: `./stocky-<model-slug>-<YYYYMMDD>.png`. Pass `"-"` to write raw PNG bytes to stdout. Writes atomically via a same-directory temp file and rename.
- `-s, --size PRESET|WxH`: Logical card dimensions before `--scale`. Presets: `og` (`1200x630`, default), `hd` (`1920x1080`), `square` (`1080x1080`), `4k` (`3840x2160`), `wide` (`1500x500`), or custom `WxH` (`600..7680` × `300..4320`).
- `--scale N`: HiDPI scale factor `1..4` (default `2`, so `og` renders `2400×1260`). Total pixel area is capped at `64,000,000` pixels to prevent overflow/OOM.
- `-t, --theme NAME`: Built-in WCAG AA theme: `midnight` (default dark), `paper` (light), `ember` (warm dark), `glacier` (cool frost light).
- `--list-themes`: Print available themes with ANSI colour swatches (honours `NO_COLOR`).
- `--accent auto|#RRGGBB`: `auto` picks from the 20-distro accent table based on `os.id`/`os.idLike`; `#RRGGBB` overrides with any custom hex colour. Emblem text and accent label contrast are automatically kept ≥ 4.5:1.
- `--title TEXT`: Override the card headline (validated for privacy).
- `--footer TEXT`: Centred footer caption (max 60 characters, validated for privacy).
- `--logo FILE`: Replace the default typographic OS wordmark and panel background art on the emblem tile with a user-supplied PNG or JPEG image (max 4 MiB, max `4096×4096` checked before full decode). Local rendering only; rejected by `stocky share`.
- `--hide LIST` / `--only LIST`: Comma-separated field keys (`cpu`, `gpu`, `os`, `kernel`, `display`, `desktop`, `shell`, `terminal`, `packages`, `init`, `board`, `load`, `memory`, `swap`, `disk`, `temperature`, `battery`, `uptime`, `virtualization`).

### Data, Privacy & Execution
- `--show-hostname`: Opt in to including the system hostname (off by default).
- `--json`: Print `stocky.card/1` JSON to stdout. Does not render a PNG unless `-o` is also given.
- `--from-json FILE`: Render from a `stocky.card/1` or Stocky `stocky.discovery/1|2` JSON file (`"-"` reads stdin, 4 MiB max). Always re-validates privacy fail-closed.
- Terminal summary: after writing a PNG file, `stocky` prints the specs to stdout in a fastfetch-style layout, with an emblem tile (distro wordmark, version, architecture) on the left. Colour follows the accent and is off under `NO_COLOR`, `TERM=dumb` or non-TTY stdout. It is not printed with `-q`, with `-o -` (stdout carries the PNG) or with `--json` (stdout carries the JSON; the `Wrote` line goes to stderr). When stderr is an interactive terminal, a plain render also prints one hint line (`Share it: stocky share --copy (asks before uploading)`) to stderr; it is omitted on non-TTY stderr, under `-q`, and with `--json`, `--text`, `-o -`, `--share`, or `stocky share`.
- `--text`: Print the terminal summary only, without rendering a PNG. With `-o FILE` it prints the summary and writes the PNG (also under `-q`). `--text -o -` and `--text --json` are usage errors (exit 2), because both would write to stdout.
- `--no-probes`: Never invoke optional external probes (`lspci`, `rpm`, `system_profiler`, `winget`).
- `--timeout DUR`: Global collection deadline (default `1.5s`; each individual collector has a `250ms` deadline).
- `-f, --force`: Overwrite an existing output file (default refuses with exit code `3`).
- `-q, --quiet` / `-v, --verbose`: Quiet suppresses the terminal summary and the `Wrote` line; verbose prints per-collector timings, stage timings, peak RSS, and every drawn string to stderr.

### Sharing (`stocky share` and `stocky card --share`)
- `--share`: When passed to `stocky card`, writes the local PNG (if `-o` is set) and uploads the card with one confirmation.
- `--yes`: Skip the interactive `Share this card publicly? [y/N]` prompt (required when stdin is not a TTY; otherwise exit `2`).
- `--copy`: Copy the resulting link to the clipboard (`wl-copy`, `xclip`, `xsel`, `pbcopy`, `clip.exe`, or OSC 52 on a TTY). Never fails the command if no clipboard tool is available.
- `--server URL`: Share service base URL (env `STOCKY_SHARE_URL`; default `https://linux-machine.com`). Requires `https://`, except `http://` for loopback (`127.0.0.1` / `localhost`).
- `--list`: List locally recorded shared cards from the `0600` state file (`$XDG_STATE_HOME/stocky/shares.json` on Linux, `~/Library/Application Support/stocky/shares.json` on macOS, `%LocalAppData%\stocky\shares.json` on Windows).
- `--delete ID|URL [--token T]`: Remove a shared card using the stored delete token (or `--token`) and prune the local state entry on HTTP 204 or 404.
- Constraints: `share` accepts sizes `og`, `square`, `hd`, `wide` (scale fixed at `2`). Combining `share` with `--show-hostname`, `--logo`, or `-o -` is a usage error (exit `2`).

## Exit Codes

| Code | Meaning |
|---|---|
| `0` | Success |
| `1` | Runtime or I/O error |
| `2` | Usage error (bad flag/value or reserved command `collect`/`push`) |
| `3` | Refused to overwrite existing output file (use `-f/--force`) |
| `4` | Fail-closed privacy validation failure (local or server HTTP 422) |
| `5` | Invalid input snapshot or logo (bad JSON, unknown schema, oversized) |
| `6` | Share service error (network failure, HTTP 429 rate limit, 5xx) |

## Pipelines (`--from-json`)

```bash
# Collect on a remote/headless box, transfer only the privacy-safe JSON, render locally:
stocky --json > box.json
stocky --from-json box.json -t paper -s square -o box.png

# Render an offline Stocky discovery file (serials, MACs, machineIdHash stripped automatically):
stocky --from-json my-nas-discovery.json -t glacier -o nas.png
```

## Platform Troubleshooting

### Synology DSM
Synology DSM runs a minimal busybox userland and does not need any external tools for `stocky-cli`. Copy the static binary matching your NAS CPU (`stocky-linux-amd64` for Plus/x86_64 models, `stocky-linux-arm64` or `stocky-linux-armv7` for ARM models):

```sh
chmod +x ./stocky
./stocky -o nas-card.png
```

`stocky-cli` reads `/etc.defaults/VERSION`, `/etc.defaults/synoinfo.conf`, and `/volume1` directly.

### macOS (Gatekeeper)
Unsigned binaries downloaded from a browser carry the macOS quarantine attribute. Verify the checksum and attestation first, then remove the quarantine attribute if needed:

```sh
xattr -d com.apple.quarantine ./stocky
chmod +x ./stocky
./stocky -o mac-card.png
```

### Windows (SmartScreen)
Windows SmartScreen may prompt on first run of a newly downloaded `.exe`. Verify `SHA256SUMS` and `gh attestation verify`, then click **More info → Run anyway** (or unblock via `Unblock-File .\stocky.exe` in PowerShell). Backslash paths work natively for `-o` and `--logo`.

## Building from Source & Gallery Regeneration

```bash
make build      # local static binary (CGO_ENABLED=0)
make test       # go vet + race tests
make dist       # all 9 cross-platform binaries + SHA256SUMS
make gallery    # regenerate docs/screenshots/ from synthetic fixtures
```

## Changing the panel art

The emblem tile's background art is stored as a single 8-bit grayscale mask at `internal/render/assets/panel-art.png`, embedded via `go:embed`. The renderer reads the mask's dimensions and aspect ratio from the embedded file, so swapping the illustration requires no renderer code changes:

1. Convert the source RGBA PNG (white line art on a transparent background) into a cropped, deterministic 1044 px wide grayscale mask:

   ```bash
   go run ./internal/render/cmd/panelart -in ART.png -out internal/render/assets/panel-art.png
   ```

2. Update the three scaled-mask SHA-256 pins in `internal/render/panel_art_test.go` (`TestScaleGrayMaskSHA256Pins`) to match the new mask.
3. Regenerate the golden card PNGs once:

   ```bash
   go test -run TestGoldenCards ./internal/render/ -args -update
   ```

4. Update the panel background art credit line in `README.md`.

## Releasing

Releases are strictly tag-driven from signed `v*` tags on `main` (never create a release by hand):

1. Bump `var version = "X.Y.Z"` in `cmd/stocky/main.go` (single source of truth; read by `Makefile` and `release.yml`).
2. Add the matching `## [X.Y.Z] - YYYY-MM-DD` section to `CHANGELOG.md`.
3. Merge via PR with CI green across all 4 OS runners (`ubuntu-24.04`, `ubuntu-24.04-arm`, `macos-latest`, `windows-latest`).
4. Create and push a GPG-signed tag: `git tag -s vX.Y.Z -m "stocky-cli vX.Y.Z" && git push origin vX.Y.Z`.
5. `release.yml` runs the full `gate` job (lint, vet, race tests, `govulncheck`, version match, reproducible 9-target `make dist`, E2E) before `publish` uploads archives, CycloneDX SBOMs, `SHA256SUMS`, and GitHub build-provenance attestations.
