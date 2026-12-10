#!/usr/bin/env bash
# Generate once, then reuse the SSM RSA pair; --check validates without writing.
set -euo pipefail
cd "$(dirname "$0")/.."
export MSYS2_ARG_CONV_EXCL='*'
source sandbox.env
SSM_PREFIX=${SSM_PREFIX:-/scp-admin-jwt-sandbox}
go run ./cmd/keygen --profile "$PROFILE" --region "$REGION" --prefix "$SSM_PREFIX" "$@"
