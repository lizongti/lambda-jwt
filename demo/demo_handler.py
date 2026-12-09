import json
import os

BASE = os.path.dirname(os.path.abspath(__file__))
ISSUER_API_URL = os.environ["ISSUER_API_URL"].rstrip("/")
PROTECTED_API_URL = os.environ["PROTECTED_API_URL"].rstrip("/")


def _file(name):
    with open(os.path.join(BASE, name), encoding="utf-8") as f:
        return f.read()


def _resp(status, ctype, body):
    return {"statusCode": status, "headers": {"Content-Type": ctype}, "body": body}


def handler(event, context):
    path = event.get("rawPath", "/")

    if path in ("/demo", "/demo/", "/demo/index.html"):
        return _resp(200, "text/html; charset=utf-8", _file("index.html"))
    if path == "/demo/app.html":
        return _resp(200, "text/html; charset=utf-8", _file("app.html"))
    if path == "/demo/config.js":
        cfg = {
            "tokenEndpoint": ISSUER_API_URL + "/token",
            "apiUrl": PROTECTED_API_URL,
        }
        return _resp(200, "application/javascript; charset=utf-8",
                     "window.SANDBOX = " + json.dumps(cfg) + ";\n")

    return _resp(404, "application/json", json.dumps({"error": "not found", "path": path}))
