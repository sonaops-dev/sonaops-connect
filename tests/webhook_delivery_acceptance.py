"""Exercise authorization through the public Server and restricted portal entry points."""

from management_acceptance import bearer, call_tool, token_request


def check_webhook_delivery(a):
    admin, developer, caller = a.setup()
    clients = "/manage/admin/management-clients"
    types = "/manage/admin/event-types"
    endpoints = "/manage/portal/event-endpoints"
    catalog = "/manage/portal/event-types"
    group = admin.post(
        a.console,
        "/manage/admin/api-groups",
        {"name": "Orders", "description": "", "product_id": a.fixture_product(admin)["id"]},
        201,
    )
    owner = a.provision(admin, api_ids=[])
    other = a.provision(admin, "other@fixture.invalid", name="Other")
    partner = a.Browser()
    a.activate(partner, other)
    a.activate(developer, owner)
    app = developer.post(a.portal, "/manage/portal/applications", a.app_spec("Receiver"), 201)
    client = admin.post(
        a.console,
        clients,
        {
            "name": "Event source",
            "enabled": True,
            "allow_mcp": True,
            "allow_rest": True,
            "scopes": ["events:read", "events:publish"],
            "requests_per_minute": 120,
            "allowed_cidrs": [],
        },
        201,
    )
    source = client["id"]
    credentials = admin.post(a.console, f"{clients}/{source}/credentials", {}, 201)
    args = (caller, a.management, client["client_id"], credentials["client_secret"])
    token = token_request(*args, resource=a.management + "/mcp")["access_token"]
    rest = bearer(token_request(*args, resource=a.management + "/v1")["access_token"])
    spec = caller.json(a.management, "/v1/openapi.json")["paths"]
    assert "/webhook-delivery/events" not in spec
    assert spec["/events"]["post"]["security"] == [{"ManagementOAuth": ["events:publish"]}]
    item = admin.post(
        a.console,
        types,
        {
            "key": "orders.ready",
            "version": "v1",
            "group_id": group["id"],
            "source_id": source,
            "schema": a.object_schema({"number": {"type": "integer"}}, "number"),
        },
        201,
    )
    key = item["id"]
    bundle = admin.json(a.console, f"{types}/{key}/bundle")
    assert set(bundle) == {"api_version", "kind", "key", "version", "schema"}
    assert bundle["kind"] == "EventType" and bundle["key"] == item["key"]

    def transfer(b, status):
        return admin.post(
            a.console,
            f"{types}/import",
            {"bundle": b, "source_id": source, "group_id": group["id"]},
            status,
        )

    transfer(bundle, 409)
    transfer({**bundle, "source_id": source}, 400)
    transfer({**bundle, "api_version": "wrong"}, 400)
    copied = transfer({**bundle, "version": "v2"}, 201)
    assert not copied["published"] and not copied.get("developer_ids")
    admin.post(a.console, f"{types}/{key}/publish", {})
    assert developer.json(a.portal, catalog) == []

    def grants(ids):
        admin.json(a.console, f"{types}/{key}/grants", method="PUT", payload={"developer_ids": ids})

    grants([owner["id"]])
    public = developer.json(a.portal, catalog)
    assert (
        len(public) == 1
        and public[0]["id"] == key
        and "source_id" not in public[0]
        and "developer_ids" not in public[0]
    )
    assert partner.json(a.portal, catalog) == []
    print(
        "PASS event publication and developer authorization independent of API grants", flush=True
    )
    draft = {
        "application_id": app["id"],
        "event_type_ids": [key],
        "url": "https://restricted-webhook.fixture.test/events",
    }
    developer.post(a.portal, endpoints, {**draft, "url": "http://example.com/"}, 400)
    partner.post(a.portal, endpoints, draft, 403)
    created = developer.post(a.portal, endpoints, draft, 201)
    endpoint = created["endpoint"]
    assert not endpoint["enabled"] and not endpoint["verified"]
    path = endpoints + "/" + endpoint["id"]
    assert partner.json(a.portal, endpoints) == []
    partner.post(a.portal, path + "/rotate", {}, 404)
    partner.json(a.portal, path + "/deliveries", status=404)
    developer.post(a.portal, path + "/resume", {}, 409)
    developer.post(a.portal, path + "/verify", {}, 409)
    rotated = developer.post(a.portal, path + "/rotate", {}, 201)
    assert rotated["secret"] != created["secret"]
    assert "secret" not in developer.json(a.portal, endpoints)[0]
    assert developer.json(a.portal, path + "/deliveries")["total"] == 0
    developer.post(a.portal, path + "/test", {"event_type_id": key, "data": {"number": 3}}, 403)
    print(
        "PASS application ownership, blocked egress challenge, rotation and disabled delivery",
        flush=True,
    )
    event = {
        "event_key": "order-1",
        "event_type": "orders.ready",
        "version": "v1",
        "recipient": {"kind": "application", "id": app["id"]},
        "data": {"number": 3},
    }
    admin.post(a.console, "/manage/admin/events", event, 403)
    call_tool(caller, a.management, token, "publish_event", event, error="ACCESS_DENIED")
    assert caller.json(a.management, "/v1/event-types", headers=rest) == []
    perms = [
        {"scope": scope, "resource_kind": kind, "resource_id": resource}
        for scope, kind, resource in [
            ("events:read", "event_type", key),
            ("events:publish", "event_type", key),
            ("events:publish", "application", app["id"]),
        ]
    ]
    admin.json(
        a.console,
        "/manage/admin/resource-permissions",
        method="PUT",
        status=204,
        payload={"actor_type": "management_client", "actor_key": source, "permissions": perms},
    )
    assert len(admin.json(a.console, f"{clients}/{source}/resource-permissions")) == 3
    assert [
        t["id"] for t in call_tool(caller, a.management, token, "list_event_types")["items"]
    ] == [key]

    def reject(payload, status):
        caller.json(
            a.management, "/v1/events", headers=rest, method="POST", payload=payload, status=status
        )

    reject({**event, "targets": ["arbitrary"]}, 400)
    reject({**event, "data": {"number": "bad"}}, 400)
    reject({**event, "recipient": {"kind": "developer", "id": other["id"]}}, 403)
    reject(event, 403)
    grants([])
    assert developer.json(a.portal, catalog) == []
    assert developer.json(a.portal, endpoints)[0]["event_type_ids"] == []
    assert a.sql("SELECT count(*) FROM management.webhook_delivery_events").stdout.strip() == "0"
    assert (
        "event.endpoint.rotate"
        in a.sql("SELECT action FROM audit.events WHERE action LIKE 'event.%'").stdout
    )
    print(
        "PASS scoped REST/MCP, no publisher supplied destination, grant removal and no unauthorised outbox",
        flush=True,
    )
