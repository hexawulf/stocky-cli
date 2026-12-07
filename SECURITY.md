# Security Policy

## Supported Versions

| Version | Supported |
|---|---|
| 0.1.x | :white_check_mark: |

## Privacy & Security Model

`stocky-cli` is designed to be **private by default**: it never collects or emits
IP addresses, MAC addresses, Wi-Fi SSIDs, hardware serial numbers, machine IDs,
UUIDs, usernames, home directory paths, environment secrets, or process lists.
Every string passes through `internal/privacy.Clean`, and every collected or
imported snapshot must pass fail-closed `internal/privacy.Validate` (exiting `4`
rather than rendering a leak).

See [docs/security/SECURITY_REVIEW_0.1.0.md](docs/security/SECURITY_REVIEW_0.1.0.md)
for the v0.1.0 threat notes and test coverage.

## Reporting a Vulnerability

Please do **not** open public GitHub issues for security or privacy vulnerabilities.
Instead, report them privately via GitHub Security Advisories
(**Security → Advisories → Report a vulnerability**) or email `dev@0xwulf.dev` with:

- A description of the vulnerability or privacy leak and its impact
- Reproduction steps or a minimal fixture/PoC
- Affected `stocky version`, OS, and Go version

You can expect an initial acknowledgement within 72 hours.
