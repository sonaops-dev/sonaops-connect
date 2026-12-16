"""Independently specified release-candidate fixtures for known acceptance APIs."""

APP = "00000000-0000-4000-8000-000000000001"
DEV = "00000000-0000-4000-8000-000000000002"
TASK = "11111111-1111-4111-8111-111111111111"


def sample_for(candidate):
    route = candidate["definition"]
    target = route["upstream_path"]
    sample = {"api_id": candidate["api_id"], "case_key": "acceptance-known-success", "input": {},
              "fixture": {"status": 200}, "expected_upstream": {"path": {}, "query": {}, "headers": {}, "has_body": False},
              "expected": {"status": 200, "code": "OK", "data": None}}
    upstream = sample["expected_upstream"]
    if target == "/protocol/{segment}":
        sample["input"] = {"path": {"type": "plain"}, "query": {"in": "protocol"}, "body": {"input": 12, "flag": False}}
        upstream.update(path={"segment": "plain"}, query={"out": ["protocol"]}, has_body=True,
                        headers={"X-Api-Param-Context": [APP], "X-Api-Param-Credential": ["[credential]"]},
                        body={"value": 12, "flag": False, "provider": "internal-fixture-value"})
        sample["fixture"]["body"] = {"ok": True, "private": "hidden", "result": {
            "type": "plain", "value": 12, "query": "protocol", "application": APP, "developer": DEV,
            "flag": False, "items": [{"name": "listed", "sensitive": "hidden"}]}}
        sample["expected"]["data"] = {"type": "plain", "value": 12, "query": "protocol", "application": APP,
                                        "developer": DEV, "flag": False, "items": [{"label": "listed"}]}
    elif target == "/mcp-read":
        sample["input"] = {"query": {"label": "sample"}}
        upstream["query"] = {"requested": ["sample"]}
        sample["fixture"]["body"] = {"label": "sample", "private": "hidden"}
        sample["expected"]["data"] = {"label": "sample"}
    elif target == "/idempotent/drop":
        sample["input"] = {"body": {"value": 12}}
        upstream.update(body={"value": 12}, has_body=True)
        sample["fixture"]["body"] = {"value": 12, "executions": 1}
        sample["expected"]["data"] = {"value": 12, "executions": 1}
    elif target == "/idempotency-result/{key}":
        sample["input"] = {"path": {"key": "sample-key-123"}}
        upstream["path"] = {"key": "sample-key-123"}
        sample["fixture"]["body"] = {"value": 12, "executions": 1}
        sample["expected"]["data"] = {"value": 12, "executions": 1}
    elif target == "/tenant/tasks":
        sample["input"] = {"body": {"value": 12}}
        upstream.update(body={"value": 12}, has_body=True)
        sample["fixture"]["status"] = 201
        sample["expected"]["status"] = 201
        sample["fixture"]["body"] = {"id": TASK, "value": 12, "private": "hidden"}
        sample["expected"]["data"] = {"id": TASK, "value": 12}
    elif target in {"/tenant/tasks/{id}", "/tenant/tasks/{id}/cursor"}:
        sample["input"] = {"path": {"id": TASK}}
        upstream["path"] = {"id": TASK}
        data = {"cursor": TASK + ":0"} if target.endswith("/cursor") else {"id": TASK, "value": 12}
        sample["fixture"]["body"] = {**data, "private": "hidden"}
        sample["expected"]["data"] = data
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
            sample["input"] = {"path": {"id": TASK}, "query": {"cursor": TASK + ":0"}}
            upstream.update(path={"id": TASK}, query={"cursor": [TASK + ":0"]})
        sample["fixture"]["events"] = events
        sample["expected"]["data"] = {"events": expected}
    else:
        raise AssertionError("No independent release fixture for " + target)
    return sample


def review_plan(preview, request):
    """request(path, payload, status=200) is relative to the management API root."""
    for candidate in preview.get("candidates", []):
        result = request(f"/change-sets/{preview['id']}/test", sample_for(candidate), status=200)
        assert result["passed"], result
    return request(f"/change-sets/{preview['id']}/review", {"revision": preview["revision"]}, status=201)


def review_change_set(admin, console, preview, *, base="/manage/admin", headers=None):
    def request(path, payload, status=200):
        return admin.json(console, base + path, method="POST", payload=payload, status=status, headers=headers)
    return review_plan(preview, request)
