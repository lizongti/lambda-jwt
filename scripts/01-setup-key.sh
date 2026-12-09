#!/usr/bin/env bash
# Create the KMS RSA_2048 signing key (plan section 3.1) and derive the JWKS.
set -euo pipefail
cd "$(dirname "$0")/.."
export MSYS2_ARG_CONV_EXCL='*'

PROFILE=aws-3
REGION=ap-east-1
ALIAS=alias/scp-admin-jwt-sandbox

if [ -f sandbox.env ]; then source sandbox.env; fi

if [ -z "${KEY_ID:-}" ]; then
  echo "Creating KMS key $ALIAS in $REGION ..."
  KEY_ID=$(aws kms create-key --profile "$PROFILE" --region "$REGION" \
    --key-spec RSA_2048 --key-usage SIGN_VERIFY \
    --description "SCP admin JWT sandbox signing key" \
    --query KeyMetadata.KeyId --output text)
  aws kms create-alias --profile "$PROFILE" --region "$REGION" \
    --alias-name "$ALIAS" --target-key-id "$KEY_ID"
  echo "KEY_ID=$KEY_ID" > sandbox.env
  echo "PROFILE=$PROFILE" >> sandbox.env
  echo "REGION=$REGION" >> sandbox.env
else
  echo "Reusing KEY_ID=$KEY_ID"
fi

echo "Exporting public key and building JWKS ..."
aws kms get-public-key --profile "$PROFILE" --region "$REGION" \
  --key-id "$KEY_ID" --query PublicKey --output text | tr -d '\r\n' | base64 -d > public.der
MODULUS=$(openssl rsa -pubin -inform DER -in public.der -noout -modulus | cut -d= -f2)
python scripts/make_jwks.py --key-id "$KEY_ID" --modulus "$MODULUS" > jwks.json
echo "jwks.json written:"
cat jwks.json
