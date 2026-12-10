#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p dist
for os in windows linux darwin; do
  for arch in amd64 arm64; do
    suffix=""; [[ "$os" != windows ]] || suffix=.exe
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags='-s -w' -o "dist/mcbackup-$os-$arch$suffix" .
  done
done
(cd dist && sha256sum mcbackup-* > SHA256SUMS)
