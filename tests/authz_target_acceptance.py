"""Exercise service test targets, fixed grants, and identical resource boundaries on three entrances."""

import secrets
from copy import deepcopy

from management_acceptance import bearer, call_tool, token_request
from sample_fixtures import api_draft


def check_authz_targets(a, admin, base_api, service, spec):
    suffix = secrets.token_hex(4)
    console = a.console
    anonymous = a.Browser()
    # Isolate these cases from the caller's working draft and published API.
    definition = deepcopy(spec)
    definition.update(
        name="Authorization A " + suffix,
        path="/api/v1/authz-" + suffix + "/a/{type}",
    )
    for key in ("id", "key", "generation", "revision"):
        definition.pop(key, None)
    first = admin.post(console, "/manage/admin/apis", api_draft(definition), 201)
    a.publish_apis(admin, [first], "Authorization fixture A")

    # A15: the current applied connection configuration and persisted service draft are separate test targets.
    current = next(
        item
        for item in admin.json(console, "/manage/admin/services")
        if item["id"] == service["id"]
    )
    original = {}
    for field in (
        "name",
        "description",
        "allow_cidrs",
        "scheme",
        "nodes",
        "balance",
        "health_interval_ms",
        "health_timeout_ms",
        "healthy_threshold",
        "unhealthy_threshold",
        "health_path",
        "breaker_failures",
        "breaker_cooldown_ms",
        "governance",
        "authentication",
        "caller_identity",
        "client_tls",
    ):
        if field in current:
            original[field] = current[field]
    published = current["published_config"]
    alternate = "fixture-secondary" if published["nodes"][0]["host"] == "fixture" else "fixture"
    address = (
        a.settings["FIXTURE_SECONDARY_IP"]
        if alternate == "fixture-secondary"
        else a.settings["FIXTURE_IP"]
    )
    draft = {
        **original,
        **a.service_pool("http", alternate, 8080),
        "allow_cidrs": [address + "/32"],
    }
    a.update_service(admin, service, draft)
    form = {
        "mode": "live",
        "confirm_live": True,
        "path": {"type": "plain"},
        "query": {"in": "protocol"},
        "body": {"input": 12, "flag": False},
    }
    admin.post(
        console,
        f"/manage/admin/apis/{first['id']}/test",
        {"mode": "simulate", "service_target": "pending", "path": {"type": "plain"}},
        400,
    )
    admin.post(
        console,
        f"/manage/admin/apis/{first['id']}/test",
        {**form, "service_target": "draft"},
        400,
    )
    try:
        pinned = admin.post(
            console,
            f"/manage/admin/apis/{first['id']}/test",
            form,
        )
        edited = admin.post(
            console,
            f"/manage/admin/apis/{first['id']}/test",
            {**form, "service_target": "pending"},
        )
        assert (
            pinned["target"]["kind"] == "applied"
            and pinned["target"]["revision"] == published["revision"]
        )
        assert edited["target"]["kind"] == "pending" and "revision" not in edited["target"]
        assert pinned["target"]["digest"] != edited["target"]["digest"]
        assert pinned["execution"] == edited["execution"] == "responded"
        assert pinned["duration_ms"] >= 0 and edited["duration_ms"] >= 0
        assert pinned["evidence"]["service_target"] == "applied"
        assert edited["evidence"]["service_target"] == "pending" and not edited["evidence"].get(
            "service_revision_id"
        )
        for result, destination in ((pinned, published["nodes"][0]["host"]), (edited, alternate)):
            assert result["response"]["status"] == 200, result
            logs = a.compose(
                "logs", "--no-color", "--no-log-prefix", destination, capture=True
            ).stdout
            assert result["request_id"] in logs, (
                "live test must execute against its selected target"
            )
    finally:
        a.update_service(admin, service, original)

    # A17: group additions and moving an API cannot change explicit developer/application API IDs.
    owner = a.provision(admin, "fixed-grants-" + suffix + "@fixture.invalid", [first["id"]])
    developer = a.Browser()
    a.activate(developer, owner)
    app = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("Fixed grants " + suffix, first), 201
    )
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = a.token_for(anonymous, credential)
    other_definition = deepcopy(definition)
    other_definition.update(
        name="Authorization C " + suffix, path="/api/v1/authz-" + suffix + "/c/{type}"
    )
    second = admin.post(console, "/manage/admin/apis", api_draft(other_definition), 201)
    second_release = a.publish_apis(
        admin, [second], "New API in an authorized group does not expand grants"
    )

    def assert_second_route_is_deployed():
        state = admin.json(console, "/manage/admin/gateway-status")
        assert state["generation"] == second_release["generation"], state
        assert state["release_id"] == second_release["version_id"], state
        assert not state.get("error"), state
        # Publication acknowledges the database commit before Gateway loads it.
        # Prove this exact release contains C before checking its authorization.
        published_route = a.sql(f"""
            SELECT EXISTS (
                SELECT 1
                FROM gateway.versions v,
                     jsonb_array_elements(v.snapshot->'payload'->'routes') route
                WHERE v.id = {int(second_release["version_id"])}
                  AND route->>'id' = '{a.UUID(second["id"])}'
            )
        """).stdout.strip()
        assert published_route == "t", published_route

    a.eventually(assert_second_route_is_deployed)

    def assert_fixed_grants():
        detail = admin.json(console, f"/manage/admin/developers/{owner['id']}")
        assert detail["api_ids"] == [first["id"]], detail
        applications = developer.json(a.portal, "/manage/portal/applications")
        assert next(item for item in applications if item["id"] == app["id"])["api_ids"] == [
            first["id"]
        ]

    assert_fixed_grants()
    anonymous.json(
        a.public,
        other_definition["path"].replace("{type}", "plain"),
        method="POST",
        payload={"input": 12},
        headers=bearer(token),
        status=403,
    )
    group = admin.post(
        console,
        "/manage/admin/api-groups",
        {
            "name": "Moved group " + suffix,
            "description": "",
            "product_id": service["owner_product_id"],
        },
        201,
    )
    definition["group_id"] = group["id"]
    first = a.update_api(admin, first, definition)
    a.publish_apis(admin, [first], "Moving a group preserves API ID authorization")
    assert_fixed_grants()
    anonymous.json(
        a.public,
        definition["path"].replace("{type}", "plain"),
        method="POST",
        payload={"input": 12},
        headers=bearer(token),
    )

    # A25: one explicitly authorized API, one denied API, and atomic mixed batches.
    scopes = [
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
    ]
    permissions = []
    for kind, identifier in (
        ("api", first["id"]),
        ("api_group", group["id"]),
        ("service", service["id"]),
        ("product", service["owner_product_id"]),
    ):
        permissions += [
            {"scope": scope, "resource_kind": kind, "resource_id": identifier} for scope in scopes
        ]
    operator = admin.post(
        console,
        "/manage/admin/operator-accounts",
        {"email": "operator-" + suffix + "@fixture.invalid", "scopes": scopes},
        201,
    )
    admin.json(
        console,
        "/manage/admin/resource-permissions",
        method="PUT",
        status=204,
        payload={
            "actor_type": "operator_account",
            "actor_key": operator["id"],
            "permissions": permissions,
        },
    )
    operator_browser = a.Browser()
    operator_password = secrets.token_urlsafe(28)
    session = operator_browser.login(
        console,
        operator["email"],
        secret=operator["initial_password"],
        new_password=operator_password,
    )
    assert (
        session["role"] == "operator"
        and set(session["scopes"]) == set(scopes)
        and session["permissions"]
    )
    for endpoint in ("operator-accounts", "management-clients", "management-scopes"):
        operator_browser.json(console, "/manage/admin/" + endpoint, status=403)
    operator_browser.json(
        console,
        "/manage/admin/resource-permissions",
        method="PUT",
        payload={"actor_type": "operator_account", "actor_key": operator["id"], "permissions": []},
        status=403,
    )
    operator_browser.json(console, "/manage/admin/settings", status=403)

    client = admin.post(
        console,
        "/manage/admin/management-clients",
        {
            "name": "Atomic resource test " + suffix,
            "description": "",
            "enabled": True,
            "allow_rest": True,
            "allow_mcp": True,
            "scopes": scopes,
            "allowed_cidrs": [],
            "requests_per_minute": 600,
        },
        201,
    )
    admin.json(
        console,
        "/manage/admin/resource-permissions",
        method="PUT",
        status=204,
        payload={
            "actor_type": "management_client",
            "actor_key": client["id"],
            "permissions": permissions,
        },
    )
    secret = admin.post(
        console, f"/manage/admin/management-clients/{client['id']}/credentials", {}, 201
    )
    rest = token_request(
        anonymous,
        a.management,
        client["client_id"],
        secret["client_secret"],
        resource=a.management + "/v1",
    )["access_token"]
    mcp = token_request(
        anonymous,
        a.management,
        client["client_id"],
        secret["client_secret"],
        resource=a.management + "/mcp",
    )["access_token"]
    bundle = admin.post(
        console,
        "/manage/admin/bundles/export",
        {"name": "atomic-authz-" + suffix, "api_keys": [first["key"], second["key"]]},
    )
    bundle_input = {
        "bundle": bundle,
        "service_bindings": {service["identifier"]: service["identifier"]},
    }

    def fingerprint():
        return a.sql(
            "SELECT (SELECT count(*) FROM management.change_sets)::text||'/'||(SELECT count(*) FROM management.api_revisions)::text||'/'||(SELECT md5(string_agg(management.api_definition(a)::text,',' ORDER BY id)) FROM management.apis a)"
        ).stdout.strip()

    before = fingerprint()
    for browser, origin, base, headers in (
        (operator_browser, console, "/manage/admin", {}),
        (anonymous, a.management, "/v1", bearer(rest)),
    ):
        items = browser.json(origin, base + "/apis", headers=headers)["items"]
        assert [item["id"] for item in items] == [first["id"]], items
        browser.json(origin, base + "/apis/" + first["id"], headers=headers)
        browser.json(origin, base + "/apis/" + second["id"], headers=headers, status=403)
        browser.json(
            origin,
            base + "/publish/plan",
            method="POST",
            payload={"api_ids": [first["id"], second["id"]]},
            headers=headers,
            status=403,
        )
        report = browser.json(
            origin,
            base + "/bundles/plan",
            method="POST",
            payload=bundle_input,
            headers=headers,
            status=422,
        )
        assert report["code"] == "BUNDLE_UNRESOLVED" and "id" not in report
        assert {issue["code"] for issue in report["diagnostics"]} == {
            "GROUP_UNAVAILABLE",
            "NOT_CHECKED",
        }, report
        assert any(
            issue["code"] == "NOT_CHECKED" and issue["resource_key"] == second["key"]
            for issue in report["diagnostics"]
        )
        # Resolve both parent groups to the one this operator can see. Only the
        # second API remains inaccessible, and no draft details should appear.
        visible_key = next(v["group_key"] for v in bundle["apis"] if v["key"] == first["key"])
        visible = {
            **bundle,
            "groups": [g for g in bundle["groups"] if g["key"] == visible_key],
            "apis": [{**item, "group_key": visible_key} for item in bundle["apis"]],
        }
        denied = browser.json(
            origin,
            base + "/bundles/plan",
            method="POST",
            payload={"bundle": visible},
            headers=headers,
            status=422,
        )
        assert denied["diagnostics"] == [
            {
                "code": "API_UNAVAILABLE",
                "severity": "error",
                "resource_key": second["key"],
                "path": "/key",
                "action": "resolveAPI",
            }
        ], denied
        assert fingerprint() == before, (
            "rejected mixed batch must not persist partial draft/revision/change set"
        )
    call_tool(anonymous, a.management, mcp, "get_api", {"key": first["key"]})
    call_tool(
        anonymous, a.management, mcp, "get_api", {"key": second["key"]}, error="ACCESS_DENIED"
    )
    call_tool(
        anonymous, a.management, mcp, "plan_bundle_import", bundle_input, error="BUNDLE_UNRESOLVED"
    )
    assert fingerprint() == before
    # Live scope edits revoke sessions; subsequent login reflects deny-all, never stale grants.
    admin.post(
        console,
        f"/manage/admin/operator-accounts/{operator['id']}/account",
        {"action": "set_scopes", "scopes": []},
        204,
    )
    operator_browser.json(console, "/manage/session", status=401)
    session = operator_browser.login(console, operator["email"], secret=operator_password)
    assert session["scopes"] == []
    operator_browser.json(console, "/manage/admin/apis", status=403)
    admin.post(
        console,
        f"/manage/admin/operator-accounts/{operator['id']}/account",
        {"action": "set_enabled", "enabled": False},
        204,
    )
    operator_browser.json(console, "/manage/session", status=401)
    print(
        "A15 published/draft targets, A17 fixed grants, A25 console/REST/MCP resource boundaries and atomic batches: PASS"
    )
