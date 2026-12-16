"""Real HTTP and HTTPS stream checks for the disposable acceptance deployment."""

import json
import secrets
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor


def check_sse(a, admin, base_api, upstream):
    public, console, portal = a.public, a.console, a.portal
    upstream_revision = a.published_upstream(admin, upstream)["revision"]
    schema = a.object_schema({"text": {"type": "string"}}, "text")
    routes = {}
    for kind in ("finite", "subscription", "cancel", "unknown", "partial"):
        spec = {
            "name": "SSE " + kind, "group_id": base_api["group_id"], "upstream_id": upstream["id"],
            "upstream_revision": upstream_revision,
            "method": "POST" if kind == "finite" else "GET", "path": "/api/sse/" + kind,
            "upstream_method": "POST" if kind == "finite" else "GET", "upstream_path": "/sse/" + kind,
            "timeout_ms": 3000, "rate_per_minute": 1000,
            "public_request": {}, "upstream_request": {}, "bindings": [],
            "public_response": {"mode": "events", "format": "sse", "status": 200, "events": {
                "delta": {"from": "token", "schema": schema, "mapping": {"properties": {"text": {"from": "content"}}}},
                "done": {"from": "finish", "schema": schema, "mapping": {"properties": {"text": {"from": "content"}}}},
            }},
            "outcome": {"success_statuses": [200], "errors": []},
            "stream_policy": {
                "kind": "finite" if kind == "finite" else "subscription", "resume": "none",
                "first_event_timeout_ms": 10000 if kind == "finite" else 0,
                "idle_timeout_ms": 45000, "heartbeat_interval_ms": 1000,
                "max_duration_ms": 120000, "max_event_bytes": 4096, "max_events": 1000, "max_bytes": 1048576,
                "error_event": "stream_error",
            },
        }
        if kind == "finite":
            spec["stream_policy"]["completion_event"] = "done"
        routes[kind] = admin.post(console, "/manage/admin/apis", spec, 201)
    a.publish_apis(admin, list(routes.values()), "Publish JSON-data SSE fixture operations")
    owner = a.provision(admin, "sse-" + secrets.token_hex(4) + "@fixture.invalid", [r["id"] for r in routes.values()], name="Stream acceptance")
    developer = a.Browser()
    a.activate(developer, owner)
    app = developer.post(portal, "/manage/portal/applications", a.app_spec("Stream client", *routes.values()), 201)
    credential = developer.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    anonymous = a.Browser()
    token, _ = a.token_for(anonymous, credential)

    def fixture(path, post=False):
        code = (
            "import urllib.request; "
            + f"r=urllib.request.Request('http://127.0.0.1:8080{path}',method={'POST' if post else 'GET'!r}); "
            + "print(urllib.request.urlopen(r).read().decode())"
        )
        result = a.compose("exec", "-T", "fixture", "python", "-c", code, capture=True)
        return json.loads(result.stdout)

    def open_stream(kind, origin=public, browser=anonymous, method=None, payload=None, use_token=True):
        headers = {"Accept": "text/event-stream"}
        if use_token:
            headers["Authorization"] = "Bearer " + token
        method = method or routes[kind]["method"]
        if method == "POST":
            headers["Origin"] = origin
        data = None
        if payload is not None:
            data = json.dumps(payload).encode()
            headers["Content-Type"] = "application/json"
        request = urllib.request.Request(origin + routes[kind]["path"], method=method, data=data, headers=headers)
        return browser.opener.open(request, timeout=110)

    def event(response):
        name, data = "message", []
        while True:
            line = response.readline()
            if not line:
                return None
            line = line.decode("utf-8").rstrip("\r\n")
            if not line:
                if data:
                    value = json.loads("\n".join(data))
                    assert "private" not in value and "must-not-leak" not in str(value)
                    return name, value
                continue
            if line.startswith("event:"):
                name = line[6:].strip()
            elif line.startswith("data:"):
                data.append(line[5:].removeprefix(" "))

    def finite():
        started = time.monotonic()
        with open_stream("finite") as response:
            assert response.headers.get_content_type() == "text/event-stream"
            assert event(response) == ("delta", {"text": "first"})
            assert time.monotonic() - started < 10
            assert fixture("/sse-control/ack/" + response.headers["X-Request-ID"], True)["acknowledged"]
            assert event(response) == ("done", {"text": "complete"})
            assert time.monotonic() - started >= 60
            assert event(response) is None
        print("PASS SSE POST first event observed before upstream completion and 60-second incremental transfer", flush=True)

    def subscription():
        started = time.monotonic()
        with open_stream("subscription", origin=portal, browser=developer) as response:
            assert response.status == 200
            assert event(response) == ("delta", {"text": "after-silence"})
            assert time.monotonic() - started >= 90
            assert event(response) is None
        print("PASS SSE GET portal subscription survives 90 seconds without business events", flush=True)

    with ThreadPoolExecutor(max_workers=2) as pool:
        futures = [pool.submit(finite), pool.submit(subscription)]
        for task in futures:
            task.result(timeout=115)

    for kind in ("unknown", "partial"):
        with open_stream(kind) as response:
            received = event(response)
            assert received[0] == "stream_error" and received[1]["code"] == "UPSTREAM_RESPONSE_INVALID", received
            assert event(response) is None
    print("PASS stream failures emit contracted errors without raw upstream fallback", flush=True)

    # A single connection budget must apply across all operations of this application.
    settings = admin.json(console, "/manage/admin/settings")
    admin.json(console, "/manage/admin/settings", method="PATCH", payload=dict(settings, max_streams_per_application=1))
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
    print("PASS distributed application stream quota, cancellation and upstream resource release", flush=True)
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
        assert received[0] == "stream_error" and received[1]["code"] == "STREAM_AUTHORIZATION_LOST", received
    finally:
        active.close()
        a.compose("up", "-d", "--wait", "redis")
    a.eventually(lambda: assert_stream_recovers(open_stream))
    print("PASS Redis outage rejects admission, closes lost leases and recovers", flush=True)


def assert_inactive(state, request_id):
    assert request_id in state and not state[request_id]["active"], state
    return True


def assert_stream_recovers(open_stream):
    with open_stream("cancel") as response:
        assert response.status == 200
    return True
