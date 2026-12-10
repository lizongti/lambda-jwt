#!/usr/bin/env bash
# Remove the three stacks, current SSM parameters and retained log groups.
# The former application KMS key is a migration leftover and is never deleted here.
set -euo pipefail
cd "$(dirname "$0")/.."
export MSYS2_ARG_CONV_EXCL='*'
source sandbox.env
SSM_PREFIX=${SSM_PREFIX:-/scp-admin-jwt-sandbox}

for STACK in scp-jwt-demo-sandbox scp-jwt-sandbox scp-jwt-issuer-sandbox; do
  if aws cloudformation describe-stacks --profile "$PROFILE" --region "$REGION" --stack-name "$STACK" >/dev/null 2>&1; then
    echo "Deleting stack $STACK ..."
    aws cloudformation delete-stack --profile "$PROFILE" --region "$REGION" --stack-name "$STACK"
  else
    echo "Stack $STACK is already absent; skipping."
  fi
done
for STACK in scp-jwt-demo-sandbox scp-jwt-sandbox scp-jwt-issuer-sandbox; do
  if aws cloudformation describe-stacks --profile "$PROFILE" --region "$REGION" --stack-name "$STACK" >/dev/null 2>&1; then
    echo "Waiting for $STACK ..."
    aws cloudformation wait stack-delete-complete --profile "$PROFILE" --region "$REGION" --stack-name "$STACK"
  fi
done

EXISTING_PARAMETERS=$(aws ssm get-parameters --profile "$PROFILE" --region "$REGION" \
  --names "$SSM_PREFIX/private-key" "$SSM_PREFIX/jwks" --query 'Parameters[].Name' --output text)
if [ -n "$EXISTING_PARAMETERS" ] && [ "$EXISTING_PARAMETERS" != "None" ]; then
  # shellcheck disable=SC2086 # AWS CLI text output is a whitespace-separated list of names.
  aws ssm delete-parameters --profile "$PROFILE" --region "$REGION" --names $EXISTING_PARAMETERS
else
  echo "SSM parameters are already absent; skipping."
fi

for LOG_GROUP in \
  /aws/lambda/scp-sandbox-payinadmin-demo-function \
  /aws/lambda/scp-sandbox-payinadmin-function \
  /aws/lambda/scp-sandbox-issuer-function \
  /aws/lambda/scp-sandbox-oidc-function \
  /aws/lambda/scp-jwt-issuer-sandbox-jwks-generator; do
  echo "Deleting retained log group $LOG_GROUP if present ..."
  aws logs delete-log-group --profile "$PROFILE" --region "$REGION" \
    --log-group-name "$LOG_GROUP" 2>/dev/null || true
done

echo "Done. Any former KMS SigningKey remains untouched as a Retain migration leftover."
