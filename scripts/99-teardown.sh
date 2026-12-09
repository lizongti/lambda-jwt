#!/usr/bin/env bash
# Remove the three sandbox stacks (demo -> protected -> issuer) and schedule the KMS
# key for deletion (7-day window). Local virtual domains are removed separately by
# scripts/local-domain/06-remove-local-domain.sh.
set -euo pipefail
cd "$(dirname "$0")/.."
export MSYS2_ARG_CONV_EXCL='*'
source sandbox.env

for STACK in scp-jwt-demo-sandbox scp-jwt-sandbox scp-jwt-issuer-sandbox; do
  echo "Deleting stack $STACK ..."
  aws cloudformation delete-stack --profile "$PROFILE" --region "$REGION" --stack-name "$STACK"
done
for STACK in scp-jwt-demo-sandbox scp-jwt-sandbox scp-jwt-issuer-sandbox; do
  echo "Waiting for $STACK ..."
  aws cloudformation wait stack-delete-complete --profile "$PROFILE" --region "$REGION" --stack-name "$STACK"
done

for LOG_GROUP in \
  /aws/lambda/scp-sandbox-payinadmin-demo-function \
  /aws/lambda/scp-sandbox-payinadmin-function \
  /aws/lambda/scp-sandbox-issuer-function \
  /aws/lambda/scp-jwt-issuer-sandbox-jwks-generator; do
  echo "Deleting retained log group $LOG_GROUP ..."
  aws logs delete-log-group --profile "$PROFILE" --region "$REGION" \
    --log-group-name "$LOG_GROUP"
done

echo "Scheduling KMS key $KEY_ID for deletion in 7 days ..."
aws kms schedule-key-deletion --profile "$PROFILE" --region "$REGION" \
  --key-id "$KEY_ID" --pending-window-in-days 7

echo "Done. Local files kept for reference: sandbox.env scripts/local-domain/"
