"""Exercise publication convergence with two actual Gateway processes."""

import json
import secrets
import subprocess
import time
import urllib.request
from copy import deepcopy
from urllib.parse import urlsplit
from uuid import UUID

from dependency_acceptance import publish_dependency_stream
from replica_faults import addresses, pinned_stream, restart_peer, without_data
from sample_fixtures import review_change_set, sample_for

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
    print(json.dumps({"status": error.code,"code":json.load(error)["code"]}))
except Exception as error:
    print(json.dumps({"error": type(error).__name__}))
"""


def check_multi_gateway(a, admin, base_api, service):
    fields = {
        "name",
        "description",
        "group_id",
        "service_id",
        "method",
        "path",
        "service_method",
        "service_path",
        "timeout_ms",
        "rate_per_minute",
        "request_mode",
        "response_mode",
        "public_request",
        "service_request",
        "bindings",
        "public_response",
        "outcome",
        "stream_policy",
        "governance",
        "call_policy",
    }
    current = admin.json(a.console, f"/manage/admin/apis/{base_api['id']}")
    original = {key: deepcopy(value) for key, value in current.items() if key in fields}
    assert original["service_path"] == "/protocol/{segment}"
    assert original["public_response"]["mapping"]["properties"]["query"] == {"from": "query"}
    stream = publish_dependency_stream(a, admin, base_api, service)
    paused = None
    edge_stream = None
    a.compose("up", "-d", "--no-deps", "--scale", "gateway=2", "--wait", "gateway")
    try:
        ids = a.owned_containers("gateway")
        assert len(ids) == 2
        peers = []
        for container in ids:
            name = subprocess.run(
                ["docker", "inspect", "--format", "{{.Name}}", container],
                check=True,
                capture_output=True,
                text=True,
            ).stdout.strip()
            peers.append({"container": container, **addresses(container), "name": name})
        peers.sort(key=lambda peer: peer["name"])

        def control(peer):
            # The token stays in the Server container and is never returned.
            command = (
                'wget -q -T 3 -t 1 -O - --header="Authorization: Bearer '
                '$(cat /run/secrets/service_control_token)" '
                f"http://{peer['control']}:28410/internal/services/status"
            )
            result = a.compose("exec", "-T", "server", "sh", "-c", command, capture=True)
            return json.loads(result.stdout)

        def edge_pool(expected):
            configuration = a.compose(
                "exec", "-T", "edge", "cat", "/etc/nginx/gateway-upstream.conf", capture=True
            ).stdout
            entries = {
                line.split()[1].removesuffix(":28410;")
                for line in configuration.splitlines()
                if line.strip().startswith("server ")
            }
            assert entries == {peer["ingress"] for peer in expected}, configuration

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
        a.eventually(lambda: edge_pool(peers))

        def edge_processes():
            result = a.compose(
                "exec",
                "-T",
                "edge",
                "sh",
                "-c",
                "cat /var/run/nginx.pid && (pgrep -f '^sh /opt/sonaops/nginx/gateway-readiness.sh ' || true)",
                capture=True,
            ).stdout.split()
            assert len(result) == 2, result
            return result

        master_pid, old_probe_pid = edge_processes()
        a.compose("exec", "-T", "edge", "kill", "-KILL", str(int(old_probe_pid)))

        def edge_supervised():
            master, probe_pid = edge_processes()
            assert master == master_pid and probe_pid != old_probe_pid, (master, probe_pid)
            edge_pool(peers)

        a.eventually(edge_supervised)
        assert (
            "Gateway readiness watcher stopped unexpectedly"
            in a.compose("logs", "--no-color", "edge", capture=True).stdout
        )
        print("PASS Edge restarts the failed readiness watcher without stopping NGINX", flush=True)

        owner = a.provision(
            admin,
            "replicas-" + secrets.token_hex(4) + "@fixture.invalid",
            [base_api["id"], stream["id"]],
            name="Replica convergence",
        )
        developer = a.Browser()
        a.activate(developer, owner)
        app = developer.post(
            a.portal,
            "/manage/portal/applications",
            a.app_spec("Replica client", base_api, stream),
            201,
        )
        credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
        token, _ = a.token_for(a.Browser(), credential)

        def probe(peer, expected):
            command = [
                "./scripts/compose.sh",
                "-p",
                a.sys.argv[2],
                "--env-file",
                str(a.env),
                *a.compose_files,
                "exec",
                "-T",
                "fixture",
                "python",
                "-c",
                PROBE,
            ]
            result = subprocess.run(
                command,
                input=json.dumps(
                    {
                        "host": urlsplit(a.public).netloc,
                        "token": token,
                        "ip": peer["fixture"],
                        "path": original["path"].replace("{type}", "plain") + "?in=replica-probe",
                    }
                ),
                check=True,
                capture_output=True,
                text=True,
            )
            outcome = json.loads(result.stdout)
            if expected is None:
                assert outcome == {"status": 503, "code": "RELEASE_NOT_CONVERGED"}, outcome
                return
            assert outcome == {"status": 200, "code": "OK", "query": expected}, outcome

        for peer in peers:
            a.eventually(lambda peer=peer: probe(peer, "replica-probe"))

        changed = deepcopy(original)
        changed["public_response"]["mapping"]["properties"]["query"]["conversion"] = {
            "kind": "mask"
        }
        a.update_api(admin, base_api, changed)
        preview = admin.post(
            a.console, "/manage/admin/publish/plan", {"api_ids": [base_api["id"]]}, 201
        )
        assert len(preview["candidates"]) == 1
        sample = sample_for(preview["candidates"][0])
        # This expected value describes the intended new public behavior.
        sample["source"]["definition"]["expectation"]["response"]["data"]["query"] = "***"
        tested = admin.post(a.console, f"/manage/admin/change-sets/{preview['id']}/test", sample)
        assert tested["passed"], tested
        review = admin.post(
            a.console,
            f"/manage/admin/change-sets/{preview['id']}/review",
            {"revision": preview["revision"]},
            201,
        )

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

        def service_deployment():
            return admin.json(a.console, f"/manage/admin/services/{service['id']}/deployment")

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
        service_state = service_deployment()
        assert service_state["status"] == "effective" and service_state["total"] == 1, service_state
        assert service_state["offline"] == 1, service_state
        assert service_state["target_release_id"] < release["version_id"], service_state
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
                assert state["release_id"] == release["version_id"] and not state.get("error"), (
                    state
                )
                probe(peer, "***")
            record = deployment_record()
            assert record["deployment"]["status"] == "partially_failed", record
            state = record["current_deployment"]
            assert state["status"] == "effective" and len(state["instances"]) == 2, state
            assert all(
                row["ready"] and row["loaded_generation"] == release["generation"]
                for row in state["instances"]
            ), state
            service_state = service_deployment()
            assert service_state["status"] == "effective" and service_state["ready"] == 2, (
                service_state
            )

        a.eventually(converged)
        assert control(healthy)["snapshot_digest"] == control(frozen)["snapshot_digest"]
        print(
            "PASS resumed Gateway loads the exact target generation, serves the reviewed result, and acknowledges convergence",
            flush=True,
        )
        a.update_api(admin, base_api, original)
        restore = admin.post(
            a.console, "/manage/admin/publish/plan", {"api_ids": [base_api["id"]]}, 201
        )
        reviewed = review_change_set(admin, a.console, restore)
        with pinned_stream(a, healthy, token, stream, release["version_id"]):
            with without_data(a, frozen):
                cut = time.monotonic()
                restored = admin.post(
                    a.console,
                    f"/manage/admin/change-sets/{restore['id']}/publish",
                    {
                        "revision": reviewed["revision"],
                        "note": "Restore base fixture after replica verification",
                    },
                )

                def isolated():
                    failed = control(frozen)
                    assert failed.get("error") and failed["generation"] == release["generation"]
                    assert control(healthy)["generation"] == restored["generation"]
                    probe(healthy, "replica-probe")

                a.eventually(isolated, timeout=30)
                a.eventually(lambda: edge_pool([healthy]), timeout=12)
                browser = a.Browser()
                ids = []
                for _ in range(12):
                    result = a.call(browser, token)
                    assert result["code"] == "OK" and result["data"]["query"] == "protocol", result
                    ids.append(UUID(result["request_id"]))

                def distinct_gateway_calls():
                    literals = ",".join(f"'{request_id}'" for request_id in ids)
                    rows = a.sql(
                        f"SELECT request_id,count(*) FROM audit.calls WHERE request_id IN ({literals}) GROUP BY request_id"
                    ).stdout.splitlines()
                    assert {tuple(row.split("|")) for row in rows if row} == {
                        (str(request_id), "1") for request_id in ids
                    }, rows

                a.eventually(distinct_gateway_calls)
                request = urllib.request.Request(
                    a.public + stream["path"],
                    headers={"Authorization": "Bearer " + token, "Accept": "text/event-stream"},
                )
                edge_stream = browser.opener.open(request, timeout=12)
                while True:
                    line = edge_stream.readline()
                    assert line, "Edge stream closed before first event"
                    if line.startswith(b"data:"):
                        assert json.loads(line[5:]) == {"text": "connected"}, line
                        break
                print("PASS actual Edge traffic uses only ready Gateway peers", flush=True)
                a.eventually(lambda: probe(frozen, None), timeout=50)
                print(
                    f"PASS disconnected replica fenced after {time.monotonic() - cut:.3f}s",
                    flush=True,
                )
            recovery = time.monotonic()

        def restored_on_both():
            for peer in peers:
                current = control(peer)
                assert current["generation"] == restored["generation"] and not current.get("error")
                probe(peer, "replica-probe")
            assert control(healthy)["snapshot_digest"] == control(frozen)["snapshot_digest"]

        a.eventually(restored_on_both, timeout=45)
        a.eventually(lambda: edge_pool(peers), timeout=12)
        stream_states = a.compose(
            "exec",
            "-T",
            "fixture",
            "python",
            "-c",
            "from urllib.request import urlopen; print(urlopen('http://127.0.0.1:8080/sse-control/state').read().decode())",
            capture=True,
        ).stdout
        assert json.loads(stream_states)[edge_stream.headers["X-Request-ID"]]["active"]
        while True:
            line = edge_stream.readline()
            assert line, "Edge reload closed an in-flight stream"
            if line.startswith(b":"):
                break
        edge_stream.close()
        edge_stream = None
        print("PASS Edge restores the ready peer and retains the in-flight stream", flush=True)
        print(
            f"PASS stream retained its release and peer recovered after {time.monotonic() - recovery:.3f}s",
            flush=True,
        )
        restart_peer(a, frozen, control, healthy, probe)
        a.eventually(current_membership)
    finally:
        if edge_stream is not None:
            edge_stream.close()
        if paused is not None:
            subprocess.run(
                ["docker", "unpause", paused], check=False, capture_output=True, text=True
            )
        a.compose("up", "-d", "--no-deps", "--scale", "gateway=1", "--wait", "gateway")
