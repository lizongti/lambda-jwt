import json, os, uuid

def resp(status, body):
    return {"statusCode": status,
            "headers": {"Content-Type": "application/json"},
            "body": body}

def handler(event, context):
    rc = event.get("requestContext", {})
    path = event.get("rawPath", "")

    if path == "/api/payinadmin/v1/admin-notify-test":
        print("admin-notify-test hit (no auth)")
        return resp(200, json.dumps({"code": 0, "message": "success"}))

    claims = (rc.get("authorizer") or {}).get("jwt", {}).get("claims", {})
    return resp(200, json.dumps({
        "echo": True,
        "component": os.environ.get("COMPONENT"),
        "routeKey": rc.get("routeKey"),
        "rawPath": path,
        "requestId": uuid.uuid4().hex[:8],
        "claims": claims,
    }))
