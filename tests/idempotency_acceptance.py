"""Durable service deduplication and explicit unknown-outcome acceptance."""

import copy
import secrets

from sample_fixtures import api_draft


def check_idempotency(a, admin, base_api, service):
    schema = a.object_schema(
        {"value": {"type": "integer"}, "executions": {"type": "integer"}}, "value", "executions"
    )
    common = {
        "name": "Durable write",
        "group_id": base_api["group_id"],
        "service_id": service["id"],
        "method": "POST",
        "path": "/api/v1/idem/write",
        "service_method": "POST",
        "service_path": "/idempotent/drop",
        "timeout_ms": 3000,
        "rate_per_minute": 1000,
        "request_mode": "transform",
        "response_mode": "transform",
        "public_request": {
            "body": a.object_schema({"value": {"type": "integer"}}, "value"),
            "body_required": True,
        },
        "service_request": {
            "body": a.object_schema({"value": {"type": "integer"}}, "value"),
            "body_required": True,
        },
        "bindings": [a.binding("body.value", "public", ref="body.value")],
        "public_response": {
            "mode": "single",
            "format": "json",
            "status": 200,
            "schema": schema,
            "mapping": {
                "properties": {"value": {"from": "value"}, "executions": {"from": "executions"}}
            },
        },
        "outcome": {
            "success_statuses": [200],
            "errors": [
                {
                    "service_status": 409,
                    "status": 409,
                    "code": "IDEMPOTENCY_CONFLICT",
                    "message": "Key reused for different input",
                },
                {
                    "service_status": 404,
                    "status": 404,
                    "code": "RESULT_NOT_FOUND",
                    "message": "No result",
                },
            ],
        },
        "call_policy": {
            "public_semantics": "idempotent",
            "service_semantics": "idempotent",
            "idempotency": {
                "required": True,
                "retention_seconds": 3600,
                "result_path": "/api/v1/idem/result/{key}",
            },
        },
    }
    retry = copy.deepcopy(common)
    retry.update(name="Durable retry", path="/api/v1/idem/retry")
    retry["call_policy"]["retry"] = {"max_attempts": 2, "backoff_ms": 10, "budget_ms": 2000}
    query = copy.deepcopy(common)
    query.update(
        name="Durable result",
        method="GET",
        path="/api/v1/idem/result/{key}",
        service_method="GET",
        service_path="/idempotency-result/{key}",
        public_request={"path": {"key": a.parameter("string", required=True)}},
        service_request={"path": {"key": a.parameter("string", required=True)}},
        bindings=[a.binding("path.key", "public", ref="path.key")],
        call_policy={"public_semantics": "safe", "service_semantics": "safe"},
    )
    apis = [
        admin.post(a.console, "/manage/admin/apis", api_draft(spec), 201)
        for spec in (common, retry, query)
    ]
    a.publish_apis(admin, apis, "Verify durable write and read-only result lookup")
    owner = a.provision(
        admin,
        "idem-" + secrets.token_hex(4) + "@fixture.invalid",
        [api["id"] for api in apis],
        name="Idempotency acceptance",
    )
    developer, anonymous = a.Browser(), a.Browser()
    a.activate(developer, owner)
    app = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("Durable client", *apis), 201
    )
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = a.token_for(anonymous, credential)
    key = "test-" + secrets.token_hex(16)
    headers = {"Authorization": "Bearer " + token, "Idempotency-Key": key}
    missing = anonymous.json(
        a.public,
        common["path"],
        method="POST",
        payload={"value": 12},
        headers={"Authorization": "Bearer " + token},
        status=400,
    )
    assert missing["code"] == "INVALID_IDEMPOTENCY_KEY"
    unknown = anonymous.json(
        a.public, common["path"], method="POST", payload={"value": 12}, headers=headers, status=504
    )
    assert unknown["code"] == "OUTCOME_UNKNOWN", unknown
    read = anonymous.json(a.public, "/api/v1/idem/result/" + key, headers=headers)
    assert read["data"] == {"value": 12, "executions": 1}
    repeat = anonymous.json(
        a.public, common["path"], method="POST", payload={"value": 12}, headers=headers
    )
    assert repeat["data"] == read["data"]
    conflict = anonymous.json(
        a.public, common["path"], method="POST", payload={"value": 99}, headers=headers, status=409
    )
    assert conflict["code"] == "IDEMPOTENCY_CONFLICT"
    retry_headers = dict(headers, **{"Idempotency-Key": "retry-" + secrets.token_hex(16)})
    retry_unknown = anonymous.json(
        a.public,
        retry["path"],
        method="POST",
        payload={"value": 18},
        headers=retry_headers,
        status=504,
    )
    assert retry_unknown["code"] == "OUTCOME_UNKNOWN", retry_unknown
    recovered = anonymous.json(
        a.public,
        "/api/v1/idem/result/" + retry_headers["Idempotency-Key"],
        headers=retry_headers,
    )
    assert recovered["data"] == {"value": 18, "executions": 1}
    print(
        "PASS required key, durable result recovery, digest conflict and no automatic retry after a possible write",
        flush=True,
    )
