"""Exercise D04 management and queue behavior with an isolated restricted recipient."""

import json
from uuid import UUID

from management_acceptance import bearer, call_tool, token_request


def check_delivery_mcp(a, admin, target_key, target_id):
    client_path = "/manage/admin/management-clients"
    scopes = ["webhooks:read", "webhooks:send", "webhooks:replay"]
    client = admin.post(
        a.console,
        client_path,
        {
            "name": "Webhook scoped source",
            "enabled": True,
            "allow_mcp": True,
            "allow_rest": True,
            "scopes": scopes,
            "requests_per_minute": 120,
            "allowed_cidrs": [],
        },
        201,
    )
    credentials = admin.post(a.console, f"{client_path}/{client['id']}/credentials", {}, 201)
    caller = a.Browser()
    token = token_request(
        caller,
        a.management,
        client["client_id"],
        credentials["client_secret"],
        resource=a.management + "/mcp",
    )["access_token"]
    spec = caller.json(a.management, "/v1/openapi.json")
    assert spec["paths"]["/webhook-delivery/events"]["post"]["security"] == [
        {"ManagementOAuth": ["webhooks:send"]}
    ]
    rest_token = token_request(
        caller,
        a.management,
        client["client_id"],
        credentials["client_secret"],
        resource=a.management + "/v1",
    )["access_token"]
    delivery_path = f"/v1/webhook-delivery/targets/{target_key}/deliveries"
    caller.json(a.management, delivery_path, headers=bearer(rest_token), status=403)
    history = spec["paths"]["/webhook-delivery/targets/{key}/deliveries"]["get"]
    params = {param["name"]: param["schema"] for param in history["parameters"]}
    assert params["page"]["default"] == 1 and params["page_size"]["default"] == 10
    schema = history["responses"]["200"]["content"]["application/json"]["schema"]
    assert set(schema["properties"]) == {"rows", "total", "summary"}
    event = {"id": "mcp-source-event", "targets": [target_key], "payload": {"fixture": True}}
    call_tool(caller, a.management, token, "enqueue_webhook_event", event, error="ACCESS_DENIED")
    admin.json(
        a.console,
        "/manage/admin/resource-permissions",
        method="PUT",
        status=204,
        payload={
            "actor_type": "management_client",
            "actor_key": client["id"],
            "permissions": [
                {"scope": scope, "resource_kind": "webhook_target", "resource_id": target_id}
                for scope in scopes
            ],
        },
    )
    allowed = call_tool(caller, a.management, token, "list_webhook_targets")["items"]
    assert [target["key"] for target in allowed] == [target_key]
    result = call_tool(caller, a.management, token, "enqueue_webhook_event", event)
    again = call_tool(caller, a.management, token, "enqueue_webhook_event", event)
    assert again["id"] == result["id"] and again["replayed"]
    second = call_tool(
        caller, a.management, token, "enqueue_webhook_event", {**event, "id": "second"}
    )
    first_page = caller.json(
        a.management, delivery_path + "?page_size=1", headers=bearer(rest_token)
    )
    next_page = caller.json(
        a.management, delivery_path + "?page=2&page_size=1", headers=bearer(rest_token)
    )
    assert first_page["total"] == next_page["total"] == 2
    assert [row["event_key"] for row in first_page["rows"]] == ["second"]
    assert [row["event_id"] for row in first_page["rows"]] == [second["id"]]
    assert [row["event_id"] for row in next_page["rows"]] == [result["id"]]
    print("PASS D04 scoped REST history, pagination, OpenAPI shape and MCP enqueue", flush=True)


def check_webhook_delivery(a):
    admin, developer, _ = a.setup()
    prefix = "/manage/admin/webhook-delivery"
    target_key = "restricted-fixture"
    url = "https://restricted-webhook.fixture.test/events"
    admin.post(
        a.console, prefix + "/targets", {"key": target_key, "url": "http://example.com/"}, 400
    )
    issued = admin.post(a.console, prefix + "/targets", {"key": target_key, "url": url}, 201)
    target_id = str(UUID(issued["target"]["id"]))
    assert issued["secret"].startswith("whsec_")
    assert issued["target"]["enabled"] is True
    targets = admin.json(a.console, prefix + "/targets")
    assert targets == [issued["target"]]
    rotate = admin.post(a.console, prefix + "/targets/" + target_key + "/rotate", {}, 201)
    assert rotate["target"]["id"] == target_id
    assert rotate["target"]["credential_id"] != issued["target"]["credential_id"]
    assert rotate["secret"] != issued["secret"]
    owner = a.provision(admin, api_ids=[])
    a.activate(developer, owner)
    developer.json(a.portal, prefix + "/targets", status=404)

    original = {
        "id": "delivery-fixture",
        "targets": [target_key],
        "payload": {"sensitive": "fixture-only"},
    }
    accepted = admin.post(a.console, prefix + "/events", original, 202)
    duplicate = admin.post(a.console, prefix + "/events", original, 202)
    assert duplicate["id"] == accepted["id"] and duplicate["replayed"] is True
    event_id = str(UUID(accepted["id"]))
    delivery_id = str(UUID(accepted["deliveries"][0]["id"]))
    admin.post(a.console, prefix + "/events", {**original, "payload": {"different": True}}, 409)

    delivery_path = prefix + "/targets/" + target_key + "/deliveries"
    attempt_path = prefix + "/deliveries/" + delivery_id + "/attempts"

    def assert_failed(count):
        page = admin.json(a.console, delivery_path + "?page=1&page_size=10")
        assert page["summary"] == {
            "backlog": {
                "pending": 0,
                "sending": 0,
                "due": 0,
                "oldest_seconds": None,
                "failed": 1,
                "failed_over_day": 0,
                "failures": [{"reason": "target_restricted", "count": 1}],
            },
            "total": 1,
            "succeeded": 0,
            "failed": 1,
            "p50_ms": None,
            "p95_ms": None,
            "failures": [{"reason": "target_restricted", "count": 1}],
        }
        deliveries = page["rows"]
        assert page["total"] == 1 and len(deliveries) == 1
        assert deliveries[0]["event_key"] == original["id"]
        assert deliveries[0]["state"] == "failed" and deliveries[0]["attempts"] == count, deliveries
        assert deliveries[0]["last_reason"] == "target_restricted"
        assert deliveries[0]["event_id"] == event_id
        history = admin.json(a.console, attempt_path)
        assert len(history) == count and history[-1]["reason"] == "target_restricted", history
        assert "fixture-only" not in json.dumps((deliveries, history))

    a.eventually(lambda: assert_failed(1))
    empty = admin.json(a.console, delivery_path + "?page=2&page_size=10")
    assert empty["rows"] == [] and empty["total"] == empty["summary"]["failed"] == 1
    admin.json(a.console, delivery_path + "?page_size=101", status=400)
    replayed = admin.post(a.console, prefix + "/deliveries/" + delivery_id + "/replay", {}, 202)
    assert replayed["id"] == delivery_id and replayed["replays"] == 1
    a.eventually(lambda: assert_failed(2))
    admin.send(
        a.console,
        prefix + "/targets/" + target_key + "/disable",
        method="POST",
        payload={},
        status=204,
    )
    admin.post(a.console, prefix + "/events", {**original, "id": "must-not-queue"}, 404)
    admin.post(a.console, prefix + "/deliveries/" + delivery_id + "/replay", {}, 409)
    audit = a.sql(
        "SELECT action, subject FROM audit.events WHERE action LIKE 'webhook.%' ORDER BY id"
    ).stdout
    expected = [
        ("webhook.target.create", target_id),
        ("webhook.target.rotate", target_id),
        ("webhook.event.accept", event_id),
        ("webhook.delivery.replay", delivery_id),
        ("webhook.target.disable", target_id),
    ]
    assert audit.splitlines() == ["|".join(item) for item in expected], audit
    metrics = a.compose(
        "exec", "-T", "server", "wget", "-qO-", "http://127.0.0.1:28410/metrics", capture=True
    ).stdout
    assert 'sonaops_webhook_deliveries{state="failed"} 1' in metrics
    assert 'sonaops_webhook_attempts{state="failed"} 2' in metrics
    assert "fixture-only" not in metrics and issued["secret"] not in metrics
    scoped_key = "restricted-mcp-fixture"
    scoped = admin.post(a.console, prefix + "/targets", {"key": scoped_key, "url": url}, 201)
    check_delivery_mcp(a, admin, scoped_key, scoped["target"]["id"])
    print(
        "PASS D04 management, target policy, event deduplication, audit, replay and metrics",
        flush=True,
    )
