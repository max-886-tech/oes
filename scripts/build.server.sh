#!/usr/bin/env bash
# Builds the Windows server binaries (cross-compiled from Linux).
set -euo pipefail
cd "$(dirname "$0")/.."

export GO111MODULE=auto
export GOOS=windows
COMMIT="$(git rev-parse HEAD)"

build() {
    echo "Building server for windows/$1..."
    GOARCH="$1" go build -ldflags "-s -w -X 'oes/server/config.COMMIT=$COMMIT'" -tags=jsoniter -o "releases/server_windows_$2.exe" oes/server
}

build 386 i386
build amd64 amd64
build arm64 arm64
echo "Server build finished."
