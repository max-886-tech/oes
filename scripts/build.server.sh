#!/usr/bin/env bash
# Builds the Linux server binaries (for Debian).
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

# --- Preconditions ---------------------------------------------------------
command -v go >/dev/null || { echo "error: go not found in PATH" >&2; exit 1; }
[[ -f go.mod ]] || { echo "error: go.mod not found in $ROOT" >&2; exit 1; }
[[ -d server ]] || { echo "error: server package not found in $ROOT" >&2; exit 1; }

# --- Version metadata ------------------------------------------------------
# Must match the client build script: server compares this value against the
# COMMIT baked into the client, so both must use the same format.
COMMIT="$(git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)"
VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo "$COMMIT")}"

OUT_DIR="${ROOT}/releases"
mkdir -p "$OUT_DIR"

# --- Cross-compile environment --------------------------------------------
export GO111MODULE=on
export GOFLAGS="-mod=readonly"
export CGO_ENABLED=0
export GOOS=linux

# -s -w            : strip symbol + DWARF tables
# -tags=jsoniter   : use json-iterator as the JSON backend (utils.JSON)
# -X ...common.COMMIT : inject commit into merged common package
LDFLAGS="-s -w -X 'oes/server/common.COMMIT=${COMMIT}'"

build() {
    local arch="$1" suffix="$2"
    local out="${OUT_DIR}/server_linux_${suffix}"
    echo "==> building ${out} (GOOS=linux GOARCH=${arch})"
    GOARCH="$arch" go build \
        -trimpath \
        -buildvcs=false \
        -tags=jsoniter \
        -ldflags "${LDFLAGS}" \
        -o "$out" \
        ./server
    local size
    size="$(stat -c '%s' "$out" 2>/dev/null || stat -f '%z' "$out")"
    echo "    ok (${size} bytes)"
}

build 386   i386
build amd64 amd64
build arm   arm
build arm64 arm64

echo
echo "Server build finished (COMMIT=${COMMIT}, VERSION=${VERSION}):"
ls -lh "${OUT_DIR}"/server_linux_*