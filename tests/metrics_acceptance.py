"""Private metrics API, actual traffic and dependency fault/recovery checks."""

import re


def check_metrics(a):
    admin, _, _ = a.setup()
    api, upstream, _, _ = a.add_api(admin)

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
        assert upstream["credential"]["secret"] not in output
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
    assert (
        'sonaops_gateway_request_results_total{format="json",reason="authentication"} 3' in output
    )
    assert 'sonaops_gateway_request_duration_seconds_count{format="json"} 3' in output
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
