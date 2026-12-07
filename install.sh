#!/bin/sh
# install.sh - install the stocky binary from a stocky-cli GitHub release.
#
# Author:        0xWulf (dev@0xwulf.dev)
# Project:       https://github.com/hexawulf/stocky-cli
# Description:   Downloads the release archive for this OS and CPU, verifies it
#                against the release's SHA256SUMS (always) and its GitHub build
#                attestation (opt-in), and installs `stocky`.
# Date modified: 2026-12-07
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/hexawulf/stocky-cli/main/install.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/hexawulf/stocky-cli/main/install.sh | sh -s -- --dry-run
#
# Options:
#   --version X.Y.Z   install this release instead of the latest   (env STOCKY_VERSION)
#   --dir DIR         install into DIR                              (env STOCKY_INSTALL_DIR)
#                     default: /usr/local/bin as root, else ~/.local/bin
#   --dry-run         show what would happen; download and install nothing
#   -h, --help        show this help
#
# Environment:
#   STOCKY_VERIFY_ATTESTATION=1   also require `gh attestation verify` to pass
#   NO_COLOR=1                    plain output
#
# POSIX sh on purpose (dash, busybox ash, bash, zsh). Everything runs inside
# main(), called on the last line, so a truncated download never executes.

set -eu

REPO="hexawulf/stocky-cli"
DEFAULT_BASE="https://github.com/${REPO}/releases"

if [ -t 1 ] && [ -z "${NO_COLOR:-}" ] && [ "${TERM:-}" != "dumb" ]; then
	C_OK="$(printf '\033[32m')"
	C_WARN="$(printf '\033[33m')"
	C_ERR="$(printf '\033[31m')"
	C_DIM="$(printf '\033[2m')"
	C_OFF="$(printf '\033[0m')"
else
	C_OK=""
	C_WARN=""
	C_ERR=""
	C_DIM=""
	C_OFF=""
fi

say() { printf '%s\n' "$*"; }
info() { printf '%s==>%s %s\n' "$C_DIM" "$C_OFF" "$*"; }
ok() { printf '%s✓%s %s\n' "$C_OK" "$C_OFF" "$*"; }
warn() { printf '%swarning:%s %s\n' "$C_WARN" "$C_OFF" "$*" >&2; }
die() {
	printf '%serror:%s %s\n' "$C_ERR" "$C_OFF" "$*" >&2
	exit 1
}

usage() {
	cat <<EOF
install.sh - install stocky from a stocky-cli GitHub release

Usage: curl -fsSL https://raw.githubusercontent.com/${REPO}/main/install.sh | sh -s -- [options]

Options:
  --version X.Y.Z   install this release instead of the latest   (env STOCKY_VERSION)
  --dir DIR         install into DIR                              (env STOCKY_INSTALL_DIR)
                    default: /usr/local/bin as root, else ~/.local/bin
  --dry-run         show what would happen; download and install nothing
  -h, --help        show this help

Environment:
  STOCKY_VERIFY_ATTESTATION=1   also require 'gh attestation verify' to pass
  NO_COLOR=1                    plain output

More: https://github.com/${REPO}#install
EOF
}

have() { command -v "$1" >/dev/null 2>&1; }

# fetch URL DEST: download with curl, else wget. HTTPS only, unless a test or
# mirror set STOCKY_BASE_URL (then file:// is allowed too, for offline tests).
fetch() {
	if have curl; then
		proto="=https"
		[ -n "${STOCKY_BASE_URL:-}" ] && proto="=https,file"
		curl -fsSL --proto "$proto" --tlsv1.2 --retry 3 -o "$2" "$1"
	elif have wget; then
		wget -q -O "$2" "$1"
	else
		die "need curl or wget"
	fi
}

# latest_version: follow GitHub's /releases/latest redirect (no API token, no rate limit).
latest_version() {
	if have curl; then
		url="$(curl -fsSLI --proto '=https' --tlsv1.2 -o /dev/null -w '%{url_effective}' "${DEFAULT_BASE}/latest")"
	else
		url="$(wget -q -S --spider "${DEFAULT_BASE}/latest" 2>&1 | sed -n 's/^ *[Ll]ocation: *//p' | tail -n 1 | tr -d '\r')"
	fi
	v="${url##*/tag/v}"
	[ "$v" != "$url" ] || die "could not resolve the latest release from ${DEFAULT_BASE}/latest"
	printf '%s' "$v"
}

sha256_of() {
	if have sha256sum; then
		sha256sum "$1" | awk '{print $1}'
	elif have shasum; then
		shasum -a 256 "$1" | awk '{print $1}'
	elif have openssl; then
		openssl dgst -sha256 "$1" | awk '{print $NF}'
	else
		die "need sha256sum, shasum or openssl to verify the download"
	fi
}

detect_target() {
	os="$(uname -s)"
	case "$os" in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	MINGW* | MSYS* | CYGWIN*)
		die "on Windows, download stocky-<version>-windows-amd64.zip from https://github.com/${REPO}/releases/latest"
		;;
	*) die "unsupported OS: $os" ;;
	esac

	arch="$(uname -m)"
	case "$arch" in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	armv8l | armv7l | armv7*) arch=armv7 ;;
	armv6l | armv6*) arch=armv6 ;;
	i386 | i486 | i586 | i686) arch=386 ;;
	*) die "unsupported CPU: $arch" ;;
	esac

	# An x86_64 shell under Rosetta on Apple silicon: take the native build.
	if [ "$os" = darwin ] && [ "$arch" = amd64 ] &&
		[ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
		arch=arm64
	fi
	case "${os}-${arch}" in
	linux-amd64 | linux-arm64 | linux-armv7 | linux-armv6 | linux-386 | darwin-amd64 | darwin-arm64) ;;
	*) die "no release build for ${os}-${arch}" ;;
	esac
	printf '%s-%s' "$os" "$arch"
}

main() {
	version="${STOCKY_VERSION:-}"
	dir="${STOCKY_INSTALL_DIR:-}"
	dry_run=0
	while [ $# -gt 0 ]; do
		case "$1" in
		--version)
			[ $# -ge 2 ] || die "--version needs a value"
			version="$2"
			shift 2
			;;
		--version=*)
			version="${1#*=}"
			shift
			;;
		--dir)
			[ $# -ge 2 ] || die "--dir needs a value"
			dir="$2"
			shift 2
			;;
		--dir=*)
			dir="${1#*=}"
			shift
			;;
		--dry-run)
			dry_run=1
			shift
			;;
		-h | --help)
			usage
			exit 0
			;;
		*) die "unknown option: $1 (try --help)" ;;
		esac
	done

	target="$(detect_target)"
	base="${STOCKY_BASE_URL:-$DEFAULT_BASE/download}"

	if [ -z "$version" ]; then
		[ -z "${STOCKY_BASE_URL:-}" ] || die "STOCKY_BASE_URL needs --version"
		info "Resolving the latest release"
		version="$(latest_version)"
	fi
	version="${version#v}"
	case "$version" in
	*[!0-9.]* | .* | *. | *..* | "") die "invalid version: $version" ;;
	esac
	[ "$(printf '%s' "$version" | tr -cd '.' | wc -c | tr -d ' ')" = 2 ] || die "invalid version: $version (want X.Y.Z)"

	if [ -z "$dir" ]; then
		if [ "$(id -u)" = 0 ]; then
			dir=/usr/local/bin
		else
			[ -n "${HOME:-}" ] || die "HOME is not set; pass --dir"
			dir="$HOME/.local/bin"
		fi
	fi

	archive="stocky-${version}-${target}.tar.gz"
	url="${base}/v${version}/${archive}"
	sums_url="${base}/v${version}/SHA256SUMS"

	info "stocky-cli v${version} for ${target}"
	info "Archive:     ${url}"
	info "Install to:  ${dir}/stocky"
	if [ "$dry_run" = 1 ]; then
		ok "Dry run: nothing downloaded or installed"
		exit 0
	fi

	tmp="$(mktemp -d 2>/dev/null || mktemp -d -t stocky)"
	trap 'rm -rf "$tmp"' EXIT INT TERM HUP

	fetch "$url" "$tmp/$archive" || die "download failed: $url"
	fetch "$sums_url" "$tmp/SHA256SUMS" || die "download failed: $sums_url"

	want="$(awk -v f="$archive" '$2 == f || $2 == "*" f {print $1}' "$tmp/SHA256SUMS")"
	[ -n "$want" ] || die "${archive} is not listed in SHA256SUMS"
	got="$(sha256_of "$tmp/$archive")"
	[ "$got" = "$want" ] || die "checksum mismatch for ${archive} (got ${got}, want ${want})"
	ok "SHA-256 verified"

	if [ "${STOCKY_VERIFY_ATTESTATION:-0}" = 1 ]; then
		have gh || die "STOCKY_VERIFY_ATTESTATION=1 needs the GitHub CLI (gh)"
		gh attestation verify "$tmp/$archive" --repo "$REPO" >/dev/null ||
			die "GitHub build attestation did not verify"
		ok "Build attestation verified"
	fi

	(cd "$tmp" && tar -xzf "$archive") || die "could not unpack ${archive}"
	bin="$tmp/stocky-${version}-${target}/stocky"
	[ -f "$bin" ] || die "archive has no stocky binary"

	mkdir -p "$dir" 2>/dev/null || die "cannot create ${dir}; pass --dir or run with sudo"
	[ -w "$dir" ] || die "cannot write to ${dir}; pass --dir or run with sudo"
	old=""
	if [ -x "$dir/stocky" ]; then
		old="$("$dir/stocky" version 2>/dev/null | awk '{print $2}' || true)"
	fi
	# Same-directory temp file + rename: a running stocky is never half-replaced.
	cp "$bin" "$dir/.stocky.tmp.$$"
	chmod 0755 "$dir/.stocky.tmp.$$"
	mv -f "$dir/.stocky.tmp.$$" "$dir/stocky"

	if [ -n "$old" ] && [ "$old" != "$version" ]; then
		ok "Upgraded stocky ${old} -> ${version}: ${dir}/stocky"
	else
		ok "Installed stocky ${version}: ${dir}/stocky"
	fi

	case ":${PATH:-}:" in
	*":$dir:"*) ;;
	*) warn "${dir} is not on your PATH. Add it, e.g.: export PATH=\"${dir}:\$PATH\"" ;;
	esac
	say ""
	say "Try it:     stocky -o my-machine.png"
	say "Uninstall:  rm ${dir}/stocky"
}

main "$@"
