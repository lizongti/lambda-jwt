import base64
import json
import urllib.request

import boto3

kms = boto3.client("kms")


def b64u(value):
    return base64.urlsafe_b64encode(value).rstrip(b"=").decode()


def read_tlv(data, offset=0):
    tag = data[offset]
    length = data[offset + 1]
    start = offset + 2
    if length & 0x80:
        octets = length & 0x7F
        if octets == 0 or octets > 4:
            raise ValueError("Unsupported DER length")
        length = int.from_bytes(data[start:start + octets], "big")
        start += octets
    end = start + length
    if end > len(data):
        raise ValueError("Truncated DER value")
    return tag, start, end


def read_integer(data, offset):
    tag, start, end = read_tlv(data, offset)
    if tag != 0x02:
        raise ValueError("Expected DER INTEGER")
    return int.from_bytes(data[start:end], "big"), end


def make_jwks(public_key, key_id):
    tag, spki_start, spki_end = read_tlv(public_key)
    if tag != 0x30 or spki_end != len(public_key):
        raise ValueError("Invalid SubjectPublicKeyInfo")

    tag, _, algorithm_end = read_tlv(public_key, spki_start)
    if tag != 0x30:
        raise ValueError("Invalid AlgorithmIdentifier")

    tag, bits_start, bits_end = read_tlv(public_key, algorithm_end)
    if tag != 0x03 or bits_end != spki_end or public_key[bits_start] != 0:
        raise ValueError("Invalid public-key BIT STRING")

    rsa_key = public_key[bits_start + 1:bits_end]
    tag, rsa_start, rsa_end = read_tlv(rsa_key)
    if tag != 0x30 or rsa_end != len(rsa_key):
        raise ValueError("Invalid RSAPublicKey")

    modulus, exponent_offset = read_integer(rsa_key, rsa_start)
    exponent, final_offset = read_integer(rsa_key, exponent_offset)
    if final_offset != len(rsa_key) or modulus <= 0 or exponent <= 0:
        raise ValueError("Invalid RSA parameters")

    jwks = {
        "keys": [{
            "kty": "RSA",
            "kid": key_id,
            "use": "sig",
            "alg": "RS256",
            "n": b64u(modulus.to_bytes((modulus.bit_length() + 7) // 8, "big")),
            "e": b64u(exponent.to_bytes((exponent.bit_length() + 7) // 8, "big")),
        }]
    }
    return base64.b64encode(json.dumps(jwks, separators=(",", ":")).encode()).decode()


def respond(event, status, data=None, reason=None):
    body = json.dumps({
        "Status": status,
        "Reason": reason or f"See CloudWatch Log Stream: {event.get('RequestId', '')}",
        "PhysicalResourceId": f"jwks-{event['ResourceProperties'].get('KeyId', 'unknown')}",
        "StackId": event["StackId"],
        "RequestId": event["RequestId"],
        "LogicalResourceId": event["LogicalResourceId"],
        "Data": data or {},
    }).encode()
    request = urllib.request.Request(
        event["ResponseURL"], data=body, headers={"Content-Type": ""}, method="PUT"
    )
    with urllib.request.urlopen(request) as response:
        response.read()


def handler(event, context):
    try:
        if event["RequestType"] == "Delete":
            respond(event, "SUCCESS")
            return
        key_id = event["ResourceProperties"]["KeyId"]
        public_key = kms.get_public_key(KeyId=key_id)["PublicKey"]
        respond(event, "SUCCESS", {"JwksB64": make_jwks(public_key, key_id)})
    except Exception as error:
        respond(event, "FAILED", reason=f"{type(error).__name__}: {error}"[:1024])
