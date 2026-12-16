"""Verify the real Gateway process drains an accepted stream before restart."""

import http.client
import time
import urllib.error
from concurrent.futures import ThreadPoolExecutor
from uuid import UUID


def check_gateway_drain(a, open_stream, event, fixture, admin, developer, base_api, routes):
    # Give teardown its own application so deliberately stranded fault-test
    # leases cannot be mistaken for leases held by this process-drain case.
    application = developer.post(a.portal, "/manage/portal/applications", a.app_spec("Process drain client", base_api, *routes.values()), 201)
    credential = developer.post(a.portal, f"/auth/apps/{application['id']}/credentials", {}, 201)
    access_token, _ = a.token_for(a.Browser(), credential)
    open_operation = open_stream
    open_stream = lambda kind: open_operation(kind, access_token=access_token)
    application_id = application["id"]
    response = open_stream("cancel")
    assert event(response) == ("delta", {"text": "connected"})
    request_id = response.headers["X-Request-ID"]
    application_id = str(UUID(application_id))

    def consume_until_closed():
        try:
            while event(response) is not None:
                pass
        except (http.client.IncompleteRead, ConnectionError, OSError):
            # A forced close after the grace period may omit the chunked EOF.
            pass
        finally:
            response.close()
        return time.monotonic()

    with ThreadPoolExecutor(max_workers=1) as pool:
        closed = pool.submit(consume_until_closed)
        started = time.monotonic()
        try:
            a.compose("stop", "gateway")
            ended = closed.result(timeout=max(0.1, 18 - (time.monotonic() - started)))
            elapsed = ended - started
            assert 10 <= elapsed <= 18, ("Accepted stream did not observe bounded grace", elapsed)

            def assert_released():
                state = fixture("/sse-control/state")
                assert request_id in state and not state[request_id]["active"], state
                result = a.compose("exec", "-T", "redis", "sh", "-c",
                                   'REDISCLI_AUTH="$(cat /run/secrets/redis_password)" redis-cli --raw ZCARD sonaops:streams:app:' + application_id,
                                   capture=True)
                assert result.stdout.strip() == "0", result.stdout
                audit = a.sql("SELECT count(*) FROM audit.calls WHERE request_id='" + str(UUID(request_id)) + "'").stdout.strip()
                assert audit == "1", ("Handler audit was not flushed before Gateway exit", audit)
                return True

            a.eventually(assert_released, timeout=3)
        finally:
            response.close()
            a.compose("up", "-d", "--wait", "gateway")

    def assert_recovered():
        with open_stream("cancel") as recovered:
            assert event(recovered) == ("delta", {"text": "connected"})
        return True

    a.eventually(assert_recovered)
    print(f"PASS actual Gateway grace, stream cancellation, upstream+lease+audit drain and restart recovery in {elapsed:.2f}s", flush=True)

    # A killed process cannot release its lease. Capacity must remain bounded
    # until the recorded deadline, then recover without operator intervention.
    settings = admin.json(a.console, "/manage/admin/settings")
    admin.json(a.console, "/manage/admin/settings", method="PATCH", payload=dict(settings, max_streams_per_application=1))
    time.sleep(4)
    crashed = open_stream("cancel")
    assert event(crashed) == ("delta", {"text": "connected"})
    crashed_id = crashed.headers["X-Request-ID"]
    try:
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
                return assert_recovered()
            except urllib.error.HTTPError as error:
                assert error.code == 429, error.read()
                raise AssertionError("Waiting for killed process lease to expire") from None
        a.eventually(expired_lease_admits, timeout=40)
        state = fixture("/sse-control/state")
        assert not state[crashed_id]["active"], state
    finally:
        crashed.close()
        admin.json(a.console, "/manage/admin/settings", method="PATCH", payload=settings)
    print("PASS killed Gateway retains bounded admission until lease expiry, then automatically recovers", flush=True)
