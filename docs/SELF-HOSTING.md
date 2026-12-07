# Self-Hosting `stocky-share`

`stocky-share` is a single static Go binary (`CGO_ENABLED=0`) that turns `stocky.card/1` snapshots into static PNG images and static HTML pages. In production, nginx serves `/c/<id>` and `/c/<id>.png` directly from disk while proxying only `/api/v1/*` to `stocky-share` on loopback.

> **Never use `--dev-static` in production.** `--dev-static` is a convenience mode for local tests and CI without nginx.

---

## 1. Download & Verify

Grab the Linux archive (`amd64` or `arm64`) from the [latest release](https://github.com/hexawulf/stocky-cli/releases/latest) and verify both its SHA-256 checksum and GitHub build attestation:

```bash
VER=1.0.0
ARCH=amd64   # or arm64
curl -LO "https://github.com/hexawulf/stocky-cli/releases/download/v${VER}/stocky-share-${VER}-linux-${ARCH}.tar.gz"
curl -LO "https://github.com/hexawulf/stocky-cli/releases/download/v${VER}/SHA256SUMS"
sha256sum -c SHA256SUMS --ignore-missing
gh attestation verify "stocky-share-${VER}-linux-${ARCH}.tar.gz" --repo hexawulf/stocky-cli
tar -xzf "stocky-share-${VER}-linux-${ARCH}.tar.gz"
sudo install -m 0755 "stocky-share-${VER}-linux-${ARCH}/stocky-share" /usr/local/bin/stocky-share
```

---

## 2. User, Directories & Permissions

Create a dedicated unprivileged user in the web server's group (`www-data` on Debian/Ubuntu, `nginx` on RHEL/Fedora):

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin --gid www-data stocky-share
sudo install -d -o stocky-share -g www-data -m 0750 /var/lib/stocky-share
```

On-disk layout under `--data-dir` (`/var/lib/stocky-share`):

| Path | Mode | Owner:Group | Purpose |
|---|---|---|---|
| `/var/lib/stocky-share`, `c/`, `meta/` | `0750` | `stocky-share:www-data` | Only `stocky-share` and nginx's group can traverse |
| `c/<id>.png`, `c/<id>.html` | `0644` | `stocky-share:www-data` | Served directly by nginx (unreachable by non-group users due to `0750` parent dirs) |
| `meta/<id>.json` | `0600` | `stocky-share:www-data` | Card metadata + SHA-256 delete token hash; **unreadable by nginx (`www-data`)** |

---

## 3. Hardened systemd Unit

Install `/etc/systemd/system/stocky-share.service` (replace `https://cards.example.org` with your public HTTPS origin):

```ini
[Unit]
Description=stocky-share card rendering and share API service
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=stocky-share
Group=www-data
StateDirectory=stocky-share
StateDirectoryMode=0750
UMask=0027

ExecStart=/usr/local/bin/stocky-share serve \
  --listen 127.0.0.1:5061 \
  --data-dir /var/lib/stocky-share \
  --public-url https://cards.example.org \
  --trust-proxy 127.0.0.1 \
  --min-free 5GiB \
  --max-store 20GiB

Restart=on-failure
RestartSec=3s
TimeoutStopSec=12s

ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
NoNewPrivileges=yes
CapabilityBoundingSet=
AmbientCapabilities=
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
ProtectProc=invisible
ProcSubset=pid
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
IPAddressDeny=any
IPAddressAllow=localhost
SystemCallArchitectures=native
SystemCallFilter=@system-service
SystemCallFilter=~@privileged @resources
SystemCallErrorNumber=EPERM
RemoveIPC=yes
MemoryMax=512M
TasksMax=64

[Install]
WantedBy=multi-user.target
```

Enable and verify:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now stocky-share.service
curl -fsS http://127.0.0.1:5061/api/v1/health
```

All flags also accept `STOCKY_SHARE_*` environment variables (`STOCKY_SHARE_LISTEN`, `STOCKY_SHARE_DATA_DIR`, `STOCKY_SHARE_PUBLIC_URL`, `STOCKY_SHARE_TRUST_PROXY`, `STOCKY_SHARE_MIN_FREE`, `STOCKY_SHARE_MAX_STORE`).

---

## 4. nginx Reverse Proxy & Static Card Serving

Add a rate-limit zone once inside the `http {}` block:

```nginx
limit_req_zone $binary_remote_addr zone=stocky_api:10m rate=10r/m;
```

Inside your HTTPS `server {}` block (note: shared card HTML pages reference `/assets/site.css` and `/assets/share.js` from your static site root).

nginx drops every server-level `add_header` in a `location` that sets its own, so each location below repeats the security headers. Keep them in step with your `server {}` block.

```nginx
location ^~ /api/ {
    limit_req zone=stocky_api burst=5 nodelay;
    limit_req_status 429;
    client_max_body_size 64k;

    proxy_pass http://127.0.0.1:5061;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_read_timeout 15s;
    add_header Cache-Control "no-store" always;
    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;
}

location ^~ /c/ {
    root /var/lib/stocky-share;
    try_files $uri $uri.html =404;
    add_header X-Robots-Tag "noindex" always;
    add_header Cache-Control "public, max-age=300" always;
    add_header Content-Security-Policy "default-src 'none'; img-src 'self'; style-src 'self'; script-src 'self'; font-src 'self'; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'" always;
    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;

    location ~ "^/c/[1-9A-HJ-NP-Za-km-z]{12}\.png$" {
        root /var/lib/stocky-share;
        try_files $uri =404;
        add_header X-Robots-Tag "noindex" always;
        add_header Cache-Control "public, max-age=3600" always;
        add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
        add_header X-Content-Type-Options "nosniff" always;
        add_header Referrer-Policy "strict-origin-when-cross-origin" always;
    }
}
```

Ensure `robots.txt` includes `Disallow: /c/` and `Disallow: /api/`.

---

## 5. Pointing `stocky` at Your Instance

```bash
stocky share --server https://cards.example.org
# or persistently:
export STOCKY_SHARE_URL=https://cards.example.org
stocky share
```

## 6. Administration

`stocky-share admin` operates directly on `--data-dir` (run as the `stocky-share` user):

```bash
sudo -u stocky-share stocky-share admin stats --data-dir /var/lib/stocky-share
sudo -u stocky-share stocky-share admin ls --data-dir /var/lib/stocky-share
sudo -u stocky-share stocky-share admin rm --data-dir /var/lib/stocky-share <id>
```
