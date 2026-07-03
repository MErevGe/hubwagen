#!/usr/bin/env bash
# Cross-compiles hubwagen.exe for Windows (amd64) inside a golang container.
# Run from the repository root; requires Docker.
set -euo pipefail

docker run --rm -v "$(pwd)":/src -w /src golang:1.26 bash -c '
  apt-get update -qq >/dev/null && apt-get install -y -qq gcc-mingw-w64-x86-64 >/dev/null
  CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc GOOS=windows GOARCH=amd64 \
    go build -ldflags "-s -w -H=windowsgui" -o hubwagen.exe ./cmd/hubwagen
'
echo "built hubwagen.exe"
