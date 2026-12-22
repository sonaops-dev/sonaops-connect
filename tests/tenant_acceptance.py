"""Verify object, event and cursor ownership after gateway API authorization."""

import secrets
from urllib.parse import urlencode

from sample_fixtures import api_draft


def check_tenant_isolation(a, admin, base_api, service):
    suffix = secrets.token_hex(4)
    prefix = "/api/v1/tenant-" + suffix + "/tasks"
    item_schema = a.object_schema(
        {"id": {"type": "string"}, "value": {"type": "integer"}}, "id", "value"
    )
    specs = {
        "create": ("POST", prefix, "/tenant/tasks", 201, item_schema),
        "result": ("GET", prefix + "/{id}", "/tenant/tasks/{id}", 200, item_schema),
        "cursor": (
            "GET",
            prefix + "/{id}/cursor",
            "/tenant/tasks/{id}/cursor",
            200,
            a.object_schema({"cursor": {"type": "string"}}, "cursor"),
        ),
        "events": ("GET", prefix + "/{id}/events", "/tenant/tasks/{id}/events", 200, None),
    }
    apis = {}
    for name, (method, path, target, status, schema) in specs.items():
        public, remote, bindings = {}, {}, []
        if name == "create":
            body = a.object_schema({"value": {"type": "integer"}}, "value")
            public = {"body": body, "body_required": True}
            remote = {"body": body, "body_required": True}
            bindings.append(a.binding("body.value", "public", ref="body.value"))
        else:
            public = {"path": {"id": a.parameter("string", required=True)}}
            remote = {"path": {"id": a.parameter("string", required=True)}}
            bindings.append(a.binding("path.id", "public", ref="path.id"))
        if name == "events":
            public["query"] = {"cursor": a.parameter("string")}
            remote["query"] = {"cursor": a.parameter("string")}
            bindings.append(a.binding("query.cursor", "public", ref="query.cursor"))
            event_schema = a.object_schema({"text": {"type": "string"}}, "text")
            response = {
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
        else:
            response = {
                "mode": "single",
                "format": "json",
                "status": status,
                "schema": schema,
                "mapping": {"properties": {key: {"from": key} for key in schema["properties"]}},
            }
        spec = {
            "name": "Tenant " + name + " " + suffix,
            "group_id": base_api["group_id"],
            "service_id": service["id"],
            "method": method,
            "path": path,
            "service_method": method,
            "service_path": target,
            "timeout_ms": 3000,
            "rate_per_minute": 1000,
            "request_mode": "transform",
            "response_mode": "transform",
            "public_request": public,
            "service_request": remote,
            "bindings": bindings,
            "public_response": response,
            "outcome": {
                "success_statuses": [status],
                "errors": [
                    {
                        "service_status": 403,
                        "status": 403,
                        "code": "RESOURCE_DENIED",
                        "message": "Resource unavailable",
                    },
                ],
            },
        }
        if name == "events":
            spec["stream_policy"] = {
                "kind": "finite",
                "completion_event": "done",
                "error_event": "stream_error",
                "resume": "none",
                "first_event_timeout_ms": 5000,
                "idle_timeout_ms": 10000,
                "heartbeat_interval_ms": 1000,
                "max_duration_ms": 15000,
                "max_event_bytes": 4096,
                "max_events": 10,
                "max_bytes": 16384,
            }
        apis[name] = admin.post(a.console, "/manage/admin/apis", api_draft(spec), 201)
    a.publish_apis(admin, list(apis.values()), "Verify service object and event ownership")

    def make_owner(label):
        owner = a.provision(
            admin,
            "tenant-" + label + "-" + suffix + "@fixture.invalid",
            [api["id"] for api in apis.values()],
            name="Tenant isolation " + label,
        )
        browser = a.Browser()
        a.activate(browser, owner)
        return browser

    def make_token(browser, label):
        app = browser.post(
            a.portal, "/manage/portal/applications", a.app_spec(label, *apis.values()), 201
        )
        credential = browser.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
        token, _ = a.token_for(a.Browser(), credential)
        return token

    first_owner, second_owner = make_owner("one"), make_owner("two")
    token_one, token_two = (
        make_token(first_owner, "Owner one"),
        make_token(second_owner, "Owner two"),
    )
    token_sibling = make_token(first_owner, "Sibling application")
    anonymous = a.Browser()

    def request(token, path, *, value=None, status=200, stream=False, headers=None):
        auth = {"Authorization": "Bearer " + token, **(headers or {})}
        if stream:
            auth["Accept"] = "text/event-stream"
        result, returned = anonymous.send(
            a.public,
            path,
            method="POST" if value is not None else "GET",
            payload={"value": value} if value is not None else None,
            headers=auth,
            status=status,
        )
        assert "private" not in str(result)
        return result, returned

    task_one = request(token_one, prefix, value=11, status=201)[0]["data"]["id"]
    task_two = request(token_two, prefix, value=22, status=201)[0]["data"]["id"]
    cursor_one = request(token_one, prefix + "/" + task_one + "/cursor")[0]["data"]["cursor"]
    cursor_two = request(token_two, prefix + "/" + task_two + "/cursor")[0]["data"]["cursor"]
    for token, task, value in ((token_one, task_one, 11), (token_two, task_two, 22)):
        assert request(token, prefix + "/" + task)[0]["data"] == {"id": task, "value": value}
    for token, task in ((token_two, task_one), (token_one, task_two), (token_sibling, task_one)):
        for tail in ("", "/cursor", "/events"):
            denied, _ = request(
                token, prefix + "/" + task + tail, status=403, stream=tail == "/events"
            )
            assert denied["code"] == "RESOURCE_DENIED" and denied["data"] is None

    own_path = prefix + "/" + task_one + "/events"
    denied, _ = request(
        token_one, own_path + "?" + urlencode({"cursor": cursor_two}), status=403, stream=True
    )
    assert denied["code"] == "RESOURCE_DENIED"
    stream, headers = request(
        token_one, own_path + "?" + urlencode({"cursor": cursor_one}), stream=True
    )
    assert headers.get_content_type() == "text/event-stream"
    text = stream.decode()
    assert "event: delta" in text and "event: done" in text and "own task" in text
    # Standard SSE resume remains disabled, even with an application-owned cursor.
    denied, _ = request(
        token_one, own_path, stream=True, status=400, headers={"Last-Event-ID": cursor_one}
    )
    assert denied["data"] is None
    print(
        "PASS tenant and application object, event and business cursor isolation using signed service identity",
        flush=True,
    )
