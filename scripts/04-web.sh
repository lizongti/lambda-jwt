#!/usr/bin/env bash
# Serve the demo pages on http://127.0.0.1:8800 (origin is in the A/B CORS allowlists).
# Online equivalent: run scripts/local-domain/05-local-domain.sh and use https://sbox-c.sandbox.local.
set -euo pipefail
cd "$(dirname "$0")/.."
source sandbox.env
: "${PROTECTED_API_URL:?run 02-deploy.sh first}"
: "${DEMO_API_URL:?run 02-deploy.sh first}"
export ISSUER_API_URL PROTECTED_API_URL

python -c "
import json, os
cfg = {'tokenEndpoint': os.environ['ISSUER_API_URL'] + '/token', 'apiUrl': os.environ['PROTECTED_API_URL']}
open('demo/config.js', 'w').write('window.SANDBOX = ' + json.dumps(cfg) + ';\n')
print('demo/config.js written:', cfg)
"

echo "Online demo (execute-api host, cross-origin calls will NOT work): $DEMO_API_URL/demo/index.html"
echo "Online demo via local virtual domain (recommended):              ${DEMO_ORIGIN:-https://sbox-c.sandbox.local}/demo/index.html"
cd demo
echo "Local demo:  http://127.0.0.1:8800/index.html"
python -m http.server 8800 --bind 127.0.0.1
