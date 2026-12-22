"""Check the bundle workflow with an existing API and unrelated draft."""

from copy import deepcopy

from sample_fixtures import api_draft, review_change_set, review_plan


def check_bundles(admin, console, api, spec, original_release, sql):
    root = "/manage/admin"

    def publish_apis(admin, apis, note):
        preview = admin.post(
            console, root + "/publish/plan", {"api_ids": [item["id"] for item in apis]}, 201
        )
        reviewed = review_change_set(admin, console, preview)
        return admin.post(
            console,
            root + f"/change-sets/{preview['id']}/publish",
            {"revision": reviewed["revision"], "note": note},
        )

    def update_api(admin, api, value):
        current = admin.json(console, root + f"/apis/{api['id']}")
        return admin.json(
            console,
            root + f"/apis/{api['id']}",
            method="PUT",
            payload=api_draft({**value, "generation": current["generation"]}),
        )

    key = api["key"]

    def export(release):
        return admin.post(
            console,
            root + "/bundles/export",
            {
                "name": "protocol-fixture",
                "version_id": release["version_id"],
                "api_keys": [key],
            },
        )

    def plan(bundle, status=201):
        return admin.post(console, root + "/bundles/plan", {"bundle": bundle}, status)

    reviews = {}

    def publish(preview, status=200, **kwargs):
        revision = preview["revision"]
        if status == 200 and "revision" not in kwargs:
            if preview["id"] not in reviews:
                reviews[preview["id"]] = review_change_set(admin, console, preview)
            revision = reviews[preview["id"]]["revision"]
        return admin.post(
            console,
            root + f"/change-sets/{preview['id']}/publish",
            {"revision": revision, "note": "Accept API bundle", **kwargs},
            status,
        )

    def active():
        return next(
            item["id"] for item in admin.json(console, root + "/versions") if item["active"]
        )

    first = export(original_release)
    selected = first["apis"][0]
    assert selected["key"] == key
    assert set(selected) == {"key", "group_key", "service_key", "definition"}
    assert "id" not in selected["definition"] and "service_id" not in selected["definition"]
    assert selected["definition"]["bindings"] == spec["bindings"]
    assert set(first) == {"api_version", "kind", "name", "products", "groups", "schemas", "apis"}
    assert first["api_version"] == "sonaops.io/v11"
    assert first["schemas"] == []

    with_local_id = deepcopy(first)
    with_local_id["apis"][0]["definition"]["service_id"] = spec["service_id"]
    plan(with_local_id, 400)

    prior = active()
    changed = dict(spec, name="Protocol Echo new revision")
    update_api(admin, api, changed)
    source = publish_apis(admin, [api], "Create bundle source version")
    transferable = export(source)
    rollback = admin.post(console, root + f"/versions/{prior}/plan", {}, 201)
    rollback_review = review_change_set(admin, console, rollback)
    admin.post(
        console,
        root + f"/change-sets/{rollback['id']}/publish",
        {"revision": rollback_review["revision"], "note": "Restore target baseline"},
    )
    # Business rollback preserves work drafts. Restore the fixture draft
    # explicitly before reviewing an import against the current target revision.
    update_api(admin, api, spec)
    pending = admin.post(
        console,
        root + "/apis",
        api_draft(
            dict(
                spec,
                key="bundle-unrelated-draft",
                name="Unrelated draft",
                path="/api/v1/unrelated/{type}",
            )
        ),
        201,
    )
    active_before = active()
    preview = plan(transferable)
    competing = plan(transferable)
    expired = plan(transferable)
    sql(
        f"SET session_replication_role=replica; UPDATE management.change_sets SET created_at=now()-interval '1 hour', expires_at=now()-interval '1 second' WHERE id = '{expired['id']}'; SET session_replication_role=origin"
    )
    publish(expired, 409)
    assert active() == active_before
    assert preview["changes"][0]["action"] == "update", preview
    assert "name" in preview["changes"][0]["changed_fields"]
    assert preview["status"] == "planned" and active() == active_before
    assert admin.json(console, root + f"/change-sets/{preview['id']}") == preview
    assert any(
        change["id"] == preview["id"]
        for change in admin.json(console, root + "/change-sets?kind=bundle")["rows"]
    )
    publish(preview, 409, revision="invalid")
    result = publish(preview)
    assert publish(preview) == result
    assert active() == result["version_id"]
    publish(competing, 409)

    drafts = {item["key"]: item for item in admin.json(console, root + "/apis")["items"]}
    assert drafts[key]["id"] == api["id"] and drafts[key]["name"] == changed["name"]
    assert drafts[key]["published"] and not drafts[pending["key"]]["published"]
    assert (
        sql(f"""
        SELECT EXISTS (SELECT 1 FROM management.developer_api_permissions WHERE api_id = '{api["id"]}')
           AND EXISTS (SELECT 1 FROM management.application_apis WHERE api_id = '{api["id"]}')
    """).stdout.strip()
        == "t"
    )

    noop = plan(transferable)
    assert noop["changes"][0]["action"] == "unchanged"
    assert noop["changes"][0]["name"] == changed["name"]
    detail = admin.json(console, root + f"/change-sets/{noop['id']}")
    assert detail["changes"][0]["name"] == changed["name"]
    assert publish(noop) == result
    print(
        "PASS portable bundle, expired preview, revision conflicts, selective publication, stable API and grants",
        flush=True,
    )


def bundle_manager(admin, anonymous, console, management, name, scopes):
    from management_acceptance import bearer, grant_resources, token_request

    root = "/manage/admin/management-clients"
    client = admin.post(
        console,
        root,
        {
            "name": name,
            "enabled": True,
            "allow_rest": True,
            "allow_mcp": False,
            "scopes": scopes,
        },
        201,
    )
    grant_resources(admin, console, client)
    credential = admin.post(console, f"{root}/{client['id']}/credentials", {}, 201)
    result = token_request(
        anonymous,
        management,
        client["client_id"],
        credential["client_secret"],
        resource=management + "/v1",
    )
    return bearer(result["access_token"])


def check_bundle_source(admin, anonymous, console, management, api, service, release, path):
    import json

    auth = bundle_manager(
        admin, anonymous, console, management, "Export configuration", ["bundles:export"]
    )
    bundle = anonymous.json(
        management,
        "/v1/bundles/export",
        method="POST",
        headers=auth,
        payload={
            "name": "protocol-transfer",
            "version_id": release["version_id"],
            "api_keys": [api["key"]],
        },
    )
    exported = bundle["apis"][0]
    assert exported["key"] == api["key"]
    assert exported["service_key"] == "protocol-source"
    assert exported["definition"]["public_request"]["query"]["in"]["default"] == "protocol"
    path.write_text(json.dumps(bundle, indent=2) + "\n")
    portable_json = path.read_text()
    assert api["id"] not in portable_json and service["id"] not in portable_json
    assert service["credential"]["secret"] not in portable_json
    path.with_suffix(".fixture").write_text(
        json.dumps({"api": api["id"], "service": service["id"]})
    )
    print("PASS source deployment exported portable JSON from a published release", flush=True)


def check_bundle_target(
    admin,
    anonymous,
    console,
    management,
    api,
    service,
    release,
    path,
    *,
    gateway_call,
    eventually,
    sql,
):
    import json

    source = json.loads(path.with_suffix(".fixture").read_text())
    assert source["api"] != api["id"] and source["service"] != service["id"]
    initial_version = release["version_id"]
    bundle = json.loads(path.read_text())
    assert (
        bundle["apis"][0]["definition"]["public_request"]["query"]["in"]["default"]
        == "edited-on-disk"
    )
    request = {"bundle": bundle, "service_bindings": {"protocol-source": "protocol-target"}}
    auth = bundle_manager(
        admin,
        anonymous,
        console,
        management,
        "Publish configuration",
        [
            "bundles:import",
            "products:read",
            "releases:publish",
            "releases:rollback",
            "releases:review",
            "apis:simulate",
        ],
    )
    readonly = bundle_manager(
        admin, anonymous, console, management, "Read configuration", ["apis:read"]
    )

    def request_json(url, payload, authorization=auth, status=200):
        return anonymous.json(
            management, url, method="POST", payload=payload, headers=authorization, status=status
        )

    def verify_live(version, query):
        status = admin.json(console, "/manage/admin/gateway-status")
        assert (
            status["release_id"] == version and status["generation"] == status["desired_generation"]
        ), status
        call = gateway_call()
        assert call["data"]["query"] == query, call

    eventually(lambda: verify_live(initial_version, "protocol"))
    request_json("/v1/bundles/plan", request, readonly, 403)
    # One missing target must not hide a separate draft path collision.
    invalid = deepcopy(request)
    missing = deepcopy(bundle["apis"][0])
    missing["key"] = "missing.target"
    missing["service_key"] = "absent-target"
    missing["definition"]["path"] = "/api/v1/absent/{type}"
    invalid["bundle"]["apis"][0]["key"] = "conflicting.path"
    invalid["bundle"]["apis"].append(missing)
    counts = "SELECT (SELECT count(*) FROM management.change_sets),(SELECT count(*) FROM management.apis),(SELECT count(*) FROM gateway.versions)"
    before = sql(counts).stdout
    report = request_json("/v1/bundles/plan", invalid, status=422)
    assert "id" not in report and report["truncated"] is False, report
    issues = report["diagnostics"]
    assert {item["code"] for item in issues} == {
        "SERVICE_UNAVAILABLE",
        "NOT_CHECKED",
        "ROUTE_CONFLICT",
    }, report
    assert sql(counts).stdout == before
    print("PASS offline multi-error diagnostics without business writes", flush=True)
    preview = request_json("/v1/bundles/plan", request, status=201)
    [change] = preview["changes"]
    assert preview["status"] == "planned" and change["action"] == "update"
    assert change["name"] == bundle["apis"][0]["definition"]["name"]
    assert change["target_service"] == "protocol-target"
    assert change["key"] == api["key"]
    competing = request_json("/v1/bundles/plan", request, status=201)
    expired = request_json("/v1/bundles/plan", request, status=201)
    sql(
        f"SET session_replication_role=replica; UPDATE management.change_sets SET created_at=now()-interval '1 hour', expires_at=now()-interval '1 minute' WHERE id='{expired['id']}'; SET session_replication_role=origin"
    )
    request_json(
        f"/v1/change-sets/{expired['id']}/publish", {"revision": expired["revision"]}, status=409
    )
    verify_live(initial_version, "protocol")

    endpoint = f"/v1/change-sets/{preview['id']}/publish"
    reviewed = review_plan(
        preview,
        lambda path, payload, status=200: request_json("/v1" + path, payload, status=status),
    )
    confirmation = {
        "revision": reviewed["revision"],
        "note": "Publish configuration from portable JSON",
    }
    request_json(endpoint, confirmation, readonly, 403)
    published = request_json(endpoint, confirmation)
    version = published["version_id"]
    assert version > initial_version
    eventually(lambda: verify_live(version, "edited-on-disk"))
    request_json(
        f"/v1/change-sets/{competing['id']}/publish",
        {"revision": competing["revision"]},
        status=409,
    )

    assert request_json(endpoint, confirmation) == published
    unchanged = request_json("/v1/bundles/plan", request, status=201)
    assert unchanged["changes"][0]["action"] == "unchanged"
    unchanged_review = review_plan(
        unchanged,
        lambda path, payload, status=200: request_json("/v1" + path, payload, status=status),
    )
    assert (
        request_json(
            f"/v1/change-sets/{unchanged['id']}/publish",
            {
                "revision": unchanged_review["revision"],
                "note": "Confirm unchanged configuration",
            },
        )
        == published
    )
    live = admin.json(console, f"/manage/admin/apis/{api['id']}")
    assert live["id"] == api["id"] and live["service_id"] == service["id"]

    rollback = request_json(f"/v1/versions/{initial_version}/plan", {}, status=201)
    rollback_review = review_plan(
        rollback,
        lambda path, payload, status=200: request_json("/v1" + path, payload, status=status),
    )
    reverted = request_json(
        f"/v1/change-sets/{rollback['id']}/publish",
        {"revision": rollback_review["revision"], "note": "Restore target configuration"},
    )
    assert reverted["version_id"] > version
    eventually(lambda: verify_live(reverted["version_id"], "protocol"))
    check_bundle_history(admin, anonymous, console, management, preview, sql)
    print(
        "PASS independent target preview, scoped and expired plans, concurrent release conflict, live publish, replay and rollback",
        flush=True,
    )


def check_bundle_history(admin, caller, console, management, preview, sql):
    from uuid import UUID

    from management_acceptance import bearer, token_request

    root = "/manage/admin"
    clients = root + "/management-clients"
    client = admin.post(
        console,
        clients,
        {
            "name": "Read bundle history",
            "enabled": True,
            "allow_rest": True,
            "allow_mcp": False,
            "scopes": ["releases:read"],
        },
        201,
    )
    credential = admin.post(console, f"{clients}/{client['id']}/credentials", {}, 201)
    headers = bearer(
        token_request(
            caller,
            management,
            client["client_id"],
            credential["client_secret"],
            resource=management + "/v1",
        )["access_token"]
    )
    preview_id = UUID(preview["id"])
    client_id = UUID(client["id"])

    # Populate a disposable database with newer mixed and ungranted plans.
    # The granted published plan must survive both filters before paging.
    seeded = sql(
        f"""
        WITH source AS (
            SELECT * FROM management.change_sets WHERE id = '{preview_id}'
        ), seeds AS (
            SELECT i, gen_random_uuid() AS id,
              CASE WHEN i > 60 THEN 'bundle'
                   WHEN i % 2 = 0 THEN 'selected' ELSE 'rollback' END AS kind
            FROM generate_series(1, 115) i
        )
        INSERT INTO management.change_sets(id,actor_id,base_version_id,digest,selections,preview,created_at,expires_at)
        SELECT seeds.id, CASE WHEN i <= 60 THEN '{client_id}'::uuid ELSE source.actor_id END,
          source.base_version_id,source.digest,source.selections,
          (CASE WHEN kind = 'bundle' THEN source.preview ELSE source.preview - 'bundle' END)
          || jsonb_build_object('kind',kind,'preview',
            ((source.preview->'preview') - 'published_version_id')
            || jsonb_build_object('kind',kind,'id',seeds.id,'status','planned','name','History fixture '||i,
                'expires_at',now()+interval '30 minutes')),
          now()+(i||' seconds')::interval, now()+interval '30 minutes'
        FROM source CROSS JOIN seeds
    """,
        check=False,
    )
    assert seeded.returncode == 0, seeded.stderr
    list_path = "/v1/change-sets?kind=bundle"
    detail_path = f"/v1/change-sets/{preview_id}"
    assert caller.json(management, list_path, headers=headers) == {"rows": [], "total": 0}
    caller.json(management, detail_path, headers=headers, status=403)
    admin.json(
        console,
        root + "/resource-permissions",
        method="PUT",
        status=204,
        payload={
            "actor_type": "management_client",
            "actor_key": client["id"],
            "permissions": [
                {
                    "scope": "releases:read",
                    "resource_kind": "change_set",
                    "resource_id": preview["id"],
                }
            ],
        },
    )
    page = caller.json(management, list_path + "&page=1&page_size=1", headers=headers)
    assert page["total"] == 1
    [row] = page["rows"]
    assert row["id"] == preview["id"] and row["kind"] == "bundle"
    assert row["name"] == preview["name"] and row["status"] == "published"
    assert "candidates" not in row and "revision" not in row
    detail = caller.json(management, detail_path, headers=headers)
    assert (
        detail["revision"] == preview["revision"] and detail["candidates"] == preview["candidates"]
    )
    assert caller.json(management, list_path + "&page=2&page_size=1", headers=headers) == {
        "rows": [],
        "total": 1,
    }

    # Validate that the general listing applies ownership to the count too.
    general = caller.json(management, "/v1/change-sets?page=7&page_size=10", headers=headers)
    assert general["total"] == 61 and [item["id"] for item in general["rows"]] == [preview["id"]]
    all_bundles = admin.json(console, root + "/change-sets?kind=bundle&page=2&page_size=50")
    assert all_bundles["total"] >= 56 and all(
        item["kind"] == "bundle" for item in all_bundles["rows"]
    )
    assert any(item["id"] == preview["id"] for item in all_bundles["rows"])
    caller.json(management, "/v1/change-sets?kind=invalid", headers=headers, status=400)
    caller.json(management, list_path + "&page_size=101", headers=headers, status=400)
    print(
        "PASS bundle history type and permission filters, stable pages, exact totals and detail",
        flush=True,
    )
