"""Exercise a real two-node HTTP pool in the disposable Compose project."""

import secrets


def check_node_pool(a, admin, api, upstream, spec):
    primary, secondary = "fixture", "fixture-secondary"
    sample = a.sample_for({"api_id": api["id"], "definition": spec})
    admin.json(
        a.console,
        f"/manage/admin/apis/{api['id']}/test-cases/regression",
        method="PUT",
        payload={"generation": 0, "definition": sample["source"]["definition"]},
    )
    owner = a.provision(
        admin, "nodes-" + secrets.token_hex(4) + "@fixture.invalid", [api["id"]], name="Node pool"
    )
    developer, client = a.Browser(), a.Browser()
    a.activate(developer, owner)
    app = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("Pool client", api), 201
    )
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    lifetime = admin.json(a.console, "/manage/admin/settings")["token_seconds"]
    token, _ = a.token_for(client, credential, expires_in=lifetime)
    draft = a.upstream_draft()
    draft.update(
        health_path="/health",
        health_interval_ms=1000,
        health_timeout_ms=500,
        unhealthy_threshold=2,
        healthy_threshold=2,
    )
    draft["nodes"][0]["weight"] = 2
    draft["nodes"].append({"host": secondary, "port": 8080, "weight": 1, "role": "primary"})

    def deployed():
        state = admin.json(a.console, f"/manage/admin/upstreams/{upstream['id']}/deployment")
        assert state["status"] == "effective", state

    def deploy():
        a.update_upstream(admin, upstream, draft)
        probe = a.upstream_action(admin, upstream, "test", {})
        assert probe["code"] == "ok", probe
        assert [r["host"] for r in probe["results"] if r["code"] == "ok"] == [
            node["host"] for node in draft["nodes"] if node["role"] != "disabled"
        ], probe
        a.apply_upstream(admin, upstream, "Verify node pool")
        a.eventually(deployed)

    def check_health(failed_over, exhausted=0):
        output = a.compose(
            "exec", "-T", "gateway", "wget", "-qO-", "http://127.0.0.1:28410/metrics", capture=True
        ).stdout.splitlines()
        assert f"sonaops_gateway_upstreams_on_backup {failed_over}" in output
        assert (
            f'sonaops_gateway_upstream_nodes{{state="unavailable"}} {failed_over + exhausted}'
            in output
        )
        assert f"sonaops_gateway_upstreams_exhausted {exhausted}" in output

    def check_runtime(expected):
        state = admin.json(a.console, f"/manage/admin/upstreams/{upstream['id']}/deployment")
        assert state["instances"], state
        for instance in state["instances"]:
            runtime = instance.get("runtime")
            assert runtime and runtime["draining"] == 0, state
            assert [row["state"] for row in runtime["nodes"]] == expected, runtime
            for row in runtime["nodes"]:
                if row["role"] == "disabled":
                    assert not row["history"] and "first" not in row
                else:
                    assert "first" in row and 0 < len(row["history"]) <= 8, row
                    assert set(row["first"]) <= {"at", "code", "latency_ms", "status"}

    def traffic(first, second):
        requests = [a.call(client, token)["request_id"] for _ in range(first + second)]
        logs = [
            a.compose("logs", "--no-color", "--no-log-prefix", service, capture=True).stdout
            for service in (primary, secondary)
        ]
        hits = [
            [log.count(f"verified request_id={request}") for log in logs] for request in requests
        ]
        assert all(sum(pair) == 1 for pair in hits), hits
        assert sum(pair[0] for pair in hits) == first, hits

    deploy()
    traffic(8, 4)
    print("PASS weighted 2:1 split with unique request IDs on both upstreams", flush=True)
    draft["balance"] = "least_connections"
    draft["nodes"][1]["role"] = "backup"
    deploy()
    traffic(4, 0)
    a.owned_containers(primary)
    try:
        a.compose("stop", primary)
        # No business traffic while the active probes detect the outage.
        a.eventually(lambda: check_health(1))
        a.eventually(lambda: check_runtime(["probe_failure", "failover"]))
        traffic(0, 4)
        print(
            "PASS active health checks switched traffic to backup without a client failure",
            flush=True,
        )
    finally:
        a.compose("up", "-d", "--wait", primary)
    a.eventually(lambda: check_health(0))
    a.eventually(lambda: check_runtime(["primary", "standby"]))
    traffic(4, 0)
    draft["nodes"][0]["role"] = "disabled"
    draft["nodes"][1]["role"] = "primary"
    deploy()
    traffic(0, 4)
    print(
        "PASS recovery restored primary service and disabled node received no new traffic",
        flush=True,
    )

    a.owned_containers(secondary)
    try:
        a.compose("stop", secondary)
        a.eventually(lambda: check_health(0, exhausted=1))
        a.eventually(lambda: check_runtime(["disabled", "probe_failure"]))
        denied = a.call(client, token, expected=503)
        assert denied["code"] == "UPSTREAM_UNAVAILABLE", denied
        logs = a.compose("logs", "--no-color", "--no-log-prefix", primary, capture=True).stdout
        assert denied["request_id"] not in logs
    finally:
        a.compose("up", "-d", "--wait", secondary)
    a.eventually(lambda: check_health(0))
    traffic(0, 2)
    print("PASS exhausted pool returned 503 without using disabled node and recovered", flush=True)
