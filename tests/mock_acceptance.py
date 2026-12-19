"""Review-bound mock calls on an isolated management origin."""

from copy import deepcopy

from management_acceptance import CLIENTS_ENDPOINT, call_tool, grant_resources, token_request
from sample_fixtures import sample_for


def check_case_tools(a, admin, sample):
    client = admin.post(
        a.console,
        CLIENTS_ENDPOINT,
        {
            "name": "Case library",
            "description": "Disposable MCP client",
            "enabled": True,
            "allow_rest": False,
            "allow_mcp": True,
            "scopes": ["apis:read", "apis:simulate", "apis:write"],
            "allowed_cidrs": [],
            "requests_per_minute": 100,
        },
        201,
    )
    grant_resources(admin, a.console, client)
    secret = admin.post(a.console, f"{CLIENTS_ENDPOINT}/{client['id']}/credentials", {}, 201)
    browser = a.Browser()
    token = token_request(
        browser,
        a.management,
        client["client_id"],
        secret["client_secret"],
        resource=a.management + "/mcp",
    )["access_token"]
    tool = (browser, a.management, token)
    case = {"api_id": sample["api_id"], "case_key": "mcp-check"}
    saved = call_tool(
        *tool,
        "save_api_test_case",
        {**case, "generation": 0, "definition": sample["source"]["definition"]},
    )
    fetched = call_tool(*tool, "get_api_test_case", case)
    assert fetched["revision"] == saved["revision"]
    call_tool(*tool, "archive_api_test_case", {**case, "generation": saved["generation"]})
    print("PASS MCP test case save, read and archive")


def check_mock(a):
    admin, _, _ = a.setup()
    route, _, _, definition = a.add_api(admin)
    route = a.update_api(admin, route, {**definition, "name": "Reviewed mock fixture"})
    preview = admin.post(a.console, "/manage/admin/publish/plan", {"api_ids": [route["id"]]}, 201)
    sample = sample_for(preview["candidates"][0])
    check_case_tools(a, admin, sample)
    endpoint = f"/manage/admin/change-sets/{preview['id']}"
    cases = f"/manage/admin/apis/{route['id']}/test-cases"
    path = cases + "/" + sample["case_key"]
    payload = {"generation": 0, "definition": sample["source"]["definition"]}
    saved = admin.json(a.console, path, method="PUT", payload=payload)
    assert saved["generation"] == 1 and saved in admin.json(a.console, cases)
    assert admin.json(a.console, path)["revision"] == saved["revision"]
    admin.json(a.console, path, method="PUT", payload=payload, status=409)
    admin.post(a.console, endpoint + "/test", {"api_id": route["id"], "expected": {}}, 400)
    stored = {**sample, "source": {"kind": "revision", "revision": saved["revision"]}}
    assert admin.post(a.console, endpoint + "/test", stored)["passed"]
    review = admin.post(a.console, endpoint + "/review", {"revision": preview["revision"]}, 201)
    issue = f"/manage/admin/change-sets/{preview['id']}/mock"
    changed = deepcopy(sample)
    changed["case_key"] = "unreviewed-fixture"
    admin.post(a.console, issue, {"review_revision": review["revision"], "samples": [changed]}, 409)
    credential = admin.post(
        a.console, issue, {"review_revision": review["revision"], "samples": [sample]}, 201
    )
    assert credential["url"] == a.management + "/mock" and credential["method"] == "POST"
    client = a.Browser()
    client.json(a.management, "/mock", method="POST", payload={}, status=401)
    mock_auth = {"Authorization": "Bearer " + credential["token"]}
    client.json(a.public, "/mock", method="POST", headers=mock_auth, payload={}, status=404)
    client.json(
        a.public,
        route["path"].replace("{type}", "plain"),
        method="POST",
        headers=mock_auth,
        payload={"input": 12},
        status=401,
    )
    result = client.json(a.management, "/mock", method="POST", headers=mock_auth, payload={})
    assert (
        result["code"] == "OK"
        and result["data"] == sample["source"]["definition"]["expectation"]["response"]["data"]
    )
    assert result["request_id"]
    print(
        "PASS M15 reviewed mock credential, immutable sample matching and public isolation",
        flush=True,
    )
