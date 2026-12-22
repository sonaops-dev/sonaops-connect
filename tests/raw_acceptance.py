"""Real opaque form/file transfer, mapping, release evidence and documentation."""

import base64
import hashlib
import http.client
import json
import secrets
import time
import urllib.error
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from copy import deepcopy
from pathlib import Path
from uuid import UUID

from raw_fixture import PDF
from sample_fixtures import api_draft, exchange_case


def summary(content_type, body):
    return {
        "content_type": content_type,
        "bytes": len(body),
        "sha256": "sha256:" + hashlib.sha256(body).hexdigest(),
    }


def sample(content_type, body):
    return {"content_type": content_type, "base64": base64.b64encode(body).decode()}


def check_raw(a):
    admin, _, _ = a.setup()
    base, service, _, _ = a.add_api(admin)
    suffix = secrets.token_hex(4)
    prefix = "/manage/admin"
    media = ["application/pdf", "multipart/form-data", "application/x-www-form-urlencoded"]
    raw_spec = {"media_types": media, "max_bytes": 524288}
    rows = []
    cases = {}
    for mode in (
        "inspect",
        "download",
        "echo",
        "wrong-type",
        "error",
        "too-large",
        "slow",
        "events",
    ):
        upload = mode in ("inspect", "echo", "events")
        request_spec = (
            {"format": "raw", "raw": deepcopy(raw_spec), "body_required": True}
            if upload
            else {"format": "none"}
        )
        response_spec = {
            "mode": "single",
            "format": "raw",
            "status": 200,
            "raw": {"media_types": ["application/pdf"], "max_bytes": 524288},
        }
        if mode == "too-large":
            response_spec["raw"]["max_bytes"] = 1024
        if mode == "inspect":
            response_spec = {
                "mode": "single",
                "format": "json",
                "status": 200,
                "schema": a.object_schema(
                    {
                        "bytes": {"type": "integer"},
                        "sha256": {"type": "string"},
                        "content_type": {"type": "string"},
                    },
                    "bytes",
                    "sha256",
                    "content_type",
                ),
                "mapping": {
                    "properties": {
                        name: {"from": name} for name in ("bytes", "sha256", "content_type")
                    }
                },
            }
        spec = {
            "key": "raw-" + mode + "-" + suffix,
            "name": "Opaque " + mode,
            "group_id": base["group_id"],
            "service_id": service["id"],
            "method": "POST" if upload else "GET",
            "path": "/api/v1/opaque/" + suffix + "/" + mode,
            "service_method": "POST" if upload else "GET",
            "service_path": "/raw/" + mode,
            "timeout_ms": 3000,
            "rate_per_minute": 1000,
            "request_mode": "passthrough" if upload else "transform",
            "response_mode": "transform" if mode in ("inspect", "events") else "passthrough",
            "public_request": request_spec,
            "service_request": deepcopy(request_spec),
            "bindings": [],
            "public_response": response_spec,
            "outcome": {
                "success_statuses": [200],
                "errors": [
                    {"service_status": 403, "status": 403, "code": "DENIED", "message": "Denied"}
                ],
            },
            "transfer_policy": {
                "max_duration_ms": 30000,
                "idle_timeout_ms": 3000,
                "write_timeout_ms": 1000,
            },
        }
        if mode == "events":
            event_schema = a.object_schema({"text": {"type": "string"}}, "text")
            spec["public_response"] = {
                "mode": "events",
                "format": "sse",
                "status": 200,
                "events": {
                    "delta": {
                        "from": "token",
                        "schema": event_schema,
                        "mapping": {"properties": {"text": {"from": "content"}}},
                    },
                    "done": {
                        "from": "finish",
                        "schema": event_schema,
                        "mapping": {"properties": {"text": {"from": "content"}}},
                    },
                },
            }
            spec["stream_policy"] = {
                "kind": "finite",
                "resume": "none",
                "completion_event": "done",
                "error_event": "stream_error",
                "first_event_timeout_ms": 5000,
                "idle_timeout_ms": 10000,
                "heartbeat_interval_ms": 1000,
                "max_duration_ms": 30000,
                "max_event_bytes": 4096,
                "max_events": 100,
                "max_bytes": 1048576,
            }
        row = admin.post(a.console, prefix + "/apis", api_draft(spec), 201)
        rows.append(row)
        cases[row["id"]] = (mode, upload)
    preview = admin.post(
        a.console, prefix + "/publish/plan", {"api_ids": [row["id"] for row in rows]}, 201
    )
    assert any(
        "Raw response bytes" in " ".join(row.get("warnings", [])) for row in preview["added"]
    )
    for candidate in preview["candidates"]:
        mode, upload = cases[candidate["api_id"]]
        body = PDF
        expected = summary("application/pdf", body)
        fixture = {"status": 200, "raw": sample("application/pdf", body)}
        if mode == "inspect":
            fixture = {"status": 200, "body": {**expected, "private": "hidden"}}
        elif mode == "events":
            fixture = {
                "status": 200,
                "events": [
                    {"event": "token", "data": {"content": "uploaded", "private": "hidden"}},
                    {"event": "finish", "data": {"content": "complete"}},
                ],
            }
            expected = {
                "events": [
                    {"event": "delta", "data": {"text": "uploaded"}},
                    {"event": "done", "data": {"text": "complete"}},
                ]
            }
        mapped = {"path": {}, "query": {}, "headers": {}, "has_body": upload}
        if upload:
            mapped["raw"] = summary("application/pdf", body)
        assertion = exchange_case(
            candidate["api_id"],
            {"raw": sample("application/pdf", body)} if upload else {},
            fixture,
            mapped,
            {"status": 200, "code": "OK", "data": expected},
            "success",
        )
        result = admin.post(a.console, prefix + f"/change-sets/{preview['id']}/test", assertion)
        assert result["passed"], result
    reviewed = admin.post(
        a.console,
        prefix + f"/change-sets/{preview['id']}/review",
        {"revision": preview["revision"]},
        201,
    )
    published = admin.post(
        a.console,
        prefix + f"/change-sets/{preview['id']}/publish",
        {"revision": reviewed["revision"], "note": "Opaque body acceptance"},
    )

    def loaded():
        status = admin.json(a.console, prefix + "/gateway-status")
        assert (
            status["release_id"] == published["version_id"]
            and status["generation"] == published["generation"]
        )

    a.eventually(loaded)
    owner = a.provision(admin, api_ids=[r["id"] for r in rows])
    developer, anonymous = a.Browser(), a.Browser()
    a.activate(developer, owner)
    app = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("Opaque client", *rows), 201
    )
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = a.token_for(anonymous, credential)
    by_mode = {cases[row["id"]][0]: row for row in rows}

    def open_response(mode, body=None, content_type=None, expected=200, extra=None):
        row = by_mode[mode]
        headers = {"Authorization": "Bearer " + token, "Accept": "*/*", **(extra or {})}
        if content_type:
            headers["Content-Type"] = content_type
        request = urllib.request.Request(
            a.public + row["path"], data=body, method=row["method"], headers=headers
        )
        try:
            response = anonymous.opener.open(request, timeout=10)
        except urllib.error.HTTPError as error:
            response = error
        assert response.status == expected, (mode, response.status, response.read())
        return response

    form = b"name=%E4%BD%A0%E5%A5%BD&enabled=false&count=0"
    multipart = (
        b'--sonaops-boundary\r\nContent-Disposition: form-data; name="file"; filename="report.pdf"\r\nContent-Type: application/pdf\r\n\r\n'
        + PDF
        + b"\r\n--sonaops-boundary--\r\n"
    )
    for content_type, body in [
        ("application/x-www-form-urlencoded; charset=UTF-8", form),
        ("multipart/form-data; boundary=sonaops-boundary", multipart),
        ("application/pdf", PDF * 8000),
    ]:
        with open_response(
            "inspect", body, content_type, extra={"Cookie": "forged=blocked"}
        ) as response:
            result = json.load(response)
        assert result["data"] == summary(content_type, body), result
        assert "private" not in result["data"]
    with open_response("echo", PDF, "application/pdf") as response:
        assert response.read() == PDF
        assert response.headers["Content-Disposition"] == "attachment; filename=report.pdf"
        assert (
            response.headers.get("Set-Cookie") is None and response.headers.get("X-Private") is None
        )
    with open_response("download") as response:
        assert response.read() == PDF
    with open_response("wrong-type", expected=502) as response:
        assert json.load(response)["code"] == "SERVICE_RESPONSE_INVALID"
    with open_response("error", expected=403) as response:
        assert json.load(response)["code"] == "DENIED"
    with open_response("inspect", b"x" * 524289, "application/pdf", expected=413) as response:
        assert json.load(response)["code"] == "PAYLOAD_TOO_LARGE"
    with open_response("inspect", b"x", "text/html", expected=415) as response:
        assert json.load(response)["code"] == "UNSUPPORTED_MEDIA_TYPE"
    with open_response(
        "inspect", iter([b"x" * 300000, b"y" * 300000]), "application/pdf", expected=504
    ) as response:
        assert json.load(response)["code"] == "OUTCOME_UNKNOWN"
        upload_unknown_id = response.headers["X-Request-ID"]
    with open_response("inspect", iter([]), "application/pdf", expected=400) as response:
        assert json.load(response)["code"] == "INVALID_BODY"
    with open_response(
        "download", extra={"Accept": "application/pdf;q=0,*/*;q=1"}, expected=406
    ) as response:
        assert json.load(response)["code"] == "NOT_ACCEPTABLE"

    def public_connection():
        origin = urllib.parse.urlsplit(a.public)
        if origin.scheme == "https":
            return http.client.HTTPSConnection(origin.hostname, context=a.tls_context, timeout=10)
        return http.client.HTTPConnection(origin.hostname, origin.port, timeout=10)

    multi_accept = public_connection()
    try:
        multi_accept.putrequest("GET", by_mode["download"]["path"])
        multi_accept.putheader("Authorization", "Bearer " + token)
        multi_accept.putheader("Accept", 'text/html;profile="a,b", */*;q=0.8')
        multi_accept.putheader("Accept", "application/pdf;q=0")
        multi_accept.endheaders()
        with multi_accept.getresponse() as response:
            assert response.status == 406 and json.load(response)["code"] == "NOT_ACCEPTABLE"
    finally:
        multi_accept.close()
    print(
        "PASS R21 two Accept field lines and a quoted media parameter reach negotiation", flush=True
    )

    def set_governance(**limits):
        developer.json(
            a.portal,
            f"/manage/portal/applications/{app['id']}",
            method="PUT",
            payload={"governance": limits},
        )

    def assert_app_leases(expected):
        application_id = str(UUID(app["id"]))
        result = a.compose(
            "exec",
            "-T",
            "redis",
            "sh",
            "-c",
            'REDISCLI_AUTH="$(cat /run/secrets/redis_password)" redis-cli --raw ZCARD sonaops:streams:app:'
            + application_id,
            capture=True,
        )
        assert result.stdout.strip() == str(expected), result.stdout

    set_governance(max_streams_per_application=1)
    waiting_upload = public_connection()
    try:
        waiting_upload.putrequest("POST", by_mode["inspect"]["path"])
        waiting_upload.putheader("Authorization", "Bearer " + token)
        waiting_upload.putheader("Content-Type", "application/pdf")
        waiting_upload.putheader("Transfer-Encoding", "chunked")
        waiting_upload.endheaders()
        a.eventually(lambda: assert_app_leases(1), timeout=2)
        with open_response("inspect", PDF, "application/pdf", expected=429) as response:
            assert json.load(response)["code"] == "STREAM_LIMIT_EXCEEDED"
    finally:
        waiting_upload.close()
    a.eventually(lambda: assert_app_leases(0), timeout=5)
    with open_response("inspect", PDF, "application/pdf") as response:
        assert json.load(response)["data"] == summary("application/pdf", PDF)
    set_governance()
    print(
        "PASS R20 a request waiting for its first byte holds a bounded lease and releases it",
        flush=True,
    )

    with open_response("too-large") as response:
        response_limit_id = response.headers["X-Request-ID"]
        try:
            assert response.read(len(PDF)) == PDF
            response.read()
        except (http.client.IncompleteRead, ConnectionResetError):
            pass
        else:
            raise AssertionError("oversized unknown-length download completed successfully")
    response = open_response("slow")
    assert response.read(len(PDF)) == PDF
    response.close()

    def released():
        output = a.compose(
            "exec", "-T", "gateway", "wget", "-qO-", "http://127.0.0.1:28410/metrics", capture=True
        ).stdout
        assert "sonaops_gateway_requests_active 0" in output

    a.eventually(released, timeout=10)
    with open_response("events", PDF, "application/pdf") as response:
        events = response.read().decode()
        assert "event: delta" in events and "event: done" in events and "private" not in events

    set_governance(max_stream_bytes=len(PDF) - 1)
    with open_response("download", expected=413) as response:
        assert json.load(response)["code"] == "TRANSFER_BUDGET_EXCEEDED"
    set_governance(max_stream_bytes=2 * len(PDF) - 1)
    with open_response("echo", PDF, "application/pdf", expected=413) as response:
        assert json.load(response)["code"] == "TRANSFER_BUDGET_EXCEEDED"
    set_governance(max_stream_bytes=2 * len(PDF))
    with open_response("echo", PDF, "application/pdf") as response:
        assert response.read() == PDF
    set_governance(max_stream_bytes=len(PDF))
    with open_response("slow") as response:
        governance_limit_id = response.headers["X-Request-ID"]
        assert response.read(len(PDF)) == PDF
        try:
            response.read()
        except (http.client.IncompleteRead, ConnectionResetError):
            pass
        else:
            raise AssertionError("oversized unknown-length download completed successfully")
    set_governance()
    print(
        "PASS R05/R06 actual application byte budgets, combined upload/download and exact equality",
        flush=True,
    )

    def mixed_request(index):
        started = time.monotonic()
        mode = ("inspect", "download", "events")[index % 3]
        with open_response(
            mode,
            PDF if mode != "download" else None,
            "application/pdf" if mode != "download" else None,
        ) as response:
            payload = response.read()
        if mode == "inspect":
            assert json.loads(payload)["data"] == summary("application/pdf", PDF)
        elif mode == "download":
            assert payload == PDF
        else:
            assert b"event: done" in payload
        return {
            "format": ("json", "raw", "sse")[index % 3],
            "latency_ms": round((time.monotonic() - started) * 1000, 3),
        }

    with ThreadPoolExecutor(max_workers=6) as executor:
        mixed_results = list(executor.map(mixed_request, range(36)))
    Path(
        ".local/runtime-mixed-" + ("https" if a.public.startswith("https:") else "http") + ".json"
    ).write_text(
        json.dumps(
            {
                "concurrency": 6,
                "requests": len(mixed_results),
                "errors": 0,
                "results": mixed_results,
            },
            indent=2,
        )
        + "\n"
    )

    def terminal_logs():
        for mode, protocol, response_format in (
            ("inspect", "http", "json"),
            ("download", "http", "raw"),
            ("events", "stream", "sse"),
        ):
            query = urllib.parse.urlencode({"api_id": by_mode[mode]["id"], "protocol": protocol})
            public = developer.json(a.portal, "/manage/portal/logs?" + query)
            assert public and all(
                row["protocol"] == protocol
                and row["response_format"] == response_format
                and "service_observation" not in row
                for row in public
            ), (mode, public)
            records = admin.json(a.console, "/manage/admin/logs?" + query)
            assert records and all("diagnostics" not in row for row in records)
            success = next((row for row in records if row["outcome"] == "success"), None)
            assert success
            exact = "?request_id=" + success["request_id"]
            detail = admin.json(a.console, "/manage/admin/logs" + exact)[0]["diagnostics"]
            assert detail["version_id"] > 0
            timing = detail["timing"]
            for stage in (
                "authentication",
                "authorization",
                "admission",
                "request_mapping",
                "downstream_write",
            ):
                assert timing[stage + "_us"] >= 0, timing
            attempt = timing["attempts"][0]
            assert 0 <= attempt["first_byte_us"] <= attempt["headers_us"] <= attempt["duration_us"]
            assert attempt["result"] == "response"
            public_detail = developer.json(a.portal, "/manage/portal/logs" + exact)
            assert public_detail and "diagnostics" not in public_detail[0]
            assert any(
                row["code"] == "OK"
                and row["outcome"] == "success"
                and row["service_observation"] == "success"
                and row["response_bytes"] > 0
                for row in records
            ), (mode, records)
        records = admin.json(a.console, "/manage/admin/logs?api_id=" + by_mode["download"]["id"])
        assert any(
            row["code"] == "TRANSFER_BUDGET_EXCEEDED"
            and row["outcome"] == "resource_limit"
            and row["service_observation"] == "ignored"
            for row in records
        ), records
        for mode, request_id, outcome, reason, observation, unknown in (
            ("inspect", upload_unknown_id, "resource_limit", "upload_limit", "ignored", True),
            (
                "too-large",
                response_limit_id,
                "service_failure",
                "service_response_limit",
                "failure",
                False,
            ),
            ("slow", governance_limit_id, "resource_limit", "transfer_budget", "ignored", False),
        ):
            records = admin.json(a.console, "/manage/admin/logs?api_id=" + by_mode[mode]["id"])
            entry = next((row for row in records if row["request_id"] == request_id), None)
            assert entry is not None, (mode, records)
            assert (
                entry["outcome"],
                entry["termination_reason"],
                entry["service_observation"],
                entry["write_outcome_unknown"],
            ) == (outcome, reason, observation, unknown), entry

    a.eventually(terminal_logs)
    print(
        "PASS R22/R23 streamed declaration and governance failures use distinct audit attribution",
        flush=True,
    )
    print(
        "PASS unified actual JSON/raw/SSE audit terminal results and ignored application budget failures",
        flush=True,
    )
    print(
        "PASS R14 actual JSON/raw/SSE mixed load: 36 requests, concurrency 6, zero errors",
        flush=True,
    )
    print(
        "PASS M9 actual form, multipart and large upload bytes, mixed JSON/raw/SSE, safe download headers, limits, error mapping and cancellation",
        flush=True,
    )

    live = admin.post(
        a.console,
        prefix + f"/apis/{by_mode['download']['id']}/test",
        {"mode": "live", "confirm_live": True, "path": {}, "query": {}, "headers": {}},
    )
    assert live["response"]["data"] == summary("application/pdf", PDF), live
    upload_live = admin.post(
        a.console,
        prefix + f"/apis/{by_mode['inspect']['id']}/test",
        {"mode": "live", "confirm_live": True, "raw": sample("application/pdf", PDF)},
    )
    assert upload_live["response"]["data"] == summary("application/pdf", PDF), upload_live
    document = developer.json(a.portal, "/manage/portal/openapi.json")
    download_doc = document["paths"][by_mode["download"]["path"]]["get"]["responses"]["200"]
    assert "application/pdf" in download_doc["content"]
    request_doc = document["paths"][by_mode["inspect"]["path"]]["post"]["requestBody"]
    assert "multipart/form-data" in request_doc["content"]
    bundle = admin.post(
        a.console,
        prefix + "/bundles/export",
        {"name": "raw-transfer-" + suffix, "api_keys": [r["key"] for r in rows]},
    )
    assert bundle["api_version"] == "sonaops.io/v11"
    assert all("transfer_policy" in r["definition"] for r in bundle["apis"])
    assert credential["app_secret"] not in json.dumps(bundle)
    print(
        "PASS M9 reviewed opaque exposure, byte-metadata test evidence, live control tests, authorized OpenAPI and portable contracts",
        flush=True,
    )
