# `stocky.card/1` Schema Reference

`stocky-cli` emits and consumes a stable, versioned, privacy-safe JSON snapshot
(`stocky.card/1`) designed for reproducible rendering and future gallery pipelines.

## Stability Promise

- Within `stocky.card/1`, changes are **additive only**: existing keys will not be
  renamed, removed, or change units/types.
- Unknown fields are ignored when reading a snapshot, so older binaries can safely
  render snapshots produced by newer `stocky.card/1` releases.
- Unknown or unavailable facts are **omitted** (`omitempty`), never serialized as
  placeholder strings such as `"N/A"` or `"unknown"`.
- Shared field names and units (`model`, `os.name`, `os.version`, `os.kernel`,
  `platform`, `virtualType`, `uptimeSeconds`, `cpuSummary`, `memorySummary`) match
  Stocky's `stocky.discovery/2` conventions (bytes, seconds, MHz).

## Field Reference (`stocky.card/1`)

| Field | Type | Unit / Format | Notes |
|---|---|---|---|
| `schema` | `string` | `"stocky.card/1"` | Required schema identifier |
| `collector` | `string` | `"stocky-cli <ver>"` | Producer identifier |
| `collectedAt` | `string` | `YYYY-MM-DD` (UTC) | Date only — time-of-day and timezone are never stored |
| `hostname` | `string` | — | **Omitted by default**; populated only with `--show-hostname` |
| `model` | `string` | — | Machine/product model (DMI, device-tree, Synology, `hw.model`, Windows BIOS) |
| `vendor` | `string` | — | Hardware vendor |
| `board` | `string` | — | Motherboard name or SoC identifier (e.g. `BCM2712`) |
| `os.name` | `string` | — | OS name (e.g. `Ubuntu`, `Synology DSM`, `macOS`, `Windows 11 Pro`) |
| `os.version` | `string` | — | OS version or build string |
| `os.codename` | `string` | — | Distro codename when present |
| `os.id` | `string` | lowercase slug | Used for `--accent auto` lookup (e.g. `ubuntu`, `arch`, `dsm`, `macos`) |
| `os.idLike` | `string` | space-separated slugs | Fallback accent lookup |
| `os.pretty` | `string` | — | Human-readable OS display string |
| `os.kernel` | `string` | — | Kernel release string |
| `platform` | `string` | normalized arch | `x86_64`, `aarch64`, `armv7l`, `armv6l`, `i686` |
| `virtualType` | `string` | — | `kvm`, `vmware`, `hyperv`, `container (docker)`, `Windows Subsystem for Linux 2`, etc. Omitted on bare-metal |
| `uptimeSeconds` | `int64` | seconds (multiple of 60) | Rounded down to whole minutes; boot timestamp is never stored |
| `cpuSummary.model` | `string` | — | Processor model name (ARM implementer/part mapped when `model name` is absent) |
| `cpuSummary.physicalCores` | `int` | count | Physical core count |
| `cpuSummary.logicalCores` | `int` | count | Logical thread count |
| `cpuSummary.maxMhz` | `int` | MHz | Maximum clock frequency |
| `gpus[]` | `array` | `{name, vendor, vramBytes}` | Graphics adapters; serials and PCI bus addresses are never collected |
| `memorySummary.totalBytes` | `uint64` | bytes | Total physical RAM |
| `memorySummary.usedBytes` | `uint64` | bytes | Used RAM (`total - available`) |
| `memorySummary.swapTotalBytes` | `uint64` | bytes | Total swap / zram |
| `memorySummary.swapUsedBytes` | `uint64` | bytes | Used swap |
| `disk.mount` | `string` | path | System volume only (`/`, `/volume1` on Synology, `C:\` on Windows); never under `/home`, `/Users`, `/root` |
| `disk.totalBytes` | `uint64` | bytes | System volume total capacity (or aggregate drive capacity on discovery import) |
| `disk.usedBytes` | `uint64` | bytes | System volume used bytes (omitted if unknown) |
| `disk.fsType` | `string` | — | Filesystem type (`ext4`, `btrfs`, `apfs`, `NTFS`, `zfs`) |
| `disk.driveCount` | `int` | count | Optional physical drive count (populated on Stocky discovery imports) |
| `displays[]` | `array` | `{resolution, refreshHz}` | Connected displays (omitted on headless machines) |
| `desktop` | `object` | `{name, session}` | From `XDG_CURRENT_DESKTOP` and `XDG_SESSION_TYPE` only |
| `terminal` | `string` | — | From `TERM_PROGRAM` / `WT_SESSION` or known parent emulator |
| `shell` | `string` | basename | Basename of `$SHELL` only (never full path) |
| `init` | `string` | — | PID 1 init system (`systemd`, `openrc`, `runit`, `launchd`, `init`) |
| `packages[]` | `array` | `{manager, count}` | Installed package counts per manager |
| `temperatureC` | `float64` | °C | Single best CPU/SoC thermal zone reading |
| `battery` | `object` | `{percent, status}` | Battery percentage `0..100` and status (`Charging`, `Discharging`, `Full`) |
| `load` | `[]float64` | `[1m, 5m, 15m]` | Unix load averages (omitted on Windows) |

## Example (`testdata/snapshots/pi5.json`)

```json
{
  "schema": "stocky.card/1",
  "collector": "stocky-cli 0.1.0",
  "collectedAt": "2026-12-07",
  "model": "Raspberry Pi 5 Model B Rev 1.0",
  "vendor": "Raspberry Pi Ltd",
  "board": "BCM2712",
  "os": {
    "name": "Ubuntu",
    "version": "26.04",
    "codename": "resolute",
    "id": "ubuntu",
    "idLike": "debian",
    "pretty": "Ubuntu 26.04 LTS",
    "kernel": "6.12.20-raspi"
  },
  "platform": "aarch64",
  "uptimeSeconds": 182400,
  "cpuSummary": {
    "model": "ARM Cortex-A76 (BCM2712)",
    "physicalCores": 4,
    "logicalCores": 4,
    "maxMhz": 2400
  },
  "gpus": [{ "name": "Broadcom VideoCore VII", "vendor": "Broadcom" }],
  "memorySummary": {
    "totalBytes": 8317206528,
    "usedBytes": 2748678144,
    "swapTotalBytes": 2147483648,
    "swapUsedBytes": 134217728
  },
  "disk": {
    "mount": "/",
    "totalBytes": 500107862016,
    "usedBytes": 141733920768,
    "fsType": "ext4"
  },
  "shell": "zsh",
  "terminal": "tmux",
  "init": "systemd",
  "packages": [{ "manager": "dpkg", "count": 1142 }],
  "temperatureC": 62.0,
  "load": [0.38, 0.44, 0.51]
}
```

## Stocky Discovery Import Mapping (`stocky.discovery/1|2` → `stocky.card/1`)

`--from-json` auto-detects `stocky.discovery/1` and `stocky.discovery/2` by the `schema` field (4 MiB max input). Every kept string is sanitized through `privacy.Clean` and the resulting snapshot must pass `privacy.Validate`.

| Discovery Field | Mapped To | Handling / Reason |
|---|---|---|
| `schema` | `schema` | Rewritten to `"stocky.card/1"` |
| `collector` | `collector` | Kept (cleaned) |
| `collectedAt` | `collectedAt` | Truncated to `YYYY-MM-DD`; time-of-day and timezone offset **dropped** for privacy |
| `host.hostname` | `hostname` | **Dropped by default**; kept only when `--show-hostname` is explicitly set |
| `host.machineIdHash` | — | **Dropped** — persistent host fingerprint |
| `host.model` / `items[system]` | `model`, `vendor` | Kept (cleaned) |
| `items[board].model` | `board` | Kept (cleaned) |
| `host.os.{name,version,kernel}` | `os.*` | Kept; `os.id` inferred from `os.name` for distro accent matching |
| `host.platform` | `platform` | Normalized (`x86_64`, `aarch64`, etc.) |
| `host.virtual` / `virtualType` | `virtualType` | Mapped (`wsl` → `wsl2`); `"bare-metal"`, `"nas"`, `"unknown"` omitted |
| `host.uptimeSeconds` | `uptimeSeconds` | Rounded down to whole minutes |
| `host.cpuSummary` / `items[cpu]` | `cpuSummary` | Kept (`model`, cores, `maxMhz`) |
| `host.memorySummary` | `memorySummary` | `totalBytes` kept; `swapBytes + zramBytes` → `swapTotalBytes` |
| `host.storageSummary` / `items[drive]` | `disk` | `totalBytes` and `driveCount` summed; drive names, slots, and serials **dropped** |
| `items[gpu]` | `gpus[]` | `model`, `vendor`, `vramBytes` kept; GPU `serial` and PCI `slot` **dropped** |
| `items[].serial` | — | **Dropped** — hardware serials, MACs, and HAT UUIDs never enter card output |
| `items[].raw` | — | **Dropped** — unstructured troubleshooting metadata may contain WWNs/addresses |
| `items[nic]`, `items[usb]`, `items[hat]` | — | **Dropped** — carry MACs, interface names, USB IDs, and HAT UUIDs |
| `host.smartSummary`, `skipped`, `warnings` | — | **Dropped** — fleet diagnostics outside the single-machine spec card |
