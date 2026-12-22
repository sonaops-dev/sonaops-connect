"""Transfer pinned schema closure between two independently initialized deployments."""

from copy import deepcopy
import hashlib
import json
from pathlib import Path

from management_acceptance import bearer
from sample_fixtures import sample_for


def _review(a, admin, preview, extra):
    root = "/manage/admin"
    for candidate in preview["candidates"]:
        sample = sample_for(candidate)
        if extra:
            sample["source"]["definition"]["expectation"]["response"]["data"]["transport"] = "plain"
        result = admin.post(a.console, root + f"/change-sets/{preview['id']}/test", sample)
        assert result["passed"], result
    return admin.post(
        a.console,
        root + f"/change-sets/{preview['id']}/review",
        {"revision": preview["revision"]},
        201,
    )


def _publish(a, admin, preview, extra):
    reviewed = _review(a, admin, preview, extra)
    return admin.post(
        a.console,
        f"/manage/admin/change-sets/{preview['id']}/publish",
        {"revision": reviewed["revision"], "note": "M7 independent schema bundle transfer"},
    )


def _create_schema(a, admin, key, definition):
    schema = admin.post(
        a.console,
        "/manage/admin/schemas",
        {
            "key": key,
            "name": key,
            "description": "Portable immutable shape",
            "definition": definition,
        },
        201,
    )
    return admin.post(
        a.console,
        f"/manage/admin/schemas/{schema['id']}/publish",
        {"generation": schema["generation"]},
        200,
    )


def check_schema_bundle_transfer(a, browsers, phase, bundle_path):
    bundle_path = Path(bundle_path)
    metadata_path = Path(str(bundle_path) + ".source-meta.json")
    admin, developer, anonymous = browsers
    root = "/manage/admin"
    if phase == "source":
        api, service, _, spec = a.add_api(
            admin,
            group_key="m7-transfer-group",
            group_name="Schema transfer",
            api_key="m7-transfer-api",
            service_identifier="m7-schema-source",
            public_path="/api/v1/m7-transfer/{type}",
            publish=False,
        )
        leaf = _create_schema(
            a,
            admin,
            "m7-transfer-item",
            deepcopy(spec["public_response"]["schema"]["properties"]["items"]["items"]),
        )
        definition = deepcopy(spec["public_response"]["schema"])
        definition["properties"]["items"]["items"] = {
            "reference": {"key": leaf["key"], "revision": leaf["revision"]}
        }
        definition["properties"]["transport"] = {"type": "string"}
        definition["required"].append("transport")
        revision = _create_schema(a, admin, "m7-transfer-response", definition)
        _create_schema(a, admin, "m7-unreferenced-private", {"type": "string", "minLength": 11})
        spec["public_response"]["schema"] = {
            "reference": {"key": revision["key"], "revision": revision["revision"]}
        }
        spec["public_response"]["mapping"]["properties"]["transport"] = {"from": "type"}
        api = a.update_api(admin, api, spec)
        preview = admin.post(a.console, root + "/publish/plan", {"api_ids": [api["id"]]}, 201)
        release = _publish(a, admin, preview, True)
        bundle = admin.post(
            a.console,
            root + "/bundles/export",
            {
                "name": "m7-schema-transfer",
                "version_id": release["version_id"],
                "api_keys": [api["key"]],
            },
        )
        expected = {(leaf["key"], leaf["revision"]), (revision["key"], revision["revision"])}
        assert {(s["key"], s["revision"]) for s in bundle["schemas"]} == expected
        serialized = json.dumps(bundle, indent=2) + "\n"
        source_secret = service["credential"]["secret"]
        assert source_secret not in serialized
        assert service["id"] not in serialized and api["id"] not in serialized
        assert "m7-unreferenced-private" not in serialized and "profile_id" not in serialized
        bundle_path.write_text(serialized)
        metadata_path.write_text(
            json.dumps(
                {
                    "api_id": api["id"],
                    "service_id": service["id"],
                    "credential_fingerprint": hashlib.sha256(source_secret.encode()).hexdigest(),
                }
            )
            + "\n"
        )
        print(
            "PASS M7 source exported exact nested schema closure without local IDs or credentials",
            flush=True,
        )
        return
    if phase != "target":
        raise ValueError("Unknown M7 bundle transfer phase")

    bundle = json.loads(bundle_path.read_text())
    metadata = json.loads(metadata_path.read_text())
    seed, service, _, _ = a.add_api(
        admin,
        group_key="m7-transfer-group",
        group_name="Schema transfer",
        api_key="m7-target-seed",
        service_identifier="m7-schema-target",
        service_host="fixture-secondary",
        public_path="/api/v1/m7-transfer-seed/{type}",
    )
    assert service["id"] != metadata["service_id"]
    assert (
        hashlib.sha256(service["credential"]["secret"].encode()).hexdigest()
        != metadata["credential_fingerprint"]
    )
    assert admin.json(a.console, root + "/schemas") == []
    source_service = bundle["apis"][0]["service_key"]
    bindings = {source_service: service["identifier"]}

    def plan(value, status=201):
        return admin.post(
            a.console,
            root + "/bundles/plan",
            {"bundle": value, "service_bindings": bindings},
            status,
        )

    def fingerprint():
        return a.sql(
            "SELECT (SELECT count(*) FROM management.schemas)::text||'/'||"
            "(SELECT count(*) FROM management.schema_revisions)::text||'/'||"
            "(SELECT count(*) FROM management.apis)::text||'/'||"
            "(SELECT count(*) FROM management.api_revisions)::text||'/'||"
            "(SELECT count(*) FROM management.change_sets)::text||'/'||"
            "(SELECT generation FROM gateway.active)::text"
        ).stdout.strip()

    before = fingerprint()
    damaged = deepcopy(bundle)
    damaged["schemas"][0]["definition"]["description"] = "Tampered without digest change"
    plan(damaged, 400)
    assert fingerprint() == before, "Invalid schema digest caused partial persistence"
    incomplete = deepcopy(bundle)
    incomplete["schemas"] = []
    plan(incomplete, 400)
    assert fingerprint() == before, "Missing schema closure caused partial persistence"

    preview = plan(bundle)
    assert len(preview["changes"]) == 1 and preview["changes"][0]["action"] == "create", preview
    pins = preview["changes"][0]["schemas"]
    assert {(v["key"], v["revision"]) for v in pins} == {
        (v["key"], v["revision"]) for v in bundle["schemas"]
    }
    assert all(v["action"] == "create" for v in pins)
    release = _publish(a, admin, preview, True)
    imported = next(
        row
        for row in admin.json(a.console, root + "/apis")["items"]
        if row["key"] == bundle["apis"][0]["key"]
    )
    imported = admin.json(a.console, root + f"/apis/{imported['id']}")
    assert imported["id"] != metadata["api_id"]
    assert imported["service_id"] == service["id"]
    assert (
        imported["public_response"]["schema"]
        == bundle["apis"][0]["definition"]["public_response"]["schema"]
    )
    local = admin.json(a.console, root + "/schemas")
    assert {s["key"] for s in local} == {s["key"] for s in bundle["schemas"]}
    actual_revisions = set()
    for schema in local:
        actual_revisions.update(
            (revision["key"], revision["revision"])
            for revision in admin.json(a.console, root + f"/schemas/{schema['id']}/versions")
        )
    assert actual_revisions == {(s["key"], s["revision"]) for s in bundle["schemas"]}
    owner = a.provision(admin, "m7-transfer@fixture.invalid", [imported["id"]])
    a.activate(developer, owner)
    app = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("M7 transfer client", imported), 201
    )
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = a.token_for(anonymous, credential)

    def actual_call():
        result, headers = anonymous.send(
            a.public,
            imported["path"].replace("{type}", "plain") + "?in=transferred",
            method="POST",
            payload={"input": 12, "flag": False},
            headers=bearer(token),
        )
        a.assert_request_id(result, headers)
        data = result["data"]
        assert data["transport"] == "plain" and data["query"] == "transferred", data
        assert data["application"] == app["id"] and data["developer"] == owner["id"]
        assert data["items"] == [{"label": "listed"}]
        assert "sensitive" not in json.dumps(data) and "private" not in data
        logs = a.compose(
            "logs", "--no-color", "--no-log-prefix", "fixture-secondary", capture=True
        ).stdout
        assert result["request_id"] in logs, (
            "Imported request did not use the independent target backend"
        )
        return result

    a.eventually(actual_call)
    document = developer.json(a.portal, f"/manage/portal/catalog/{imported['id']}/openapi.json")
    assert '"transport"' in json.dumps(document) and "m7-unreferenced-private" not in json.dumps(
        document
    )
    reimport = plan(bundle)
    assert all(change["action"] == "unchanged" for change in reimport["changes"])
    assert _publish(a, admin, reimport, False) == release
    actual_call()
    assert next(
        row for row in admin.json(a.console, root + "/apis")["items"] if row["id"] == seed["id"]
    )["published"]
    print(
        "PASS M7 independent target imported schema revisions and local credentials; actual call, no-op replay and malformed atomicity",
        flush=True,
    )
