"""Exercise exact-byte authentication and durable inbound Webhook admission."""

import base64
import hashlib
import hmac
import json
import os
import time
import urllib.error
import urllib.request
from concurrent.futures import FIRST_COMPLETED, ThreadPoolExecutor, wait

from management_acceptance import bearer, call_tool, token_request
from sample_fixtures import api_draft


def check_scoped_receipts(a, admin, caller, endpoint, other, records):
    clients = "/manage/admin/management-clients"
    client = admin.post(
        a.console,
        clients,
        {
            "name": "Webhook observer",
            "enabled": True,
            "allow_mcp": True,
            "allow_rest": True,
            "scopes": ["inbound:read"],
            "requests_per_minute": 120,
            "allowed_cidrs": [],
        },
        201,
    )
    credential = admin.post(a.console, clients + "/" + client["id"] + "/credentials", {}, 201)
    args = (caller, a.management, client["client_id"], credential["client_secret"])
    token = token_request(*args, resource=a.management + "/mcp")["access_token"]
    rest = bearer(token_request(*args, resource=a.management + "/v1")["access_token"])
    root = "/v1/webhooks/inbound-endpoints"

    def assign(grants):
        admin.json(
            a.console,
            "/manage/admin/resource-permissions",
            method="PUT",
            status=204,
            payload={
                "actor_type": "management_client",
                "actor_key": client["id"],
                "permissions": grants,
            },
        )

    def get(path="", status=200):
        return caller.json(a.management, root + path, headers=rest, status=status)

    path = "/" + endpoint + "/receipts"
    assert get() == []
    get(path, 403)
    call_tool(
        caller,
        a.management,
        token,
        "list_inbound_receipts",
        {"id": endpoint},
        error="ACCESS_DENIED",
    )
    assign(
        [{"resource_kind": "inbound_endpoint", "resource_id": endpoint, "scope": "inbound:read"}]
    )
    listing = get()
    assert [item["id"] for item in listing] == [endpoint]
    assert "whsec_" not in json.dumps(listing) and "ciphertext" not in json.dumps(listing)
    assert get(path) == records
    assert (
        call_tool(caller, a.management, token, "list_inbound_receipts", {"id": endpoint})["items"]
        == records
    )
    assert call_tool(caller, a.management, token, "list_inbound_endpoints")["items"] == listing
    get("/" + other + "/receipts", 403)
    get("/" + endpoint + "/bundle", 403)
    assign([])
    get(path, 403)
    call_tool(
        caller,
        a.management,
        token,
        "list_inbound_receipts",
        {"id": endpoint},
        error="ACCESS_DENIED",
    )


def check_inbound_webhook(a):
    admin, _, caller = a.setup()
    spec, service, _, _ = a.add_api(admin, service_identifier="signed-inbound")
    prefix = "/manage/admin"
    admin.post(a.console, prefix + "/apis", api_draft(dict(spec, inbound_webhook={})), 400)
    admin.post(a.console, prefix + "/apis", dict(spec, path="/api/webhooks/reserved"), 400)
    admin.send(a.console, prefix + "/services/" + service["id"] + "/webhook-profiles", status=404)
    endpoints = prefix + "/webhooks/inbound-endpoints"
    schema = a.object_schema({"event": {"type": "string"}}, "event")
    body = {"format": "json", "body": schema, "body_required": True}

    def endpoint(mode):
        draft = {
            "key": mode,
            "name": mode,
            "service_id": service["id"],
            "path": "/api/webhooks/" + mode,
            "service_path": "/inbound-webhooks",
            "request_mode": mode,
            "public_request": body
            if mode != "passthrough"
            else {"format": "json", "body_required": True},
            "service_request": body if mode == "transform" else {"format": "json"},
            "bindings": [a.binding("body.event", "public", ref="body.event")]
            if mode == "transform"
            else [],
            "tolerance_seconds": 60,
            "retention_seconds": 3600,
            "max_body_bytes": 2048,
            "timeout_ms": 10000,
            "rate_per_minute": 0,
        }
        api = admin.post(a.console, endpoints, draft, 201)
        return api, draft["path"], endpoints + "/" + api["id"]

    api, path, url = endpoint("transform")
    credentials = url + "/credentials"

    def activate(secret, overlap=0, root=credentials):
        key = admin.post(
            a.console, root, {"secret": "whsec_" + base64.b64encode(secret).decode()}, 201
        )
        admin.post(a.console, root + "/" + key["id"] + "/activate", {"grace_seconds": overlap}, 204)
        return key

    old = os.urandom(32)
    old_key = activate(old)
    release = admin.post(a.console, url + "/publish", {"generation": 1})

    def loaded():
        status = admin.json(a.console, prefix + "/gateway-status")
        assert status["generation"] == release["generation"]

    a.eventually(loaded)
    payload = b'{ "event": "ok" }\n'

    def deliver(event_id, key, expected, raw=payload, signed=None, timestamp=None):
        stamp = str(int(time.time() if timestamp is None else timestamp))
        digest = hmac.digest(
            key,
            f"{event_id}.{stamp}.".encode() + (raw if signed is None else signed),
            hashlib.sha256,
        )
        headers = {
            "Webhook-Id": event_id,
            "Webhook-Timestamp": stamp,
            "Webhook-Signature": "v1," + base64.b64encode(digest).decode(),
            "Content-Type": "application/json",
        }
        request = urllib.request.Request(a.public + path, data=raw, headers=headers, method="POST")
        try:
            response = a.Browser().opener.open(request, timeout=15)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            raw_response = response.read()
            if expected is not None:
                assert response.status == expected, (response.status, expected, raw_response)
            return response.status, json.loads(raw_response) if raw_response else None

    deliver("original", old, 401, signed=b'{"event":"ok"}')
    deliver("stale", old, 401, timestamp=time.time() - 90)
    deliver("malformed", old, 400, raw=b"{")
    deliver("oversized", old, 413, raw=b"x" * 2049)
    assert admin.json(a.console, url + "/receipts") == []
    deliver("original", old, 204)
    deliver("original", old, 204)
    deliver("original", old, 409, raw=b'{"event":"changed"}')

    def release_service_fixture(host, expected):
        a.compose(
            "exec",
            "-T",
            "fixture",
            "python",
            "-c",
            """import http.client
import sys

connection = http.client.HTTPConnection(sys.argv[1], 8080, timeout=3)
try:
    connection.request('POST', '/inbound-webhook-control/release', body=b'')
    with connection.getresponse() as response:
        assert response.status == int(sys.argv[2]), response.status
finally:
    connection.close()
""",
            host,
            str(expected),
        )

    release_service_fixture("fixture", 404)
    with ThreadPoolExecutor(2) as executor:
        attempts = [
            executor.submit(deliver, "single-admission", old, None, b'{"event":"latch"}')
            for _ in range(2)
        ]
        try:
            completed, pending = wait(attempts, timeout=6, return_when=FIRST_COMPLETED)
            assert len(completed) == 1 and len(pending) == 1
            status, error = next(iter(completed)).result()
            assert status == 503 and error["code"] == "WEBHOOK_EVENT_PENDING", (status, error)
        finally:
            release_service_fixture("127.0.0.1", 204)
        assert next(iter(pending)).result() == (204, None)
    unknown = b'{"event":"unknown"}'
    deliver("unknown", old, 504, raw=unknown)
    deliver("unknown", old, 503, raw=unknown)
    a.sql(
        "UPDATE gateway.inbound_receipts SET leased_until=now()-interval '1 second' WHERE event_id='unknown'"
    )
    a.compose("restart", "gateway")
    a.eventually(lambda: deliver("unknown", old, 204, raw=unknown))

    new = os.urandom(32)
    activate(new, overlap=60)
    deliver("rotation-old", old, 204)
    deliver("rotation-new", new, 204)
    admin.post(a.console, credentials + f"/{old_key['id']}/revoke", {}, 204)
    deliver("retired", old, 401)
    deliver("original", new, 204)
    persisted = a.sql("SELECT count(*) FROM gateway.inbound_receipts WHERE accepted").stdout.strip()
    assert persisted == "5", persisted
    attempts = a.compose(
        "exec",
        "-T",
        "fixture",
        "python",
        "-c",
        """import json, sqlite3
with sqlite3.connect('/tmp/sonaops-inbound-webhooks.db') as db:
    print(json.dumps(dict(db.execute('SELECT event,attempts FROM applied'))))
""",
        capture=True,
    )
    assert json.loads(attempts.stdout) == {
        "original": 1,
        "single-admission": 1,
        "unknown": 2,
        "rotation-old": 1,
        "rotation-new": 1,
    }, attempts.stdout

    def check_webhook_timing():
        rows = admin.json(a.console, prefix + "/logs?api_id=" + api["id"] + "&outcome=success")
        assert rows
        for row in rows:
            detail = admin.json(a.console, prefix + "/logs?request_id=" + row["request_id"])[0]
            timing = detail["diagnostics"]["timing"]
            assert timing["authentication_us"] >= 0 and timing["authorization_us"] is None
            if timing["attempts"]:
                assert timing["admission_us"] >= 0 and timing["request_mapping_us"] >= 0
                return
        raise AssertionError("No delivered webhook in audit log")

    a.eventually(check_webhook_timing)
    records = admin.json(a.console, url + "/receipts")
    assert all(row["state"] == "accepted" for row in records) and len(records) == 5, records
    assert next(row for row in records if row["event_id"] == "unknown")["attempts"] == 2
    for mode in ["validate", "passthrough"]:
        _, path, url = endpoint(mode)
        secret = os.urandom(32)
        activate(secret, root=url + "/credentials")
        release = admin.post(a.console, url + "/publish", {"generation": 1})
        a.eventually(loaded)
        deliver("original", new, 401)
        if mode == "validate":
            deliver("original", secret, 400, raw=b'{"event":false}')
        assert admin.json(a.console, url + "/receipts") == []
        raw = b'{ "event": "exact" }\n'
        deliver("original", secret, 204, raw=raw)
        deliver("original", secret, 204, raw=raw)
        rows = admin.json(a.console, url + "/receipts")
        assert len(rows) == 1 and rows[0]["attempts"] == 1 and rows[0]["state"] == "accepted", rows
        admin.json(a.console, url, method="PATCH", payload={"enabled": False}, status=204)
        deliver("original", secret, 401)
    bundle = admin.json(a.console, url + "/bundle")
    assert bundle["api_version"] == "sonaops.io/v11" and bundle["kind"] == "InboundEndpointBundle"
    assert all(
        x not in json.dumps(bundle) for x in [service["id"], "credentials", "whsec_", "enabled"]
    )
    bundle["definition"].update(key="imported", path="/api/webhooks/imported")
    preview = admin.post(a.console, endpoints + "/bundle/preview", bundle)
    assert preview["credential_required"] and preview["service_id"] == service["id"]
    admin.post(a.console, endpoints + "/bundle/import", dict(bundle, credentials=[]), 400)
    created = admin.post(a.console, endpoints + "/bundle/import", bundle, 201)
    imported = next(row for row in admin.json(a.console, endpoints) if row["id"] == created["id"])
    assert imported["credentials"] == [] and not imported["enabled"] and imported["pending_changes"]
    admin.post(a.console, endpoints + "/" + created["id"] + "/publish", {"generation": 1}, 409)
    check_scoped_receipts(a, admin, caller, api["id"], created["id"], records)
    print(
        "PASS WH01-WH02 three request modes, exact signatures, replay, concurrency, durable retry, rotation, revocation and disabled Bundle import",
        flush=True,
    )
