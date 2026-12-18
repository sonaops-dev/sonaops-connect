"""Dependency outage and recovery checks against an isolated real deployment."""

import json
import secrets
import time
import urllib.request


def check_dependencies(a, admin, base_api, upstream):
    a_ref = a
    schema = a.object_schema({"text": {"type": "string"}}, "text")
    stream = admin.post(
        a.console,
        "/manage/admin/apis",
        {
            "name": "Dependency stream",
            "group_id": base_api["group_id"],
            "upstream_id": upstream["id"],
            "method": "GET",
            "path": "/api/dependencies/events",
            "upstream_method": "GET",
            "upstream_path": "/sse/cancel",
            "timeout_ms": 3000,
            "rate_per_minute": 1000,
            "public_request": {"format": "none"},
            "upstream_request": {"format": "none"},
            "bindings": [],
            "public_response": {
                "mode": "events",
                "format": "sse",
                "status": 200,
                "events": {
                    "delta": {
                        "from": "token",
                        "schema": schema,
                        "mapping": {"properties": {"text": {"from": "content"}}},
                    },
                },
            },
            "outcome": {"success_statuses": [200], "errors": []},
            "stream_policy": {
                "kind": "subscription",
                "resume": "none",
                "error_event": "stream_error",
                "first_event_timeout_ms": 0,
                "idle_timeout_ms": 45000,
                "heartbeat_interval_ms": 1000,
                "max_duration_ms": 120000,
                "max_event_bytes": 4096,
                "max_events": 1000,
                "max_bytes": 1048576,
            },
        },
        201,
    )
    a.publish_apis(admin, [stream], "Dependency failure fixture")
    owner = a.provision(admin, "dependencies-" + secrets.token_hex(4) + "@fixture.invalid",
                        [base_api["id"], stream["id"]], name="Dependency checks")
    developer, anonymous = a.Browser(), a.Browser()
    a.activate(developer, owner)
    app = developer.post(a.portal, "/manage/portal/applications",
                         a.app_spec("Dependency client", base_api, stream), 201)
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    lifetime = admin.json(a.console, "/manage/admin/settings")["token_seconds"]
    token, basic = a.token_for(anonymous, credential, expires_in=lifetime)
    a.eventually(lambda: a.call(anonymous, token))

    def start(service):
        a_ref.compose("up", "-d", "--wait", service)

    def open_stream():
        request = urllib.request.Request(a.public + stream["path"], headers={
            "Accept": "text/event-stream", "Authorization": "Bearer " + token,
        })
        response = anonymous.opener.open(request, timeout=22)
        assert response.status == 200
        data = []
        while True:
            line = response.readline()
            assert line, "stream closed before its first business event"
            if line.startswith(b"data:"):
                data.append(line[5:].strip())
            elif line.strip() == b"" and data:
                assert json.loads(b"\n".join(data)) == {"text": "connected"}
                return response

    def expect_closed(response, timeout):
        until = time.monotonic() + timeout
        try:
            while time.monotonic() < until:
                line = response.readline()
                if not line:
                    return
                if line.startswith(b"event: stream_error"):
                    # A declared error is followed by a closed response.
                    while response.readline():
                        assert time.monotonic() < until, "stream did not close after dependency error"
                    return
            raise AssertionError("active stream survived its dependency safety deadline")
        finally:
            response.close()

    # Warm the verifier with the exact signed token before stopping both Auth replicas.
    auth_stream = open_stream()
    try:
        a.compose("stop", "auth")
        assert a.call(anonymous, token)["code"] == "OK"
        another_stream = open_stream()
        another_stream.close()
        unavailable = anonymous.app_oauth(basic, status=503, grant_type="client_credentials")
        assert unavailable["error"] == "temporarily_unavailable", unavailable
    finally:
        auth_stream.close()
        start("auth")
    a.eventually(lambda: a.token_for(anonymous, credential, expires_in=lifetime))
    a.eventually(lambda: a.call(anonymous, token))
    print("PASS Auth outage preserves known signed JWT calls with live authorization; token issuance fails and recovers", flush=True)

    database_stream = open_stream()
    failed_group = "Uncommitted dependency test " + secrets.token_hex(4)
    try:
        a.compose("stop", "postgres")
        failed_at = time.monotonic()
        assert a.call(anonymous, token, expected=503)["code"] == "AUTHORIZATION_UNAVAILABLE"
        admin.post(a.console, "/manage/admin/groups", {"name": failed_group, "description": ""}, 503)
        expect_closed(database_stream, max(0, 18 - (time.monotonic() - failed_at)))
    finally:
        database_stream.close()
        start("postgres")
    a.eventually(lambda: a.call(anonymous, token))
    assert all(group["name"] != failed_group for group in admin.json(a.console, "/manage/admin/groups"))
    print("PASS PostgreSQL outage rejects calls and configuration writes, closes active stream, and recovers without uncommitted mutation", flush=True)

    redis_stream = open_stream()
    try:
        a.compose("stop", "redis")
        failed_at = time.monotonic()
        failure = a.call(anonymous, token, expected=503)
        assert failure["code"] == "RATE_LIMIT_UNAVAILABLE", failure
        expect_closed(redis_stream, max(0, 22 - (time.monotonic() - failed_at)))
    finally:
        redis_stream.close()
        start("redis")
    a.eventually(lambda: a.call(anonymous, token))
    recovered = open_stream()
    recovered.close()
    print("PASS Redis outage rejects rate-limited calls, closes streams on lease loss, and restores bounded admission", flush=True)
