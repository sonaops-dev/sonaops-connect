"""Verify the real Gateway process drains an accepted stream before restart."""

import http.client
import json
import subprocess
import time
import urllib.error
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack
from uuid import UUID

DRAIN_GRACE_MIN_SECONDS = 10
DRAIN_GRACE_MAX_SECONDS = 18
DRAIN_RELEASE_SECONDS = 3


def drain_credential(a, developer, base_api, routes, name="Process drain client"):
    # Isolate ordinary drain from leases deliberately stranded by the kill test.
    application = developer.post(
        a.portal,
        "/manage/portal/applications",
        a.app_spec(name, base_api, *routes.values()),
        201,
    )
    credential = developer.post(a.portal, f"/auth/apps/{application['id']}/credentials", {}, 201)
    access_token, _ = a.token_for(a.Browser(), credential)
    return str(UUID(application["id"])), access_token


def drain_probes(a, fixture_service, application_id, request_ids):
    a.owned_containers("gateway")
    services = (fixture_service, "redis", "postgres")
    result = a.compose("ps", "--format", "json", *services, capture=True)
    containers = {row["Service"]: row["ID"] for row in map(json.loads, result.stdout.splitlines())}
    assert set(containers) == set(services), containers

    def execute(service, *args):
        return subprocess.run(
            ["docker", "exec", containers[service], *args],
            check=True,
            capture_output=True,
            text=True,
            timeout=DRAIN_RELEASE_SECONDS,
        ).stdout

    def upstream_streams():
        state = execute(
            fixture_service,
            "python",
            "-c",
            "from urllib.request import urlopen; print(urlopen('http://127.0.0.1:8080/sse-control/state').read().decode())",
        )
        state = json.loads(state)
        return sum(
            request_id not in state or state[request_id]["active"] for request_id in request_ids
        )

    def redis_leases():
        return int(
            execute(
                "redis",
                "sh",
                "-c",
                'REDISCLI_AUTH="$(cat /run/secrets/redis_password)" redis-cli --raw ZCARD sonaops:streams:app:"$1"',
                "sh",
                application_id,
            )
        )

    def audit_rows():
        literals = ",".join(f"'{request_id}'" for request_id in request_ids)
        return int(
            execute(
                "postgres",
                "psql",
                "-X",
                "-v",
                "ON_ERROR_STOP=1",
                "-U",
                "sona_admin",
                "-d",
                "sonaops",
                "-Atc",
                f"SELECT count(*) FROM audit.calls WHERE request_id IN ({literals})",
            )
        )

    return {
        "upstream_streams_remaining": upstream_streams,
        "redis_leases_remaining": redis_leases,
        "audit_rows": audit_rows,
    }


def check_graceful_gateway_drain(a, open_stream, event, fixture_service, application_id, count=1):
    # Keep the measurements available when a round fails.
    report = {"connection_count": count, "errors": []}
    with ExitStack() as stack:
        responses = []
        for _ in range(count):
            response = stack.enter_context(open_stream("cancel"))
            assert event(response) == ("delta", {"text": "connected"})
            responses.append(response)
        request_ids = [str(UUID(response.headers["X-Request-ID"])) for response in responses]
        probes = drain_probes(a, fixture_service, application_id, request_ids)

        def consume_until_closed(response):
            try:
                while event(response) is not None:
                    pass
            except (http.client.IncompleteRead, OSError):
                # Closing after the grace period can omit the chunked EOF.
                pass
            finally:
                response.close()
            return time.monotonic()

        with ThreadPoolExecutor(max_workers=count) as pool:
            closed = [pool.submit(consume_until_closed, response) for response in responses]
            started = time.monotonic()
            try:
                a.compose("stop", "gateway")
                stopped = time.monotonic()
                report["gateway_stop_seconds"] = stopped - started
                closed_at = [
                    future.result(
                        timeout=max(0.1, DRAIN_GRACE_MAX_SECONDS - (time.monotonic() - started))
                    )
                    for future in closed
                ]
                report["connection_close_seconds"] = [ended - started for ended in closed_at]
                if not all(
                    DRAIN_GRACE_MIN_SECONDS <= seconds <= DRAIN_GRACE_MAX_SECONDS
                    for seconds in report["connection_close_seconds"]
                ):
                    report["errors"].append("Accepted streams did not observe bounded grace")

                # Perform network/role discovery before shutdown. The timed
                # observation runs only three direct, read-only container probes.
                with ThreadPoolExecutor(max_workers=len(probes)) as observers:

                    def assert_released():
                        samples = {name: observers.submit(probe) for name, probe in probes.items()}
                        report.update({name: future.result() for name, future in samples.items()})
                        assert (
                            not report["upstream_streams_remaining"]
                            and not report["redis_leases_remaining"]
                            and report["audit_rows"] == count
                        ), report
                        return True

                    try:
                        a.eventually(assert_released, timeout=DRAIN_RELEASE_SECONDS)
                    except AssertionError:
                        report["errors"].append("Upstream, Redis lease or audit release timed out")
                report["release_seconds"] = time.monotonic() - stopped
                if report["release_seconds"] > DRAIN_RELEASE_SECONDS:
                    report["errors"].append("Cleanup observation exceeded the three-second bound")
            except (OSError, http.client.HTTPException, subprocess.SubprocessError) as error:
                report["errors"].append(type(error).__name__)
            finally:
                a.compose("up", "-d", "--wait", "gateway")

    try:
        a.eventually(lambda: assert_recovered(open_stream, event))
    except AssertionError:
        report["errors"].append("Gateway did not resume serving the SSE route")
    return report


def assert_recovered(open_stream, event):
    with open_stream("cancel") as recovered:
        assert event(recovered) == ("delta", {"text": "connected"})
    return True


def check_gateway_drain(
    a, open_stream, event, fixture, fixture_service, admin, developer, base_api, routes
):
    application_id, access_token = drain_credential(a, developer, base_api, routes)
    open_operation = open_stream
    open_stream = lambda kind: open_operation(kind, access_token=access_token)
    report = check_graceful_gateway_drain(a, open_stream, event, fixture_service, application_id)
    assert not report["errors"], report
    elapsed = report["connection_close_seconds"][0]
    print(
        f"PASS actual Gateway grace, stream cancellation, upstream+lease+audit drain and restart recovery in {elapsed:.2f}s",
        flush=True,
    )

    # A killed process cannot release its lease. Capacity must remain bounded
    # until the recorded deadline, then recover without operator intervention.
    settings = admin.json(a.console, "/manage/admin/settings")
    admin.json(
        a.console,
        "/manage/admin/settings",
        method="PATCH",
        payload=dict(settings, max_streams_per_application=1),
    )
    time.sleep(4)
    crashed = open_stream("cancel")
    assert event(crashed) == ("delta", {"text": "connected"})
    crashed_id = crashed.headers["X-Request-ID"]
    try:
        a.owned_containers("gateway")
        a.compose("kill", "--signal", "SIGKILL", "gateway")
        crashed.close()
        a.compose("up", "-d", "--wait", "gateway")
        try:
            unexpected = open_stream("cancel")
        except urllib.error.HTTPError as error:
            assert error.code == 429, error.read()
        else:
            unexpected.close()
            raise AssertionError("Killed process lease disappeared before its deadline")

        def expired_lease_admits():
            try:
                return assert_recovered(open_stream, event)
            except urllib.error.HTTPError as error:
                assert error.code == 429, error.read()
                raise AssertionError("Waiting for killed process lease to expire") from None

        a.eventually(expired_lease_admits, timeout=40)
        probes = drain_probes(a, fixture_service, application_id, [str(UUID(crashed_id))])

        def fully_released():
            assert probes["redis_leases_remaining"]() == 0
            state = fixture("/sse-control/state")
            assert not any(row["active"] for row in state.values())
            output = a.compose(
                "exec",
                "-T",
                "gateway",
                "wget",
                "-qO-",
                "http://127.0.0.1:28410/metrics",
                capture=True,
            ).stdout
            assert "sonaops_gateway_requests_active 0\n" in output
            assert "sonaops_gateway_audit_dropped_total 0\n" in output
            return True

        a.eventually(fully_released, timeout=15)
    finally:
        crashed.close()
        admin.json(a.console, "/manage/admin/settings", method="PATCH", payload=settings)
    print(
        "PASS killed Gateway retains bounded admission until lease expiry, then automatically recovers",
        flush=True,
    )
