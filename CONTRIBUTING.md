# Contributing to stocky-cli

Thank you for your interest in `stocky-cli`.

## Ground rules

- **Zero extra runtime dependencies:** `go.mod` runtime dependencies stay strictly within `github.com/shirou/gopsutil/v4`, `golang.org/x/image`, and `golang.org/x/sys` plus the Go standard library.
- **Privacy first:** never collect IPs, MACs, SSIDs, serials, machine IDs, UUIDs, usernames, or home paths. Every string must pass `internal/privacy.Clean` and `internal/privacy.Validate`.
- **Synthetic fixtures only:** never commit real machine output, hostnames, serials, or private IPs.
- **Conventional commits:** `type(scope): summary`, GPG-signed where possible.

## Local checks before opening a PR

```bash
gofmt -l .
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go vet ./...
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
golangci-lint run
go test -race -count=1 ./...
```
