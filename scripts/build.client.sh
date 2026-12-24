#!/usr/bin/env bash
# Builds the Windows client binaries (cross-compiled from Linux).
set -euo pipefail
cd "$(dirname "$0")/.."

export GO111MODULE=auto
export GOOS=windows
COMMIT="$(git rev-parse HEAD)"

build() {
    echo "Building client for windows/$1..."
    GOARCH="$1" go build -ldflags "-s -w -H=windowsgui -X 'oes/client/config.COMMIT=$COMMIT'" -o "built/windows_$2" oes/client
    }

build 386 i386
build amd64 amd64
build arm64 arm64
echo "Client build finished."
