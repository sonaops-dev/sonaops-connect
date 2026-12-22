"""Exercise scoped SSE resume over the edge and on two Gateway processes."""

import http.client
import json
import subprocess
import time
import urllib.request
from urllib.parse import urlsplit

from sample_fixtures import api_draft, exchange_case


def frames(response):
    events = []
    event = {}
    for line in response:
        line = line.decode().rstrip("\r\n")
        if not line:
            if "data" in event:
                event["data"] = json.loads(event["data"])
                events.append(event)
            event = {}
        elif not line.startswith(":"):
            key, _, value = line.partition(":")
            event[key] = value.removeprefix(" ")
    return events


def check_cursor(a):
    admin, developer, client = a.setup()
    base, service, _, _ = a.add_api(admin)
    prefix = "/manage/admin"
    routes = {}
    for version in ("v1", "v2", "none"):
        resume = version != "none"
        policy = {
            "kind": "subscription",
            "resume": "service_cursor" if resume else "none",
            "first_event_timeout_ms": 0,
            "idle_timeout_ms": 3000,
            "heartbeat_interval_ms": 1000,
            "max_duration_ms": 10000,
            "max_event_bytes": 4096,
            "max_events": 100,
            "max_bytes": 65536,
        }
        if resume:
            policy["cursor_retention_seconds"] = 6
        routes[version] = admin.post(
            a.console,
            prefix + "/apis",
            api_draft(
                {
                    "name": "SSE resume " + version,
                    "group_id": base["group_id"],
                    "service_id": service["id"],
                    "method": "GET",
                    "path": "/api/v1/cursor/stream-" + version,
                    "service_method": "GET",
                    "service_path": "/sse-cursor",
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
                                "schema": a.object_schema({"text": {"type": "string"}}, "text"),
                                "mapping": {"properties": {"text": {"from": "content"}}},
                            }
                        },
                    },
                    "call_policy": {"public_semantics": "safe", "service_semantics": "safe"},
                    "stream_policy": policy,
                    "outcome": {
                        "success_statuses": [200],
                        "errors": [
                            {
                                "service_status": 403,
                                "status": 403,
                                "code": "CURSOR_DENIED",
                                "message": "Access denied",
                            },
                            {
                                "service_status": 410,
                                "status": 410,
                                "code": "CURSOR_EXPIRED",
                                "message": "Cursor expired",
                            },
                        ],
                    },
                }
            ),
            201,
        )
    preview = admin.post(
        a.console, prefix + "/publish/plan", {"api_ids": [r["id"] for r in routes.values()]}, 201
    )
    changes = prefix + f"/change-sets/{preview['id']}"
    for candidate in preview["candidates"]:
        resume = candidate["definition"]["stream_policy"]["resume"] == "service_cursor"
        sample = {"event": "token", "data": {"content": "initial", "private": "hidden"}}
        expected = {"event": "delta", "data": {"text": "initial"}}
        if resume:
            sample["id"] = expected["id"] = "sample-cursor"
        result = admin.post(
            a.console,
            changes + "/test",
            exchange_case(
                candidate["api_id"],
                {},
                {"status": 200, "events": [sample]},
                {"path": {}, "query": {}, "headers": {}, "has_body": False},
                {"status": 200, "code": "OK", "data": {"events": [expected]}},
                "success",
            ),
        )
        assert result["passed"], result
    reviewed = admin.post(a.console, changes + "/review", {"revision": preview["revision"]}, 201)
    release = admin.post(a.console, changes + "/publish", {"revision": reviewed["revision"]})

    def loaded():
        assert (
            admin.json(a.console, prefix + "/gateway-status")["generation"] == release["generation"]
        )

    a.eventually(loaded)
    owner = a.provision(admin, api_ids=[route["id"] for route in routes.values()])
    a.activate(developer, owner)

    def issue(name):
        app = developer.post(
            a.portal, "/manage/portal/applications", a.app_spec(name, *routes.values()), 201
        )
        credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
        return credential, a.token_for(client, credential)[0]

    credential, token = issue("Cursor owner")
    _, other_app_token = issue("Second app")
    url = urlsplit(a.public)
    path = routes["v1"]["path"]

    def headers(access=token, resume=None):
        result = {"Authorization": "Bearer " + access, "Accept": "text/event-stream"}
        if resume is not None:
            result["Last-Event-ID"] = resume
        return result

    def public_events(version="v1", resume=None):
        req = urllib.request.Request(
            a.public + routes[version]["path"], headers=headers(resume=resume)
        )
        with client.opener.open(req, timeout=8) as response:
            return frames(response)

    initial = public_events()
    assert [frame["data"] for frame in initial] == [{"text": "0"}, {"text": "1"}]
    last = initial[-1]["id"]
    resumed = public_events(resume=last)
    assert resumed[0] == initial[-1]
    assert resumed[1]["data"] == {"text": "2"}
    assert all("id" not in frame for frame in public_events("none"))

    for version, access, cursor, status, code in (
        ("v1", other_app_token, last, 403, "CURSOR_DENIED"),
        ("v2", token, last, 403, "CURSOR_DENIED"),
        ("v1", token, "one,two", 400, "INVALID_STREAM_CURSOR"),
        ("none", token, last, 400, "RESUME_NOT_SUPPORTED"),
    ):
        out, _ = client.send(
            a.public, routes[version]["path"], status=status, headers=headers(access, cursor)
        )
        assert out["code"] == code

    conn = (
        http.client.HTTPSConnection(url.hostname, url.port, context=a.tls_context, timeout=8)
        if url.scheme == "https"
        else http.client.HTTPConnection(url.hostname, url.port, timeout=8)
    )
    try:
        conn.putrequest("GET", path)
        for key, value in headers().items():
            conn.putheader(key, value)
        conn.putheader("Last-Event-ID", last)
        conn.putheader("Last-Event-ID", last)
        conn.endheaders()
        response = conn.getresponse()
        assert response.status == 400
        assert json.load(response)["code"] == "INVALID_STREAM_CURSOR"
    finally:
        conn.close()

    check_cross_instance(a, path, token)
    expired = public_events()[-1]["id"]
    time.sleep(6.2)
    out, _ = client.send(a.public, path, status=410, headers=headers(resume=expired))
    assert out["code"] == "CURSOR_EXPIRED"
    current = public_events()[-1]["id"]
    a.set_grants(admin, owner, routes["v2"], routes["none"])
    reissued, _ = a.eventually(lambda: a.token_for(client, credential))
    out, _ = client.send(a.public, path, status=403, headers=headers(reissued, current))
    assert out["code"] == "ACCESS_DENIED"
    print(
        "PASS M14 SSE cursor replay, cross-instance resume, scoping, expiry, malformed and revoked access",
        flush=True,
    )


def check_cross_instance(a, path, token):
    a.compose("up", "-d", "--no-deps", "--scale", "gateway=2", "--wait", "gateway")
    try:
        containers = a.compose("ps", "-q", "gateway", capture=True).stdout.split()
        assert len(containers) == 2
        peers = []
        for container in containers:
            inspect = subprocess.run(
                ["docker", "inspect", "--format", "{{json .NetworkSettings.Networks}}", container],
                check=True,
                capture_output=True,
                text=True,
            )
            peers.append(
                next(
                    item["IPAddress"]
                    for network, item in json.loads(inspect.stdout).items()
                    if network.endswith("_fixture")
                )
            )

        # Send fixture credentials only through stdin, including on failure.
        script = """
import json, sys, urllib.request
p = json.load(sys.stdin)
h = {"Host": p["host"], "Authorization": "Bearer " + p["token"], "Accept": "text/event-stream"}
if p.get("cursor"):
    h["Last-Event-ID"] = p["cursor"]
url = "http://" + p["ip"] + ":28410" + p["path"]
with urllib.request.urlopen(urllib.request.Request(url, headers=h), timeout=8) as r:
    print(json.dumps([[line[4:].strip(), next(r).decode().strip(), next(r).decode().strip()]
                      for raw in r if (line := raw.decode()).startswith("id: ")]))
"""

        def request(peer, resume=None):
            result = subprocess.run(
                [
                    "./scripts/compose.sh",
                    "-p",
                    a.sys.argv[2],
                    "--env-file",
                    str(a.env),
                    *a.compose_files,
                    "exec",
                    "-T",
                    "fixture",
                    "python",
                    "-c",
                    script,
                ],
                input=json.dumps(
                    {
                        "host": urlsplit(a.public).netloc,
                        "ip": peer,
                        "path": path,
                        "token": token,
                        "cursor": resume,
                    }
                ),
                capture_output=True,
                text=True,
            )
            assert result.returncode == 0, "stream was unavailable from the chosen Gateway"
            return json.loads(result.stdout)

        a.eventually(lambda: request(peers[1]))
        first = request(peers[0])
        replay = request(peers[1], first[-1][0])
        assert replay[0] == first[-1]
        assert json.loads(replay[1][2].removeprefix("data: ")) == {"text": "2"}
    finally:
        a.compose("up", "-d", "--no-deps", "--scale", "gateway=1", "--wait", "gateway")
