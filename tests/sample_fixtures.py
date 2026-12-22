"""Independently specified release-candidate fixtures for known acceptance APIs."""

APP = "00000000-0000-4000-8000-000000000001"
DEV = "00000000-0000-4000-8000-000000000002"
TASK = "11111111-1111-4111-8111-111111111111"


def api_draft(route):
    """Project a canonical fixture route onto the draft write form."""
    prefix, namespace, version, business = route["path"].split("/", 3)
    assert not prefix and namespace == "api" and version.startswith("v"), route["path"]
    assert version[1:].isascii() and version[1:].isdecimal() and version[1] != "0", route["path"]
    return {**route, "path": business}


def exchange_case(api_id, inputs, fixture, service, response, key):
    definition = {
        "input": inputs,
        "fixture": fixture,
        "expectation": {"kind": "exchange", "service": service, "response": response},
    }
    return {
        "api_id": api_id,
        "case_key": key,
        "source": {"kind": "inline", "definition": definition},
    }


def sample_for(candidate):
    route = candidate["definition"]
    target = route["service_path"]
    sample = exchange_case(
        candidate["api_id"],
        {},
        {"status": 200},
        {"path": {}, "query": {}, "headers": {}, "has_body": False},
        {"status": 200, "code": "OK", "data": None},
        "acceptance-known-success",
    )
    service = sample["source"]["definition"]["expectation"]["service"]
    if target == "/protocol/{segment}":
        sample["source"]["definition"]["input"] = {
            "path": {"type": "plain"},
            "query": {"in": ["protocol"]},
            "body": {"input": 12, "flag": False},
        }
        service.update(
            path={"segment": "plain"},
            query={"out": ["protocol"]},
            has_body=True,
            headers={"X-Api-Param-Context": [APP], "X-Api-Param-Credential": ["[credential]"]},
            body={"value": 12, "flag": False, "provider": "internal-fixture-value"},
        )
        sample["source"]["definition"]["fixture"]["body"] = {
            "ok": True,
            "private": "hidden",
            "result": {
                "type": "plain",
                "value": 12,
                "query": "protocol",
                "application": APP,
                "developer": DEV,
                "flag": False,
                "items": [{"name": "listed", "sensitive": "hidden"}],
            },
        }
        sample["source"]["definition"]["expectation"]["response"]["data"] = {
            "type": "plain",
            "value": 12,
            "query": "protocol",
            "application": APP,
            "developer": DEV,
            "flag": False,
            "items": [{"label": "listed"}],
        }
    elif target == "/mcp-read":
        sample["source"]["definition"]["input"] = {"query": {"label": ["sample"]}}
        service["query"] = {"requested": ["sample"]}
        sample["source"]["definition"]["fixture"]["body"] = {"label": "sample", "private": "hidden"}
        sample["source"]["definition"]["expectation"]["response"]["data"] = {"label": "sample"}
    elif target == "/idempotent/drop":
        sample["source"]["definition"]["input"] = {"body": {"value": 12}}
        service.update(body={"value": 12}, has_body=True)
        sample["source"]["definition"]["fixture"]["body"] = {"value": 12, "executions": 1}
        sample["source"]["definition"]["expectation"]["response"]["data"] = {
            "value": 12,
            "executions": 1,
        }
    elif target == "/idempotency-result/{key}":
        sample["source"]["definition"]["input"] = {"path": {"key": "sample-key-123"}}
        service["path"] = {"key": "sample-key-123"}
        sample["source"]["definition"]["fixture"]["body"] = {"value": 12, "executions": 1}
        sample["source"]["definition"]["expectation"]["response"]["data"] = {
            "value": 12,
            "executions": 1,
        }
    elif target == "/tenant/tasks":
        sample["source"]["definition"]["input"] = {"body": {"value": 12}}
        service.update(body={"value": 12}, has_body=True)
        sample["source"]["definition"]["fixture"]["status"] = 201
        sample["source"]["definition"]["expectation"]["response"]["status"] = 201
        sample["source"]["definition"]["fixture"]["body"] = {
            "id": TASK,
            "value": 12,
            "private": "hidden",
        }
        sample["source"]["definition"]["expectation"]["response"]["data"] = {
            "id": TASK,
            "value": 12,
        }
    elif target in {"/tenant/tasks/{id}", "/tenant/tasks/{id}/cursor"}:
        sample["source"]["definition"]["input"] = {"path": {"id": TASK}}
        service["path"] = {"id": TASK}
        data = {"cursor": TASK + ":0"} if target.endswith("/cursor") else {"id": TASK, "value": 12}
        sample["source"]["definition"]["fixture"]["body"] = {**data, "private": "hidden"}
        sample["source"]["definition"]["expectation"]["response"]["data"] = data
    elif target.startswith("/sse/") or target == "/tenant/tasks/{id}/events":
        assert route["public_response"]["mode"] == "events"
        assert route["public_response"]["events"]["delta"]["from"] == "token"
        events = [{"event": "token", "data": {"content": "sample", "private": "hidden"}}]
        expected = [{"event": "delta", "data": {"text": "sample"}}]
        if route["stream_policy"]["kind"] == "finite":
            assert route["stream_policy"]["completion_event"] == "done"
            events.append({"event": "finish", "data": {"content": "complete"}})
            expected.append({"event": "done", "data": {"text": "complete"}})
        if target.startswith("/tenant/"):
            sample["source"]["definition"]["input"] = {
                "path": {"id": TASK},
                "query": {"cursor": [TASK + ":0"]},
            }
            service.update(path={"id": TASK}, query={"cursor": [TASK + ":0"]})
        sample["source"]["definition"]["fixture"]["events"] = events
        sample["source"]["definition"]["expectation"]["response"]["data"] = {"events": expected}
    else:
        raise AssertionError("No independent release fixture for " + target)
    return sample


def review_plan(preview, request):
    """request(path, payload, status=200) is relative to the management API root."""
    for candidate in preview.get("candidates", []):
        result = request(f"/change-sets/{preview['id']}/test", sample_for(candidate), status=200)
        assert result["passed"], result
    return request(
        f"/change-sets/{preview['id']}/review", {"revision": preview["revision"]}, status=201
    )


def review_change_set(admin, console, preview, *, base="/manage/admin", headers=None):
    def request(path, payload, status=200):
        return admin.json(
            console, base + path, method="POST", payload=payload, status=status, headers=headers
        )

    return review_plan(preview, request)
