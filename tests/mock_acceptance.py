"""Review-bound mock calls on an isolated management origin."""

from copy import deepcopy

from sample_fixtures import sample_for


def check_mock(a):
    admin, _, _ = a.setup()
    route, _, _, definition = a.add_api(admin)
    route = a.update_api(admin, route, {**definition, "name": "Reviewed mock fixture"})
    preview = admin.post(a.console, "/manage/admin/publish/plan", {"api_ids": [route["id"]]}, 201)
    sample = sample_for(preview["candidates"][0])
    sample.pop("case_key")
    endpoint = f"/manage/admin/change-sets/{preview['id']}"
    assert admin.post(a.console, endpoint + "/test", sample)["passed"]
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
    assert result["code"] == "OK" and result["data"] == sample["expected"]["data"]
    assert result["request_id"]
    print(
        "PASS M15 reviewed mock credential, immutable sample matching and public isolation",
        flush=True,
    )
