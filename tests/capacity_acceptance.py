"""A fixed mixed-load target and a same-deployment HTTP/TLS comparison."""

import http.client
import json
import math
import os
import re
import platform
import subprocess
import sys
import time
import urllib.error
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from urllib.parse import urlsplit
from uuid import UUID

from capacity_client import workload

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
    return {
        f"p{int(p * 100)}": percentile(values, p) if values else None for p in (0.50, 0.95, 0.99)
    }


def ingress_timings(a, token, origin, headers):
    parsed = urlsplit(origin)
    measures = {"connect_ms": [], "request_to_headers_ms": [], "body_read_ms": []}
    for _ in range(3):
        if parsed.scheme == "https":
            connection = http.client.HTTPSConnection(
                parsed.netloc, timeout=5, context=a.tls_context
            )
        else:
            connection = http.client.HTTPConnection(parsed.netloc, timeout=5)
        try:
            start = time.monotonic()
            connection.connect()
            connected = time.monotonic()
            connection.request(
                "POST",
                a.path + "/plain?in=protocol",
                body=b'{"input":12}',
                headers={
                    "Authorization": "Bearer " + token,
                    "Content-Type": "application/json",
                    "Origin": origin,
                    **(headers or {}),
                },
            )
            with connection.getresponse() as response:
                first = time.monotonic()
                body = json.loads(response.read())
                end = time.monotonic()
                assert response.status == 200 and body["code"] == "OK"
            for key, seconds in zip(
                measures, (connected - start, first - connected, end - first), strict=True
            ):
                measures[key].append(seconds * 1000)
        finally:
            connection.close()
    return measures


def edge_request_times(a, request_ids):
    result = a.compose(
        "logs", "--no-log-prefix", "--tail", "2000", "edge", check=False, capture=True
    )
    times = {}
    for line in result.stdout.splitlines():
        fields = line.split()
        if len(fields) == 6 and fields[-1] in request_ids:
            try:
                times[fields[-1]] = float(fields[-2]) * 1000
            except ValueError:
                continue
    return times


def dependency_timings(a):
    postgres = a.sql("EXPLAIN (ANALYZE, FORMAT JSON) SELECT 1", check=False)
    redis = a.compose(
        "exec",
        "-T",
        "redis",
        "sh",
        "-c",
        'REDISCLI_AUTH="$(cat /run/secrets/redis_password)" redis-cli --raw INFO LATENCYSTATS',
        check=False,
        capture=True,
    )
    service = a.compose(
        "exec",
        "-T",
        "fixture",
        "python",
        "-c",
        """
import http.client
import json
import time
import urllib.error

samples = []
for _ in range(3):
    connection = http.client.HTTPConnection("127.0.0.1", 8080, timeout=3)
    try:
        start = time.monotonic()
        connection.connect()
        connected = time.monotonic()
        connection.request("HEAD", "/health")
        with connection.getresponse() as response:
            received = time.monotonic()
            assert response.status == 204
            response.read()
        samples.append({
            "tcp_connect_ms": (connected - start) * 1000,
            "headers_ms": (received - connected) * 1000,
        })
    finally:
        connection.close()
print(json.dumps(samples))
        """,
        check=False,
        capture=True,
    )
    timing = {
        "postgres_select_1_ms": None,
        "redis_command_latency_percentiles_usec": {},
        "service_fixture_loopback_health_ms": None,
    }
    try:
        if postgres.returncode == 0:
            plan = json.loads(postgres.stdout)[0]
            timing["postgres_select_1_ms"] = {
                "planning": plan["Planning Time"],
                "execution": plan["Execution Time"],
            }
        if service.returncode == 0:
            timing["service_fixture_loopback_health_ms"] = json.loads(service.stdout)
        for line in redis.stdout.splitlines():
            key, _, values = line.partition(":")
            if key in {
                "latency_percentiles_usec_eval",
                "latency_percentiles_usec_evalsha",
                "latency_percentiles_usec_ping",
                "latency_percentiles_usec_zcard",
            }:
                command = key.removeprefix("latency_percentiles_usec_")
                timing["redis_command_latency_percentiles_usec"][command] = {
                    name: float(value)
                    for name, value in (part.split("=") for part in values.split(","))
                }
    except (ValueError, IndexError, KeyError):
        timing["diagnostic"] = "Dependency endpoint did not return valid timing data"
    return timing


GATEWAY_RESOURCE_COMMAND = (
    "awk '/VmRSS:/ {print $2}' /proc/1/status; ls /proc/1/fd | wc -l; "
    "if test -r /sys/fs/cgroup/cpu.stat; then awk '/^usage_usec / {print $2}' /sys/fs/cgroup/cpu.stat; fi"
)


def parse_gateway_resources(text):
    rss, fd, *cpu = map(int, text.split())
    return {
        "rss_kib": rss,
        "open_fds": fd,
        "gateway_cgroup_cpu_usage_usec": cpu[0] if cpu else None,
    }


def resources(a):
    result = a.compose(
        "exec",
        "-T",
        "gateway",
        "sh",
        "-c",
        GATEWAY_RESOURCE_COMMAND,
        capture=True,
    )
    return parse_gateway_resources(result.stdout)


def load_error(error):
    if isinstance(error, urllib.error.HTTPError):
        return f"http_{error.code}"
    if isinstance(error, AssertionError):
        match = re.search(r"expected [0-9]+, got ([0-9]+):", str(error))
        if match:
            return "http_" + match[1]
    if isinstance(error, TimeoutError) or isinstance(getattr(error, "reason", None), TimeoutError):
        return "timeout"
    return type(error).__name__


def client_job(a, token, count, concurrency):
    job = {
        "port": int(a.settings["PROXY_HTTPS_PORT" if a.tls_proxy else "API_PORT"]),
        "ca": Path(a.settings["PROXY_CERT"]).read_text() if a.tls_proxy else "",
        "token": token,
        "count": count,
        "concurrency": concurrency,
    }
    # The token is never in argv, the environment or the report.
    child = subprocess.run(
        [sys.executable, "-I", str(Path(__file__).with_name("capacity_client.py"))],
        input=json.dumps(job),
        text=True,
        capture_output=True,
        timeout=30,
        env={},
    )
    if child.returncode != 0:
        raise RuntimeError("isolated capacity client failed")
    return json.loads(child.stdout)


def measure_capacity(
    a, token, application_id, open_stream, event, fixture, origin, headers=None, *, target=TARGET
):
    errors = []

    def json_call(queued):
        started = time.monotonic()
        result = a.call(a.Browser(), token, origin=origin, headers=headers)
        assert result["code"] == "OK", result["code"]
        return (time.monotonic() - started) * 1000, result["request_id"], (started - queued) * 1000

    queue_ms = {}
    client_stages = {}
    isolated = a.scenario == "capacity"

    def load(phase, count, concurrency):
        started = time.monotonic()
        latency, ids = [], []
        queue_ms[phase] = []
        if isolated:
            try:
                result = client_job(a, token, count, concurrency)
            except (subprocess.TimeoutExpired, RuntimeError) as error:
                errors.append(f"{phase}:{type(error).__name__}")
                return [], 0, []
            good = []
            for sample in result["samples"]:
                if "error" in sample:
                    errors.append(f"{phase}:{sample['error']}")
                else:
                    good.append(sample)
                    queue_ms[phase].append(sample["queue"])
                    latency.append(sample["total"])
                    ids.append(sample["id"])
            if len(ids) != len(set(ids)) or len(result["samples"]) != count:
                errors.append(f"{phase}:InvalidSampleCount")
            client_stages[phase] = {
                stage: latency_percentiles(
                    [item[stage] for item in good if item[stage] is not None]
                )
                for stage in ("queue", "tcp", "tls", "headers", "body", "total")
            }
            return latency, len(latency) / result["seconds"], ids
        with ThreadPoolExecutor(max_workers=concurrency) as pool:
            futures = [pool.submit(json_call, time.monotonic()) for _ in range(count)]
            for future in futures:
                try:
                    elapsed, request_id, queued = future.result()
                    queue_ms[phase].append(queued)
                    latency.append(elapsed)
                    ids.append(request_id)
                except (AssertionError, OSError, http.client.HTTPException) as error:
                    errors.append(f"{phase}:{load_error(error)}")
        seconds = time.monotonic() - started
        return latency, len(latency) / seconds, ids

    load("warmup", target["warmup_json_calls"], 1)
    before = resources(a)
    baseline, baseline_rps, baseline_ids = load(
        "baseline", target["baseline_json_calls"], target["baseline_json_concurrency"]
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
        with ThreadPoolExecutor(max_workers=target["streams"]) as pool:
            futures = [pool.submit(connect) for _ in range(target["streams"])]
            for future in futures:
                try:
                    response, elapsed = future.result()
                    streams.append(response)
                    first_events.append(elapsed)
                    request_ids.append(response.headers["X-Request-ID"])
                except (AssertionError, OSError, http.client.HTTPException) as error:
                    errors.append(f"stream:{load_error(error)}")
        during = resources(a)
        json_latencies, mixed_rps, mixed_ids = load(
            "mixed", target["json_calls"], target["json_concurrency"]
        )
    finally:
        for response in streams:
            response.close()

    released = time.monotonic()
    application_id = str(UUID(application_id))
    remaining = {}

    def assert_released():
        state = fixture("/sse-control/state")
        remaining["service_streams"] = sum(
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
        a.eventually(assert_released, timeout=target["release_seconds"])
    except AssertionError:
        errors.append("release:Timeout")
    release_seconds = time.monotonic() - released
    resource_after = resources(a)
    duration_seconds = time.monotonic() - started

    # Use the Gateway's own audit timestamps to distinguish time in its handler
    # from time in the client, ingress and network. Query after load measurement.
    gateway, edge, outside_edge = {}, {}, {}
    proxy_times = edge_request_times(a, set(baseline_ids) | set(mixed_ids))
    for phase, ids, elapsed in (
        ("baseline", baseline_ids, baseline),
        ("mixed", mixed_ids, json_latencies),
    ):
        if not ids:
            continue
        edge[phase] = latency_percentiles(
            [proxy_times[request_id] for request_id in ids if request_id in proxy_times]
        )
        outside_edge[phase] = latency_percentiles(
            [
                ms - proxy_times[request_id]
                for request_id, ms in zip(ids, elapsed, strict=True)
                if request_id in proxy_times
            ]
        )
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

    probes = {"measurements": None, "diagnostic": ""}
    try:
        probes["measurements"] = ingress_timings(a, token, origin, headers)
    except (AssertionError, OSError, ValueError, http.client.HTTPException) as error:
        probes["diagnostic"] = type(error).__name__
    return {
        "client_process": "isolated_loopback" if isolated else "controller",
        "client_stages_ms": client_stages,
        "samples_ms": {
            "baseline": baseline,
            "mixed": json_latencies,
            "first_event": first_events,
            "client_queue": queue_ms,
        },
        "origin": origin,
        "https": origin.startswith("https:"),
        "first_event_ms": latency_percentiles(first_events),
        "baseline_json_ms": latency_percentiles(baseline),
        "json_ms": latency_percentiles(json_latencies),
        "gateway_json_ms": gateway,
        "edge_json_ms": edge,
        "client_outside_edge_json_ms": outside_edge,
        "edge_matched_requests": len(proxy_times),
        "ingress_probes": probes,
        "dependency_probes": dependency_timings(a),
        "timing_scope": {
            "client": "Full call time from concurrent client jobs",
            "edge": "Edge request_time from matching request IDs",
            "gateway": "Gateway audit duration from matching request IDs",
            "outside_edge": "Client elapsed minus Edge request_time for the same request",
            "ingress_probes": "Fresh connections after the load, including TLS for HTTPS",
            "dependency_probes": "Post-load SQL plan, Redis command history, fixture loopback health probes",
            "cpu": "Cumulative Gateway cgroup CPU usage at workload boundaries",
        },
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
    target = TARGET | workload(os.environ) if a.scenario == "capacity" else TARGET
    report = host_resources() | measure_capacity(
        a, token, application_id, open_stream, event, fixture, a.public, target=target
    )
    report["target"] = target
    destination = Path(".local") / ("capacity-https.json" if a.tls_proxy else "capacity-http.json")
    destination.write_text(json.dumps(report, indent=2) + "\n")
    assert_capacity(report)
    print(
        "PASS bounded mixed-load capacity target " + json.dumps(report, sort_keys=True), flush=True
    )
