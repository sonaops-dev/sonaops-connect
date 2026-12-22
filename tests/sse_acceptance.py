"""Real HTTP and HTTPS stream checks for the disposable acceptance deployment."""

import base64
import json
import secrets
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor

from capacity_acceptance import check_capacity
from drain_acceptance import check_gateway_drain
from runtime_comparison import check_runtime_comparison
from sample_fixtures import api_draft


def check_sse(a, admin, base_api, service):
    public, console, portal = a.public, a.console, a.portal
    published = a.published_service(admin, service)
    fixture_service = (
        "fixture-secondary"
        if published["nodes"][0]["host"]
        in {"fixture-secondary", a.settings["FIXTURE_SECONDARY_IP"]}
        else "fixture"
    )
    assert published["nodes"][0]["host"] in {
        "fixture",
        "fixture-secondary",
        a.settings["FIXTURE_IP"],
        a.settings["FIXTURE_SECONDARY_IP"],
    }
    # Configure the declared mixed-load target before creating the load client.
    base = admin.json(console, f"/manage/admin/apis/{base_api['id']}")
    fields = (
        "name",
        "description",
        "group_id",
        "service_id",
        "method",
        "path",
        "service_method",
        "service_path",
        "timeout_ms",
        "rate_per_minute",
        "request_mode",
        "response_mode",
        "public_request",
        "service_request",
        "bindings",
        "public_response",
        "outcome",
        "stream_policy",
        "governance",
        "call_policy",
    )
    prepared = {key: base[key] for key in fields if key in base}
    comparison = a.scenario == "runtime-comparison"
    prepared["rate_per_minute"] = (
        10000 if comparison or a.scenario in ("soak", "staircase") else 1000
    )
    base_api = a.update_api(admin, base_api, prepared)
    a.publish_apis(admin, [base_api], "Set declared mixed-load request budget")
    schema = a.object_schema({"text": {"type": "string"}}, "text")
    routes = {}
    for kind in ("finite", "subscription", "cancel", "unknown", "partial", "drain"):
        spec = {
            "name": "SSE " + kind,
            "group_id": base_api["group_id"],
            "service_id": service["id"],
            "method": "POST" if kind == "finite" else "GET",
            "path": "/api/v1/sse/" + kind,
            "service_method": "POST" if kind == "finite" else "GET",
            "service_path": "/sse/" + kind,
            "timeout_ms": 3000,
            "rate_per_minute": 1000,
            "request_mode": "transform",
            "response_mode": "transform",
            "public_request": {},
            "service_request": {},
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
                    "done": {
                        "from": "finish",
                        "schema": schema,
                        "mapping": {"properties": {"text": {"from": "content"}}},
                    },
                },
            },
            "outcome": {"success_statuses": [200], "errors": []},
            "stream_policy": {
                "kind": "finite" if kind == "finite" else "subscription",
                "resume": "none",
                "first_event_timeout_ms": 10000 if kind == "finite" else 0,
                "idle_timeout_ms": 45000,
                "heartbeat_interval_ms": 1000,
                "max_duration_ms": 120000,
                "max_event_bytes": 4096,
                "max_events": 1000,
                "max_bytes": 1048576,
                "error_event": "stream_error",
            },
        }
        if kind == "finite":
            spec["stream_policy"]["completion_event"] = "done"
        if kind == "drain":
            spec["stream_policy"]["max_duration_ms"] = 10000
        routes[kind] = admin.post(console, "/manage/admin/apis", api_draft(spec), 201)
    a.publish_apis(admin, list(routes.values()), "Publish JSON-data SSE fixture operations")
    if a.scenario == "soak":
        from websocket_acceptance import publish_socket

        routes["socket"], _ = publish_socket(a, admin, base_api, service)
    owner = a.provision(
        admin,
        "sse-" + secrets.token_hex(4) + "@fixture.invalid",
        [base_api["id"], *[r["id"] for r in routes.values()]],
        name="Stream acceptance",
    )
    developer = a.Browser()
    a.activate(developer, owner)
    app = developer.post(
        portal,
        "/manage/portal/applications",
        a.app_spec("Stream client", base_api, *routes.values()),
        201,
    )
    credential = developer.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    anonymous = a.Browser()
    token, _ = a.token_for(anonymous, credential)
    document = developer.json(portal, "/manage/portal/openapi.json")
    operation = document["paths"][routes["finite"]["path"]]["post"]
    assert operation["x-sonaops-stream"] == {
        "kind": "finite",
        "resume": "none",
        "completion_event": "done",
        "error_event": "stream_error",
    }
    schemas = operation["responses"]["200"]["content"]["text/event-stream"]["itemSchema"]["oneOf"]
    finite_events = {schema["properties"]["event"]["const"]: schema for schema in schemas}
    assert set(finite_events) == {"delta", "done", "stream_error"}

    def fixture(path, post=False):
        code = (
            "import urllib.request; "
            + f"r=urllib.request.Request('http://127.0.0.1:8080{path}',method={'POST' if post else 'GET'!r}); "
            + "print(urllib.request.urlopen(r).read().decode())"
        )
        result = a.compose("exec", "-T", fixture_service, "python", "-c", code, capture=True)
        return json.loads(result.stdout)

    def open_stream(
        kind,
        origin=public,
        browser=anonymous,
        method=None,
        payload=None,
        use_token=True,
        access_token=None,
        extra_headers=None,
    ):
        headers = {"Accept": "text/event-stream", **(extra_headers or {})}
        if use_token:
            headers["Authorization"] = "Bearer " + (access_token or token)
        method = method or routes[kind]["method"]
        if method == "POST":
            headers["Origin"] = origin
        data = None
        if payload is not None:
            data = json.dumps(payload).encode()
            headers["Content-Type"] = "application/json"
        request = urllib.request.Request(
            origin + routes[kind]["path"], method=method, data=data, headers=headers
        )
        return browser.opener.open(request, timeout=110)

    def event(response, validate_finite_payload=False):
        name, data = "message", []
        while True:
            line = response.readline()
            if not line:
                return None
            line = line.decode("utf-8").rstrip("\r\n")
            if not line:
                if data:
                    wire_data = "\n".join(data)
                    value = json.loads(wire_data)
                    if validate_finite_payload:
                        properties = finite_events[name]["properties"]
                        assert "id" not in properties
                        declared_data = properties["data"]
                        assert declared_data["type"] == "string"
                        assert declared_data["contentMediaType"] == "application/json"
                        payload = declared_data["contentSchema"]
                        assert payload["type"] == "object"
                        assert (
                            set(payload["required"]) <= value.keys() <= payload["properties"].keys()
                        )
                    assert "private" not in value and "must-not-leak" not in str(value)
                    return name, value
                continue
            if line.startswith("event:"):
                name = line[6:].strip()
            elif line.startswith("data:"):
                data.append(line[5:].removeprefix(" "))

    def run_capacity():
        # Keep the fixed benchmark independent of leases deliberately stranded
        # during the earlier Redis outage. Those have their own expiry contract.
        load_app = developer.post(
            portal,
            "/manage/portal/applications",
            a.app_spec("Mixed load client", base_api, *routes.values()),
            201,
        )
        load_credential = developer.post(
            portal, f"/auth/apps/{load_app['id']}/credentials", {}, 201
        )
        load_token, _ = a.token_for(anonymous, load_credential)
        check_capacity(
            a,
            load_token,
            load_app["id"],
            lambda kind: open_stream(kind, access_token=load_token),
            event,
            fixture,
        )

    if a.scenario in ("staircase", "soak"):
        from reliability_acceptance import check_reliability

        check_reliability(a, app, credential, open_stream, event, fixture_service, routes)
        return

    if comparison:
        check_runtime_comparison(
            a, open_stream, event, fixture, fixture_service, developer, base_api, routes
        )
        return

    if a.scenario == "publication-load":
        from publication_load_acceptance import check_publication_load

        check_publication_load(a, admin, prepared, token, open_stream, event, fixture)
        return

    if a.scenario == "drain":
        check_gateway_drain(
            a, open_stream, event, fixture, fixture_service, admin, developer, base_api, routes
        )
        return

    if a.scenario == "capacity":
        run_capacity()
        return

    # Issue a real short-lived token, then restore platform settings before
    # any stream starts. Existing signed tokens keep their own expiry deadline.
    original_token_policy = admin.json(console, "/manage/admin/settings")
    try:
        admin.json(
            console,
            "/manage/admin/settings",
            method="PATCH",
            payload=dict(original_token_policy, token_seconds=60),
        )
        short_token, _ = a.eventually(lambda: a.token_for(anonymous, credential, expires_in=60))
    finally:
        admin.json(console, "/manage/admin/settings", method="PATCH", payload=original_token_policy)
    token, _ = a.eventually(
        lambda: a.token_for(
            anonymous, credential, expires_in=original_token_policy["token_seconds"]
        )
    )

    def token_expiry():
        claims = json.loads(
            base64.urlsafe_b64decode(
                short_token.split(".")[1] + "=" * (-len(short_token.split(".")[1]) % 4)
            )
        )
        remaining = claims["exp"] - time.time()
        assert 40 < remaining <= 60, remaining
        started = time.monotonic()
        with open_stream("cancel", access_token=short_token) as response:
            request_id = response.headers["X-Request-ID"]
            assert event(response) == ("delta", {"text": "connected"})
            terminal = event(response)
            assert terminal == (
                "stream_error",
                {"code": "STREAM_TOKEN_EXPIRED", "request_id": request_id},
            ), terminal
            assert event(response) is None
        elapsed = time.monotonic() - started
        assert remaining - 1 <= elapsed <= remaining + 5, (remaining, elapsed)
        assert time.time() >= claims["exp"] - 1

        def assert_expiry_cleanup():
            state = fixture("/sse-control/state")
            assert_inactive(state, request_id)
            expected = sum(
                value["active"]
                for value in state.values()
                if value["mode"] in {"finite", "subscription"}
            )
            leases = a.compose(
                "exec",
                "-T",
                "redis",
                "sh",
                "-c",
                'REDISCLI_AUTH="$(cat /run/secrets/redis_password)" redis-cli --raw ZCARD sonaops:streams:app:'
                + app["id"],
                capture=True,
            )
            assert int(leases.stdout.strip()) == expected, (leases.stdout, expected)
            code = a.sql(
                "SELECT code FROM audit.calls WHERE request_id='" + request_id + "'"
            ).stdout.strip()
            assert code == "STREAM_TOKEN_EXPIRED", code

        a.eventually(assert_expiry_cleanup)
        print(
            f"PASS real 60-second application token expiry emits distinct stream error and releases service+lease after {elapsed:.2f}s",
            flush=True,
        )

    def finite():
        started = time.monotonic()
        with open_stream("finite") as response:
            assert response.headers.get_content_type() == "text/event-stream"
            assert event(response, validate_finite_payload=True) == ("delta", {"text": "first"})
            assert time.monotonic() - started < 10
            assert fixture("/sse-control/ack/" + response.headers["X-Request-ID"], True)[
                "acknowledged"
            ]
            assert event(response, validate_finite_payload=True) == ("done", {"text": "complete"})
            assert time.monotonic() - started >= 60
            assert event(response) is None
        print(
            "PASS SSE POST first event observed before service completion and 60-second incremental transfer",
            flush=True,
        )

    def subscription():
        started = time.monotonic()
        with open_stream("subscription", origin=portal, browser=developer) as response:
            assert response.status == 200
            assert event(response) == ("delta", {"text": "after-silence"})
            assert time.monotonic() - started >= 90
            assert event(response) is None
        print(
            "PASS SSE GET portal subscription survives 90 seconds without business events",
            flush=True,
        )

    with ThreadPoolExecutor(max_workers=3) as pool:
        futures = [pool.submit(finite), pool.submit(subscription), pool.submit(token_expiry)]
        for task in futures:
            task.result(timeout=115)

    def assert_stream_metrics():
        metrics = a.compose(
            "exec", "-T", "gateway", "wget", "-qO-", "http://127.0.0.1:28410/metrics", capture=True
        ).stdout
        values = {}
        for line in metrics.splitlines():
            if line and not line.startswith("#"):
                key, value = line.rsplit(" ", 1)
                values[key] = float(value)
        assert values["sonaops_gateway_streams_active"] == 0, metrics
        assert (
            values['sonaops_gateway_stream_handshakes_total{kind="finite",result="accepted"}'] >= 1
        ), metrics
        assert (
            values['sonaops_gateway_stream_outcomes_total{kind="finite",outcome="completed"}'] >= 1
        ), metrics
        assert (
            values[
                'sonaops_gateway_stream_outcomes_total{kind="subscription",outcome="stream_closed"}'
            ]
            >= 1
        ), metrics
        assert (
            values[
                'sonaops_gateway_stream_outcomes_total{kind="subscription",outcome="token_expired"}'
            ]
            >= 1
        ), metrics
        assert values['sonaops_gateway_stream_first_event_seconds_count{kind="finite"}'] >= 1, (
            metrics
        )
        assert values['sonaops_gateway_stream_duration_seconds_count{kind="subscription"}'] >= 1, (
            metrics
        )
        assert values['sonaops_gateway_stream_events_total{kind="finite"}'] >= 2, metrics
        assert values['sonaops_gateway_response_bytes_total{format="sse"}'] > 0, metrics
        assert app["id"] not in metrics, "Application ID leaked into metric labels"

    a.eventually(assert_stream_metrics)
    print(
        "PASS stream metrics expose handshake, completion, latency, volume and drained connection state",
        flush=True,
    )

    # An existing stream keeps the reviewed plan it acquired. A new request
    # uses the next snapshot, and both remain subject to their lifetime bounds.
    def check_timeline(key, version, outcome):
        rows = admin.json(console, "/manage/admin/logs?request_id=" + key)
        assert len(rows) == 1
        row = rows[0]
        assert row["status"] == 200 and row["outcome"] == outcome and row["event_count"] > 0
        assert row["diagnostics"]["version_id"] == version, (row["diagnostics"], version)
        timing = row["diagnostics"]["timing"]
        assert timing["response_mapping_us"] >= 0 and timing["downstream_write_us"] >= 0
        assert timing["attempts"][0]["status"] == 200

    previous = admin.json(console, "/manage/admin/gateway-status")["release_id"]
    with open_stream("drain") as old_stream:
        assert event(old_stream) == ("delta", {"text": "connected"})
        updated_base = dict(
            prepared, description=prepared.get("description", "") + " [stream handoff]"
        )
        base_api = a.update_api(admin, base_api, updated_base)
        handoff = a.publish_apis(admin, [base_api], "Verify existing stream snapshot handoff")

        def handoff_loaded():
            state = admin.json(console, "/manage/admin/gateway-status")
            assert state["generation"] == handoff["generation"] and not state.get("error"), state

        a.eventually(handoff_loaded)
        with open_stream("drain") as new_stream:
            assert event(new_stream) == ("delta", {"text": "connected"})
            metrics = a.compose(
                "exec",
                "-T",
                "gateway",
                "wget",
                "-qO-",
                "http://127.0.0.1:28410/metrics",
                capture=True,
            ).stdout
            assert "sonaops_gateway_streams_active 2\n" in metrics, metrics
            assert "sonaops_gateway_streams_old_generation 1\n" in metrics, metrics
            terminal = event(old_stream)
            assert terminal == (
                "stream_error",
                {
                    "code": "STREAM_LIFETIME_EXCEEDED",
                    "request_id": old_stream.headers["X-Request-ID"],
                },
            ), terminal
            assert event(old_stream) is None
    a.eventually(
        lambda: assert_inactive(fixture("/sse-control/state"), old_stream.headers["X-Request-ID"])
    )
    a.eventually(
        lambda: check_timeline(old_stream.headers["X-Request-ID"], previous, "resource_limit")
    )
    print(
        "PASS published snapshot handoff preserves existing stream and bounds old-generation resource drain",
        flush=True,
    )

    for kind in ("unknown", "partial"):
        with open_stream(kind) as response:
            received = event(response)
            assert (
                received[0] == "stream_error" and received[1]["code"] == "SERVICE_RESPONSE_INVALID"
            ), received
            assert event(response) is None
    print("PASS stream failures emit contracted errors without raw service fallback", flush=True)

    # A single connection budget must apply across all operations of this application.
    settings = admin.json(console, "/manage/admin/settings")
    admin.json(
        console,
        "/manage/admin/settings",
        method="PATCH",
        payload=dict(settings, max_streams_per_application=1),
    )
    time.sleep(4)
    response = open_stream("cancel")
    assert event(response) == ("delta", {"text": "connected"})
    request_id = response.headers["X-Request-ID"]
    try:
        rejected = open_stream("cancel")
    except urllib.error.HTTPError as error:
        assert error.code == 429, error.read()
    else:
        rejected.close()
        raise AssertionError("Concurrent stream quota was bypassed")
    response.close()
    a.eventually(lambda: assert_inactive(fixture("/sse-control/state"), request_id))
    with open_stream("cancel") as restored:
        assert event(restored) == ("delta", {"text": "connected"})
    print(
        "PASS distributed application stream quota, cancellation and service resource release",
        flush=True,
    )
    admin.json(console, "/manage/admin/settings", method="PATCH", payload=settings)
    time.sleep(4)

    # Redis is required for rate admission and renewable concurrency leases.
    active = open_stream("cancel")
    assert event(active)[0] == "delta"
    try:
        a.compose("stop", "redis")
        try:
            unavailable = open_stream("cancel")
        except urllib.error.HTTPError as error:
            assert error.code == 503
        else:
            unavailable.close()
            raise AssertionError("Redis outage allowed new stream")
        received = event(active)
        assert (
            received[0] == "stream_error" and received[1]["code"] == "STREAM_DEPENDENCY_UNAVAILABLE"
        ), received
    finally:
        active.close()
        a.compose("up", "-d", "--wait", "redis")
    a.eventually(lambda: assert_stream_recovers(open_stream))
    print("PASS Redis outage rejects admission, closes lost leases and recovers", flush=True)
    run_capacity()

    # The quota changes above published two more policy snapshots.
    before_revocation = admin.json(console, "/manage/admin/gateway-status")["release_id"]
    active = open_stream("cancel")
    assert event(active) == ("delta", {"text": "connected"})
    request_id = active.headers["X-Request-ID"]
    started = time.monotonic()
    try:
        a.set_grants(
            admin, owner, base_api, *[route for kind, route in routes.items() if kind != "cancel"]
        )
        denied = event(active)
        assert denied[0] == "stream_error" and denied[1]["code"] == "STREAM_AUTHORIZATION_LOST", (
            denied
        )
        assert time.monotonic() - started < 3, (
            "Authorization invalidation did not promptly reach the active stream"
        )
    finally:
        active.close()
    a.eventually(lambda: assert_inactive(fixture("/sse-control/state"), request_id))
    a.eventually(lambda: check_timeline(request_id, before_revocation, "revoked"))
    a.set_grants(admin, owner, base_api, *routes.values())
    a.set_app_scope(developer, app, base_api, *routes.values())
    a.eventually(lambda: assert_stream_recovers(open_stream))
    print(
        "PASS authorization invalidation promptly stops an existing stream and explicit reselection restores access",
        flush=True,
    )
    check_gateway_drain(
        a, open_stream, event, fixture, fixture_service, admin, developer, base_api, routes
    )


def assert_inactive(state, request_id):
    assert request_id in state and not state[request_id]["active"], state
    return True


def assert_stream_recovers(open_stream):
    with open_stream("cancel") as response:
        assert response.status == 200
    return True
