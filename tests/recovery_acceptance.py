"""Restore a disposable dump into a separate project and exercise the serving path."""

import os
import subprocess
import sys
import time
from pathlib import Path
from uuid import UUID


def check_recovery(a):
    # Never accept an existing project, externally managed credentials or user data.
    for name in ("postgres", "auth", "gateway", "server", "edge"):
        a.owned_containers(name)
    project = sys.argv[2] + "-restore"
    if Path(os.environ["CONFIG_DIR"]).resolve() != (a.env.parent / "config").resolve():
        raise RuntimeError("Recovery requires the generated acceptance configuration")
    for kind in ("volume", "container", "network"):
        resources = subprocess.check_output(
            ["docker", kind, "ls", "-q", "--filter", f"label=com.docker.compose.project={project}"]
            + (["-a"] if kind == "container" else []),
            text=True,
        )
        if resources.strip():
            raise RuntimeError("Recovery target must be a fresh disposable project")

    admin, developer, client = a.setup()
    api, _, release, _ = a.add_api(admin)
    owner = a.provision(admin, api_ids=[api["id"]])
    a.activate(developer, owner)
    app = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("Recovery check", api), 201
    )
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    original, _ = a.token_for(client, credential)
    before = a.eventually(lambda: a.call(client, original))
    key = str(UUID(before["request_id"]))

    def flushed():
        assert (
            a.sql(
                f"SELECT count(*) FROM audit.calls WHERE request_id='{key}' AND outcome='success'"
            ).stdout.strip()
            == "1"
        )
        return True

    a.eventually(flushed)
    started = time.monotonic()
    a.check_restore(release["version_id"], app["id"], api["id"])
    restored = time.monotonic()
    # Release the loopback ports and fixture subnet. The source database
    # volume remains intact until the test harness cleans up this invocation.
    a.compose("down", "--remove-orphans")
    target = [
        "./scripts/compose.sh",
        "-p",
        project,
        "--env-file",
        str(a.env),
        *a.compose_files,
    ]
    subprocess.run([*target, "up", "-d", "--build", "--wait"], check=True)
    fresh = a.Browser()
    token, _ = a.token_for(fresh, credential)
    result = a.eventually(lambda: a.call(fresh, token))
    assert result["data"] == before["data"] and result["request_id"] != key
    versions = admin.json(a.console, "/manage/admin/versions")
    assert any(v["id"] == release["version_id"] and v["active"] for v in versions)
    entries = admin.json(a.console, "/manage/admin/logs?request_id=" + key)
    assert len(entries) == 1 and entries[0]["diagnostics"]["version_id"] == release["version_id"]
    print(
        f"PASS isolated PostgreSQL backup and restore {restored - started:.3f}s; "
        f"project cutover and application checks {time.monotonic() - restored:.3f}s; "
        "fresh token, original grant, encrypted upstream signing, active release and audit",
        flush=True,
    )
