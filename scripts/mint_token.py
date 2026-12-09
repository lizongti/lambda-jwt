"""Mint an RS256 JWT signed by KMS, following plan section 2.1.

Uses the aws CLI (no boto3 dependency). Prints the compact JWT on stdout.
"""
import argparse
import base64
import json
import os
import subprocess
import sys
import tempfile
import time
import uuid

b64u = lambda b: base64.urlsafe_b64encode(b).rstrip(b"=").decode()


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--key-id", required=True)
    p.add_argument("--issuer", required=True)
    p.add_argument("--scope", default="scp/payinadmin")
    p.add_argument("--aud", default="scp-admin")
    p.add_argument("--sub", default="sandbox-user-sk")
    p.add_argument("--account", default="sandbox_operator")
    p.add_argument("--lifetime", type=int, default=900)
    p.add_argument("--profile", default="aws-3")
    p.add_argument("--region", default="ap-east-1")
    p.add_argument("--expired", action="store_true", help="mint an already-expired token")
    p.add_argument("--tamper", action="store_true", help="modify payload after signing (forgery test)")
    p.add_argument("--no-clock-skew", action="store_true", help="do not backdate iat/nbf by 30s")
    a = p.parse_args()

    now = int(time.time())
    if a.expired:
        now -= a.lifetime + 120
    skew = 0 if a.no_clock_skew else 30

    header = {"alg": "RS256", "typ": "JWT", "kid": a.key_id}
    payload = {
        "iss": a.issuer,
        "aud": a.aud,
        "sub": a.sub,
        "account": a.account,
        "scope": a.scope,
        "iat": now - skew,
        "nbf": now - skew,
        "exp": now + a.lifetime,
        "jti": str(uuid.uuid4()),
    }

    signing_input = (
        b64u(json.dumps(header, separators=(",", ":")).encode())
        + "."
        + b64u(json.dumps(payload, separators=(",", ":")).encode())
    )

    fd, msg_path = tempfile.mkstemp(prefix="jwt-msg-", dir=os.path.dirname(os.path.abspath(__file__)))
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(signing_input.encode())
        env = dict(os.environ, MSYS2_ARG_CONV_EXCL="*")
        out = subprocess.run(
            [
                "aws", "kms", "sign",
                "--profile", a.profile,
                "--region", a.region,
                "--key-id", a.key_id,
                "--message", "fileb://" + msg_path.replace("\\", "/"),
                "--message-type", "RAW",
                "--signing-algorithm", "RSASSA_PKCS1_V1_5_SHA_256",
                "--query", "Signature",
                "--output", "text",
            ],
            check=True, capture_output=True, text=True, env=env,
        )
        signature = base64.b64decode(out.stdout.strip())
    finally:
        os.unlink(msg_path)

    token = signing_input + "." + b64u(signature)

    if a.tamper:
        h, pl, sig = token.split(".")
        payload["account"] = "forged_admin"
        payload["scope"] = "scp/payinadmin scp/kycadmin"
        token = h + "." + b64u(json.dumps(payload, separators=(",", ":")).encode()) + "." + sig

    print(token)


if __name__ == "__main__":
    sys.exit(main())
