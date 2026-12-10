#!/usr/bin/env bash
# Serve the demo pages with Go on http://127.0.0.1:8800.
set -euo pipefail
cd "$(dirname "$0")/.."
source sandbox.env
: "${ISSUER_API_URL:?run 02-deploy.sh first}"
: "${PROTECTED_API_URL:?run 02-deploy.sh first}"
export ISSUER_API_URL PROTECTED_API_URL

echo "Online demo (execute-api host, cross-origin calls will NOT work): $DEMO_API_URL/demo/index.html"
echo "Online demo via local virtual domain (recommended):              ${DEMO_ORIGIN:-https://sbox-c.sandbox.local}/demo/index.html"
go run ./cmd/demoserver --addr 127.0.0.1:8800
