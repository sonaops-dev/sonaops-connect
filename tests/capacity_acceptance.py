"""A fixed mixed-load acceptance target, measured on the actual deployment."""

import json
import math
import platform
import os
import subprocess
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from uuid import UUID


TARGET = {"baseline_json_calls": 100, "baseline_json_concurrency": 10, "streams": 20, "json_calls": 100, "json_concurrency": 10,
          "stream_first_event_p95_ms": 1000, "json_p95_ms": 1000, "release_seconds": 15}


def percentile(values, fraction):
    return sorted(values)[max(0, math.ceil(len(values) * fraction) - 1)]


def check_capacity(a, token, application_id, open_stream, event, fixture):
    def resources():
        result = a.compose("exec", "-T", "gateway", "sh", "-c",
                           "awk '/VmRSS:/ {print $2}' /proc/1/status; ls /proc/1/fd | wc -l", capture=True)
        rss, fd = map(int, result.stdout.split())
        return {"rss_kib": rss, "open_fds": fd}

    def json_call():
        started = time.monotonic()
        result = a.call(a.Browser(), token)
        assert result["code"] == "OK"
        return (time.monotonic() - started) * 1000

    for _ in range(5):
        json_call()
    before = resources()
    with ThreadPoolExecutor(max_workers=TARGET["baseline_json_concurrency"]) as pool:
        baseline = list(pool.map(lambda _: json_call(), range(TARGET["baseline_json_calls"])))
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
            for response, elapsed in pool.map(lambda _: connect(), range(TARGET["streams"])):
                streams.append(response)
                first_events.append(elapsed)
                request_ids.append(response.headers["X-Request-ID"])
        during = resources()
        with ThreadPoolExecutor(max_workers=TARGET["json_concurrency"]) as pool:
            json_latencies = list(pool.map(lambda _: json_call(), range(TARGET["json_calls"])))
    finally:
        for response in streams:
            response.close()

    released = time.monotonic()
    application_id = str(UUID(application_id))

    def assert_released():
        state = fixture("/sse-control/state")
        assert all(request_id in state and not state[request_id]["active"] for request_id in request_ids), state
        # Only the numeric count is returned. The Redis password remains inside the test service.
        result = a.compose("exec", "-T", "redis", "sh", "-c",
                           'REDISCLI_AUTH="$(cat /run/secrets/redis_password)" redis-cli --raw ZCARD sonaops:streams:app:' + application_id,
                           capture=True)
        assert result.stdout.strip() == "0", result.stdout
        return True

    a.eventually(assert_released, timeout=TARGET["release_seconds"])
    release_seconds = time.monotonic() - released
    assert release_seconds <= TARGET["release_seconds"]
    docker_info = subprocess.run(["docker", "info", "--format", "{{.OSType}} {{.Architecture}} {{.NCPU}} {{.MemTotal}}"], check=True, capture_output=True, text=True).stdout.split()
    report = {
        "target": TARGET, "host": {"system": platform.platform(), "architecture": platform.machine(), "logical_cpus": os.cpu_count()},
        "docker_budget": {"os": docker_info[0], "architecture": docker_info[1], "cpus": int(docker_info[2]), "memory_bytes": int(docker_info[3])},
        "origin": a.public, "https": a.tls_proxy, "first_event_ms": {"p95": percentile(first_events, 0.95), "p99": percentile(first_events, 0.99)},
        "baseline_json_ms": {"p95": percentile(baseline, 0.95), "p99": percentile(baseline, 0.99)},
        "json_ms": {"p95": percentile(json_latencies, 0.95), "p99": percentile(json_latencies, 0.99)},
        "errors": 0, "resources_before": before, "resources_during": during, "resources_after": resources(),
        "release_seconds": release_seconds, "duration_seconds": time.monotonic() - started,
    }
    destination = Path(".local") / ("capacity-https.json" if a.tls_proxy else "capacity-http.json")
    destination.write_text(json.dumps(report, indent=2) + "\n")
    assert report["baseline_json_ms"]["p95"] < TARGET["json_p95_ms"], report
    assert report["first_event_ms"]["p95"] < TARGET["stream_first_event_p95_ms"], report
    assert report["json_ms"]["p95"] < TARGET["json_p95_ms"], report
    print("PASS fixed mixed-load capacity target " + json.dumps(report, sort_keys=True), flush=True)
