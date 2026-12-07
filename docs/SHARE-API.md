# Share API Reference (`/api/v1/`, `stocky.share/1`)

This document specifies the public **v1.0.0** wire contract between `stocky share` and `stocky-share`.
Within `/api/v1/` and `stocky.share/1`, changes are additive only: existing fields, status codes, and error codes remain stable.

## Base URL & Transport

- Default public base URL: `https://linux-machine.com` (configurable on the server via `--public-url` / `STOCKY_SHARE_PUBLIC_URL`; tests use `http://127.0.0.1:<port>`).
- The CLI sends `User-Agent: stocky/<version> (+https://github.com/hexawulf/stocky-cli)` and enforces `https://` except for loopback (`127.0.0.1`, `localhost`, `::1`).
- **No CORS headers** are emitted on any API endpoint (browsers never call `/api/v1/`).
- All API responses set `Cache-Control: no-store`.

---

## Endpoints

### `POST /api/v1/cards`

Upload a privacy-validated `stocky.card/1` snapshot and render options. The server drops any `hostname`, re-validates every string fail-closed, renders the PNG itself at scale `2`, writes static `/c/<id>.png` and `/c/<id>.html` plus `0600` metadata atomically, and returns the URLs and one-time delete token.

- **Request header:** `Content-Type: application/json` (anything else → `415`)
- **Max request body:** `64 KiB` (`65536` bytes; larger → `413`)
- **JSON decoding:** single top-level JSON object with `DisallowUnknownFields` (malformed, trailing tokens, or unknown fields → `400`)

**Request body:**

```json
{
  "schema": "stocky.share/1",
  "card": {
    "schema": "stocky.card/1",
    "collector": "stocky-cli 1.0.0",
    "collectedAt": "2026-12-07",
    "model": "Raspberry Pi 5 Model B Rev 1.0",
    "os": { "name": "Ubuntu", "version": "26.04", "id": "ubuntu", "pretty": "Ubuntu 26.04 LTS", "kernel": "6.12.20-raspi" },
    "platform": "aarch64",
    "cpuSummary": { "model": "ARM Cortex-A76 (BCM2712)", "physicalCores": 4, "logicalCores": 4, "maxMhz": 2400 }
  },
  "options": {
    "theme": "midnight",
    "size": "og",
    "accent": "auto",
    "title": "",
    "footer": "",
    "hide": [],
    "only": []
  }
}
```

**Response (`201 Created`):**

```json
{
  "id": "7fKq2mXwZ9aB",
  "url": "https://linux-machine.com/c/7fKq2mXwZ9aB",
  "image": "https://linux-machine.com/c/7fKq2mXwZ9aB.png",
  "deleteToken": "<43-char base64url>",
  "createdAt": "2026-12-07T08:00:00Z"
}
```

- `id`: 12 characters, Bitcoin base58 alphabet (`123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz`), generated from `crypto/rand` with rejection sampling (~70 bits).
- `deleteToken`: 32 random bytes encoded as unpadded `base64url` (43 characters). Returned **once**; the server stores only its SHA-256 hex digest.

### `DELETE /api/v1/cards/{id}`

Permanently removes `c/<id>.png`, `c/<id>.html`, and `meta/<id>.json`.

- **Request header:** `Authorization: Bearer <deleteToken>`
- **Success:** `204 No Content`
- **Unknown ID or invalid/wrong token:** `404 Not Found` with the **exact same response body** (token verified via constant-time SHA-256 comparison).

### `GET /api/v1/health`

Liveness probe.

- **Response (`200 OK`):**

```json
{"status":"ok","version":"1.0.0"}
```

---

## Option Allow-Lists & Limits

| Field / Guard | Rule | On Violation |
|---|---|---|
| Body size | ≤ 64 KiB (`http.MaxBytesReader`) | `413 too_large` |
| `Content-Type` | `application/json` | `415 unsupported_media_type` |
| `options.theme` | `midnight`, `paper`, `ember`, `glacier` (default `midnight`) | `422 invalid_option` |
| `options.size` | `og`, `square`, `hd`, `wide` (default `og`; scale fixed at `2`; no `4k` or custom `WxH`) | `422 invalid_option` |
| `options.accent` | `auto` or `#RRGGBB` (default `auto`) | `422 invalid_option` |
| `options.title` | ≤ 80 runes; passes `privacy.ValidateString`; rejects `://`, `www.`, and `name.tld` tokens (2–24 letter TLD) | `422 privacy_violation` or `invalid_option` |
| `options.footer` | ≤ 60 runes; passes `privacy.ValidateString`; rejects `://`, `www.`, and `name.tld` tokens | `422 privacy_violation` or `invalid_option` |
| `options.hide` / `only` | Subset of documented field keys (`cpu`, `gpu`, `os`, `kernel`, `display`, `desktop`, `shell`, `terminal`, `packages`, `init`, `board`, `load`, `memory`, `swap`, `disk`, `temperature`, `battery`, `uptime`, `virtualization`) | `422 invalid_option` |
| `card.*` | `stocky.card/1` schema, hostname always dropped, every string re-validated via `privacy.ValidateString` / `ValidateMount`; every displayed string (all but `schema`, `collector`, `collectedAt`) rejects `://`, `www.` and `name.tld` tokens; a trailing `.app` on `terminal` (macOS `iTerm.app`) is dropped first | `422 privacy_violation` or `invalid_card` (field name only; rejected value never echoed) |
| Per-IP create rate | 10 creates/hour, burst 3 (`X-Real-IP` trusted only from `--trust-proxy` / loopback) | `429 rate_limited` + `Retry-After` |
| Per-IP delete rate | 60 deletes/hour | `429 rate_limited` + `Retry-After` |
| Global create rate | 500 creates/hour | `429 rate_limited` + `Retry-After` |
| Render concurrency | Semaphore of `min(runtime.NumCPU(), 2)` (default 96 MiB `GOMEMLIMIT`), 10 s per-request timeout | `503 internal` |
| Storage guard | Free disk space ≥ `--min-free` (default `5GiB`) and store size ≤ `--max-store` (default `20GiB`) | `503 storage_full` |

---

## Error Format

Every non-2xx response returns JSON:

```json
{"error":{"code":"<snake_case>","message":"<plain English>","field":"<optional>"}}
```

| HTTP Status | `error.code` | Meaning |
|---|---|---|
| `400` | `bad_request` | Malformed JSON, unknown field, trailing JSON, or wrong schema |
| `404` | `not_found` | Card ID unknown, invalid, or wrong delete token |
| `405` | `method_not_allowed` | Unsupported HTTP method for endpoint |
| `413` | `too_large` | Request body exceeds 64 KiB |
| `415` | `unsupported_media_type` | `Content-Type` is not `application/json` |
| `422` | `privacy_violation` | A card or option string failed fail-closed privacy validation (`field` identifies the field; value is never echoed) |
| `422` | `invalid_option` | Option failed allow-list, length, or URL/domain rule (`field` identifies the option) |
| `422` | `invalid_card` | A card string contains a URL or domain name (`field` is its JSON path, e.g. `card.gpus[0].name`) |
| `429` | `rate_limited` | Rate limit exceeded (`Retry-After` header in seconds) |
| `503` | `storage_full` | Free disk below `--min-free` or store size above `--max-store` |
| `500` | `internal` | Unexpected server error |

---

## Local `curl` Examples

Start a local server (for testing):

```bash
stocky-share serve --listen 127.0.0.1:5061 --data-dir /tmp/stocky-data --public-url http://127.0.0.1:5061 --min-free 0
```

Health check:

```bash
curl -fsS http://127.0.0.1:5061/api/v1/health
```

Upload a synthetic fixture:

```bash
CARD=$(cat testdata/snapshots/pi5.json)
curl -fsS -X POST http://127.0.0.1:5061/api/v1/cards \
  -H 'Content-Type: application/json' \
  -d "{\"schema\":\"stocky.share/1\",\"card\":${CARD},\"options\":{\"theme\":\"midnight\",\"size\":\"og\"}}"
```

Delete a card using its one-time token:

```bash
curl -i -X DELETE http://127.0.0.1:5061/api/v1/cards/7fKq2mXwZ9aB \
  -H 'Authorization: Bearer <deleteToken>'
```
