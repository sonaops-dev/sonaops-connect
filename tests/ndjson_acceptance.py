"""Exercise NDJSON drafts, reviewed evidence and public delivery over HTTP or TLS."""

import http.client
import json
import os
import subprocess
import time
import urllib.request
from pathlib import Path
from urllib.parse import urlsplit


def check_ndjson(a):
    admin, developer, client = a.setup()
    base, upstream, _, _ = a.add_api(admin)
    revision = a.published_upstream(admin, upstream)["revision"]
    admin_prefix = "/manage/admin"
    media = "application/x-ndjson"
    routes = {}
    for kind in ("complete", "incomplete", "truncated"):
        eof = kind == "truncated"
        policy = {
            "kind": "finite",
            "resume": "none",
            "completion": "eof" if eof else "record",
            "emit_error_record": kind == "incomplete",
            "first_event_timeout_ms": 0,
            "heartbeat_interval_ms": 0,
            "idle_timeout_ms": 3000,
            "max_duration_ms": 15000,
            "max_event_bytes": 4096,
            "max_events": 20,
            "max_bytes": 65536,
        }
        if not eof:
            policy.update(terminal_field="kind", terminal_value="done")
        routes[kind] = admin.post(
            a.console,
            admin_prefix + "/apis",
            {
                "name": "NDJSON " + kind,
                "group_id": base["group_id"],
                "upstream_id": upstream["id"],
                "upstream_revision": revision,
                "method": "GET",
                "path": "/api/ndjson/" + kind,
                "upstream_method": "GET",
                "upstream_path": "/ndjson/" + kind,
                "public_request": {"format": "none"},
                "upstream_request": {"format": "none"},
                "bindings": [],
                "public_response": {
                    "mode": "records",
                    "format": "ndjson",
                    "status": 200,
                    "schema": a.object_schema(
                        {"kind": {"type": "string"}, "message": {"type": "string"}},
                        "kind",
                        "message",
                    ),
                    "mapping": {
                        "properties": {"kind": {"from": "type"}, "message": {"from": "text"}}
                    },
                },
                "stream_policy": policy,
                "outcome": {"success_statuses": [200]},
            },
            201,
        )
    samples = [
        {"type": "entry", "text": "🌊", "private": "not public"},
        {"type": "done", "text": "complete"},
    ]
    expected = [
        {"kind": "entry", "message": "🌊"},
        {"kind": "done", "message": "complete"},
    ]
    complete = routes["complete"]
    test_base = f"{admin_prefix}/apis/{complete['id']}/test"
    simulated = admin.post(a.console, test_base, {"mode": "simulate", "upstream_records": samples})
    assert simulated["response"]["data"] == {"records": expected}, simulated
    invalid = admin.post(
        a.console, test_base, {"mode": "simulate", "upstream_records": samples[:1]}
    )
    assert invalid["validation"]["code"] == "INVALID_RECORD_FIXTURE", invalid
    raw, headers = admin.send(
        a.console,
        test_base + "/stream",
        method="POST",
        payload={"mode": "live", "confirm_live": True},
    )
    assert headers.get_content_type() == media
    assert [json.loads(line) for line in raw.splitlines()] == expected
    preview = admin.post(
        a.console,
        admin_prefix + "/publish/plan",
        {"api_ids": [r["id"] for r in routes.values()]},
        201,
    )
    changes = admin_prefix + f"/change-sets/{preview['id']}"
    for route in routes.values():
        response = admin.post(
            a.console,
            changes + "/test",
            {
                "api_id": route["id"],
                "input": {},
                "fixture": {"status": 200, "records": samples},
                "expected_upstream": {"path": {}, "query": {}, "headers": {}, "has_body": False},
                "expected": {"status": 200, "code": "OK", "data": {"records": expected}},
            },
        )
        assert response["passed"], response
    reviewed = admin.post(a.console, changes + "/review", {"revision": preview["revision"]}, 201)
    release = admin.post(
        a.console,
        changes + "/publish",
        {"revision": reviewed["revision"], "note": "NDJSON stream acceptance"},
    )

    def loaded():
        assert (
            admin.json(a.console, admin_prefix + "/gateway-status")["generation"]
            == release["generation"]
        )

    a.eventually(loaded)
    owner = a.provision(admin, api_ids=[route["id"] for route in routes.values()])
    a.activate(developer, owner)
    app = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("NDJSON client", *routes.values()), 201
    )
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = a.token_for(client, credential)
    auth = {"Authorization": "Bearer " + token}
    client.send(
        a.public, complete["path"], headers={**auth, "Accept": "text/event-stream"}, status=406
    )
    client.send(
        a.public, complete["path"], headers={**auth, "Last-Event-ID": "forbidden"}, status=400
    )

    def open_stream(kind):
        return client.opener.open(
            urllib.request.Request(
                a.public + routes[kind]["path"], headers={**auth, "Accept": media}
            ),
            timeout=10,
        )

    with open_stream("complete") as response:
        assert response.headers.get_content_type() == media
        first = json.loads(response.readline())
        received = time.monotonic()
        final = json.loads(response.readline())
        assert time.monotonic() - received > 0.25
        assert [first, final] == expected
        assert response.readline() == b""
    with open_stream("incomplete") as response:
        assert json.loads(response.readline()) == expected[0]
        error = json.loads(response.readline())["_stream_error"]
        assert error["code"] == "STREAM_INCOMPLETE", error
        assert error["request_id"] == response.headers["X-Request-ID"]
    origin = urlsplit(a.public)
    if origin.scheme == "https":
        connection = http.client.HTTPSConnection(origin.netloc, timeout=10, context=a.tls_context)
    else:
        connection = http.client.HTTPConnection(origin.netloc, timeout=10)
    try:
        connection.request("GET", routes["truncated"]["path"], headers={**auth, "Accept": media})
        response = connection.getresponse()
        assert response.status == 200 and response.chunked, response.headers
        try:
            response.read()
        except http.client.IncompleteRead as exc:
            assert [json.loads(line) for line in exc.partial.splitlines()] == expected[:1], exc
        else:
            raise AssertionError("invalid NDJSON tail appeared to end cleanly")
    finally:
        connection.close()

    document = developer.json(a.portal, "/manage/portal/openapi.json")
    operation = document["paths"][routes["incomplete"]["path"]]["get"]
    item = operation["responses"]["200"]["content"][media]["itemSchema"]
    assert any("_stream_error" in variant["properties"] for variant in item["oneOf"])
    assert operation["x-sonaops-stream"]["terminal_field"] == "kind"
    if os.getenv("SONAOPS_NDJSON_BROWSER") == "1":
        artifact = Path(a.env).parent / "ndjson-browser.json"
        try:
            artifact.write_text(
                json.dumps(
                    {
                        "admin_email": a.admin_email,
                        "admin_password": a.password,
                        "developer_email": owner["email"],
                        "developer_password": a.password,
                        "group_id": base["group_id"],
                        "upstream_id": upstream["id"],
                        "app_id": app["id"],
                        "routes": routes,
                    }
                )
            )
            subprocess.run(
                [
                    "pnpm",
                    "exec",
                    "node",
                    "web/ndjson-browser-acceptance.mjs",
                    str(a.env),
                    str(artifact),
                ],
                check=True,
            )
        finally:
            artifact.unlink(missing_ok=True)
    print(
        "PASS M14 NDJSON reviewed drafts, simulation, live debug, incrementality and termination",
        flush=True,
    )
