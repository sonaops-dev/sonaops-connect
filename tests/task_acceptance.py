"""Task templates, reviewed family publication and durable upstream lifecycle."""

import base64
import hashlib
import json
import os
import secrets
import subprocess
import urllib.request
from urllib.error import HTTPError
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from management_acceptance import bearer, call_tool, grant_resources, token_request
from raw_acceptance import sample, summary
from raw_fixture import PDF
from task_fixture import KEY_RETENTION, RESULT_RETENTION, STATUS_RETENTION


def check_tasks(a):
    admin, _, _ = a.setup()
    base, upstream, _, _ = a.add_api(admin)
    suffix = secrets.token_hex(4)
    prefix = "/manage/admin"
    path = "/api/jobs-" + suffix
    form = {
        "name": "Durable export",
        "key": "tasks." + suffix,
        "group_id": base["group_id"],
        "upstream_id": upstream["id"],
        "public_base_path": path,
        "upstream_base_path": "/jobs",
        "version": "v1",
        "recover_by_key": True,
        "include_cancel": True,
        "include_events": True,
        "result_mode": "resource",
        "result_format": "raw",
        "status_retention_seconds": STATUS_RETENTION,
        "result_retention_seconds": RESULT_RETENTION,
        "key_retention_seconds": KEY_RETENTION,
    }
    # All management surfaces share the same template service and scope checks.
    client_form = {
        "name": "Task management fixture",
        "description": "",
        "enabled": True,
        "allow_rest": True,
        "allow_mcp": True,
        "scopes": ["apis:read", "apis:write"],
        "allowed_cidrs": [],
        "requests_per_minute": 300,
    }
    management_client = admin.post(a.console, prefix + "/management-clients", client_form, 201)
    issued = admin.post(
        a.console, prefix + f"/management-clients/{management_client['id']}/credentials", {}, 201
    )
    anonymous = a.Browser()
    credentials = (anonymous, a.management, management_client["client_id"], issued["client_secret"])
    mcp_token = token_request(*credentials, resource=a.management + "/mcp")["access_token"]
    read_token = token_request(*credentials, resource=a.management + "/mcp", scope="apis:read")[
        "access_token"
    ]
    call_tool(
        anonymous, a.management, read_token, "plan_task_template", form, error="TOOL_UNAVAILABLE"
    )
    mcp_form = {**form, "key": "mcp.tasks." + suffix, "public_base_path": "/api/mcp-jobs-" + suffix}
    call_tool(
        anonymous, a.management, mcp_token, "plan_task_template", mcp_form, error="ACCESS_DENIED"
    )
    grant_resources(admin, a.console, management_client)
    mcp_plan = call_tool(anonymous, a.management, mcp_token, "plan_task_template", mcp_form)
    mcp_rows = call_tool(
        anonymous,
        a.management,
        mcp_token,
        "create_task_template",
        {"input": mcp_form, "revision": mcp_plan["revision"]},
    )["items"]
    assert len(mcp_rows) == 6 and not any(row["published"] for row in mcp_rows)
    rest_read = token_request(*credentials, scope="apis:read")["access_token"]
    anonymous.json(
        a.management,
        "/v1/task-templates/plan",
        method="POST",
        payload=form,
        headers=bearer(rest_read),
        status=403,
    )
    planned = admin.post(a.console, prefix + "/task-templates/plan", form)
    assert len(planned["apis"]) == 6
    minimal_form = {
        **form,
        "version": "v2",
        "public_base_path": "/api/jobs-v2-" + suffix,
        "recover_by_key": False,
        "include_cancel": False,
        "include_events": False,
        "result_mode": "none",
        "result_format": "",
        "result_retention_seconds": 0,
    }
    minimal = admin.post(a.console, prefix + "/task-templates/plan", minimal_form)
    assert [row["task"]["role"] for row in minimal["apis"]] == ["submit", "status"]
    assert "result_path" not in minimal["apis"][0]["call_policy"]["idempotency"]
    inline = admin.post(
        a.console,
        prefix + "/task-templates/plan",
        {**minimal_form, "result_mode": "inline", "result_retention_seconds": 86400},
    )
    inline_schema = inline["apis"][1]["public_response"]["schema"]
    assert "result" in inline_schema["properties"] and "result" not in inline_schema["required"]
    wrong = {"input": form, "revision": "sha256:" + "0" * 64}
    admin.post(a.console, prefix + "/task-templates", wrong, 409)
    rows = admin.post(
        a.console, prefix + "/task-templates", {"input": form, "revision": planned["revision"]}, 201
    )
    by_role = {row["task"]["role"]: row for row in rows}
    # A collision late in a family must roll back the earlier inserts too.
    admin.post(
        a.console, prefix + "/task-templates", {"input": form, "revision": planned["revision"]}, 409
    )
    assert (
        len(
            [
                r
                for r in admin.json(a.console, prefix + "/apis")
                if r.get("task", {}).get("family") == form["key"]
            ]
        )
        == 6
    )
    admin.post(a.console, prefix + "/publish/plan", {"api_ids": [rows[0]["id"]]}, 409)
    preview = admin.post(
        a.console, prefix + "/publish/plan", {"api_ids": [row["id"] for row in rows]}, 201
    )
    representation = {"task_id": "sample-task", "state": "queued", "progress": 0}
    for candidate in preview["candidates"]:
        route = candidate["definition"]
        role = route["task"]["role"]
        values = {}
        mapped = {"path": {}, "query": {}, "headers": {}, "has_body": False}
        fixture = {"status": 200, "body": representation}
        expected = {"status": 200, "code": "OK", "data": representation}
        if role == "submit":
            values = {"body": {"input": "sample"}}
            mapped.update(body={"input": "sample"}, has_body=True)
            fixture["status"] = 202
            expected["status"] = 202
        else:
            name = "key" if role == "lookup" else "id"
            values = {"path": {name: "sample-task"}}
            mapped["path"] = {name: "sample-task"}
        if role == "result":
            fixture = {"status": 200, "raw": sample("application/pdf", PDF)}
            expected["data"] = summary("application/pdf", PDF)
        elif role == "events":
            terminal = {**representation, "state": "succeeded", "progress": 100}
            fixture = {
                "status": 200,
                "events": [
                    {"event": "progress", "data": representation},
                    {"event": "done", "data": terminal},
                ],
            }
            expected["data"] = {
                "events": [
                    {"event": "progress", "data": representation},
                    {"event": "done", "data": terminal},
                ]
            }
        else:
            expected["headers"] = {
                "Location": [path + "/sample-task"],
                "Retry-After": ["2"],
                "Cache-Control": ["no-store"],
            }
        tested = admin.post(
            a.console,
            prefix + f"/change-sets/{preview['id']}/test",
            {
                "api_id": candidate["api_id"],
                "input": values,
                "fixture": fixture,
                "expected_upstream": mapped,
                "expected": expected,
            },
        )
        assert tested["passed"], tested
    reviewed = admin.post(
        a.console,
        prefix + f"/change-sets/{preview['id']}/review",
        {"revision": preview["revision"]},
        201,
    )
    release = admin.post(
        a.console,
        prefix + f"/change-sets/{preview['id']}/publish",
        {"revision": reviewed["revision"], "note": "Task family acceptance"},
    )

    def loaded():
        status = admin.json(a.console, prefix + "/gateway-status")
        assert status["generation"] == release["generation"]

    a.eventually(loaded)
    by_id = {role: row["id"] for role, row in by_role.items()}
    denied = a.provision(
        admin,
        email="incomplete-tasks-" + suffix + "@fixture.invalid",
        api_ids=[by_id["submit"]],
        status=409,
    )
    assert by_id["status"] in str(denied) and by_id["lookup"] in str(denied), denied
    owner = a.provision(admin, api_ids=[row["id"] for row in rows])
    developer, client = a.Browser(), a.Browser()
    a.activate(developer, owner)
    denied = developer.post(
        a.portal,
        "/manage/portal/applications",
        a.app_spec("Incomplete task client", by_role["submit"], by_role["status"]),
        409,
    )
    assert by_id["lookup"] in str(denied), denied
    app = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("Task client", *rows), 201
    )
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = a.token_for(client, credential)
    headers = {"Authorization": "Bearer " + token}

    def request(role, task="", *, payload=None, status=200, key=None, access=None):
        row = by_role[role]
        route = row["path"].replace("{id}", task).replace("{key}", task)
        return client.send(
            a.public,
            route,
            method=row["method"],
            payload=payload,
            status=status,
            headers={**(access or headers), **({"Idempotency-Key": key} if key else {})},
        )

    request("submit", payload={"input": "normal"}, status=400)
    key = "task-" + secrets.token_hex(12)
    submitted, h = request("submit", payload={"input": "normal"}, status=202, key=key)
    task = submitted["data"]["task_id"]
    assert h["Location"] == path + "/" + task and h["Retry-After"] == "2"
    assert "private" not in json.dumps(submitted)
    repeat, _ = request("submit", payload={"input": "normal"}, status=202, key=key)
    assert repeat["data"]["task_id"] == task
    request("submit", payload={"input": "different"}, status=409, key=key)

    concurrent_key = "concurrent-" + secrets.token_hex(10)

    def submit_concurrent():
        response, _ = request("submit", payload={"input": "normal"}, status=202, key=concurrent_key)
        return response["data"]["task_id"]

    with ThreadPoolExecutor(max_workers=4) as pool:
        ids = [pool.submit(submit_concurrent) for _ in range(4)]
        assert len({future.result() for future in ids}) == 1

    lookup, _ = request("lookup", key)
    assert lookup["data"]["task_id"] == task

    def done():
        current, h = request("status", task)
        assert current["data"]["state"] == "succeeded", current
        assert "Retry-After" not in h

    a.eventually(done)
    result, h = request("result", task)
    assert result == PDF and h.get_content_type() == "application/pdf"
    request("cancel", task, status=409)
    # Both cancellation and transport disconnection leave task semantics upstream.
    pending, _ = request(
        "submit",
        payload={"input": "wait-for-cancel"},
        status=202,
        key="cancel-" + secrets.token_hex(10),
    )
    pending_id = pending["data"]["task_id"]
    not_ready, _ = request("result", pending_id, status=409)
    assert not_ready["code"] == "TASK_NOT_READY", not_ready
    stream = client.opener.open(
        urllib.request.Request(a.public + path + "/" + pending_id + "/events", headers=headers),
        timeout=10,
    )
    assert stream.readline().startswith(b"event: progress")
    stream.close()
    current, _ = request("status", pending_id)
    assert current["data"]["state"] in {"queued", "running"}
    # Fixture restart loses sockets but preserves persisted business jobs.
    a.compose("restart", "fixture")
    current, _ = a.eventually(lambda: request("status", pending_id))
    assert current["data"]["task_id"] == pending_id, current
    assert current["data"]["state"] in {"queued", "running"}, current
    cancelled, _ = request("cancel", pending_id)
    assert cancelled["data"]["state"] == "cancelled"
    cancelled2, _ = request("cancel", pending_id)
    assert cancelled2["data"] == cancelled["data"]
    cancelled_result, _ = request("result", pending_id, status=409)
    assert cancelled_result["code"] == "TASK_CANCELLED", cancelled_result
    unknown_key = "unknown-" + secrets.token_hex(10)
    unknown, _ = request("submit", payload={"input": "unknown"}, status=504, key=unknown_key)
    assert unknown["code"] == "OUTCOME_UNKNOWN", unknown

    def assert_unknown_audit():
        rows = admin.json(a.console, f"{prefix}/logs?api_id={by_role['submit']['id']}&status=504")
        row = next((row for row in rows if row["request_id"] == unknown["request_id"]), None)
        assert row and row["code"] == "OUTCOME_UNKNOWN", rows
        assert row["write_outcome_unknown"] and row["termination_reason"] == "upstream_transport", (
            row
        )
        assert unknown_key not in json.dumps(row), row

    a.eventually(assert_unknown_audit)
    recovered, _ = request("lookup", unknown_key)
    recovered_id = recovered["data"]["task_id"]
    repeat, _ = request("submit", payload={"input": "unknown"}, status=202, key=unknown_key)
    assert repeat["data"]["task_id"] == recovered_id
    # Same developer, different application: gateway API rights do not grant task ownership.
    other = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("Other task client", *rows), 201
    )
    other_key = developer.post(a.portal, f"/auth/apps/{other['id']}/credentials", {}, 201)
    other_token, _ = a.token_for(client, other_key)
    for role in ("status", "cancel", "result", "events"):
        request(role, task, status=403, access={"Authorization": "Bearer " + other_token})
    request("lookup", key, status=404, access={"Authorization": "Bearer " + other_token})
    foreign_owner = a.provision(
        admin, "foreign-tasks-" + suffix + "@fixture.invalid", [row["id"] for row in rows]
    )
    foreign = a.Browser()
    a.activate(foreign, foreign_owner)
    foreign_app = foreign.post(
        a.portal, "/manage/portal/applications", a.app_spec("Foreign task client", *rows), 201
    )
    foreign_credential = foreign.post(
        a.portal, f"/auth/apps/{foreign_app['id']}/credentials", {}, 201
    )
    foreign_token, _ = a.token_for(client, foreign_credential)
    for role in ("status", "cancel", "result", "events"):
        request(role, task, status=403, access={"Authorization": "Bearer " + foreign_token})
    failed, _ = request(
        "submit", payload={"input": "fail"}, status=202, key="fail-" + secrets.token_hex(10)
    )
    failure_id = failed["data"]["task_id"]

    def failed_state():
        current, _ = request("status", failure_id)
        assert current["data"]["state"] == "failed"

    a.eventually(failed_state)
    failed_result, _ = request("result", failure_id, status=409)
    assert failed_result["code"] == "TASK_FAILED", failed_result
    expired_key = "expired-" + secrets.token_hex(10)
    expired, _ = request("submit", payload={"input": "expired-result"}, status=202, key=expired_key)
    expired_id = expired["data"]["task_id"]
    current, _ = request("status", expired_id)
    assert current["data"]["state"] == "succeeded", current
    response, _ = request("result", expired_id, status=410)
    assert response["code"] == "TASK_EXPIRED", response
    response, _ = request("lookup", expired_key, status=410)
    assert response["code"] == "TASK_EXPIRED", response
    events, _ = request("events", task)
    assert b"event: done" in events and b"private" not in events
    document = developer.json(a.portal, "/manage/portal/openapi.json")
    assert (
        document["paths"][path]["post"]["x-sonaops-task"]["operations"]["result"]
        == path + "/{id}/result"
    )
    bundle = admin.post(
        a.console,
        prefix + "/bundles/export",
        {"name": "tasks-" + suffix, "api_keys": [row["key"] for row in rows]},
    )
    assert bundle["api_version"] == "sonaops.io/v7" and len(bundle["apis"]) == 6
    assert all(row["definition"]["task"]["family"] == form["key"] for row in bundle["apis"])
    individual_doc = developer.json(
        a.portal, f"/manage/portal/catalog/{by_role['submit']['id']}/openapi.json"
    )
    assert individual_doc["paths"][path]["post"]["x-sonaops-task"]["operations"] == {"submit": path}
    if os.getenv("SONAOPS_TASKS_BROWSER") == "1":
        artifact = Path(a.env).parent / "task-browser.json"
        artifact.write_text(
            json.dumps(
                {
                    "admin_email": a.admin_email,
                    "admin_password": a.password,
                    "developer_email": owner["email"],
                    "developer_password": a.password,
                    "routes": by_role,
                    "group_id": base["group_id"],
                    "upstream_id": upstream["id"],
                    "unknown_request_id": unknown["request_id"],
                }
            )
        )
        subprocess.run(
            ["pnpm", "exec", "node", "web/task-browser-acceptance.mjs", str(a.env), str(artifact)],
            check=True,
        )
        artifact.unlink()
    # A retained submit grant loses its execution dependency when lookup is revoked.
    # Existing task status remains accessible with a newly issued token.
    selected = [row for row in rows if row["id"] != by_id["lookup"]]
    a.set_grants(admin, owner, *selected)
    new_token, _ = a.eventually(lambda: a.token_for(client, credential))
    new_access = {"Authorization": "Bearer " + new_token}
    request("status", task, access=new_access)
    request("lookup", key, status=403, access=new_access)
    request(
        "submit",
        payload={"input": "normal"},
        status=403,
        key="revoked-" + secrets.token_hex(10),
        access=new_access,
    )
    a.set_grants(admin, owner, *rows)
    a.set_app_scope(developer, app, *rows)
    restored_token, _ = a.eventually(lambda: a.token_for(client, credential))
    restored = {"Authorization": "Bearer " + restored_token}
    recovered, _ = request("lookup", key, access=restored)
    assert recovered["data"]["task_id"] == task
    response, _ = request(
        "submit",
        payload={"input": "normal"},
        status=202,
        key="restored-" + secrets.token_hex(10),
        access=restored,
    )
    assert response["data"]["task_id"] != task
    print(
        "PASS M12 optional task roles, atomic drafts, reviewed publication and explicit grant dependencies",
        flush=True,
    )
    print(
        "PASS M12 concurrent durable deduplication, unknown recovery, expiry, PDF, stream lifecycle and ownership isolation",
        flush=True,
    )
    if os.getenv("SONAOPS_FILE_TASKS") == "1":
        check_file_tasks(a, admin, minimal_form, suffix)


def check_file_tasks(a, admin, template, suffix):
    prefix = "/manage/admin"
    path = "/api/file-jobs-" + suffix
    form = {
        **template,
        "key": "file.tasks." + suffix,
        "public_base_path": path,
        "upstream_base_path": "/file-jobs",
        "recover_by_key": True,
        "file_input": "raw_sha256_atomic",
        "request_media_types": ["application/pdf"],
        "max_upload_bytes": 1048576,
    }

    def digest(payload):
        return "sha-256=:" + base64.b64encode(hashlib.sha256(payload).digest()).decode() + ":"

    planned = admin.post(a.console, prefix + "/task-templates/plan", form)
    rows = admin.post(
        a.console, prefix + "/task-templates", {"input": form, "revision": planned["revision"]}, 201
    )
    plan = admin.post(
        a.console, prefix + "/publish/plan", {"api_ids": [row["id"] for row in rows]}, 201
    )
    for candidate in plan["candidates"]:
        role = candidate["definition"]["task"]["role"]
        values = {}
        mapped = {"path": {}, "query": {}, "headers": {}, "has_body": False}
        status = 202 if role == "submit" else 200
        task = {"task_id": "sample-task", "state": "queued", "progress": 0}
        if role == "submit":
            values = {
                "raw": sample("application/pdf", PDF),
                "headers": {"Content-Digest": [digest(PDF)]},
            }
            mapped.update(raw=summary("application/pdf", PDF), has_body=True)
        else:
            parameter = "key" if role == "lookup" else "id"
            values = {"path": {parameter: "sample-task"}}
            mapped["path"] = values["path"]
        result = admin.post(
            a.console,
            prefix + f"/change-sets/{plan['id']}/test",
            {
                "api_id": candidate["api_id"],
                "input": values,
                "fixture": {"status": status, "body": task},
                "expected_upstream": mapped,
                "expected": {
                    "status": status,
                    "code": "OK",
                    "data": task,
                    "headers": {
                        "Location": [path + "/sample-task"],
                        "Retry-After": ["2"],
                        "Cache-Control": ["no-store"],
                    },
                },
            },
        )
        assert result["passed"], result
    reviewed = admin.post(
        a.console, prefix + f"/change-sets/{plan['id']}/review", {"revision": plan["revision"]}, 201
    )
    release = admin.post(
        a.console, prefix + f"/change-sets/{plan['id']}/publish", {"revision": reviewed["revision"]}
    )

    def loaded():
        status = admin.json(a.console, prefix + "/gateway-status")
        assert status["generation"] == release["generation"]

    a.eventually(loaded)
    owner = a.provision(
        admin,
        email="file-tasks-" + suffix + "@fixture.invalid",
        api_ids=[row["id"] for row in rows],
    )
    developer, client = a.Browser(), a.Browser()
    a.activate(developer, owner)
    app = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("File task client", *rows), 201
    )
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = a.token_for(client, credential)

    def call(payload, key, status, *, claimed=None, omit=False):
        headers = {
            "Authorization": "Bearer " + token,
            "Idempotency-Key": key,
            "Content-Type": "application/pdf",
        }
        if not omit:
            headers["Content-Digest"] = digest(payload) if claimed is None else claimed
        request = urllib.request.Request(
            a.public + path, data=payload, method="POST", headers=headers
        )
        try:
            response = client.opener.open(request, timeout=10)
        except HTTPError as err:
            response = err
        with response:
            out = json.loads(response.read())
            assert response.status == status, (response.status, out)
            assert ("Location" in response.headers) == (status == 202)
            return out

    key = "file-" + secrets.token_hex(8)
    assert call(PDF, key + "-missing", 400, omit=True)["code"] == "INVALID_FIELD"
    failed_key = key + "-invalid"
    assert (
        call(PDF, failed_key, 400, claimed=digest(PDF + b"x"))["code"] == "CONTENT_DIGEST_MISMATCH"
    )
    client.send(
        a.public,
        path + "/requests/" + failed_key + "/task",
        status=404,
        headers={"Authorization": "Bearer " + token},
    )
    one = call(PDF, key, 202)
    two = call(PDF, key, 202)
    assert one["data"]["task_id"] == two["data"]["task_id"]
    assert call(PDF + b"x", key, 409)["code"] == "TASK_CONFLICT"
    print(
        "PASS M14 composed atomic Raw file task, verified upload and durable deduplication",
        flush=True,
    )
