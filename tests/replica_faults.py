"""Fault probes scoped to one replica in a disposable Compose stack."""

import ipaddress
import json
import selectors
import subprocess
import sys
import time
from contextlib import contextmanager
from urllib.parse import urlsplit
from uuid import UUID

STREAM = """
import json, sys, urllib.request
row = json.loads(sys.stdin.readline())
req = urllib.request.Request("http://" + row["ip"] + ":28410" + row["path"],
    headers={"Host":row["host"],"Authorization":"Bearer "+row["token"],"Accept":"text/event-stream"})
with urllib.request.urlopen(req,timeout=15) as response:
    for line in response:
        if line.startswith(b"data:"):
            assert json.loads(line[5:]) == {"text":"connected"}
            print(response.headers["X-Request-ID"],flush=True)
            assert sys.stdin.readline().strip()=="check"
            for next_line in response:
                if next_line.startswith(b":"):
                    print("alive",flush=True)
                    break
            break
"""


@contextmanager
def pinned_stream(a, peer, token, route, version_id):
    (fixture,) = a.owned_containers("fixture")
    with subprocess.Popen(
        ["docker", "exec", "-i", fixture, "python", "-c", STREAM],
        text=True,
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
    ) as process:
        try:
            process.stdin.write(
                json.dumps(
                    {
                        "host": urlsplit(a.public).netloc,
                        "path": route["path"],
                        "token": token,
                        "ip": peer["fixture"],
                    }
                )
                + "\n"
            )
            process.stdin.flush()
            with selectors.DefaultSelector() as selector:
                selector.register(process.stdout, selectors.EVENT_READ)
                assert selector.select(20), "stream did not start"
                request_id = UUID(process.stdout.readline().strip())
            yield
            state = a.compose(
                "exec",
                "-T",
                "fixture",
                "python",
                "-c",
                "from urllib.request import urlopen; print(urlopen('http://127.0.0.1:8080/sse-control/state').read().decode())",
                capture=True,
            )
            assert json.loads(state.stdout)[str(request_id)]["active"]
            process.stdin.write("check\n")
            process.stdin.flush()
            process.wait(timeout=20)
            assert process.returncode == 0 and process.stdout.read().strip() == "alive"
        finally:
            if process.poll() is None:
                process.stdin.close()
                process.kill()

    def original_release():
        rows = a.sql(
            f"SELECT version_id FROM audit.calls WHERE request_id='{request_id}'"
        ).stdout.split()
        assert rows == [str(version_id)], rows

    a.eventually(original_release)


def addresses(container):
    info = json.loads(
        subprocess.check_output(
            ["docker", "inspect", "--format", "{{json .NetworkSettings.Networks}}", container],
            text=True,
        )
    )
    return {
        kind: str(
            ipaddress.ip_address(
                next(value["IPAddress"] for key, value in info.items() if key.endswith(suffix))
            )
        )
        for kind, suffix in (
            ("fixture", "_fixture"),
            ("control", "-control"),
            ("ingress", "-ingress"),
        )
    }


@contextmanager
def without_data(a, peer):
    project = sys.argv[2]
    container = peer["container"]
    if container not in a.owned_containers("gateway"):
        raise RuntimeError("Unowned gateway")
    network = project + "-data"
    owner = subprocess.check_output(
        [
            "docker",
            "network",
            "inspect",
            "--format",
            '{{index .Labels "io.sonaops.project"}}',
            network,
        ],
        text=True,
    )
    if owner.strip() != project:
        raise RuntimeError("Unowned data network")
    subprocess.run(["docker", "network", "disconnect", network, container], check=True)
    try:
        yield
    finally:
        subprocess.run(["docker", "network", "connect", network, container], check=True)


def restart_peer(a, peer, control, healthy, probe):
    container = peer["container"]
    if container not in a.owned_containers("gateway"):
        raise RuntimeError("Unowned gateway")
    previous = control(peer)
    started = time.monotonic()
    subprocess.run(["docker", "stop", container], check=True, capture_output=True)
    try:
        probe(healthy, "replica-probe")
    finally:
        subprocess.run(["docker", "start", container], check=True, capture_output=True)
    peer.update(addresses(container))

    def ready():
        try:
            current = control(peer)
        except subprocess.CalledProcessError as error:
            raise AssertionError("replica starting") from error
        assert current["instance_id"] != previous["instance_id"]
        assert current["snapshot_digest"] == previous["snapshot_digest"]
        assert current["generation"] == previous["generation"] and not current.get("error")
        probe(peer, "replica-probe")
        peer["status"] = current

    a.eventually(ready, timeout=45)
    print(
        f"PASS healthy replica served during peer restart, converged after {time.monotonic() - started:.3f}s",
        flush=True,
    )
