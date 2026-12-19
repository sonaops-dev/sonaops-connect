"""Bounded, loopback-only JSON load client. Read one job from private stdin."""

import http.client
import json
import os
import socket
import ssl
import sys
import time
from concurrent.futures import ThreadPoolExecutor
from uuid import UUID

TLS_HOST = "api.sonaops.fixture.invalid"


def workload(env):
    def number(name, default, low, high):
        value = env.get("CAPACITY_" + name, str(default))
        if (
            not value.isascii()
            or not value.isdecimal()
            or len(value) > 3
            or not low <= int(value) <= high
        ):
            raise ValueError(f"CAPACITY_{name} must be an integer between {low} and {high}")
        return int(value)

    calls = number("CALLS", 100, 10, 400)
    concurrency = number("CONCURRENCY", 10, 1, min(calls, 32))
    streams = number("STREAMS", 20, 1, 64)
    return dict(
        json_calls=calls,
        baseline_json_calls=calls,
        json_concurrency=concurrency,
        baseline_json_concurrency=concurrency,
        streams=streams,
    )


def run(job):
    if set(job) != {"token", "port", "ca", "count", "concurrency"}:
        raise ValueError("unexpected fields")
    count, concurrency, port = job["count"], job["concurrency"], job["port"]
    if not all(type(v) is int for v in [count, concurrency, port]) or not (
        1 <= count <= 400 and 1 <= concurrency <= min(32, count) and 1024 <= port <= 65535
    ):
        raise ValueError("client budget exceeded")
    if (
        not isinstance(job["ca"], str)
        or not isinstance(job["token"], str)
        or not job["token"]
        or not job["token"].isascii()
        or not job["token"].isprintable()
    ):
        raise ValueError("invalid fixture credentials")
    tls = None
    if job["ca"]:
        tls = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
        tls.load_verify_locations(cadata=job["ca"])
    host = TLS_HOST if tls else f"127.0.0.1:{port}"
    origin = ("https://" if tls else "http://") + host
    headers = {
        "Authorization": "Bearer " + job["token"],
        "Origin": origin,
        "Content-Type": "application/json",
        "Accept": "application/json",
        "Connection": "close",
    }

    def execute(queued):
        started = time.monotonic()
        connection = http.client.HTTPConnection(host, timeout=5)
        try:
            # Dial only the disposable loopback port, retaining the fixture's
            # Host header, TLS SNI and peer certificate verification.
            connection.sock = socket.create_connection(("127.0.0.1", port), timeout=5)
            connected = time.monotonic()
            if tls:
                connection.sock = tls.wrap_socket(connection.sock, server_hostname=TLS_HOST)
            secured = time.monotonic()
            connection.request(
                "POST", "/api/v1/protocol/plain?in=protocol", body=b'{"input":12}', headers=headers
            )
            with connection.getresponse() as response:
                received = time.monotonic()
                if response.status != 200:
                    return {"error": f"http_{response.status}"}
                body = json.loads(response.read(65537))
                decoded = time.monotonic()
                request_id = body["request_id"]
                parsed = UUID(request_id)
                if (
                    parsed.version != 4
                    or str(parsed) != request_id
                    or body["code"] != "OK"
                    or response.headers.get_all("X-Request-ID") != [request_id]
                ):
                    return {"error": "invalid_response"}
            return dict(
                id=request_id,
                queue=(started - queued) * 1000,
                tcp=(connected - started) * 1000,
                tls=(secured - connected) * 1000 if tls else None,
                headers=(received - secured) * 1000,
                body=(decoded - received) * 1000,
                total=(decoded - started) * 1000,
            )
        except (
            ValueError,
            OSError,
            http.client.HTTPException,
            KeyError,
            TypeError,
            AttributeError,
        ) as exc:
            return {"error": type(exc).__name__}
        finally:
            connection.close()

    start = time.monotonic()
    with ThreadPoolExecutor(max_workers=concurrency) as pool:
        pending = [pool.submit(execute, time.monotonic()) for _ in range(count)]
        samples = [item.result() for item in pending]
    return {"samples": samples, "seconds": time.monotonic() - start}


if __name__ == "__main__":
    if sys.argv[1:] == ["--validate"]:
        try:
            workload(os.environ)
        except ValueError as error:
            sys.exit(str(error))
    elif len(sys.argv) == 1:
        try:
            print(json.dumps(run(json.loads(sys.stdin.buffer.read(65537)))))
        except (TypeError, ValueError, KeyError, ssl.SSLError):
            sys.exit("invalid capacity job")
    else:
        sys.exit("expected a JSON job on stdin or --validate")
