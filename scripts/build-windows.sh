#!/usr/bin/env bash
# Builds the single-file Windows program. Usage: scripts/build-windows.sh <version>
set -euo pipefail
cd "$(dirname "$0")/.."
version=$1 number=$(sed 's/[^0-9.].*//' <<<"$1")
go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.json --arch amd64 --product-version "$number.0" --file-version "$number.0"
mkdir -p release
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -H=windowsgui -X main.version=$version" -o "release/TekniqPro-$version.exe" .
ls -l "release/TekniqPro-$version.exe"
