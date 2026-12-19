"""Single-variable capacity steps and a 30-minute mixed transport run."""

import json
import struct
import subprocess
import time
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import urlsplit
from uuid import UUID

from capacity_acceptance import (
    TARGET,
    assert_capacity,
    host_resources,
    latency_percentiles,
    measure_capacity,
    resources,
)
from websocket_acceptance import open_socket, receive
from websocket_fixture import write_frame

MINUTES = 30
STEPS = ((20, 10), (40, 10), (80, 10), (20, 20), (20, 40))
BUDGET = {"rss_kib": 524288, "open_fds": 1024}
PREFIX = "sonaops_gateway_"


def inventory(a):
    containers = a.compose("ps", "-q", capture=True).stdout.split()
    assert containers
    # Never serialize Docker environment variables or mounted secrets.
    template = '{{index .Config.Labels "com.docker.compose.service"}} {{.Image}} {{.HostConfig.NanoCpus}} {{.HostConfig.Memory}}'
    rows = subprocess.check_output(
        ["docker", "inspect", "--format", template, *containers], text=True
    )
    return [line.split() for line in rows.splitlines()]


def observe(a):
    text = a.compose(
        "exec", "-T", "gateway", "wget", "-qO-", "http://127.0.0.1:28410/metrics", capture=True
    ).stdout
    values = {}
    for line in text.splitlines():
        if line.startswith(PREFIX):
            key, value = line.removeprefix(PREFIX).split()
            if key in ("requests_active", "audit_dropped_total") or key.startswith("pool_wait"):
                values[key] = float(value)
    assert len(values) == 6, values
    return resources(a) | values


def within_budget(sample):
    for key, limit in BUDGET.items():
        assert sample[key] < limit, (key, sample[key], limit)
    assert not sample["audit_dropped_total"], sample


def check_reliability(a, app, credential, open_stream, event, fixture, routes):
    assert a.tls_proxy
    directory = Path(".local") / ("reliability-" + a.env.parent.name)
    directory.mkdir(mode=0o700)
    print("Evidence:", directory, flush=True)

    def save(name, row):
        row["recorded_utc"] = datetime.now(timezone.utc).isoformat()
        with (directory / (name + ".json")).open("x") as output:
            json.dump(row, output, indent=2, allow_nan=False)

    save(
        "manifest",
        host_resources()
        | {
            "images_service_sha256_nanocpus_memory": inventory(a),
            "budget": BUDGET,
            "scenario": a.scenario,
            "steps": STEPS,
            "minutes": MINUTES,
            "tls": a.tls_context.minimum_version.name,
            "client": "urllib, fresh HTTP connections",
        },
    )

    def access():
        return a.token_for(a.Browser(), credential)[0]

    initial = observe(a)
    save("initial", initial)
    within_budget(initial)
    if a.scenario == "staircase":
        for count, workers in STEPS:
            target = TARGET | {"streams": count, "json_concurrency": workers}
            token = access()
            start = observe(a)
            measured = measure_capacity(
                a,
                token,
                app["id"],
                lambda kind: open_stream(kind, access_token=token),
                event,
                fixture,
                a.public,
                target=target,
            )
            end = observe(a)
            save(
                f"streams-{count}-workers-{workers}",
                measured | {"target": target, "start": start, "end": end},
            )
            print("Step", count, workers, measured["json_ms"], measured["error_types"], flush=True)
            assert_capacity(measured)
            within_budget(end)
            assert not end["requests_active"]
            for key, limit in BUDGET.items():
                assert measured["resources_during"][key] < limit
        print("PASS five TLS load steps", flush=True)
        return

    start = time.monotonic()
    with ThreadPoolExecutor(max_workers=20) as pool:
        for index in range(MINUTES):
            wait_until(start + index * 60)
            row = soak_minute(
                a,
                pool,
                access(),
                app["id"],
                open_stream,
                event,
                fixture,
                routes["socket"],
                start + index * 60,
            )
            save(f"minute-{index + 1:02}", row)
            print(
                "Minute",
                index + 1,
                row["json_ms"],
                row["end"]["rss_kib"],
                row["end"]["open_fds"],
                flush=True,
            )
            verify_minute(row)
    wait_until(start + MINUTES * 60)
    final = observe(a)
    save("final", final | {"duration_seconds": time.monotonic() - start})
    within_budget(final)
    assert not final["requests_active"]
    print(f"PASS {MINUTES}-minute TLS soak", flush=True)


def verify_minute(row):
    samples = row["samples_ms"]
    assert {kind: len(values) for kind, values in samples.items()} == {
        "json": 300,
        "sse": 20,
        "wss": 6,
    }
    assert row["during"]["requests_active"] == 20
    assert not row["end"]["requests_active"]
    within_budget(row["during"])
    within_budget(row["end"])
    assert latency_percentiles(samples["json"])["p95"] < TARGET["json_p95_ms"]
    assert latency_percentiles(samples["sse"])["p95"] < TARGET["stream_first_event_p95_ms"]
    assert row["release_seconds"] <= TARGET["release_seconds"]
    assert row["elapsed_seconds"] <= 60


def wait_until(deadline):
    time.sleep(max(0, deadline - time.monotonic()))


def socket_exchange(a, token, route):
    started = time.monotonic()
    connection, stream = open_socket(
        a, token, a.portal, 101, url=urlsplit(a.public), path=route["path"]
    )
    with connection, stream:
        write_frame(stream, 1, b'{"text":"soak"}', masked=True)
        opcode, data = receive(stream)
        assert opcode == 1 and json.loads(data) == {"text": "soak"}
        elapsed = (time.monotonic() - started) * 1000
        write_frame(stream, 8, struct.pack("!H", 1000), masked=True)
        assert receive(stream)[0] == 8
    return elapsed


def soak_minute(a, pool, token, app_id, open_stream, event, fixture, route, start):
    def call():
        begin = time.monotonic()
        assert a.call(a.Browser(), token)["code"] == "OK"
        return (time.monotonic() - begin) * 1000

    def subscribe():
        begin = time.monotonic()
        response = open_stream("cancel", access_token=token)
        try:
            assert event(response) == ("delta", {"text": "connected"})
            return response, (time.monotonic() - begin) * 1000
        except BaseException:
            response.close()
            raise

    first, ids, latency, wss = [], [], [], []
    with ExitStack() as stack:
        futures = [pool.submit(subscribe) for _ in range(20)]
        failures = []
        for future in futures:
            try:
                response, elapsed = future.result()
            except Exception as error:
                failures.append(error)
                continue
            stack.callback(response.close)
            first.append(elapsed)
            ids.append(response.headers["X-Request-ID"])
        if failures:
            raise ExceptionGroup("SSE admission failed", failures)
        with ThreadPoolExecutor(max_workers=10) as clients:
            for offset in range(0, 60, 10):
                wait_until(start + offset)
                socket = pool.submit(socket_exchange, a, token, route)
                latency.extend(clients.map(lambda _: call(), range(50)))
                wss.append(socket.result())
        during = observe(a)
        assert during["requests_active"] == 20, during
        wait_until(start + 55)

    released = time.monotonic()

    def cleared():
        state = fixture("/sse-control/state")
        assert not any(state[key]["active"] for key in ids)
        count = a.compose(
            "exec",
            "-T",
            "redis",
            "sh",
            "-c",
            'REDISCLI_AUTH="$(cat /run/secrets/redis_password)" redis-cli --raw ZCARD sonaops:streams:app:"$1"',
            "sh",
            str(UUID(app_id)),
            capture=True,
        )
        assert int(count.stdout) == 0
        end = observe(a)
        assert not end["requests_active"]
        return end

    end = a.eventually(cleared, timeout=TARGET["release_seconds"])
    return {
        "json_ms": latency_percentiles(latency),
        "first_event_ms": latency_percentiles(first),
        "samples_ms": {"json": latency, "sse": first, "wss": wss},
        "during": during,
        "end": end,
        "release_seconds": time.monotonic() - released,
        "elapsed_seconds": time.monotonic() - start,
    }
