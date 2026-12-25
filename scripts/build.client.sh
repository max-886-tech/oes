#!/usr/bin/env bash
# Builds the Windows client binaries (cross-compiled from Linux/Debian).
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

# --- Preconditions ---------------------------------------------------------
command -v go >/dev/null || { echo "error: go not found in PATH" >&2; exit 1; }
[[ -f go.mod ]] || { echo "error: go.mod not found in $ROOT" >&2; exit 1; }
[[ -d client ]] || { echo "error: client package not found in $ROOT" >&2; exit 1; }

# --- Version metadata ------------------------------------------------------
COMMIT="$(git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)"
VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo "$COMMIT")}"

OUT_DIR="${ROOT}/built"
mkdir -p "$OUT_DIR"

# --- Cross-compile environment --------------------------------------------
export GO111MODULE=on
export GOFLAGS="-mod=readonly"
export CGO_ENABLED=0
export GOOS=windows

# -s -w         : strip symbol + DWARF tables (smaller exe)
# -H=windowsgui : no console window on launch
# -X ...COMMIT  : inject commit into merged core package
LDFLAGS="-s -w -H=windowsgui -X 'oes/client/core.COMMIT=${COMMIT}'"

build() {
    local arch="$1" suffix="$2"
    local out="${OUT_DIR}/client_windows_${suffix}.exe"
    echo "==> building ${out} (GOOS=windows GOARCH=${arch})"
    GOARCH="$arch" go build \
        -trimpath \
        -buildvcs=false \
        -ldflags "${LDFLAGS}" \
        -o "$out" \
        ./client
    local size
    size="$(stat -c '%s' "$out" 2>/dev/null || stat -f '%z' "$out")"
    echo "    ok (${size} bytes)"
}

build 386   i386
build amd64 amd64
build arm64 arm64

echo
echo "Client build finished (COMMIT=${COMMIT}, VERSION=${VERSION}):"
ls -lh "${OUT_DIR}"/client_windows_*.exe