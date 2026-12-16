"""Task templates, reviewed family publication and durable upstream lifecycle."""

import json
import os
import secrets
import subprocess
import urllib.error
import urllib.request
from pathlib import Path

from management_acceptance import bearer, call_tool, grant_resources, token_request
from raw_acceptance import sample, summary
from raw_fixture import PDF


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
        "include_events": True,
        "result_format": "raw",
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
    owner = a.provision(admin, api_ids=[row["id"] for row in rows])
    developer, client = a.Browser(), a.Browser()
    a.activate(developer, owner)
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
    request("result", task, status=409)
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
    slow, _ = request(
        "submit", payload={"input": "slow"}, status=202, key="slow-" + secrets.token_hex(10)
    )
    slow_id = slow["data"]["task_id"]
    stream = client.opener.open(
        urllib.request.Request(a.public + path + "/" + slow_id + "/events", headers=headers),
        timeout=10,
    )
    assert stream.readline().startswith(b"event: progress")
    stream.close()
    current, _ = request("status", slow_id)
    assert current["data"]["state"] in {"queued", "running"}
    # Fixture restart loses sockets but preserves persisted business jobs.
    a.compose("restart", "fixture")
    a.eventually(lambda: request("status", slow_id))
    cancelled, _ = request("cancel", slow_id)
    assert cancelled["data"]["state"] == "cancelled"
    cancelled2, _ = request("cancel", slow_id)
    assert cancelled2["data"] == cancelled["data"]
    request("result", slow_id, status=409)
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
    assert bundle["api_version"] == "sonaops.io/v4" and len(bundle["apis"]) == 6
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
    print(
        "PASS M10 atomic draft templates, complete-family reviewed publication, local task headers and portable relations",
        flush=True,
    )
    print(
        "PASS M10 durable submit, idempotency conflict/unknown recovery, polling, SSE disconnect, upstream restart, PDF results, cancellation and ownership isolation",
        flush=True,
    )
