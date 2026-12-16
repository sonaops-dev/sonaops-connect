"""Exercise exact-byte authentication and durable inbound Webhook admission."""

import base64
import hashlib
import hmac
import json
import os
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor


def check_inbound_webhook(a):
    admin, _, _ = a.setup()
    base, upstream, _, _ = a.add_api(admin)
    revision = a.published_upstream(admin, upstream)["revision"]
    prefix = "/manage/admin"
    profiles = f"{prefix}/upstreams/{upstream['id']}/webhook-profiles"
    profile = admin.post(a.console, profiles, {"key": "example", "name": "example"}, 201)
    credentials = profiles + f"/{profile['id']}/credentials"

    def activate(secret, overlap=0):
        key = admin.post(
            a.console, credentials, {"secret": "whsec_" + base64.b64encode(secret).decode()}, 201
        )
        admin.post(
            a.console, credentials + f"/{key['id']}/activate", {"overlap_seconds": overlap}, 204
        )
        return key

    old = os.urandom(32)
    old_key = activate(old)
    schema = a.object_schema({"event": {"type": "string"}}, "event")
    body = {"format": "json", "body": schema, "body_required": True}
    path = "/api/webhooks/example"
    api = admin.post(
        a.console,
        prefix + "/apis",
        {
            "name": "Inbound webhook",
            "group_id": base["group_id"],
            "upstream_id": upstream["id"],
            "upstream_revision": revision,
            "method": "POST",
            "path": path,
            "upstream_method": "POST",
            "upstream_path": "/inbound-webhooks",
            "public_request": body,
            "upstream_request": body,
            "bindings": [a.binding("body.event", "public", ref="body.event")],
            "public_response": {"mode": "single", "format": "json", "status": 204},
            "outcome": {"success_statuses": [204]},
            "inbound_webhook": {
                "protocol": "standard_webhooks",
                "profile_key": "example",
                "tolerance_seconds": 60,
                "retention_seconds": 3600,
                "max_body_bytes": 2048,
            },
        },
        201,
    )
    plan = admin.post(a.console, prefix + "/publish/plan", {"api_ids": [api["id"]]}, 201)
    change = prefix + f"/change-sets/{plan['id']}"
    tested = admin.post(
        a.console,
        change + "/test",
        {
            "api_id": api["id"],
            "input": {"body": {"event": "ok"}},
            "fixture": {"status": 204},
            "expected_upstream": {
                "path": {},
                "query": {},
                "headers": {},
                "has_body": True,
                "body": {"event": "ok"},
            },
            "expected": {"status": 204, "code": "OK", "data": None},
        },
    )
    assert tested["passed"], tested
    reviewed = admin.post(a.console, change + "/review", {"revision": plan["revision"]}, 201)
    release = admin.post(
        a.console,
        change + "/publish",
        {"revision": reviewed["revision"], "note": "Inbound webhook fixture"},
    )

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
            assert response.status == expected, (response.status, expected, response.read())
            return response.headers

    deliver("tampered", old, 401, signed=b'{"event":"ok"}')
    deliver("stale", old, 401, timestamp=time.time() - 90)
    deliver("malformed", old, 400, raw=b"{")
    deliver("oversized", old, 413, raw=b"x" * 2049)
    deliver("original", old, 204)
    deliver("original", old, 204)
    deliver("original", old, 409, raw=b'{"event":"changed"}')
    with ThreadPoolExecutor(1) as executor:
        first = executor.submit(deliver, "single-admission", old, 204, b'{"event":"slow"}')

        def leased():
            active = a.sql(
                "SELECT count(*) FROM gateway.webhook_receipts WHERE event_id='single-admission' AND nonce IS NOT NULL"
            )
            assert active.stdout.strip() == "1"

        a.eventually(leased)
        deliver("single-admission", old, 503, raw=b'{"event":"slow"}')
        first.result()
    unknown = b'{"event":"unknown"}'
    deliver("unknown", old, 504, raw=unknown)
    deliver("unknown", old, 503, raw=unknown)
    a.sql(
        "UPDATE gateway.webhook_receipts SET leased_until=now()-interval '1 second' WHERE event_id='unknown'"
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
    persisted = a.sql("SELECT count(*) FROM gateway.webhook_receipts WHERE accepted").stdout.strip()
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
    print(
        "PASS D03 exact signatures, bounded replay, concurrent admission, durable retry, rotation and revocation",
        flush=True,
    )
