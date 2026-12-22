"""Publish and invoke all independent JSON request/response combinations."""

import json
import secrets
import urllib.error
import urllib.request
from itertools import product

from sample_fixtures import api_draft, exchange_case


def check_body_modes(a, admin, service, group):
    modes = ("passthrough", "validate", "transform")
    schema = a.object_schema({"value": {"type": "integer"}}, "value")
    rows = {}
    for incoming, outgoing in product(modes, repeat=2):
        name = f"{incoming}-{outgoing}"
        route = {
            "name": name,
            "description": "Body mode fixture",
            "group_id": group,
            "service_id": service["id"],
            "method": "POST",
            "path": "/api/v1/modes/" + name,
            "service_method": "POST",
            "service_path": "/body-modes",
            "timeout_ms": 3000,
            "rate_per_minute": 100,
            "request_mode": incoming,
            "response_mode": outgoing,
            "public_request": {"format": "json", "body_required": True},
            "service_request": {"format": "json"},
            "bindings": [],
            "public_response": {"mode": "single", "format": "json", "status": 200},
            "outcome": {"success_statuses": [200], "errors": []},
        }
        if incoming == "validate":
            route["public_request"]["body"] = schema
        if incoming == "transform":
            route["public_request"]["body"] = a.object_schema(
                {"input": {"type": "integer"}}, "input"
            )
            route["service_request"].update(body=schema, body_required=True)
            route["bindings"] = [a.binding("body.value", "public", ref="body.input")]
        if outgoing == "transform":
            route["public_response"].update(
                schema=a.object_schema({"mapped": {"type": "integer"}}, "mapped"),
                mapping={"properties": {"mapped": {"from": "value"}}},
            )
        else:
            route["outcome"].update(success_statuses=[200, 204], error_statuses=[409])
            if outgoing == "validate":
                route["public_response"]["schema"] = schema
        api = admin.post(a.console, "/manage/admin/apis", api_draft(route), 201)
        rows[api["id"]] = (api, incoming, outgoing)
    plan = admin.post(a.console, "/manage/admin/publish/plan", {"api_ids": list(rows)}, 201)
    root = f"/manage/admin/change-sets/{plan['id']}"
    for key, (_, incoming, outgoing) in rows.items():
        sample = exchange_case(
            key,
            {"body": {"input" if incoming == "transform" else "value": 2}},
            {"status": 200, "body": {"value": 2}},
            {"path": {}, "query": {}, "headers": {}, "has_body": True, "body": {"value": 2}},
            {
                "status": 200,
                "code": "OK",
                "data": {"mapped" if outgoing == "transform" else "value": 2},
            },
            "echo",
        )
        result = admin.post(a.console, root + "/test", sample)
        assert result["passed"], (incoming, outgoing, result)
    reviewed = admin.post(a.console, root + "/review", {"revision": plan["revision"]}, 201)
    admin.post(
        a.console, root + "/publish", {"revision": reviewed["revision"], "note": "All JSON modes"}
    )
    print("PASS all nine JSON mode combinations reviewed and published", flush=True)
    owner = a.provision(
        admin, "modes-" + secrets.token_hex(4) + "@fixture.invalid", list(rows), name="Modes"
    )
    dev, client = a.Browser(), a.Browser()
    a.activate(dev, owner)
    app = dev.post(
        a.portal,
        "/manage/portal/applications",
        a.app_spec("Modes", *[row[0] for row in rows.values()]),
        201,
    )
    credential = dev.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = a.token_for(
        client,
        credential,
        expires_in=admin.json(a.console, "/manage/admin/settings")["token_seconds"],
    )
    catalog = {api["id"]: api for api in dev.json(a.portal, "/manage/portal/catalog")}

    def invoke(api, data, expected):
        req = urllib.request.Request(
            a.public + api["path"],
            data=data,
            headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"},
        )
        try:
            response = client.opener.open(req, timeout=10)
        except urllib.error.HTTPError as err:
            response = err
        with response:
            body = response.read()
            assert response.status == expected, (api["name"], response.status, body)
            assert response.headers.get("X-Request-ID")
            return body

    for key, (api, incoming, outgoing) in rows.items():
        public = catalog[key]
        assert (public["request_mode"], public["response_mode"]) == (incoming, outgoing)
        payload = b'{ "input" : 2 }' if incoming == "transform" else b'{ "value" : 2 }'
        body = invoke(api, payload, 200)
        if outgoing == "transform":
            assert json.loads(body)["data"] == {"mapped": 2}
        elif incoming == "transform":
            assert json.loads(body) == {"value": 2}
        else:
            assert body == payload
    print("PASS all nine public JSON routes, original bytes and transformed payloads", flush=True)
    api = next(row[0] for row in rows.values() if row[1:] == ("validate", "validate"))
    conflict = b'{ "value" : 4 }'
    assert invoke(api, conflict, 409) == conflict
    assert invoke(api, b'{"value":6}', 204) == b""
    for body, status in [(b'{"value":"bad"}', 400), (b'{"value":7}', 504), (b'{"value":5}', 504)]:
        error = json.loads(invoke(api, body, status))
        assert error["code"] != "OK" and "value" not in error
    print(
        "PASS allowed business error, empty response, request and response validation and hidden undeclared status",
        flush=True,
    )
