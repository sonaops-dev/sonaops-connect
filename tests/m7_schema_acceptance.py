"""Real schema revision pinning, selective exposure and restricted discovery."""

import json
import secrets
import urllib.request
from copy import deepcopy

from management_acceptance import bearer, call_tool, token_request
from sample_fixtures import sample_for


def check_m7_schemas(a, admin, base_api, service, spec):
    suffix = secrets.token_hex(4)
    console, portal = a.console, a.portal
    prefix = "/manage/admin"
    anonymous = a.Browser()

    def create_schema(key, definition):
        draft = admin.post(
            console,
            prefix + "/schemas",
            {
                "key": key,
                "name": key,
                "description": "M7 immutable schema fixture",
                "definition": definition,
            },
            201,
        )
        revision = admin.post(
            console, prefix + f"/schemas/{draft['id']}/publish", {"generation": draft["generation"]}
        )
        return draft, revision

    def ref(revision):
        return {"reference": {"key": revision["key"], "revision": revision["revision"]}}

    def publish(routes, note, echo_id=None):
        preview = admin.post(
            console, prefix + "/publish/plan", {"api_ids": [r["id"] for r in routes]}, 201
        )
        for candidate in preview["candidates"]:
            sample = sample_for(candidate)
            # Expected fixture is independent of the candidate compiler result.
            if candidate["api_id"] == echo_id:
                sample["source"]["definition"]["expectation"]["response"]["data"]["echo"] = "plain"
            result = admin.post(console, prefix + f"/change-sets/{preview['id']}/test", sample)
            assert result["passed"], result
        review = admin.post(
            console,
            prefix + f"/change-sets/{preview['id']}/review",
            {"revision": preview["revision"]},
            201,
        )
        result = admin.post(
            console,
            prefix + f"/change-sets/{preview['id']}/publish",
            {"revision": review["revision"], "note": note},
        )
        return preview, result

    base_schema = deepcopy(spec["public_response"]["schema"])
    leaf, leaf_r1 = create_schema(
        "schema-item-" + suffix, base_schema["properties"]["items"]["items"]
    )
    root_definition = deepcopy(base_schema)
    root_definition["properties"]["items"]["items"] = ref(leaf_r1)
    root, root_r1 = create_schema("schema-response-" + suffix, root_definition)
    _, request_r1 = create_schema(
        "schema-input-" + suffix, deepcopy(spec["public_request"]["body"])
    )
    _, private_request_r1 = create_schema(
        "private-service-input-" + suffix, deepcopy(spec["service_request"]["body"])
    )
    unrelated, _ = create_schema("private-unrelated-" + suffix, {"type": "string", "minLength": 8})
    routes = []
    definitions = []
    for name in ("a", "b"):
        definition = deepcopy(spec)
        for key in ("id", "key", "generation", "revision"):
            definition.pop(key, None)
        definition.update(
            name="Schema " + name.upper() + " " + suffix,
            path="/api/m7-schema-" + suffix + "/" + name + "/{type}",
        )
        definition["public_response"]["schema"] = ref(root_r1)
        definition["public_request"]["body"] = ref(request_r1)
        definition["service_request"]["body"] = ref(private_request_r1)
        if name == "a":
            definition["consumer_version"] = {
                "family_id": "schema-a-" + suffix,
                "version": "v1",
                "state": "active",
            }
        definitions.append(definition)
        routes.append(admin.post(console, prefix + "/apis", definition, 201))
    publish(routes, "Pin both APIs to shared schema R1")
    owner = a.provision(
        admin, "schema-owner-" + suffix + "@fixture.invalid", [r["id"] for r in routes]
    )
    developer = a.Browser()
    a.activate(developer, owner)
    app = developer.post(
        portal, "/manage/portal/applications", a.app_spec("Schema client", *routes), 201
    )
    credentials = developer.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = a.token_for(anonymous, credentials)

    def call(index, extra=False):
        result = anonymous.json(
            a.public,
            definitions[index]["path"].replace("{type}", "plain") + "?in=protocol",
            method="POST",
            payload={"input": 12, "flag": False},
            headers=bearer(token),
        )
        data = result["data"]
        assert data["application"] == app["id"] and data["developer"] == owner["id"]
        assert data["items"] == [{"label": "listed"}]
        assert ("echo" in data) == extra, data
        if extra:
            assert data["echo"] == "plain"
        assert "sensitive" not in json.dumps(data) and "private" not in data
        return result

    a.eventually(lambda: call(0))
    a.eventually(lambda: call(1))
    for invalid in ({"input": "not-an-integer"}, {"input": 12, "provider": "forged"}):
        anonymous.json(
            a.public,
            definitions[0]["path"].replace("{type}", "plain"),
            method="POST",
            payload=invalid,
            headers=bearer(token),
            status=400,
        )
    before = admin.json(console, prefix + "/gateway-status")["desired_generation"]
    root_definition_r2 = deepcopy(root_definition)
    root_definition_r2["properties"]["echo"] = {"type": "string"}
    root_definition_r2["required"].append("echo")
    current_root = next(
        row for row in admin.json(console, prefix + "/schemas") if row["id"] == root["id"]
    )
    saved_root = admin.json(
        console,
        prefix + f"/schemas/{root['id']}",
        method="PUT",
        payload={
            "generation": current_root["generation"],
            "name": root["name"],
            "description": root["description"],
            "definition": root_definition_r2,
        },
    )
    root_r2 = admin.post(
        console, prefix + f"/schemas/{root['id']}/publish", {"generation": saved_root["generation"]}
    )
    assert root_r2["revision"] != root_r1["revision"]
    assert admin.json(console, prefix + "/gateway-status")["desired_generation"] == before
    call(0)
    call(1)
    versions = admin.json(console, prefix + f"/schemas/{root['id']}/versions")
    assert (
        next(v["definition"] for v in versions if v["revision"] == root_r1["revision"])
        == root_r1["definition"]
    )
    next_definition = deepcopy(definitions[0])
    next_definition["public_response"]["schema"] = ref(root_r2)
    next_definition["public_response"]["mapping"]["properties"]["echo"] = {"from": "type"}
    a.update_api(admin, routes[0], next_definition)
    refused = admin.post(console, prefix + "/publish/plan", {"api_ids": [routes[0]["id"]]}, 409)
    assert "/public_response/schema/properties/echo" in refused["message"], refused
    a.update_api(admin, routes[0], definitions[0])
    next_definition["consumer_version"]["version"] = "v2"
    next_definition["path"] = "/api/m7-schema-" + suffix + "/a-v2/{type}"
    next_api = admin.post(console, prefix + "/apis", next_definition, 201)
    preview, _ = publish([next_api], "Expose schema R2 on A v2", echo_id=next_api["id"])
    added = next(row for row in preview["added"] if row["id"] == next_api["id"])
    assert any(path.endswith("echo") for path in added["exposed_fields"]), added
    developer.json(portal, f"/manage/portal/catalog/{next_api['id']}/openapi.json", status=404)
    routes.append(next_api)
    definitions.append(next_definition)
    a.set_grants(admin, owner, *routes)
    a.set_app_scope(developer, app, *routes)
    token, _ = a.token_for(anonymous, credentials)
    a.eventually(lambda: call(2, True))
    call(0)
    call(1)
    impact = admin.json(console, prefix + f"/schemas/{root['id']}/impact")
    assert {api["id"]: api["name"] for api in impact["apis"]}.items() >= {
        route["id"]: route["name"] for route in routes
    }.items(), impact
    leaf_impact = admin.json(console, prefix + f"/schemas/{leaf['id']}/impact")
    assert root["key"] in leaf_impact["schema_keys"], leaf_impact
    for index, route in enumerate(routes):
        document = developer.json(portal, f"/manage/portal/catalog/{route['id']}/openapi.json")
        serialized = json.dumps(document)
        assert ('"echo"' in serialized) == (index == 2), serialized
        assert (
            unrelated["key"] not in serialized
            and private_request_r1["key"] not in serialized
            and "service_identity" not in serialized
        )
    developer.json(portal, "/manage/portal/schemas", status=404)
    bundle = admin.post(
        console,
        prefix + "/bundles/export",
        {"name": "schemas-" + suffix, "api_keys": [r["key"] for r in routes]},
    )
    closure = {(item["key"], item["revision"]) for item in bundle["schemas"]}
    assert closure == {
        (root_r1["key"], root_r1["revision"]),
        (root_r2["key"], root_r2["revision"]),
        (leaf_r1["key"], leaf_r1["revision"]),
        (request_r1["key"], request_r1["revision"]),
        (private_request_r1["key"], private_request_r1["revision"]),
    }, closure
    assert "profile_id" not in json.dumps(bundle) and unrelated["key"] not in json.dumps(bundle)
    imported = admin.post(console, prefix + "/bundles/plan", {"bundle": bundle}, 201)
    assert all(change["action"] == "unchanged" for change in imported["changes"]), imported
    malformed = deepcopy(bundle)
    malformed["schemas"][0]["definition"]["description"] = "changed-without-revision"
    admin.json(
        console, prefix + "/bundles/plan", method="POST", payload={"bundle": malformed}, status=400
    )
    # The same resolver must govern SSE event schemas and redact each event.
    _, event_r1 = create_schema(
        "schema-event-" + suffix,
        {"type": "object", "properties": {"text": {"type": "string"}}, "required": ["text"]},
    )
    event_definition = {
        "name": "Schema SSE " + suffix,
        "group_id": base_api["group_id"],
        "service_id": service["id"],
        "method": "GET",
        "path": "/api/m7-schema-" + suffix + "/events",
        "service_method": "GET",
        "service_path": "/sse/cancel",
        "timeout_ms": 3000,
        "rate_per_minute": 100,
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
                    "schema": ref(event_r1),
                    "mapping": {"properties": {"text": {"from": "content"}}},
                }
            },
        },
        "outcome": {"success_statuses": [200]},
        "stream_policy": {
            "kind": "subscription",
            "resume": "none",
            "first_event_timeout_ms": 0,
            "idle_timeout_ms": 1000,
            "heartbeat_interval_ms": 250,
            "max_duration_ms": 3000,
            "max_event_bytes": 1024,
            "max_events": 10,
            "max_bytes": 4096,
            "error_event": "stream_error",
        },
    }
    event_api = admin.post(console, prefix + "/apis", event_definition, 201)
    _, event_release = publish([event_api], "Use immutable shared event schema")

    def event_loaded():
        state = admin.json(console, prefix + "/gateway-status")
        assert state["generation"] >= event_release["generation"] and not state.get("error"), state

    a.eventually(event_loaded)
    a.set_grants(admin, owner, *routes, event_api)
    a.set_app_scope(developer, app, *routes, event_api)
    request = urllib.request.Request(
        a.public + event_definition["path"],
        headers={**bearer(token), "Accept": "text/event-stream"},
    )
    with anonymous.opener.open(request, timeout=10) as stream:
        event_name, payload = "", None
        while payload is None:
            raw = stream.readline()
            assert raw, "Stream ended before a shared-schema event"
            line = raw.decode("utf-8").strip()
            if line.startswith("event:"):
                event_name = line[6:].strip()
            if line.startswith("data:"):
                payload = json.loads(line[5:])
        assert event_name == "delta" and payload == {"text": "connected"}, (event_name, payload)
    # Exact resource discovery on the external REST surface.
    client = admin.post(
        console,
        prefix + "/management-clients",
        {
            "name": "Schema reader " + suffix,
            "description": "",
            "enabled": True,
            "allow_rest": True,
            "allow_mcp": True,
            "scopes": ["schemas:read", "schemas:publish"],
            "allowed_cidrs": [],
            "requests_per_minute": 600,
        },
        201,
    )
    admin.json(
        console,
        prefix + "/resource-permissions",
        method="PUT",
        status=204,
        payload={
            "actor_type": "management_client",
            "actor_key": client["id"],
            "permissions": [
                {"scope": "schemas:read", "resource_kind": "schema", "resource_id": root["id"]}
            ],
        },
    )
    secret = admin.post(
        console, prefix + f"/management-clients/{client['id']}/credentials", {}, 201
    )
    rest = token_request(
        anonymous,
        a.management,
        client["client_id"],
        secret["client_secret"],
        resource=a.management + "/v1",
    )["access_token"]
    headers = bearer(rest)
    visible = anonymous.json(a.management, "/v1/schemas", headers=headers)
    assert [row["id"] for row in visible] == [root["id"]], visible
    anonymous.json(a.management, f"/v1/schemas/{leaf['id']}/versions", headers=headers, status=403)
    anonymous.json(
        a.management,
        f"/v1/schemas/{leaf['id']}/publish",
        method="POST",
        payload={"generation": leaf["generation"]},
        headers=headers,
        status=403,
    )
    mcp = token_request(
        anonymous,
        a.management,
        client["client_id"],
        secret["client_secret"],
        resource=a.management + "/mcp",
    )["access_token"]
    mcp_visible = call_tool(anonymous, a.management, mcp, "list_schemas", {})
    assert [row["id"] for row in mcp_visible] == [root["id"]], mcp_visible
    call_tool(
        anonymous,
        a.management,
        mcp,
        "list_schema_versions",
        {"id": leaf["id"]},
        error="ACCESS_DENIED",
    )
    call_tool(
        anonymous,
        a.management,
        mcp,
        "publish_schema",
        {"id": leaf["id"], "generation": leaf["generation"]},
        error="ACCESS_DENIED",
    )
    print(
        "PASS M7 schemas immutable nested closure, A/B selective pins, exposure diff, authorized OpenAPI/Bundle and exact resource isolation",
        flush=True,
    )
