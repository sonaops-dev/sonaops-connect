"""Dependency outage and recovery checks against an isolated real deployment."""

import json
import secrets
import time
import urllib.request
from uuid import uuid4

from sample_fixtures import api_draft


def publish_dependency_stream(a, admin, base_api, service):
    schema = a.object_schema({"text": {"type": "string"}}, "text")
    stream = admin.post(
        a.console,
        "/manage/admin/apis",
        api_draft(
            {
                "name": "Dependency stream",
                "group_id": base_api["group_id"],
                "service_id": service["id"],
                "method": "GET",
                "path": "/api/v1/dependencies/events",
                "service_method": "GET",
                "service_path": "/sse/cancel",
                "timeout_ms": 3000,
                "rate_per_minute": 1000,
                "request_mode": "transform",
                "response_mode": "transform",
                "public_request": {"format": "none"},
                "service_request": {"format": "none"},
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
            }
        ),
        201,
    )
    a.publish_apis(admin, [stream], "Dependency failure fixture")
    return stream


def pending_batch(a, admin, service, routes):
    for route in routes:
        case = a.sample_for({"api_id": route["id"], "definition": route})
        admin.json(
            a.console,
            f"/manage/admin/apis/{route['id']}/test-cases/regression",
            method="PUT",
            payload={"generation": 0, "definition": case["source"]["definition"]},
        )
    draft = a.service_draft("fixture-secondary", a.settings["FIXTURE_SECONDARY_IP"])
    a.update_service(admin, service, draft)
    preview = a.preview_service(admin, service)
    path = f"/manage/admin/change-sets/{preview['id']}/regressions"
    run = admin.post(a.console, path, {"revision": preview["revision"]})
    assert run["status"] == "running"
    return preview["id"], f"{path}/{run['id']}/batches"


def check_rate_admission(a, admin, developer, anonymous, api, service, lifetime):
    instance = admin.json(a.console, "/manage/admin/gateway-status")["instance_id"]
    aggregate = "sonaops:aggregate-rate:"

    def counts(app_id):
        keys = (
            f"sonaops:rate:{api['id']}:{app_id}",
            f"{aggregate}application:{app_id}",
            f"{aggregate}api:{api['id']}",
            f"{aggregate}service:{service['id']}",
            f"{aggregate}instance:{instance}",
        )
        result = a.compose(
            "exec",
            "-T",
            "redis",
            "sh",
            "-c",
            'REDISCLI_AUTH="$(cat /run/secrets/redis_password)" redis-cli --json MGET "$@"',
            "sh",
            *keys,
            capture=True,
        )
        return [int(value or 0) for value in json.loads(result.stdout)]

    cases = (
        ({"rate_per_minute": 1}, "Request rate exceeded", [1, 0, 0, 0, 0]),
        ({"application_rate_per_minute": 1}, "Aggregate request rate exceeded", [1, 1, 0, 0, 0]),
    )
    for i, (limits, reason, charged) in enumerate(cases):
        app = developer.post(
            a.portal, "/manage/portal/applications", a.app_spec(f"Rate buckets {i}", api), 201
        )
        developer.json(
            a.portal,
            f"/manage/portal/applications/{app['id']}",
            method="PUT",
            payload={"governance": limits},
        )
        credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
        token, _ = a.token_for(anonymous, credential, expires_in=lifetime)

        before = counts(app["id"])
        assert a.call(anonymous, token)["code"] == "OK"
        admitted = counts(app["id"])
        assert [after - start for start, after in zip(before, admitted, strict=True)] == [1] * 5
        failure = a.call(anonymous, token, expected=429)
        assert failure["code"] == "RATE_LIMITED" and failure["message"] == reason, failure
        rejected = counts(app["id"])
        assert [after - start for start, after in zip(admitted, rejected, strict=True)] == charged

    print("PASS rate admission increments buckets through the first refusal", flush=True)


def check_dependencies(a, admin, base_api, service):
    stream = publish_dependency_stream(a, admin, base_api, service)
    owner = a.provision(
        admin,
        "dependencies-" + secrets.token_hex(4) + "@fixture.invalid",
        [base_api["id"], stream["id"]],
        name="Dependency checks",
    )
    developer, anonymous = a.Browser(), a.Browser()
    a.activate(developer, owner)
    app = developer.post(
        a.portal,
        "/manage/portal/applications",
        a.app_spec("Dependency client", base_api, stream),
        201,
    )
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    lifetime = admin.json(a.console, "/manage/admin/settings")["token_seconds"]
    token, basic = a.token_for(anonymous, credential, expires_in=lifetime)
    a.eventually(lambda: a.call(anonymous, token))
    check_rate_admission(a, admin, developer, anonymous, base_api, service, lifetime)

    def start(service):
        a.compose("up", "-d", "--wait", service)

    def open_stream():
        request = urllib.request.Request(
            a.public + stream["path"],
            headers={
                "Accept": "text/event-stream",
                "Authorization": "Bearer " + token,
            },
        )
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
                        assert time.monotonic() < until, (
                            "stream did not close after dependency error"
                        )
                    return
            raise AssertionError("active stream survived its dependency safety deadline")
        finally:
            response.close()

    # Warm the verifier with the exact signed token before stopping both Auth replicas.
    auth_stream = open_stream()
    try:
        a.owned_containers("auth")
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
    print(
        "PASS Auth outage preserves known signed JWT calls with live authorization; token issuance fails and recovers",
        flush=True,
    )

    standalone = a.scenario == "dependency"
    if standalone:
        preview_id, batches = pending_batch(a, admin, service, [base_api, stream])
    database_stream = open_stream()
    failed_group = "Uncommitted dependency test " + secrets.token_hex(4)
    try:
        a.owned_containers("postgres")
        started = time.monotonic()
        a.compose("stop", "postgres")
        failed_at = time.monotonic()
        assert a.call(anonymous, token, expected=503)["code"] == "AUTHORIZATION_UNAVAILABLE"
        rejected = time.monotonic()
        if standalone:
            admin.post(a.console, batches, {"batch_id": str(uuid4())}, 503)
        admin.post(
            a.console,
            "/manage/admin/api-groups",
            {"name": failed_group, "description": "", "product_id": service["owner_product_id"]},
            503,
        )
        expect_closed(database_stream, max(0, 18 - (time.monotonic() - failed_at)))
    finally:
        database_stream.close()
        recovering = time.monotonic()
        start("postgres")
    a.eventually(lambda: a.call(anonymous, token))
    print(
        f"postgres stop-to-rejection {rejected - started:.3f}s, restart-to-call {time.monotonic() - recovering:.3f}s",
        flush=True,
    )
    assert all(
        group["name"] != failed_group for group in admin.json(a.console, "/manage/admin/api-groups")
    )
    print(
        "PASS PostgreSQL outage rejects calls and configuration writes, closes active stream, and recovers without uncommitted mutation",
        flush=True,
    )

    if standalone:
        # Descriptive metadata leaves release evidence valid. Change the actual destination.
        a.update_service(admin, service, a.service_draft("fixture", a.settings["FIXTURE_IP"]))
        admin.post(a.console, batches, {"batch_id": str(uuid4())}, 409)
        a.service_action(admin, service, "apply", {"preview_id": preview_id, "note": ""}, 409)
        print(
            "PASS unavailable batch and obsolete preview cannot commit after recovery", flush=True
        )
    redis_stream = open_stream()
    try:
        a.owned_containers("redis")
        started = time.monotonic()
        a.compose("stop", "redis")
        failed_at = time.monotonic()
        failure = a.call(anonymous, token, expected=503)
        assert failure["code"] == "RATE_LIMIT_UNAVAILABLE", failure
        rejected = time.monotonic()
        if standalone:
            a.set_grants(admin, owner, stream)
            assert a.call(anonymous, token, expected=403)["code"] == "ACCESS_DENIED"
        expect_closed(redis_stream, max(0, 22 - (time.monotonic() - failed_at)))
    finally:
        redis_stream.close()
        recovering = time.monotonic()
        start("redis")
    if standalone:
        assert a.call(anonymous, token, expected=403)["code"] == "ACCESS_DENIED"
        a.set_grants(admin, owner, base_api, stream)
        a.set_app_scope(developer, app, base_api, stream)
    a.eventually(lambda: a.call(anonymous, token))
    print(
        f"redis stop-to-rejection {rejected - started:.3f}s, restart-to-call {time.monotonic() - recovering:.3f}s",
        flush=True,
    )
    recovered = open_stream()
    recovered.close()
    print(
        "PASS Redis outage rejects rate-limited calls, closes streams on lease loss, and restores bounded admission",
        flush=True,
    )
