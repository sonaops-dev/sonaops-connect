"""Private metrics API, actual traffic and dependency fault/recovery checks."""

import re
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
    application = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("First success fixture", api), 201
    )
    credential = developer.post(a.portal, f"/auth/apps/{application['id']}/credentials", {}, 201)
    token, _ = a.token_for(anonymous, credential)
    application_id = UUID(application["id"])
    a.owned_containers("postgres")
    a.sql(
        "ALTER TABLE audit.calls ADD CONSTRAINT milestone_audit_unavailable "
        f"CHECK (app_id <> '{application_id}')"
    )
    try:
        a.call(anonymous, token)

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
