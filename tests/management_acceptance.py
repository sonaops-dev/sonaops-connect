"""Verify management REST and MCP through public entry points of the disposable fixture."""

import base64
import json
from urllib.parse import quote

from sample_fixtures import api_draft

TOKEN_ENDPOINT = "/oauth/management/token"
METADATA_ENDPOINT = "/.well-known/oauth-protected-resource/mcp"
CLIENTS_ENDPOINT = "/manage/admin/management-clients"
PROTOCOL = "2025-11-25"


def bearer(token):
    return {"Authorization": "Bearer " + token}


def token_request(anonymous, origin, client_id, secret, *, expected=200, **options):
    credential = base64.b64encode(f"{client_id}:{secret}".encode()).decode()
    return anonymous.json(
        origin,
        TOKEN_ENDPOINT,
        method="POST",
        status=expected,
        form={"grant_type": "client_credentials", **options},
        headers={"Authorization": "Basic " + credential},
    )


def mcp_request(
    anonymous, origin, method, *, token=None, params=None, status=200, notification=False
):
    headers = {"Accept": "application/json, text/event-stream", "MCP-Protocol-Version": PROTOCOL}
    if token is not None:
        headers.update(bearer(token))
    payload = {"jsonrpc": "2.0", "method": method}
    if params is not None:
        payload["params"] = params
    if not notification:
        payload["id"] = 1
    response, response_headers = anonymous.send(
        origin, "/mcp", method="POST", payload=payload, headers=headers, status=status
    )
    if status == 200:
        assert response["id"] == 1 and response["jsonrpc"] == "2.0", response
        assert "error" not in response, response
        return response["result"]
    return response_headers


def call_tool(anonymous, origin, token, name, arguments=None, *, error=None):
    result = mcp_request(
        anonymous,
        origin,
        "tools/call",
        token=token,
        params={"name": name, "arguments": arguments or {}},
    )
    if error is not None:
        assert result["isError"], result
        diagnostic = json.loads(result["content"][0]["text"])
        assert diagnostic["code"] == error, diagnostic
        return None
    assert not result.get("isError"), result
    output = result["structuredContent"]
    assert json.loads(result["content"][0]["text"]) == output
    return output


def check_scoped_developer(admin, anonymous, console, management, client_form, api_id):
    client = admin.post(
        console,
        CLIENTS_ENDPOINT,
        {
            **client_form,
            "name": "Developer operation acceptance client",
            "allow_mcp": False,
            "scopes": ["developers:write", "developers:status", "grants:write", "audit:read"],
        },
        201,
    )
    credentials_path = f"{CLIENTS_ENDPOINT}/{client['id']}/credentials"
    credential = admin.post(console, credentials_path, {}, 201)
    args = (anonymous, management, client["client_id"], credential["client_secret"])
    provisioning = {
        "name": "Managed developer fixture",
        "kind": "organization",
        "email": "management-scope-fixture@fixture.invalid",
        "api_ids": [api_id],
    }
    reduced_token = token_request(*args, scope="developers:write")["access_token"]
    anonymous.json(
        management,
        "/v1/developers",
        method="POST",
        payload=provisioning,
        headers=bearer(reduced_token),
        status=403,
    )
    grant_resources(admin, console, client)
    scoped_token = token_request(*args, resource=management + "/v1")["access_token"]
    developer, response_headers = anonymous.send(
        management,
        "/v1/developers",
        method="POST",
        payload=provisioning,
        headers=bearer(scoped_token),
        status=201,
    )
    developer_id = developer["id"]
    events = anonymous.json(management, "/v1/audit", headers=bearer(scoped_token))
    event = next(
        event
        for event in events
        if event["action"] == "developer.created" and event["subject"] == developer_id
    )
    assert event["actor"] == client["id"] and event["actor_type"] == "management_client"
    assert event["credential_id"] == credential["credential_id"]
    assert event["request_id"] == response_headers["X-Request-ID"]
    anonymous.json(
        management,
        f"/v1/developers/{developer_id}",
        method="PATCH",
        payload={"enabled": False},
        headers=bearer(scoped_token),
        status=204,
    )
    admin.json(
        console, credentials_path + "/" + credential["credential_id"], method="DELETE", status=204
    )


def api_summaries(admin, console):
    endpoint = "/manage/admin/apis?limit=100"
    page = admin.json(console, endpoint)
    yield from page["items"]
    while cursor := page.get("next_cursor"):
        page = admin.json(console, endpoint + "&cursor=" + quote(cursor))
        yield from page["items"]


def grant_resources(admin, console, client):
    resources = []
    for endpoint, kind in (
        ("apis", "api"),
        ("api-groups", "api_group"),
        ("services", "service"),
        ("products", "product"),
        ("developers", "developer"),
        ("applications", "application"),
    ):
        items = (
            api_summaries(admin, console)
            if kind == "api"
            else admin.json(console, "/manage/admin/" + endpoint)
        )
        for item in items:
            for scope in client["scopes"]:
                resources.append({"scope": scope, "resource_kind": kind, "resource_id": item["id"]})
    admin.json(
        console,
        "/manage/admin/resource-permissions",
        method="PUT",
        status=204,
        payload={
            "actor_type": "management_client",
            "actor_key": client["id"],
            "permissions": resources,
        },
    )


def check_management(
    admin, anonymous, console, management, public, portal, api, spec, business_token
):
    for origin in (console, portal):
        for path in ("/v1/apis", "/v1/openapi.json", "/mcp", TOKEN_ENDPOINT):
            # The browser ingress serves its SPA shell for unrecognized paths.
            _, headers = anonymous.send(origin, path)
            assert headers.get_content_type() == "text/html"
    anonymous.json(public, "/v1/apis", status=404)
    anonymous.json(public, "/v1/openapi.json", status=404)
    anonymous.json(public, "/mcp", status=404)
    anonymous.post(public, TOKEN_ENDPOINT, {}, 404)
    anonymous.json(management, "/manage/session", status=404)
    openapi = anonymous.json(management, "/v1/openapi.json")
    assert openapi["openapi"].startswith("3.1.")
    assert openapi["info"] == {"title": "Sonaops Connect Management API", "version": "1.0.0"}
    assert "/apis" in openapi["paths"] and "/bundles/export" in openapi["paths"]
    anonymous.json(management, "/v1/apis", status=401)
    admin.json(management, "/v1/apis", status=401)
    anonymous.json(management, "/v1/apis", headers=bearer(business_token), status=401)

    mcp_resource = management + "/mcp"
    challenge = mcp_request(anonymous, management, "tools/list", status=401)["WWW-Authenticate"]
    assert challenge.startswith("Bearer ") and management + METADATA_ENDPOINT in challenge, (
        challenge
    )
    metadata = anonymous.json(management, METADATA_ENDPOINT)
    assert metadata["resource"] == mcp_resource and metadata["authorization_servers"] == [
        management
    ], metadata
    discovery = anonymous.json(management, "/.well-known/oauth-authorization-server")
    assert (
        discovery["issuer"] == management
        and discovery["token_endpoint"] == management + TOKEN_ENDPOINT
    )
    assert "client_credentials" in discovery["grant_types_supported"]

    client_form = {
        "name": "Management acceptance client",
        "description": "Isolated test fixture",
        "enabled": True,
        "allow_rest": True,
        "allow_mcp": True,
        "scopes": [
            "apis:read",
            "apis:write",
            "apis:simulate",
            "apis:test",
            "api-groups:read",
            "products:read",
            "services:read",
            "bundles:export",
            "bundles:import",
            "releases:publish",
            "releases:review",
        ],
        "allowed_cidrs": [],
        "requests_per_minute": 600,
    }
    client = admin.post(console, CLIENTS_ENDPOINT, client_form, 201)
    grant_resources(admin, console, client)
    assert client["client_id"].startswith("mgmt_")
    assert "client_secret" not in client
    credentials_endpoint = f"{CLIENTS_ENDPOINT}/{client['id']}/credentials"
    initial, headers = admin.send(
        console, credentials_endpoint, method="POST", payload={}, status=201
    )
    assert initial["client_id"] == client["client_id"] and len(initial["client_secret"]) == 43
    assert "no-store" in headers["Cache-Control"]
    credentials = admin.json(console, credentials_endpoint)
    assert len(credentials) == 1 and credentials[0]["id"] == initial["credential_id"]
    assert initial["client_secret"] not in json.dumps(credentials)
    assert "client_secret" not in credentials[0]
    assert initial["client_secret"] not in json.dumps(admin.json(console, CLIENTS_ENDPOINT))

    initial_args = (anonymous, management, client["client_id"], initial["client_secret"])
    assert (
        token_request(*initial_args, expected=400, scope="releases:rollback")["error"]
        == "invalid_scope"
    )
    assert (
        token_request(*initial_args, expected=400, resource=public + "/mcp")["error"]
        == "invalid_target"
    )
    assert admin.json(console, credentials_endpoint)[0]["last_issued_at"] is None
    rest = token_request(*initial_args, scope="apis:read")
    assert admin.json(console, credentials_endpoint)[0]["last_issued_at"]
    assert (
        rest["scope"] == "apis:read"
        and rest["token_type"] == "Bearer"
        and 0 < rest["expires_in"] <= 300
    )
    rest_token = rest["access_token"]
    assert anonymous.json(management, "/v1/capabilities", headers=bearer(rest_token))["scopes"] == [
        "apis:read"
    ]
    assert any(
        item["id"] == api["id"]
        for item in anonymous.json(management, "/v1/apis", headers=bearer(rest_token))["items"]
    )
    anonymous.json(
        management,
        "/v1/apis",
        method="POST",
        headers=bearer(rest_token),
        payload=api_draft(spec),
        status=403,
    )
    anonymous.json(management, "/v1/management-clients", headers=bearer(rest_token), status=404)
    anonymous.json(
        public,
        api["path"].replace("{type}", "plain"),
        method="POST",
        headers=bearer(rest_token),
        payload={"input": 12},
        status=401,
    )

    read_mcp = token_request(*initial_args, resource=mcp_resource, scope="apis:read")[
        "access_token"
    ]
    write_mcp = token_request(*initial_args, resource=mcp_resource)["access_token"]
    anonymous.json(management, "/v1/apis", headers=bearer(read_mcp), status=401)
    mcp_request(anonymous, management, "tools/list", token=rest_token, status=401)
    mcp_request(anonymous, management, "tools/list", token=business_token, status=401)
    initialized = mcp_request(
        anonymous,
        management,
        "initialize",
        token=read_mcp,
        params={
            "protocolVersion": PROTOCOL,
            "capabilities": {},
            "clientInfo": {"name": "acceptance", "version": "1.0.0"},
        },
    )
    assert initialized["protocolVersion"] == PROTOCOL and "tools" in initialized["capabilities"]
    mcp_request(
        anonymous,
        management,
        "notifications/initialized",
        token=read_mcp,
        status=202,
        notification=True,
    )
    readonly_tools = {
        tool["name"]
        for tool in mcp_request(anonymous, management, "tools/list", token=read_mcp)["tools"]
    }
    assert {"get_api", "plan_api_draft"} <= readonly_tools
    assert (
        not {"apply_api_draft", "list_services", "test_api_live", "publish_change_set"}
        & readonly_tools
    )
    assert (
        call_tool(anonymous, management, read_mcp, "get_api", {"key": api["key"]})["id"]
        == api["id"]
    )
    call_tool(anonymous, management, read_mcp, "apply_api_draft", error="TOOL_UNAVAILABLE")
    call_tool(anonymous, management, read_mcp, "test_api_live", error="TOOL_UNAVAILABLE")
    call_tool(anonymous, management, read_mcp, "publish_change_set", error="TOOL_UNAVAILABLE")
    call_tool(
        anonymous,
        management,
        write_mcp,
        "test_api_live",
        {"key": api["key"], "input": {}},
        error="TEST_ERROR",
    )

    draft_path = "/api/v1/management-acceptance/{type}"
    draft_input = {
        "key": "management-acceptance",
        "generation": 0,
        "route": api_draft({**spec, "name": "Management Acceptance Draft", "path": draft_path}),
    }
    plan = call_tool(anonymous, management, write_mcp, "plan_api_draft", draft_input)
    assert plan["proposed"]["path"] == draft_path and "existing" not in plan, plan
    saved = call_tool(anonymous, management, write_mcp, "apply_api_draft", draft_input)
    assert (
        saved["key"] == draft_input["key"] and saved["path"] == draft_path and saved["revision"]
    ), saved
    assert not saved["published"]
    assert (
        anonymous.json(management, f"/v1/apis/{saved['id']}", headers=bearer(rest_token))[
            "revision"
        ]
        == saved["revision"]
    )
    simulation = call_tool(
        anonymous,
        management,
        write_mcp,
        "simulate_api",
        {
            "key": draft_input["key"],
            "input": {
                "path": {"type": "plain"},
                "query": {"in": "from-mcp"},
                "body": {"input": 12},
            },
            "fixture": {
                "status": 200,
                "body": {
                    "ok": True,
                    "result": {
                        "type": "plain",
                        "value": 12,
                        "query": "from-mcp",
                        "application": "00000000-0000-4000-8000-000000000001",
                        "developer": "00000000-0000-4000-8000-000000000002",
                        "flag": True,
                        "items": [{"name": "listed", "sensitive": "private fixture marker"}],
                    },
                },
            },
        },
    )
    assert simulation["response"]["data"]["items"] == [{"label": "listed"}], simulation
    assert simulation["response"]["data"]["query"] == "from-mcp"
    assert "private fixture marker" not in json.dumps(simulation)
    assert "service_request" not in simulation and "service_response" not in simulation
    # Disable the disposable fixture after its tests.
    admin.json(
        console,
        f"/manage/admin/apis/{saved['id']}",
        method="PATCH",
        payload={"enabled": False},
        status=204,
    )

    live_route = {
        "name": "MCP Live Read Draft",
        "group_id": spec["group_id"],
        "service_id": spec["service_id"],
        "method": "GET",
        "path": "/api/v1/mcp-read",
        "service_method": "GET",
        "service_path": "/mcp-read",
        "timeout_ms": 3000,
        "rate_per_minute": 100,
        "request_mode": "transform",
        "response_mode": "transform",
        "public_request": {"query": {"label": {"schema": {"type": "string"}, "required": True}}},
        "service_request": {
            "query": {"requested": {"schema": {"type": "string"}, "required": True}}
        },
        "bindings": [
            {"target": "query.requested", "source": {"kind": "public", "ref": "query.label"}}
        ],
        "public_response": {
            "mode": "single",
            "format": "json",
            "status": 200,
            "schema": {
                "type": "object",
                "properties": {"label": {"type": "string"}},
                "required": ["label"],
            },
            "mapping": {"properties": {"label": {"from": "label"}}},
        },
        "outcome": {"success_statuses": [200]},
    }
    live_key = "mcp-live-read"
    live_draft = call_tool(
        anonymous,
        management,
        write_mcp,
        "apply_api_draft",
        {"key": live_key, "generation": 0, "route": api_draft(live_route)},
    )
    live_input = {"key": live_key, "input": {"query": {"label": "live read"}}}
    live = call_tool(anonymous, management, write_mcp, "test_api_live", live_input)
    assert live["mode"] == "live" and live["response"]["data"] == {"label": "live read"}, live
    assert "service_request" not in live and "service_response" not in live
    assert "private MCP live fixture" not in json.dumps(live)
    call_tool(
        anonymous,
        management,
        write_mcp,
        "apply_api_draft",
        {
            "key": live_key,
            "revision": live_draft["revision"],
            "generation": live_draft["generation"],
            "route": api_draft({**live_route, "service_method": "POST"}),
        },
    )
    call_tool(anonymous, management, write_mcp, "test_api_live", live_input, error="TEST_ERROR")
    admin.json(
        console,
        f"/manage/admin/apis/{live_draft['id']}",
        method="PATCH",
        payload={"enabled": False},
        status=204,
    )

    bundle = call_tool(
        anonymous,
        management,
        write_mcp,
        "export_api_bundle",
        {
            "name": "mcp-preview",
            "api_keys": [api["key"]],
        },
    )
    plan = call_tool(anonymous, management, write_mcp, "plan_bundle_import", {"bundle": bundle})
    assert plan["status"] == "planned" and plan["changes"][0]["action"] == "unchanged", plan
    review = call_tool(
        anonymous,
        management,
        write_mcp,
        "review_change_set",
        {"id": plan["id"], "revision": plan["revision"]},
    )
    publish = {"id": plan["id"], "revision": review["revision"], "note": "MCP no-op acceptance"}
    call_tool(anonymous, management, write_mcp, "apply_bundle_import", error="TOOL_UNAVAILABLE")
    call_tool(
        anonymous,
        management,
        write_mcp,
        "publish_change_set",
        {**publish, "revision": "incorrect"},
        error="CONFLICT",
    )
    assert (
        call_tool(anonymous, management, write_mcp, "publish_change_set", publish)["version_id"]
        == plan["base_version_id"]
    )

    replacement = admin.post(console, credentials_endpoint, {}, 201)
    admin.post(console, credentials_endpoint, {}, 409)
    replacement_args = (anonymous, management, client["client_id"], replacement["client_secret"])
    replacement_mcp = token_request(*replacement_args, resource=mcp_resource)["access_token"]
    admin.json(
        console, credentials_endpoint + "/" + initial["credential_id"], method="DELETE", status=204
    )
    assert token_request(*initial_args, expected=401)["error"] == "invalid_client"
    anonymous.json(management, "/v1/apis", headers=bearer(rest_token), status=401)
    mcp_request(anonymous, management, "tools/list", token=read_mcp, status=401)
    mcp_request(anonymous, management, "tools/list", token=write_mcp, status=401)
    assert "tools" in mcp_request(anonymous, management, "tools/list", token=replacement_mcp)

    admin.json(
        console,
        f"{CLIENTS_ENDPOINT}/{client['id']}",
        method="PUT",
        payload={**client_form, "enabled": False},
    )
    mcp_request(anonymous, management, "tools/list", token=replacement_mcp, status=401)
    assert token_request(*replacement_args, expected=401)["error"] == "invalid_client"
    check_scoped_developer(admin, anonymous, console, management, client_form, api["id"])
    print(
        "PASS management credential lifecycle, scopes, ingress and token audiences, MCP draft tests and change-set publishing",
        flush=True,
    )
