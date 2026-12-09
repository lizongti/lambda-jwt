#!/usr/bin/env bash
# Deploy three independent stacks: issuer (A) -> protected (B) -> demo (C).
# The browser origin used for cross-origin calls is DEMO_ORIGIN (the local virtual
# domain mapped by scripts/local-domain/05-local-domain.sh), because execute-api origins get no CORS headers.
set -euo pipefail
cd "$(dirname "$0")/.."
export MSYS2_ARG_CONV_EXCL='*'
source sandbox.env

DEMO_ORIGIN=${DEMO_ORIGIN:-https://sbox-c.sandbox.local}
BUCKET=scp-jwt-sandbox-artifacts-255491288557

if ! aws s3api head-bucket --profile "$PROFILE" --region "$REGION" --bucket "$BUCKET" >/dev/null 2>&1; then
  echo "Creating artifact bucket $BUCKET ..."
  aws s3api create-bucket --profile "$PROFILE" --region "$REGION" --bucket "$BUCKET" \
    --create-bucket-configuration "LocationConstraint=$REGION"
fi

echo "Packaging issuer template (issuer/ -> S3) ..."
aws cloudformation package --profile "$PROFILE" --region "$REGION" \
  --template-file issuer/template.yaml --s3-bucket "$BUCKET" \
  --output-template-file issuer.packaged.yaml >/dev/null

echo "Step 1/3: deploy issuer stack scp-jwt-issuer-sandbox (domain A) ..."
aws cloudformation deploy --profile "$PROFILE" --region "$REGION" \
  --stack-name scp-jwt-issuer-sandbox --template-file issuer.packaged.yaml \
  --capabilities CAPABILITY_IAM \
  --parameter-overrides "DemoOrigin=$DEMO_ORIGIN"

KEY_ID=$(aws cloudformation describe-stacks --profile "$PROFILE" --region "$REGION" \
  --stack-name scp-jwt-issuer-sandbox \
  --query "Stacks[0].Outputs[?OutputKey=='SigningKeyId'].OutputValue" --output text)
ISSUER=$(aws cloudformation describe-stacks --profile "$PROFILE" --region "$REGION" \
  --stack-name scp-jwt-issuer-sandbox \
  --query "Stacks[0].Outputs[?OutputKey=='Issuer'].OutputValue" --output text)
ISSUER_API_URL=${ISSUER%/oidc}

echo "Waiting for discovery endpoint $ISSUER/.well-known/openid-configuration ..."
for i in $(seq 1 30); do
  C=$(curl -s -o /dev/null -w "%{http_code}" "$ISSUER/.well-known/openid-configuration" || true)
  [ "$C" = "200" ] && break
  [ "$i" = "30" ] && { echo "discovery endpoint not ready (last=$C)"; exit 1; }
  sleep 5
done
curl -s "$ISSUER/.well-known/openid-configuration"; echo

echo "Packaging protected template (protected/ -> S3) ..."
aws cloudformation package --profile "$PROFILE" --region "$REGION" \
  --template-file protected/template.yaml --s3-bucket "$BUCKET" \
  --output-template-file protected.packaged.yaml >/dev/null

echo "Step 2/3: deploy protected stack scp-jwt-sandbox (domain B) ..."
aws cloudformation deploy --profile "$PROFILE" --region "$REGION" \
  --stack-name scp-jwt-sandbox --template-file protected.packaged.yaml \
  --capabilities CAPABILITY_IAM \
  --parameter-overrides Component=payinadmin "JwtIssuer=$ISSUER" "DemoOrigin=$DEMO_ORIGIN"

PROTECTED_API_URL=$(aws cloudformation describe-stacks --profile "$PROFILE" --region "$REGION" \
  --stack-name scp-jwt-sandbox \
  --query "Stacks[0].Outputs[?OutputKey=='HttpApiUrl'].OutputValue" --output text)

# Addresses written into the browser-facing config.js. Defaults keep the execute-api
# hosts; set PUBLIC_* to the virtual domains so the page uses A/B/C hostnames too.
PUBLIC_ISSUER_URL=${PUBLIC_ISSUER_URL:-$ISSUER_API_URL}
PUBLIC_PROTECTED_URL=${PUBLIC_PROTECTED_URL:-$PROTECTED_API_URL}

echo "Packaging demo template (demo/ -> S3) ..."
aws cloudformation package --profile "$PROFILE" --region "$REGION" \
  --template-file demo/template.yaml --s3-bucket "$BUCKET" \
  --output-template-file demo.packaged.yaml >/dev/null

echo "Step 3/3: deploy demo stack scp-jwt-demo-sandbox (domain C) ..."
aws cloudformation deploy --profile "$PROFILE" --region "$REGION" \
  --stack-name scp-jwt-demo-sandbox --template-file demo.packaged.yaml \
  --capabilities CAPABILITY_IAM \
  --parameter-overrides Component=payinadmin \
    "ProtectedApiUrl=$PUBLIC_PROTECTED_URL" "IssuerApiUrl=$PUBLIC_ISSUER_URL"

DEMO_API_URL=$(aws cloudformation describe-stacks --profile "$PROFILE" --region "$REGION" \
  --stack-name scp-jwt-demo-sandbox \
  --query "Stacks[0].Outputs[?OutputKey=='DemoApiUrl'].OutputValue" --output text)

grep -v -E '^(KEY_ID|API_URL|PROTECTED_API_URL|DEMO_API_URL|DEMO_ORIGIN|ISSUER|ISSUER_API_URL|PUBLIC_ISSUER_URL|PUBLIC_PROTECTED_URL|BUCKET)=' sandbox.env > sandbox.env.tmp || true
mv sandbox.env.tmp sandbox.env
{
  echo "KEY_ID=$KEY_ID"
  echo "ISSUER_API_URL=$ISSUER_API_URL"
  echo "ISSUER=$ISSUER"
  echo "PROTECTED_API_URL=$PROTECTED_API_URL"
  echo "DEMO_API_URL=$DEMO_API_URL"
  echo "DEMO_ORIGIN=$DEMO_ORIGIN"
  echo "PUBLIC_ISSUER_URL=$PUBLIC_ISSUER_URL"
  echo "PUBLIC_PROTECTED_URL=$PUBLIC_PROTECTED_URL"
  echo "BUCKET=$BUCKET"
} >> sandbox.env

# Changing only CorsConfiguration never produces a new API deployment, so the running
# stage keeps serving the old CORS snapshot (verified 2026-12-09 with a MaxAge probe).
# Force one explicit deployment per API, then hand the stage back to auto-deploy.
refresh_stage() { # api-url label
  local url="$1" label="$2" host api_id
  host=${url#https://}
  api_id=${host%%.*}
  echo "Refreshing $label stage deployment (api-id $api_id) ..."
  aws apigatewayv2 update-stage --profile "$PROFILE" --region "$REGION" \
    --api-id "$api_id" --stage-name '$default' --no-auto-deploy >/dev/null
  aws apigatewayv2 create-deployment --profile "$PROFILE" --region "$REGION" \
    --api-id "$api_id" --stage-name '$default' --description "cors refresh" \
    --query 'DeploymentId' --output text
  aws apigatewayv2 update-stage --profile "$PROFILE" --region "$REGION" \
    --api-id "$api_id" --stage-name '$default' --auto-deploy >/dev/null
}
refresh_stage "$ISSUER_API_URL" "A/issuer"
refresh_stage "$PROTECTED_API_URL" "B/protected"
refresh_stage "$DEMO_API_URL" "C/demo"
sleep 5

echo
echo "Issuer (A):      $ISSUER_API_URL"
echo "Protected (B):   $PROTECTED_API_URL"
echo "Demo (C):        $DEMO_API_URL/demo/index.html"
echo "Browser origin:  $DEMO_ORIGIN  (run scripts/local-domain/05-local-domain.sh, then open $DEMO_ORIGIN/demo/index.html)"
