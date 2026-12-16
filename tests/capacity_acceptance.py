"""A fixed mixed-load target and a same-deployment HTTP/TLS comparison."""

import http.client
import json
import math
import os
import platform
import subprocess
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from uuid import UUID

TARGET = {
    "warmup_json_calls": 5,
    "baseline_json_calls": 100,
    "baseline_json_concurrency": 10,
    "streams": 20,
    "json_calls": 100,
    "json_concurrency": 10,
    "stream_first_event_p95_ms": 1000,
    "json_p95_ms": 1000,
    "release_seconds": 15,
}


def percentile(values, fraction):
    return sorted(values)[max(0, math.ceil(len(values) * fraction) - 1)]


def latency_percentiles(values):
    return {f"p{int(p * 100)}": percentile(values, p) if values else None for p in (0.95, 0.99)}


def measure_capacity(a, token, application_id, open_stream, event, fixture, origin, headers=None):
    def resources():
        result = a.compose(
            "exec",
            "-T",
            "gateway",
            "sh",
            "-c",
            "awk '/VmRSS:/ {print $2}' /proc/1/status; ls /proc/1/fd | wc -l",
            capture=True,
        )
        rss, fd = map(int, result.stdout.split())
        return {"rss_kib": rss, "open_fds": fd}

    errors = []

    def json_call():
        started = time.monotonic()
        result = a.call(a.Browser(), token, origin=origin, headers=headers)
        assert result["code"] == "OK", result["code"]
        return (time.monotonic() - started) * 1000, result["request_id"]

    def load(phase, count, concurrency):
        started = time.monotonic()
        latency, ids = [], []
        with ThreadPoolExecutor(max_workers=concurrency) as pool:
            futures = [pool.submit(json_call) for _ in range(count)]
            for future in futures:
                try:
                    elapsed, request_id = future.result()
                    latency.append(elapsed)
                    ids.append(request_id)
                except (AssertionError, OSError, http.client.HTTPException) as error:
                    errors.append(f"{phase}:{type(error).__name__}")
        seconds = time.monotonic() - started
        return latency, len(latency) / seconds, ids

    load("warmup", TARGET["warmup_json_calls"], 1)
    before = resources()
    baseline, baseline_rps, baseline_ids = load(
        "baseline", TARGET["baseline_json_calls"], TARGET["baseline_json_concurrency"]
    )
    streams, first_events, request_ids = [], [], []
    started = time.monotonic()

    def connect():
        start = time.monotonic()
        response = open_stream("cancel")
        try:
            assert event(response) == ("delta", {"text": "connected"})
            return response, (time.monotonic() - start) * 1000
        except BaseException:
            response.close()
            raise

    try:
        with ThreadPoolExecutor(max_workers=TARGET["streams"]) as pool:
            futures = [pool.submit(connect) for _ in range(TARGET["streams"])]
            for future in futures:
                try:
                    response, elapsed = future.result()
                    streams.append(response)
                    first_events.append(elapsed)
                    request_ids.append(response.headers["X-Request-ID"])
                except (AssertionError, OSError, http.client.HTTPException) as error:
                    errors.append(f"stream:{type(error).__name__}")
        during = resources()
        json_latencies, mixed_rps, mixed_ids = load(
            "mixed", TARGET["json_calls"], TARGET["json_concurrency"]
        )
    finally:
        for response in streams:
            response.close()

    released = time.monotonic()
    application_id = str(UUID(application_id))
    remaining = {}

    def assert_released():
        state = fixture("/sse-control/state")
        remaining["upstream_streams"] = sum(
            request_id not in state or state[request_id]["active"] for request_id in request_ids
        )
        # Only the numeric count is returned. The Redis password remains inside the test service.
        result = a.compose(
            "exec",
            "-T",
            "redis",
            "sh",
            "-c",
            'REDISCLI_AUTH="$(cat /run/secrets/redis_password)" redis-cli --raw ZCARD sonaops:streams:app:'
            + application_id,
            capture=True,
        )
        remaining["redis_leases"] = int(result.stdout.strip())
        assert not any(remaining.values()), remaining
        return True

    try:
        a.eventually(assert_released, timeout=TARGET["release_seconds"])
    except AssertionError:
        errors.append("release:Timeout")
    release_seconds = time.monotonic() - released
    resource_after = resources()
    duration_seconds = time.monotonic() - started

    # Use the Gateway's own audit timestamps to distinguish time in its handler
    # from time in the client, ingress and network. Query after load measurement.
    gateway = {}
    for phase, ids in (("baseline", baseline_ids), ("mixed", mixed_ids)):
        if not ids:
            continue
        literals = ",".join(f"'{UUID(request_id)}'" for request_id in ids)
        expected = len(ids)

        def audited_latencies(literals=literals, expected=expected):
            data = a.sql(f"SELECT latency_ms FROM audit.calls WHERE request_id IN ({literals})")
            values = list(map(int, data.stdout.split()))
            assert len(values) == expected
            return values

        try:
            gateway[phase] = latency_percentiles(a.eventually(audited_latencies, timeout=3))
        except AssertionError:
            errors.append(f"{phase}:MissingAudit")

    return {
        "origin": origin,
        "https": origin.startswith("https:"),
        "first_event_ms": latency_percentiles(first_events),
        "baseline_json_ms": latency_percentiles(baseline),
        "json_ms": latency_percentiles(json_latencies),
        "gateway_json_ms": gateway,
        "baseline_json_per_second": baseline_rps,
        "mixed_json_per_second": mixed_rps,
        "errors": len(errors),
        "error_types": errors,
        "resources_before": before,
        "resources_during": during,
        "resources_after": resource_after,
        "release_seconds": release_seconds,
        "remaining": remaining,
        "duration_seconds": duration_seconds,
    }


def host_resources():
    docker_info = subprocess.run(
        ["docker", "info", "--format", "{{.OSType}} {{.Architecture}} {{.NCPU}} {{.MemTotal}}"],
        check=True,
        capture_output=True,
        text=True,
    ).stdout.split()
    return {
        "target": TARGET,
        "host": {
            "system": platform.platform(),
            "architecture": platform.machine(),
            "logical_cpus": os.cpu_count(),
        },
        "docker_budget": {
            "os": docker_info[0],
            "architecture": docker_info[1],
            "cpus": int(docker_info[2]),
            "memory_bytes": int(docker_info[3]),
        },
    }


def assert_capacity(report):
    assert report["errors"] == 0, report
    assert report["release_seconds"] <= TARGET["release_seconds"], report
    assert report["baseline_json_ms"]["p95"] < TARGET["json_p95_ms"], report
    assert report["first_event_ms"]["p95"] < TARGET["stream_first_event_p95_ms"], report
    assert report["json_ms"]["p95"] < TARGET["json_p95_ms"], report


def check_capacity(a, token, application_id, open_stream, event, fixture):
    report = host_resources() | measure_capacity(
        a, token, application_id, open_stream, event, fixture, a.public
    )
    destination = Path(".local") / ("capacity-https.json" if a.tls_proxy else "capacity-http.json")
    destination.write_text(json.dumps(report, indent=2) + "\n")
    assert_capacity(report)
    print("PASS fixed mixed-load capacity target " + json.dumps(report, sort_keys=True), flush=True)
