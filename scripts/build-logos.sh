#!/usr/bin/env bash
# Author:      0xWulf <dev@0xwulf.dev>
# Description: Deterministically rasterise official OS SVG logos into RGBA PNGs
#              and emit internal/render/logos/manifest.json inside a digest-pinned
#              Alpine container (rsvg-convert + oxipng).
# Created:     2026-12-07
# Modified:    2026-12-07 (pin rsvg-convert, cairo, oxipng)

set -euo pipefail

# Digest-pinned Alpine 3.24 base image (verified multi-arch manifest digest).
readonly ALPINE_IMAGE="alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf"
# Exact versions of every package that shapes the PNG bytes. Alpine removes
# superseded releases from its stable repos, so after an Alpine update the
# install fails loudly: bump these pins, rerun twice, commit the new PNGs.
readonly APK_PINS="rsvg-convert=2.62.3-r0 cairo=1.18.4-r1 oxipng=9.1.5-r0"
readonly CONTAINER_NAME="sclv11-logos"
readonly MAX_PNG_BYTES=65536
readonly MAX_TOTAL_BYTES=716800

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
SRC_DIR="${REPO_ROOT}/assets/logos/src"
SOURCES_JSON="${REPO_ROOT}/assets/logos/sources.json"
BUILD_PY="${SCRIPT_DIR}/build-logos.py"
OUT_DIR="${REPO_ROOT}/internal/render/logos"

DRY_RUN=0
LOG_DIR="${LOG_DIR:-}"

usage() {
  printf 'Usage: %s [--dry-run] [--log-dir DIR]\n' "$0"
  printf '\nOptions:\n'
  printf '  --dry-run       Show planned container command and source files without writing\n'
  printf '  --log-dir DIR   Also write a timestamped build log under DIR\n'
  printf '  -h, --help      Show this help\n'
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --dry-run)
      DRY_RUN=1
      shift
      ;;
    --log-dir)
      if [ "$#" -lt 2 ]; then
        printf 'error: --log-dir requires a directory argument\n' >&2
        exit 2
      fi
      LOG_DIR="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      printf 'error: unknown argument: %s\n' "$1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

log_file=""
if [ -n "${LOG_DIR}" ]; then
  mkdir -p "${LOG_DIR}"
  log_file="${LOG_DIR}/build-logos-$(date -u +%Y%m%d-%H%M%S).log"
fi

log() {
  local ts
  ts="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  printf '[%s] %s\n' "${ts}" "$*"
  if [ -n "${log_file}" ]; then
    printf '[%s] %s\n' "${ts}" "$*" >> "${log_file}"
  fi
}

for req in "${SOURCES_JSON}" "${BUILD_PY}"; do
  if [ ! -f "${req}" ]; then
    log "ERROR: missing ${req}"
    exit 1
  fi
done

if [ ! -d "${SRC_DIR}" ]; then
  log "ERROR: missing ${SRC_DIR}"
  exit 1
fi

log "repo_root=${REPO_ROOT}"
log "image=${ALPINE_IMAGE}"
log "container=${CONTAINER_NAME}"

if [ "${DRY_RUN}" -eq 1 ]; then
  log "DRY-RUN: would rasterise SVGs from ${SRC_DIR} using ${SOURCES_JSON} into ${OUT_DIR}"
  for svg in "${SRC_DIR}"/*.svg; do
    [ -e "${svg}" ] || continue
    log "DRY-RUN: source $(basename "${svg}") ($(wc -c < "${svg}") bytes)"
  done
  log "DRY-RUN: would invoke docker run --rm --name ${CONTAINER_NAME} ${ALPINE_IMAGE}"
  exit 0
fi

if ! command -v docker >/dev/null 2>&1; then
  log "ERROR: docker is required to run the pinned rasteriser container"
  exit 1
fi

mkdir -p "${OUT_DIR}"
UID_GID="$(id -u):$(id -g)"

docker run --rm \
  --name "${CONTAINER_NAME}" \
  -e "HOST_UID_GID=${UID_GID}" \
  -e "APK_PINS=${APK_PINS}" \
  -e "MAX_PNG_BYTES=${MAX_PNG_BYTES}" \
  -e "MAX_TOTAL_BYTES=${MAX_TOTAL_BYTES}" \
  -v "${SRC_DIR}:/src:ro" \
  -v "${SOURCES_JSON}:/sources.json:ro" \
  -v "${BUILD_PY}:/build.py:ro" \
  -v "${OUT_DIR}:/out:rw" \
  "${ALPINE_IMAGE}" \
  sh -eu -c 'apk add --no-cache ${APK_PINS} python3 >/dev/null; python3 /build.py; chown -R "${HOST_UID_GID}" /out'

log "build-logos.sh completed cleanly"
