# Security Policy

## Supported Versions

| Version | Supported |
|---|---|
| 1.0.x | :white_check_mark: |
| 0.1.x | :x: (upgrade to 1.0.x) |

## Privacy & Security Model

### Local CLI (`stocky`)

`stocky-cli` is designed to be **private by default**: it never collects or emits
IP addresses, MAC addresses, Wi-Fi SSIDs, hardware serial numbers, machine IDs,
UUIDs, usernames, home directory paths, environment secrets, or process lists.
Every string passes through `internal/privacy.Clean`, and every collected or
imported snapshot must pass fail-closed `internal/privacy.Validate` (exiting `4`
rather than rendering or uploading a leak).

### Share Service (`stocky-share`) Threat Model

1. **Abuse & spam image hosting:** Clients upload only `stocky.card/1` JSON (≤ 64 KiB) plus allow-listed render options (`theme`, `size ∈ {og, square, hd, wide}`, scale fixed at `2`, `accent`, `hide`/`only`). The server renders the PNG itself with the embedded Go renderer — arbitrary images cannot be hosted (`--logo` is rejected). Custom `title` (≤ 80 runes) and `footer` (≤ 60 runes) reject URLs and domain names (`://`, `www.`, `name.tld`). Per-IP (`10/h` burst 3 creates, `60/h` deletes) and global (`500/h`) token-bucket rate limits sit behind nginx `limit_req`.
2. **XSS on shared card pages:** Every card value is rendered through Go `html/template` auto-escaping. Pages contain zero inline `<script>` or `style` blocks and are served under a strict Content-Security-Policy (`default-src 'none'; img-src 'self'; style-src 'self'; script-src 'self'; font-src 'self'; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`).
3. **Path traversal:** Card IDs are validated against exact 12-character base58 (`share.ValidID`) before any filesystem access. Raw `..` and `%2e` paths return `404` before routing, and dev static serving confines opens via `os.OpenInRoot`.
4. **Denial of service & disk exhaustion:** Bodies are capped at 64 KiB via `http.MaxBytesReader`; `http.Server` sets `ReadHeaderTimeout` (5 s), `ReadTimeout` (10 s), `WriteTimeout` (15 s), `IdleTimeout` (60 s), and `MaxHeaderBytes` (16 KiB). Renders are gated by a `min(runtime.NumCPU(), 2)` semaphore (default 96 MiB `GOMEMLIMIT`) and 10 s context timeout. A storage guard rejects creates with `503 storage_full` whenever free disk drops below `--min-free` (5 GiB) or total store usage exceeds `--max-store` (20 GiB).
5. **Enumeration & scraping:** IDs carry ~70 bits of `crypto/rand` entropy (rejection-sampled base58). Pages carry `X-Robots-Tag: noindex` and `<meta name="robots" content="noindex">`; `robots.txt` disallows `/c/` and `/api/`; there is no listing API. `DELETE` returns identical `404` bodies for unknown IDs and wrong tokens.
6. **Delete token theft:** Tokens are 256-bit `crypto/rand` values stored locally in a `0600` file (inside a `0700` dir). The server stores only `SHA-256(token)` in `0600` `meta/<id>.json` (unreadable by nginx's group) and verifies in constant time (`subtle.ConstantTimeCompare`).
7. **Privacy re-check & hostname stripping:** `stocky share --show-hostname` exits `2`. The server independently calls `snapshot.Parse(raw, false)` (always dropping `hostname`) and re-validates every string; `422` errors return only the field name and never echo rejected values.
8. **Log hygiene:** `stocky-share` writes JSON lines to stdout containing only `ts`, `event`, `id`, `status`, `duration_ms`, and `render_ms` — never client IP, User-Agent, request body, delete token, or rejected input. Rate-limit buckets stay in memory only and evict idle entries.

See [docs/security/SECURITY_REVIEW_1.0.0.md](docs/security/SECURITY_REVIEW_1.0.0.md)
(and [v0.1.0](docs/security/SECURITY_REVIEW_0.1.0.md)) for the full threat-control-test matrix.

## Reporting a Vulnerability

Please do **not** open public GitHub issues for security or privacy vulnerabilities.
Instead, report them privately via GitHub Security Advisories
(**Security → Advisories → Report a vulnerability**) or email `dev@0xwulf.dev` with:

- A description of the vulnerability or privacy leak and its impact
- Reproduction steps or a minimal fixture/PoC
- Affected `stocky` / `stocky-share` version, OS, and Go version

You can expect an initial acknowledgement within 72 hours.
