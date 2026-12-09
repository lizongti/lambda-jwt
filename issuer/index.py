import base64, json, os, time, uuid
import boto3

kms = boto3.client("kms")

def b64u(b):
    return base64.urlsafe_b64encode(b).rstrip(b"=").decode()

def resp(status, body):
    return {"statusCode": status,
            "headers": {"Content-Type": "application/json"},
            "body": body}

def mint(issuer, scope, account, lifetime):
    now = int(time.time())
    header = {"alg": "RS256", "typ": "JWT", "kid": os.environ["KMS_KEY_ID"]}
    payload = {
        "iss": issuer,
        "aud": "scp-admin",
        "sub": "sandbox-user-sk",
        "account": account,
        "scope": scope,
        "iat": now - 30,
        "nbf": now - 30,
        "exp": now + lifetime,
        "jti": str(uuid.uuid4()),
    }
    signing_input = (
        b64u(json.dumps(header, separators=(",", ":")).encode())
        + "."
        + b64u(json.dumps(payload, separators=(",", ":")).encode())
    )
    sig = kms.sign(
        KeyId=os.environ["KMS_KEY_ID"],
        Message=signing_input.encode(),
        MessageType="RAW",
        SigningAlgorithm="RSASSA_PKCS1_V1_5_SHA_256",
    )["Signature"]
    return signing_input + "." + b64u(sig), payload

def handler(event, context):
    rc = event.get("requestContext", {})
    path = event.get("rawPath", "")
    domain = rc.get("domainName", "")
    issuer = "https://" + domain + "/oidc"

    if path == "/oidc/.well-known/openid-configuration":
        return resp(200, json.dumps({
            "issuer": issuer,
            "jwks_uri": issuer + "/jwks.json",
            "id_token_signing_alg_values_supported": ["RS256"],
        }))
    if path == "/oidc/jwks.json":
        return resp(200, base64.b64decode(os.environ["JWKS_B64"]).decode())

    if path == "/token":
        body = {}
        if event.get("body"):
            body = json.loads(event["body"])
        if rc.get("http", {}).get("method") == "GET":
            body = event.get("queryStringParameters") or {}
        scope = body.get("scope", "scp/payinadmin")
        account = body.get("account", "sandbox_operator")
        lifetime = min(max(int(body.get("lifetime", 900)), 60), 900)
        if not scope.startswith("scp/"):
            return resp(400, json.dumps({"error": "scope must be scp/<component>"}))
        token, payload = mint(issuer, scope, account, lifetime)
        return resp(200, json.dumps({
            "token": token,
            "tokenType": "Bearer",
            "expiresIn": lifetime,
            "expiresAt": payload["exp"],
            "scope": scope,
            "account": account,
        }))

    return resp(404, json.dumps({"error": "not found", "path": path}))
