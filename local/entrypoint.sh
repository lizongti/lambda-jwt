#!/bin/sh
set -eu

CERT_DIR=${CERT_DIR:-/certs}
mkdir -p "$CERT_DIR"

: "${ISSUER_API_URL:?set ISSUER_API_URL in sandbox.env}"
: "${PROTECTED_API_URL:?set PROTECTED_API_URL in sandbox.env}"
: "${DEMO_API_URL:?set DEMO_API_URL in sandbox.env}"

echo "=== self-signed CA + SAN certificate ==="
if [ ! -f "$CERT_DIR/ca.crt" ]; then
  openssl req -x509 -newkey rsa:2048 -days 3650 -nodes \
    -keyout "$CERT_DIR/ca.key" -out "$CERT_DIR/ca.crt" \
    -subj "/CN=SCP Sandbox Local CA" 2>/dev/null
fi
if [ ! -f "$CERT_DIR/site.crt" ]; then
  openssl req -newkey rsa:2048 -nodes \
    -keyout "$CERT_DIR/site.key" -out "$CERT_DIR/site.csr" \
    -subj "/CN=sbox-c.sandbox.local" 2>/dev/null
  cat > "$CERT_DIR/san.ext" <<'EOF'
subjectAltName=DNS:sbox-a.sandbox.local,DNS:sbox-b.sandbox.local,DNS:sbox-c.sandbox.local
extendedKeyUsage=serverAuth
EOF
  openssl x509 -req -in "$CERT_DIR/site.csr" \
    -CA "$CERT_DIR/ca.crt" -CAkey "$CERT_DIR/ca.key" -CAcreateserial \
    -days 825 -out "$CERT_DIR/site.crt" -extfile "$CERT_DIR/san.ext" 2>/dev/null
fi
openssl x509 -in "$CERT_DIR/site.crt" -noout -subject -ext subjectAltName

echo "=== upstream mapping ==="
cat > /app/upstreams.json <<EOF
{
  "sbox-a.sandbox.local": "$ISSUER_API_URL",
  "sbox-b.sandbox.local": "$PROTECTED_API_URL",
  "sbox-c.sandbox.local": "$DEMO_API_URL"
}
EOF
cat /app/upstreams.json

echo "=== starting TLS reverse proxy ==="
exec /app/proxy /app/upstreams.json "$CERT_DIR/site.crt" "$CERT_DIR/site.key"
