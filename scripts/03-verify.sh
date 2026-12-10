#!/usr/bin/env bash
# Run the complete three-domain gateway and browser-configuration regression in Go.
set -euo pipefail
cd "$(dirname "$0")/.."
export MSYS2_ARG_CONV_EXCL='*'
source sandbox.env
export PROFILE REGION SSM_PREFIX ISSUER_API_URL ISSUER PROTECTED_API_URL DEMO_API_URL
export DEMO_ORIGIN PUBLIC_ISSUER_URL PUBLIC_PROTECTED_URL
: "${PROTECTED_API_URL:?run 02-deploy.sh first}"
: "${DEMO_API_URL:?run 02-deploy.sh first}"
: "${DEMO_ORIGIN:?run 02-deploy.sh first}"
: "${SSM_PREFIX:?run 01-setup-key.sh first}"
go run ./cmd/verify --prefix "$SSM_PREFIX"
