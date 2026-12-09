import argparse
import base64
import json

p = argparse.ArgumentParser()
p.add_argument("--key-id", required=True)
p.add_argument("--modulus", required=True, help="RSA modulus as hex (openssl rsa -modulus)")
a = p.parse_args()

n = bytes.fromhex(a.modulus).lstrip(b"\x00")
e = (65537).to_bytes(3, "big")
b64u = lambda b: base64.urlsafe_b64encode(b).rstrip(b"=").decode()

jwks = {
    "keys": [
        {
            "kty": "RSA",
            "kid": a.key_id,
            "use": "sig",
            "alg": "RS256",
            "n": b64u(n),
            "e": b64u(e),
        }
    ]
}
print(json.dumps(jwks, indent=2))
