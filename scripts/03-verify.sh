#!/usr/bin/env bash
# Run the plan's section 7.3 gateway test cases against the sandbox, plus the
# cross-origin assertions for the three-domain shape (A issuer / B protected / C demo).
# CORS is checked by sending Origin: $DEMO_ORIGIN straight to the execute-api hosts:
# the gateway only looks at the Origin header, so the local proxy is not needed here.
set -uo pipefail
cd "$(dirname "$0")/.."
export MSYS2_ARG_CONV_EXCL='*'
source sandbox.env
export ISSUER_API_URL PROTECTED_API_URL DEMO_API_URL DEMO_ORIGIN PUBLIC_ISSUER_URL PUBLIC_PROTECTED_URL
: "${PROTECTED_API_URL:?run 02-deploy.sh first}"
: "${DEMO_API_URL:?run 02-deploy.sh first}"
: "${DEMO_ORIGIN:?run 02-deploy.sh first}"

SVC=payinadmin
API="$PROTECTED_API_URL"
PATH_POST="/api/$SVC/v1/admin-callback-domain"
ORIGIN="$DEMO_ORIGIN"

echo "Minting tokens via KMS Sign ..."
TOKEN=$(python scripts/mint_token.py --key-id "$KEY_ID" --issuer "$ISSUER" --scope scp/payinadmin)
OTHER=$(python scripts/mint_token.py --key-id "$KEY_ID" --issuer "$ISSUER" --scope scp/kycadmin)
EXPIRED=$(python scripts/mint_token.py --key-id "$KEY_ID" --issuer "$ISSUER" --scope scp/payinadmin --expired)
BADAUD=$(python scripts/mint_token.py --key-id "$KEY_ID" --issuer "$ISSUER" --scope scp/payinadmin --aud wrong-audience)
BADISS=$(python scripts/mint_token.py --key-id "$KEY_ID" --issuer "https://evil.example.com/oidc" --scope scp/payinadmin)
TAMPERED=$(python scripts/mint_token.py --key-id "$KEY_ID" --issuer "$ISSUER" --scope scp/payinadmin --tamper)

PASS=0; FAIL=0
: > verify-report.txt
check() { # name expected actual
  local name="$1" expected="$2" actual="$3" verdict
  if [ "$actual" = "$expected" ]; then verdict=PASS; PASS=$((PASS+1)); else verdict=FAIL; FAIL=$((FAIL+1)); fi
  printf '%-52s expect=%-4s actual=%-4s %s\n' "$name" "$expected" "$actual" "$verdict" | tee -a verify-report.txt
}

code() { curl -s -o sandbox-body.json -w "%{http_code}" "$@"; }
acao() { curl -s -D - -o /dev/null "$@" | tr -d '\r' | grep -i '^access-control-allow-origin:' | awk '{print $2}'; }

echo "--- 7.3 a/b/c: token presence, scope ---"
check "a. no token" 401 "$(code -X POST "$API$PATH_POST" -d '{}')"
B_CODE=$(code -X POST "$API$PATH_POST" -H "Authorization: Bearer $TOKEN" -d '{}')
check "b. valid token" 200 "$B_CODE"
python -c "
import json,sys
d=json.load(open('sandbox-body.json'))
c=d.get('claims',{})
print('   echo claims: sub=%s account=%s scope=%s aud=%s' % (c.get('sub'),c.get('account'),c.get('scope'),c.get('aud')))
assert c.get('account')=='sandbox_operator', 'claims not propagated'
" && echo "b2. claims propagated to lambda         PASS" | tee -a verify-report.txt || { echo "b2. claims propagated FAIL" | tee -a verify-report.txt; FAIL=$((FAIL+1)); }
check "c. other-service token (scp/kycadmin)" 403 "$(code -X POST "$API$PATH_POST" -H "Authorization: Bearer $OTHER" -d '{}')"

echo "--- 7.3 d: alias path bypass ---"
for p in live next prev latest; do
  check "d. /$p without token" 401 "$(code -X POST "$API/$p$PATH_POST" -d '{}')"
  check "d. /$p with token" 200 "$(code -X POST "$API/$p$PATH_POST" -H "Authorization: Bearer $TOKEN" -d '{}')"
done

echo "--- 7.3 e: CORS preflight without token (Origin = domain C) ---"
for prefix in "" "/live" "/next" "/prev" "/latest"; do
  H=$(curl -s -D - -o /dev/null -X OPTIONS "$API$prefix/api/$SVC/v1/x" \
      -H "Origin: $ORIGIN" -H "Access-Control-Request-Method: POST" \
      -H "Access-Control-Request-Headers: authorization,content-type")
  PCODE=$(printf '%s' "$H" | head -1 | awk '{print $2}')
  ACAO=$(printf '%s' "$H" | grep -i '^access-control-allow-origin:' | tr -d '\r' | awk '{print $2}')
  # the gateway answers preflight itself with 200, not 204 as the plan's example assumed
  case "$PCODE" in 200|204) PRES=OK;; *) PRES="$PCODE";; esac
  check "e. preflight '${prefix:-/}' status(actual=$PCODE)" OK "$PRES"
  check "e. preflight '${prefix:-/}' allow-origin" "$ORIGIN" "$ACAO"
done

echo "--- 7.3 f/g: expiry, public notify route ---"
check "f. expired token" 401 "$(code -X POST "$API$PATH_POST" -H "Authorization: Bearer $EXPIRED" -d '{}')"
check "g. admin-notify-test without token" 200 "$(code -X POST "$API/api/payinadmin/v1/admin-notify-test" -d '{}')"

echo "--- extra: forgery and issuer/audience confusion ---"
check "h. wrong audience" 401 "$(code -X POST "$API$PATH_POST" -H "Authorization: Bearer $BADAUD" -d '{}')"
check "i. tampered payload" 401 "$(code -X POST "$API$PATH_POST" -H "Authorization: Bearer $TAMPERED" -d '{}')"
check "j. wrong issuer" 401 "$(code -X POST "$API$PATH_POST" -H "Authorization: Bearer $BADISS" -d '{}')"
check "k. discovery document" 200 "$(code "$ISSUER/.well-known/openid-configuration")"
python -c "
import json
d=json.load(open('sandbox-body.json'))
print('   discovery issuer =', d.get('issuer'))
assert d.get('issuer')=='$ISSUER'
" && echo "k2. discovery issuer matches            PASS" | tee -a verify-report.txt || { echo "k2. discovery issuer FAIL" | tee -a verify-report.txt; FAIL=$((FAIL+1)); }
check "l. jwks.json" 200 "$(code "$ISSUER/jwks.json")"
JWKS_DESCRIPTOR=$(python -c "
import json
d=json.load(open('sandbox-body.json', encoding='utf-8'))
assert len(d.get('keys', [])) == 1
k=d['keys'][0]
assert k.get('n') and k.get('e')
print(k.get('kid'), k.get('alg'), k.get('kty'), k.get('use'))
")
check "l2. JWKS matches template-created KMS key" "$KEY_ID RS256 RSA sig" "$JWKS_DESCRIPTOR"

echo "--- cross-origin actual responses (Origin = domain C) ---"
check "m. B 200 actual response ACAO" "$ORIGIN" "$(acao -X POST "$API$PATH_POST" -H "Origin: $ORIGIN" -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{}')"
check "m. B 401 actual response ACAO" "$ORIGIN" "$(acao -X POST "$API$PATH_POST" -H "Origin: $ORIGIN" -H 'Content-Type: application/json' -d '{}')"
check "m. B 403 actual response ACAO" "$ORIGIN" "$(acao -X POST "$API$PATH_POST" -H "Origin: $ORIGIN" -H "Authorization: Bearer $OTHER" -H 'Content-Type: application/json' -d '{}')"
check "m. B public notify ACAO" "$ORIGIN" "$(acao -X POST "$API/api/payinadmin/v1/admin-notify-test" -H "Origin: $ORIGIN" -H 'Content-Type: application/json' -d '{}')"

echo "--- issuer A: preflight and token endpoint CORS ---"
check "n. A preflight /token ACAO" "$ORIGIN" "$(acao -X OPTIONS "$ISSUER_API_URL/token" -H "Origin: $ORIGIN" -H 'Access-Control-Request-Method: POST' -H 'Access-Control-Request-Headers: content-type')"
check "n. A POST /token ACAO" "$ORIGIN" "$(acao -X POST "$ISSUER_API_URL/token" -H "Origin: $ORIGIN" -H 'Content-Type: application/json' -d '{"scope":"scp/payinadmin"}')"

echo "--- demo C: pages and generated config.js ---"
check "o. C /demo/index.html" 200 "$(code "$DEMO_API_URL/demo/index.html")"
check "o. C /demo/app.html" 200 "$(code "$DEMO_API_URL/demo/app.html")"
check "o. C /demo/config.js" 200 "$(code "$DEMO_API_URL/demo/config.js")"
python -c "
import json, os
s = open('sandbox-body.json', encoding='utf-8').read()
cfg = json.loads(s.split('=', 1)[1].strip().rstrip(';'))
want_token = (os.environ.get('PUBLIC_ISSUER_URL') or os.environ['ISSUER_API_URL']) + '/token'
want_api = os.environ.get('PUBLIC_PROTECTED_URL') or os.environ['PROTECTED_API_URL']
print('   config.js =', cfg)
assert cfg['tokenEndpoint'] == want_token, 'tokenEndpoint not pointing at A'
assert cfg['apiUrl'] == want_api, 'apiUrl not pointing at B'
" && echo "o2. config.js points at A and B         PASS" | tee -a verify-report.txt || { echo "o2. config.js points at A and B FAIL" | tee -a verify-report.txt; FAIL=$((FAIL+1)); }
check "o. C has no mint proxy route" 404 "$(code -X POST "$DEMO_API_URL/demo/mint" -d '{}')"

echo
rm -f sandbox-body.json
echo "TOTAL: PASS=$PASS FAIL=$FAIL  (report: verify-report.txt)"
[ "$FAIL" -eq 0 ]
