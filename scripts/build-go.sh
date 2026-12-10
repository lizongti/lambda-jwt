#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
for TARGET in issuer oidc protected demo; do
  echo "Building $TARGET/bootstrap (linux/arm64) ..."
  CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" \
    -o "$TARGET/bootstrap" "./$TARGET"
done
