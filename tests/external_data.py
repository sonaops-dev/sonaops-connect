"""Verify the application using PostgreSQL and Redis of an independent Compose project."""

import json
from pathlib import Path
import sys

import acceptance


def provision(state: Path):
    admin, developer, anonymous = acceptance.setup()
    owner = acceptance.provision(admin)
    acceptance.activate(developer, owner)
    app = developer.post(acceptance.portal, "/manage/portal/applications",
                         {"name": "External data fixture", "description": "Persistence probe"}, 201)
    credential = developer.post(acceptance.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    acceptance.token_for(anonymous, credential)
    settings = admin.json(acceptance.console, "/manage/admin/settings")
    admin.json(acceptance.console, "/manage/admin/settings", method="PATCH", payload=settings)
    release = next(item for item in admin.json(acceptance.console, "/manage/admin/versions") if item["active"])
    # The shell creates this isolated test directory and its files with umask 077.
    state.write_text(json.dumps({
        "credential": credential, "release": release["id"], "password": acceptance.password,
    }))


def verify(state: Path):
    expected = json.loads(state.read_text())
    acceptance.password = expected["password"]
    anonymous = acceptance.Browser()
    admin = acceptance.Browser()
    developer = acceptance.Browser()
    anonymous.json(acceptance.console, "/auth/bootstrap", status=404)
    assert admin.login(acceptance.console, acceptance.admin_email)["role"] == "admin"
    assert developer.login(acceptance.portal, acceptance.developer_email)["role"] == "developer"
    versions = admin.json(acceptance.console, "/manage/admin/versions")
    assert any(version["active"] and version["id"] == expected["release"] for version in versions)
    apps = developer.json(acceptance.portal, "/manage/portal/applications")
    assert any(app["id"] == expected["credential"]["app_key"] for app in apps)
    acceptance.token_for(anonymous, expected["credential"])
    missing = anonymous.json(acceptance.public, "/api/unknown", status=404)
    assert missing["code"] == "API_NOT_FOUND"


def main():
    state = acceptance.env.parent / "persisted.json"
    if len(sys.argv) == 3:
        provision(state)
    elif sys.argv[3:] == ["verify"]:
        verify(state)
    else:
        raise SystemExit("usage: external_data.py <app.env> <compose-project> [verify]")


if __name__ == "__main__":
    main()
