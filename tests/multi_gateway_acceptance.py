"""Exercise publication convergence with two actual Gateway processes."""

from copy import deepcopy
import ipaddress
import json
import secrets
import subprocess
from urllib.parse import urlsplit

from sample_fixtures import sample_for, review_change_set


# Request credentials are read from stdin inside the fixture process. A failed
# subprocess therefore cannot include a token in its command or exception text.
PROBE = r"""
import json, sys, urllib.error, urllib.request
request = json.load(sys.stdin)
headers = {"Host": request["host"], "Authorization": "Bearer " + request["token"],
           "Content-Type": "application/json"}
url = "http://" + request["ip"] + ":28410" + request["path"]
try:
    response = urllib.request.urlopen(urllib.request.Request(
        url, data=json.dumps({"input": 12, "flag": False}).encode(), headers=headers, method="POST"), timeout=5)
    with response:
        payload = json.load(response)
        print(json.dumps({"status": response.status, "code": payload.get("code"), "query": (payload.get("data") or {}).get("query")}))
except urllib.error.HTTPError as error:
    print(json.dumps({"status": error.code}))
except Exception as error:
    print(json.dumps({"error": type(error).__name__}))
"""


def check_multi_gateway(a, admin, base_api, upstream):
    fields = {
        "name",
        "description",
        "group_id",
        "upstream_id",
        "method",
        "path",
        "upstream_method",
        "upstream_path",
        "timeout_ms",
        "rate_per_minute",
        "public_request",
        "upstream_request",
        "bindings",
        "public_response",
        "outcome",
        "stream_policy",
        "governance",
        "call_policy",
    }
    current = next(api for api in admin.json(a.console, "/manage/admin/apis") if api["id"] == base_api["id"])
    original = {key: deepcopy(value) for key, value in current.items() if key in fields}
    assert original["upstream_path"] == "/protocol/{segment}"
    assert original["public_response"]["mapping"]["properties"]["query"] == {"from": "query"}
    paused = None
    a.compose("up", "-d", "--no-deps", "--scale", "gateway=2", "--wait", "gateway")
    try:
        ids = a.compose("ps", "-q", "gateway", capture=True).stdout.split()
        assert len(ids) == 2
        peers = []
        for container in ids:
            info = json.loads(subprocess.run(
                ["docker", "inspect", "--format", "{{json .NetworkSettings.Networks}}", container],
                check=True, capture_output=True, text=True).stdout)
            fixture = next(value["IPAddress"] for key, value in info.items() if key.endswith("_fixture"))
            control = next(value["IPAddress"] for key, value in info.items() if key.endswith("-control"))
            name = subprocess.run(["docker", "inspect", "--format", "{{.Name}}", container],
                                  check=True, capture_output=True, text=True).stdout.strip()
            peers.append({"container": container, "fixture": str(ipaddress.ip_address(fixture)),
                          "control": str(ipaddress.ip_address(control)), "name": name})
        peers.sort(key=lambda peer: peer["name"])

        def control(peer):
            # The token stays in the Server container and is never returned.
            command = ('wget -q -T 3 -t 1 -O - --header="Authorization: Bearer '
                       '$(cat /run/secrets/upstream_control_token)" '
                       f'http://{peer["control"]}:28410/internal/upstreams/status')
            result = a.compose("exec", "-T", "server", "sh", "-c", command, capture=True)
            return json.loads(result.stdout)

        for peer in peers:
            peer["status"] = control(peer)
        assert len({peer["status"]["instance_id"] for peer in peers}) == 2

        def current_membership():
            active = set(
                a.sql(
                    "SELECT instance_id::text FROM gateway.instances WHERE stopped_at IS NULL AND last_seen_at>now()-interval '15 seconds'"
                ).stdout.split()
            )
            assert active == {peer["status"]["instance_id"] for peer in peers}, active

        a.eventually(current_membership)

        owner = a.provision(admin, "replicas-" + secrets.token_hex(4) + "@fixture.invalid",
                            [base_api["id"]], name="Replica convergence")
        developer = a.Browser()
        a.activate(developer, owner)
        app = developer.post(a.portal, "/manage/portal/applications", a.app_spec("Replica client", base_api), 201)
        credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
        token, _ = a.token_for(a.Browser(), credential)

        def probe(peer, expected):
            command = ["./scripts/compose.sh", "-p", a.sys.argv[2], "--env-file", str(a.env),
                       *a.compose_files, "exec", "-T", "fixture", "python", "-c", PROBE]
            result = subprocess.run(command, input=json.dumps({
                "host": urlsplit(a.public).netloc, "token": token, "ip": peer["fixture"],
                "path": original["path"].replace("{type}", "plain") + "?in=replica-probe",
            }), check=True, capture_output=True, text=True)
            outcome = json.loads(result.stdout)
            assert outcome == {"status": 200, "code": "OK", "query": expected}, outcome

        for peer in peers:
            a.eventually(lambda peer=peer: probe(peer, "replica-probe"))

        changed = deepcopy(original)
        changed["public_response"]["mapping"]["properties"]["query"]["conversion"] = {"kind": "mask"}
        a.update_api(admin, base_api, changed)
        preview = admin.post(a.console, "/manage/admin/publish/plan", {"api_ids": [base_api["id"]]}, 201)
        assert len(preview["candidates"]) == 1
        sample = sample_for(preview["candidates"][0])
        # This expected value describes the intended new public behavior.
        sample["source"]["definition"]["expectation"]["response"]["data"]["query"] = "***"
        tested = admin.post(a.console, f"/manage/admin/change-sets/{preview['id']}/test", sample)
        assert tested["passed"], tested
        review = admin.post(a.console, f"/manage/admin/change-sets/{preview['id']}/review",
                            {"revision": preview["revision"]}, 201)

        healthy, frozen = peers
        frozen_before = control(frozen)
        subprocess.run(
            ["docker", "pause", frozen["container"]], check=True, capture_output=True, text=True
        )
        paused = frozen["container"]
        release = admin.post(
            a.console,
            f"/manage/admin/change-sets/{preview['id']}/publish",
            {"revision": review["revision"], "note": "Two-process convergence verification"},
        )

        def deployment_record():
            return next(
                row
                for row in admin.json(a.console, "/manage/admin/versions")
                if row["id"] == release["version_id"]
            )

        def deployment():
            return deployment_record()["deployment"]

        def upstream_deployment():
            return admin.json(a.console, f"/manage/admin/upstreams/{upstream['id']}/deployment")

        def healthy_updated():
            state = control(healthy)
            assert (
                state["generation"] == release["generation"]
                and state["release_id"] == release["version_id"]
            ), state
            probe(healthy, "***")

        a.eventually(healthy_updated)

        initial = deployment()
        assert len(initial["instances"]) == 2, initial
        assert {row["id"] for row in initial["instances"]} == {
            peer["status"]["instance_id"] for peer in peers
        }
        assert initial["status"] == "deploying", initial

        def partial_failure():
            state = deployment()
            assert state["status"] == "partially_failed", state
            frozen_row = next(
                row for row in state["instances"] if row["id"] == frozen_before["instance_id"]
            )
            assert (
                frozen_row["loaded_generation"]
                == frozen_before["generation"]
                < release["generation"]
            ), state
            assert any(
                row["loaded_generation"] == release["generation"] and row["ready"]
                for row in state["instances"]
            ), state

        a.eventually(partial_failure, timeout=45)
        upstream_state = upstream_deployment()
        assert upstream_state["status"] == "effective" and upstream_state["total"] == 1, (
            upstream_state
        )
        assert upstream_state["offline"] == 1, upstream_state
        assert upstream_state["target_release_id"] < release["version_id"], upstream_state
        print(
            "PASS two live Gateway processes publish independently; paused peer cannot make deployment effective",
            flush=True,
        )

        subprocess.run(
            ["docker", "unpause", frozen["container"]], check=True, capture_output=True, text=True
        )
        paused = None

        def converged():
            for peer in peers:
                state = control(peer)
                assert state["generation"] == release["generation"], state
                assert state["release_id"] == release["version_id"] and not state.get("error"), state
                probe(peer, "***")
            record = deployment_record()
            assert record["deployment"]["status"] == "partially_failed", record
            state = record["current_deployment"]
            assert state["status"] == "effective" and len(state["instances"]) == 2, state
            assert all(
                row["ready"] and row["loaded_generation"] == release["generation"]
                for row in state["instances"]
            ), state
            upstream_state = upstream_deployment()
            assert upstream_state["status"] == "effective" and upstream_state["ready"] == 2, (
                upstream_state
            )

        a.eventually(converged)
        print("PASS resumed Gateway loads the exact target generation, serves the reviewed result, and acknowledges convergence", flush=True)
        a.update_api(admin, base_api, original)
        restore = admin.post(a.console, "/manage/admin/publish/plan", {"api_ids": [base_api["id"]]}, 201)
        reviewed = review_change_set(admin, a.console, restore)
        restored = admin.post(a.console, f"/manage/admin/change-sets/{restore['id']}/publish",
                   {"revision": reviewed["revision"], "note": "Restore base fixture after replica verification"})
        def restored_on_both():
            for peer in peers:
                assert control(peer)["generation"] == restored["generation"]
                probe(peer, "replica-probe")
        a.eventually(restored_on_both)
    finally:
        if paused is not None:
            subprocess.run(["docker", "unpause", paused], check=False, capture_output=True, text=True)
        a.compose("up", "-d", "--no-deps", "--scale", "gateway=1", "--wait", "gateway")
