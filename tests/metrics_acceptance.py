"""Private metrics API, actual traffic and dependency fault/recovery checks."""

import re
import subprocess
from concurrent.futures import ThreadPoolExecutor
from uuid import UUID


def check_metrics(a):
    admin, developer, anonymous = a.setup()
    api, registered_service, _, _ = a.add_api(admin)

    def metrics(service):
        return a.compose(
            "exec", "-T", service, "wget", "-qO-", "http://127.0.0.1:28410/metrics", capture=True
        ).stdout

    for service in ("gateway", "server", "auth"):
        output = metrics(service)
        assert f'sonaops_service_ready{{service="{service}"}} 1' in output, output
        assert f'sonaops_dependency_up{{service="{service}",dependency="postgres"}} 1' in output
        assert f'sonaops_dependency_up{{service="{service}",dependency="redis"}} 1' in output
        assert "sonaops_process_heap_bytes" in output
        assert registered_service["credential"]["secret"] not in output
    server_samples = dict(
        line.split()
        for line in metrics("server").splitlines()
        if line.startswith("sonaops_server_")
    )
    assert float(server_samples["sonaops_server_call_partition_coverage_seconds"]) >= 7 * 86400
    assert float(server_samples["sonaops_server_call_retention_overdue_seconds"]) == 0
    assert float(server_samples["sonaops_server_retention_failures_total"]) == 0
    a.Browser().json(a.public, "/metrics", status=404)
    for _ in range(3):
        a.Browser().json(
            a.public,
            re.sub(r"\{[^}]+\}", "plain", api["path"]),
            method="POST",
            payload={},
            status=401,
        )
    output = metrics("gateway")
    for dependency in ("postgres", "redis"):
        for metric in ("waits_total", "wait_seconds_total"):
            label = f'sonaops_gateway_pool_{metric}{{dependency="{dependency}"}}'
            sample = next(line for line in output.splitlines() if line.startswith(label + " "))
            assert float(sample.split()[1]) >= 0
    assert (
        'sonaops_gateway_request_results_total{format="json",reason="authentication"} 3' in output
    )
    assert 'sonaops_gateway_request_duration_seconds_count{format="json"} 3' in output
    assert 'sonaops_gateway_stage_duration_seconds_count{stage="authentication"} 3' in output
    assert 'sonaops_gateway_stage_duration_seconds_count{stage="authorization"} 0' in output
    assert 'sonaops_gateway_stage_duration_seconds_count{stage="downstream_write"}' in output

    def check_diagnostics():
        records = admin.json(a.console, "/manage/admin/logs?api_id=" + api["id"])
        assert records and all("diagnostics" not in row for row in records)
        key = records[0]["request_id"]
        detail = admin.json(a.console, "/manage/admin/logs?request_id=" + key)
        assert len(detail) == 1 and detail[0]["request_id"] == key
        diagnostics = detail[0]["diagnostics"]
        assert diagnostics["version_id"] > 0
        trace = diagnostics["trace_id"]
        assert len(trace) == 32 and int(trace, 16) > 0
        assert len(diagnostics["span_id"]) == 16 and int(diagnostics["span_id"], 16) > 0
        matching = admin.json(a.console, "/manage/admin/logs?trace_id=" + trace)
        assert [row["request_id"] for row in matching] == [key]
        timing = diagnostics["timing"]
        assert timing["authentication_us"] >= 0 and timing["authorization_us"] is None
        assert timing["downstream_write_us"] >= 0 and timing["attempts"] == []

    a.eventually(check_diagnostics)
    assert "sonaops_gateway_certificate_health_available 1" in output
    assert "sonaops_gateway_requests_active 0" in output
    assert "sonaops_gateway_release_pending_seconds 0.000" in output
    print(
        "PASS M8 private metrics for all services, bounded request/latency/error metadata, certificate observation and no public exposure",
        flush=True,
    )

    for dependency in ("redis", "postgres"):
        a.compose("stop", dependency)
        try:
            for service in ("gateway", "server", "auth"):
                output = metrics(service)
                assert (
                    f'sonaops_dependency_up{{service="{service}",dependency="{dependency}"}} 0'
                    in output
                )
                assert f'sonaops_service_ready{{service="{service}"}} 0' in output
                if service == "gateway" and dependency == "postgres":
                    assert "sonaops_gateway_certificate_health_available 0" in output
                    assert "sonaops_gateway_audit_dropped_total 0\n" in output
                    a.Browser().json(
                        a.public,
                        re.sub(r"\{[^}]+\}", "plain", api["path"]),
                        method="POST",
                        payload={},
                        status=401,
                    )

                    def check_dropped():
                        data = metrics("gateway")
                        assert "sonaops_gateway_audit_dropped_total 1\n" in data
                        assert (
                            'sonaops_gateway_stage_duration_seconds_count{stage="authentication"} 4'
                            in data
                        )

                    a.eventually(check_dropped)
        finally:
            a.compose("up", "-d", "--wait", dependency)

        def recovered():
            for service in ("gateway", "server", "auth"):
                output = metrics(service)
                assert f'sonaops_service_ready{{service="{service}"}} 1' in output

        a.eventually(recovered)
    print(
        "PASS M8 dependency faults remain observable through metrics API and recover without an external monitoring service",
        flush=True,
    )

    owner = a.provision(admin, api_ids=[api["id"]])
    a.activate(developer, owner)

    def milestone_app(name):
        application = developer.post(
            a.portal, "/manage/portal/applications", a.app_spec(name, api), 201
        )
        credential = developer.post(
            a.portal, f"/auth/apps/{application['id']}/credentials", {}, 201
        )
        token, _ = a.token_for(anonymous, credential)
        return UUID(application["id"]), token

    def first_success(application_id):
        return a.sql(
            f"SELECT first_success_at FROM management.applications WHERE id='{application_id}'"
        ).stdout.strip()

    application_id, token = milestone_app("Audit failure fixture")
    a.owned_containers("postgres")
    a.sql(
        "ALTER TABLE audit.calls ADD CONSTRAINT milestone_audit_unavailable "
        f"CHECK (app_id <> '{application_id}')"
    )
    try:
        assert a.call(anonymous, token)["code"] == "OK"

        def retained_first_success():
            overview = developer.json(a.portal, "/manage/portal/overview")
            assert overview["first_success_at"], overview
            assert "sonaops_gateway_audit_dropped_total 2\n" in metrics("gateway")

        a.eventually(retained_first_success)
        assert (
            a.sql(
                f"SELECT count(*) FROM audit.calls WHERE app_id='{application_id}'"
            ).stdout.strip()
            == "0"
        )
    finally:
        a.sql("ALTER TABLE audit.calls DROP CONSTRAINT milestone_audit_unavailable")
    print("PASS first successful call is recorded when its call log is dropped", flush=True)

    application_id, token = milestone_app("Milestone retry fixture")

    def milestone_count(samples, suffix):
        key = f"sonaops_gateway_application_first_success_{suffix} "
        return next(int(line.split()[1]) for line in samples.splitlines() if line.startswith(key))

    timeouts_before = milestone_count(metrics("gateway"), "wait_timeouts_total")
    a.sql(
        "ALTER TABLE management.applications ADD CONSTRAINT milestone_write_unavailable "
        f"CHECK (id <> '{application_id}' OR first_success_at IS NULL)"
    )
    try:
        result = a.call(anonymous, token)
        assert result["code"] == "OK"
        assert not first_success(application_id)
        samples = metrics("gateway")
        assert "sonaops_gateway_application_first_success_pending 1\n" in samples
        assert milestone_count(samples, "wait_timeouts_total") == timeouts_before + 1
    finally:
        a.sql("ALTER TABLE management.applications DROP CONSTRAINT milestone_write_unavailable")

    def recovered_milestone():
        assert first_success(application_id)
        # The milestone retry operates on metadata while the original audit is retained once.
        request_id = UUID(result["request_id"])
        assert (
            a.sql(
                f"SELECT count(*) FROM audit.calls WHERE request_id='{request_id}'"
            ).stdout.strip()
            == "1"
        )

    a.eventually(recovered_milestone)
    print("PASS a failed milestone write is retried without another business call", flush=True)

    locked_app, locked_token = milestone_app("Contended milestone fixture")
    healthy_app, healthy_token = milestone_app("Available milestone fixture")
    lock_session = "sonaops_metric_milestone_lock"
    deferred_before = milestone_count(metrics("gateway"), "deferred_total")
    with ThreadPoolExecutor(max_workers=1) as workers:
        lock = workers.submit(
            a.sql,
            f"SET application_name='{lock_session}'; BEGIN; "
            f"SELECT id FROM management.applications WHERE id='{locked_app}' FOR UPDATE; "
            "SELECT pg_sleep(30); ROLLBACK;",
            check=False,
        )
        try:

            def app_locked():
                assert (
                    a.sql(
                        "SELECT count(*) FROM pg_stat_activity "
                        f"WHERE application_name='{lock_session}' AND wait_event='PgSleep'"
                    ).stdout.strip()
                    == "1"
                )

            a.eventually(app_locked, timeout=8)
            locked_result = a.call(anonymous, locked_token)
            assert locked_result["code"] == "OK"
            assert a.call(anonymous, healthy_token)["code"] == "OK"
            assert first_success(healthy_app), "a contended application stalled an available one"
            app_locked()
            assert not first_success(locked_app)
            assert milestone_count(metrics("gateway"), "deferred_total") > deferred_before
        finally:
            a.sql(
                f"SELECT pg_cancel_backend(pid) FROM pg_stat_activity WHERE application_name='{lock_session}'"
            )
        assert lock.result(timeout=5).returncode != 0

    def recovered_lock():
        assert first_success(locked_app)
        request_id = UUID(locked_result["request_id"])
        assert (
            a.sql(
                f"SELECT count(*) FROM audit.calls WHERE request_id='{request_id}'"
            ).stdout.strip()
            == "1"
        )

    a.eventually(recovered_lock)
    print("PASS one locked application defers while other milestone writes complete", flush=True)

    application_id, token = milestone_app("Gateway crash fixture")
    (gateway_container,) = a.owned_containers("gateway")
    assert not first_success(application_id)
    assert a.call(anonymous, token)["code"] == "OK"
    subprocess.run(
        ["docker", "kill", "--signal", "KILL", gateway_container], check=True, capture_output=True
    )
    try:
        committed = first_success(application_id)
        assert committed, "the first successful call was lost on abrupt Gateway exit"
    finally:
        a.compose("up", "-d", "--wait", "gateway")
    assert first_success(application_id) == committed
    overview = developer.json(a.portal, f"/manage/portal/overview?application_id={application_id}")
    assert overview["first_success_at"], overview
    print("PASS first confirmed success survives SIGKILL and Gateway restart", flush=True)
