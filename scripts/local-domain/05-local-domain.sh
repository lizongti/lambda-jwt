#!/usr/bin/env bash
# Set up local virtual HTTPS domains for the three online APIs (A/B/C).
#   sbox-a.sandbox.local -> issuer API      (online Lambda, unchanged)
#   sbox-b.sandbox.local -> protected API   (online Lambda, unchanged)
#   sbox-c.sandbox.local -> demo API        (online Lambda, unchanged)
# Requires ONE UAC approval to edit the hosts file. Everything else is per-user.
set -euo pipefail
cd "$(dirname "$0")"
export MSYS2_ARG_CONV_EXCL='*'
source ../../sandbox.env
export ISSUER_API_URL PROTECTED_API_URL DEMO_API_URL DEMO_ORIGIN
: "${ISSUER_API_URL:?run 02-deploy.sh first}"
: "${PROTECTED_API_URL:?run 02-deploy.sh first}"
: "${DEMO_API_URL:?run 02-deploy.sh first}"

WIN_DIR=$(cygpath -w "$PWD")

echo "=== 1/6 self-signed CA + SAN certificate ==="
if [ ! -f ca.crt ]; then
  openssl req -x509 -newkey rsa:2048 -days 3650 -nodes \
    -keyout ca.key -out ca.crt -subj "/CN=SCP Sandbox Local CA" 2>/dev/null
fi
if [ ! -f site.crt ]; then
  openssl req -newkey rsa:2048 -nodes -keyout site.key -out site.csr \
    -subj "/CN=sbox-c.sandbox.local" 2>/dev/null
  cat > san.ext <<'EOF'
subjectAltName=DNS:sbox-a.sandbox.local,DNS:sbox-b.sandbox.local,DNS:sbox-c.sandbox.local
extendedKeyUsage=serverAuth
EOF
  openssl x509 -req -in site.csr -CA ca.crt -CAkey ca.key -CAcreateserial \
    -days 825 -out site.crt -extfile san.ext 2>/dev/null
fi
openssl x509 -in site.crt -noout -subject -ext subjectAltName

echo "=== 2/6 upstream mapping ==="
python -c "
import json, os
m = {
  'sbox-a.sandbox.local': os.environ['ISSUER_API_URL'],
  'sbox-b.sandbox.local': os.environ['PROTECTED_API_URL'],
  'sbox-c.sandbox.local': os.environ['DEMO_API_URL'],
}
open('upstreams.json','w').write(json.dumps(m, indent=2))
print(json.dumps(m, indent=2))
"

echo "=== 3/6 build proxy ==="
GOFLAGS=-mod=mod go build -o scp-sandbox-local-proxy.exe proxy.go
ls -l scp-sandbox-local-proxy.exe

echo "=== 4/6 trust CA in CurrentUser\\Root ==="
powershell -NoProfile -Command "
\$c = New-Object System.Security.Cryptography.X509Certificates.X509Certificate2('$WIN_DIR\ca.crt');
\$s = New-Object System.Security.Cryptography.X509Certificates.X509Store('Root','CurrentUser');
\$s.Open('ReadWrite'); \$s.Add(\$c); \$s.Close();
Write-Host ('trusted: ' + \$c.Subject)"
powershell -NoProfile -Command "
Get-ChildItem Cert:\\CurrentUser\\Root | Where-Object { \$_.Subject -like '*SCP Sandbox Local CA*' } | Format-List Subject,Thumbprint,NotAfter"

echo "=== 5/6 hosts entries (UAC prompt: please approve) ==="
powershell -NoProfile -Command "Start-Process powershell -Verb RunAs -Wait \
  -ArgumentList '-NoProfile','-ExecutionPolicy','Bypass','-File','$WIN_DIR\update-hosts.ps1'"
grep 'scp-sandbox-local' /c/Windows/System32/drivers/etc/hosts

echo "=== 6/6 start proxy on 127.0.0.1:443 ==="
if tasklist //FI "IMAGENAME eq scp-sandbox-local-proxy.exe" 2>/dev/null | grep -q scp-sandbox-local-proxy; then
  echo "proxy already running"
else
  nohup ./scp-sandbox-local-proxy.exe upstreams.json site.crt site.key > proxy.log 2>&1 &
  sleep 2
fi
cat proxy.log

echo
echo "Open in the browser:  https://sbox-c.sandbox.local/demo/index.html"
echo "A=$ISSUER_API_URL  B=$PROTECTED_API_URL  C=$DEMO_API_URL"
