"""Compose end-to-end checks using only a disposable, isolated protocol fixture."""

import base64
import hashlib
import http.cookiejar
import json
import re
import secrets
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from snapshot_acceptance import check_snapshot_compatibility


env = Path(sys.argv[1])
settings = dict(line.split("=", 1) for line in env.read_text().splitlines())
console = settings["CONSOLE_ORIGIN"]
portal = settings["PORTAL_ORIGIN"]
public = settings["AUTH_ISSUER"]
password = secrets.token_urlsafe(26)
bootstrap = (Path(settings["CONFIG_DIR"]) / "secrets/bootstrap_token").read_text().strip()
admin_email = "operator@fixture.invalid"
developer_email = "developer@fixture.invalid"
path = "/openapi/v1/protocol"


def compose(*args, check=True, capture=False):
    return subprocess.run(
        ["docker", "compose", "-p", sys.argv[2], "--env-file", str(env),
         "-f", "compose.yaml", "-f", "deploy/compose.preview.yaml",
         "-f", "tests/compose.acceptance.yaml", *args],
        check=check, capture_output=capture, text=True,
    )


def sql(statement, check=True):
    return compose("exec", "-T", "postgres", "psql", "-X", "-v", "ON_ERROR_STOP=1",
                   "-U", "sona_admin", "-d", "sonaops", "-Atc", statement,
                   check=check, capture=True)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class Browser:
    def __init__(self):
        self.opener = urllib.request.build_opener(
            urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect(),
        )

    def send(self, origin, path="", *, status=200, method="GET", payload=None, form=None, headers=None):
        data = None
        headers = dict(headers or {})
        if payload is not None:
            headers["Content-Type"] = "application/json"
            data = json.dumps(payload).encode()
        if form is not None:
            headers["Content-Type"] = "application/x-www-form-urlencoded"
            data = urllib.parse.urlencode(form).encode()
        if method not in {"GET", "HEAD"}:
            headers.setdefault("Origin", origin)
        req = urllib.request.Request(origin + path, data=data, method=method, headers=headers)
        try:
            response = self.opener.open(req, timeout=12)
        except urllib.error.HTTPError as err:
            response = err
        with response:
            raw = response.read()
            if response.status != status:
                raise AssertionError(f"{method} {req.full_url.partition('?')[0]}: "
                                     f"expected {status}, got {response.status}: {raw[:350]!r}")
            if raw and response.headers.get_content_type() == "application/json":
                raw = json.loads(raw)
            return raw, response.headers

    def json(self, origin, path="", **kwargs):
        return self.send(origin, path, **kwargs)[0]

    def post(self, origin, path, payload, status=200):
        return self.json(origin, path, method="POST", payload=payload, status=status)

    def login_form(self, authorize_url, email):
        form = self.json(authorize_url).decode()
        nonce = re.search(r'name="flow" value="([A-Za-z0-9_-]+)"', form)[1]
        _, headers = self.send(public, "/oauth/authorize", status=303, method="POST",
                               form={"flow": nonce, "email": email, "password": password})
        return headers["Location"]

    def login(self, origin, email):
        _, headers = self.send(origin, "/auth/login", status=303)
        returned = self.login_form(headers["Location"], email)
        self.send(returned, status=303)
        return self.json(origin, "/manage/session")

    def app_oauth(self, auth, path="/oauth/token", status=200, **form):
        return self.json(public, path, method="POST", form=form,
                         headers={"Authorization": "Basic " + auth}, status=status)


def eventually(check, timeout=25):
    stop = time.monotonic() + timeout
    while True:
        try:
            return check()
        except AssertionError:
            if time.monotonic() >= stop:
                raise
            time.sleep(0.35)


def setup():
    admin = Browser()
    dev = Browser()
    anon = Browser()
    assert b"Sonaops" in anon.json(console, "/")
    assert b"Sonaops" in anon.json(portal, "/")
    assert anon.json(public, "/.well-known/openid-configuration")["issuer"] == public
    assert anon.json(public, "/.well-known/jwks.json")["keys"][0]["alg"] == "EdDSA"
    empty = anon.json(public, "/openapi/unknown", status=404)
    assert {"code", "message", "data", "timestamp", "request_id"} <= empty.keys()
    assert empty["data"] is None and empty["timestamp"].endswith("Z")
    anon.json(public, "/readyz", status=404)
    assert anon.json(console, "/auth/bootstrap")["available"] is True
    admin.post(console, "/auth/bootstrap",
               {"token": bootstrap, "email": admin_email, "password": password}, 204)
    assert anon.json(console, "/auth/bootstrap")["available"] is False
    admin.post(console, "/auth/bootstrap",
               {"token": bootstrap, "email": admin_email, "password": password}, 409)
    assert admin.login(console, admin_email)["role"] == "admin"
    assert admin.json(console, "/manage/admin/apis") == []
    owner = admin.post(console, "/manage/admin/developers",
                       {"name": "Protocol Fixture", "email": developer_email, "kind": "organization"}, 201)
    invite = {"token": owner["invite_token"], "password": password}
    dev.post(portal, "/auth/invite", invite, 204)
    dev.post(portal, "/auth/invite", invite, 400)
    assert dev.login(portal, developer_email)["role"] == "developer"
    dev.json(portal, "/manage/admin/settings", status=404)
    admin.json(console, "/manage/portal/settings", status=404)
    return admin, dev, anon, owner


def check_oidc():
    browser = Browser()
    verifier = secrets.token_urlsafe(40)
    challenge = base64.urlsafe_b64encode(hashlib.sha256(verifier.encode()).digest()).decode().rstrip("=")
    callback = portal + "/auth/return"
    nonce = secrets.token_urlsafe(32)
    state = secrets.token_urlsafe(32)
    options = {
        "client_id": "sonaops-portal", "redirect_uri": callback, "response_type": "code",
        "scope": "openid email", "state": state, "nonce": nonce,
        "code_challenge_method": "S256", "code_challenge": challenge,
    }
    bad_options = dict(options, redirect_uri=console + "/auth/return")
    browser.json(public, "/oauth/authorize?" + urllib.parse.urlencode(bad_options), status=400)
    returned = urllib.parse.urlsplit(
        browser.login_form(public + "/oauth/authorize?" + urllib.parse.urlencode(options), developer_email))
    returned_query = urllib.parse.parse_qs(returned.query)
    assert returned_query["iss"] == [public] and returned_query["state"] == [state]
    form = {"client_id": "sonaops-portal", "redirect_uri": callback, "grant_type": "authorization_code",
            "code": returned_query["code"][0], "code_verifier": verifier}
    bad = dict(form, code_verifier=secrets.token_urlsafe(40))
    assert browser.json(public, "/oauth/token", method="POST", status=400, form=bad)["error"] == "invalid_grant"
    response = browser.json(public, "/oauth/token", method="POST", form=form)
    assert browser.json(public, "/oauth/token", method="POST", status=400, form=form)["error"] == "invalid_grant"
    encoded_claims = response["id_token"].split(".")[1]
    claims = json.loads(base64.urlsafe_b64decode(encoded_claims + "=" * (-len(encoded_claims) % 4)))
    assert claims["iss"] == public and claims["aud"] == ["sonaops-portal"] and claims["nonce"] == nonce
    auth = {"Authorization": "Bearer " + response["access_token"]}
    assert browser.json(public, "/oauth/userinfo", headers=auth)["email"] == developer_email
    return response


def add_api(admin, dev):
    group = admin.post(console, "/manage/admin/groups", {"name": "Protocol", "description": ""}, 201)
    upstream = admin.post(console, "/manage/admin/upstreams", {"name": "Fixture", "target": "fixture"}, 201)
    app = dev.post(portal, "/manage/portal/applications",
                   {"name": "Protocol Client", "description": "", "ip_allowlist": []}, 201)
    spec = {
        "name": "Protocol Echo", "group_id": group["id"], "upstream_id": upstream["id"],
        "method": "POST", "path": path + "/{type}", "upstream_method": "POST",
        "upstream_path": "/protocol/{segment}", "timeout_ms": 3000, "rate_per_minute": 100,
        "request": [{"from": "path.type", "to": "path.segment", "type": "string", "required": True},
                    {"from": "query.in", "to": "query.out", "type": "string", "required": True},
                    {"from": "body.input", "to": "body.value", "type": "integer", "required": True}],
        "response": [{"from": "result.type", "to": "type"}, {"from": "result.value", "to": "value"},
                     {"from": "result.query", "to": "query"}, {"from": "result.application", "to": "application"},
                     {"from": "result.developer", "to": "developer"}],
        "errors": [{"upstream_status": 409, "status": 422, "code": "FIXTURE_CONFLICT", "message": "Conflict"}],
    }
    api = admin.post(console, "/manage/admin/apis", spec, 201)
    release = admin.post(console, "/manage/admin/publish", {"note": "Initial protocol release"}, 200)
    doc = dev.json(portal, f"/manage/portal/catalog/{api['id']}/openapi.json")
    assert spec["path"] in doc["paths"] and doc["servers"][0]["url"] == public
    return app, api, upstream, release, spec


def call(browser, token, *, origin=public, expected=200, variant="plain", payload=None):
    auth = {"Authorization": "Bearer " + token}
    return browser.json(origin, path + "/" + variant + "?in=protocol", status=expected,
                        method="POST", headers=auth, payload={"input": 12, "ignored": True} if payload is None else payload)


def options(app, api, state=None):
    payload = {"application_id": app["id"], "api_id": api["id"]}
    if state is not None:
        payload["state"] = state
    return payload


def token_for(browser, credential):
    raw = f"{credential['app_key']}:{credential['app_secret']}".encode()
    basic = base64.b64encode(raw).decode()
    result = browser.app_oauth(basic, grant_type="client_credentials")
    assert result["token_type"] == "Bearer" and result["expires_in"] == 300
    return result["access_token"], basic


def patch(admin, segment, value):
    admin.json(console, "/manage/admin/" + segment, method="PATCH", payload=value, status=200 if segment.startswith("applications/") else 204)


def main():
    admin, dev, anon, owner = setup()
    oidc = check_oidc()
    print("PASS empty stack, bootstrap, OIDC PKCE, one-time code and invitation", flush=True)
    app, api, upstream, release, spec = add_api(admin, dev)
    credential = dev.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, basic = token_for(anon, credential)
    eventually(lambda: call(anon, token, expected=403))
    call(anon, oidc["access_token"], expected=401)
    call(anon, oidc["id_token"], expected=401)
    dev.post(portal, "/manage/portal/permissions", options(app, api), 201)
    admin.post(console, "/manage/admin/permissions", options(app, api, "granted"), 200)
    response = call(anon, token)
    assert response["data"] == {"type": "plain", "value": 12, "query": "protocol",
                                "application": app["id"], "developer": owner["id"]}
    assert call(anon, token, origin=portal)["data"] == response["data"]
    assert call(anon, token, expected=422, variant="conflict")["code"] == "FIXTURE_CONFLICT"
    assert call(anon, token, expected=400, payload={"input": "invalid"})["data"] is None

    request_id = response["request_id"]
    def check_log():
        calls = dev.json(portal, "/manage/portal/logs")
        assert any(item["request_id"] == request_id and item["status"] == 200 for item in calls)
    eventually(check_log)

    updated = dict(spec, description="Second durable revision")
    admin.json(console, f"/manage/admin/apis/{api['id']}", method="PUT", payload=updated)
    second = admin.post(console, "/manage/admin/publish", {"note": "Second release"})
    assert second["generation"] > release["generation"]

    for segment in (f"applications/{app['id']}", f"developers/{owner['id']}",
                    f"apis/{api['id']}", f"upstreams/{upstream['id']}"):
        patch(admin, segment, {"enabled": False})
        call(anon, token, expected=403)
        patch(admin, segment, {"enabled": True})
        call(anon, token)
    denied = sql("SET ROLE sona_gateway; SELECT enabled FROM management.applications", check=False)
    assert denied.returncode and "permission denied" in denied.stderr
    denied = sql("SET ROLE sona_server; SELECT password_hash FROM auth.accounts", check=False)
    assert denied.returncode and "permission denied" in denied.stderr
    denied = sql("SET ROLE sona_auth; UPDATE gateway.active SET generation=9", check=False)
    assert denied.returncode and "permission denied" in denied.stderr
    print("PASS published API, approval, signed upstream identity, projection, errors and database boundaries", flush=True)

    compose("stop", "server")
    token, basic = token_for(anon, credential)
    call(anon, token)
    compose("up", "-d", "--wait", "server")
    admin.post(console, "/manage/admin/permissions", options(app, api, "revoked"))
    call(anon, token, expected=403)
    rolled_back = admin.post(console, f"/manage/admin/versions/{release['version_id']}/rollback", {"note": "Restore initial"})
    assert rolled_back["version_id"] == release["version_id"] and rolled_back["generation"] > second["generation"]
    call(anon, token, expected=403)
    admin.post(console, "/manage/admin/permissions", options(app, api, "granted"))
    call(anon, token)
    check_snapshot_compatibility(sql, compose, call, anon, token, release["version_id"])
    anon.app_oauth(basic, path="/oauth/revoke", token=token)
    call(anon, token, expected=403)
    previous, _ = token_for(anon, credential)
    next_credential = dev.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    replacement, _ = token_for(anon, next_credential)
    call(anon, replacement)
    dev.json(portal, f"/auth/apps/{app['id']}/credentials/{credential['credential_id']}",
             method="DELETE", status=204)
    call(anon, previous, expected=403)
    assert anon.app_oauth(basic, status=401, grant_type="client_credentials")["error"] == "invalid_client"
    print("PASS Server outage, revocation, rollback and credential rotation", flush=True)

    compose("stop")
    compose("up", "-d", "--wait")
    versions = admin.json(console, "/manage/admin/versions")
    assert any(v["id"] == release["version_id"] and v["active"] for v in versions)
    token, _ = token_for(anon, next_credential)
    call(anon, token)
    print("PASS Compose restart preserves sessions, release, permissions and credentials", flush=True)
    check_restore(release["version_id"], app["id"], api["id"])


def check_restore(release_id, app_id, api_id):
    project = sys.argv[2] + "-restore"
    dump = env.parent / "restore.dump"
    base = ["docker", "compose", "-p", sys.argv[2], "--env-file", str(env),
            "-f", "compose.yaml", "-f", "deploy/compose.preview.yaml",
            "-f", "tests/compose.acceptance.yaml"]
    with dump.open("wb") as file:
        subprocess.run([*base, "exec", "-T", "postgres", "pg_dump", "-U", "sona_admin",
                        "-Fc", "sonaops"], stdout=file, check=True)

    compose("-p", project, "up", "-d", "--wait", "postgres")
    with dump.open("rb") as file:
        subprocess.run([*base, "-p", project, "exec", "-T", "postgres", "pg_restore",
                        "-U", "sona_admin", "-d", "sonaops", "--exit-on-error",
                        "--single-transaction"], stdin=file, check=True)
    predicates = f"""
SELECT a.version_id = {release_id}
  AND EXISTS (SELECT 1 FROM management.permissions p
    WHERE p.application_id = '{app_id}' AND p.api_id = '{api_id}' AND p.state = 'granted')
  AND EXISTS (SELECT 1 FROM auth.accounts WHERE role = 'admin')
  AND EXISTS (SELECT 1 FROM auth.credentials
    WHERE application_id = '{app_id}' AND revoked_at IS NULL)
FROM gateway.active a;
"""
    result = compose("-p", project, "exec", "-T", "postgres", "psql", "-X", "-Atc", predicates,
                     "-U", "sona_admin", "-d", "sonaops", capture=True)
    assert result.stdout.strip() == "t"
    print("PASS PostgreSQL backup restored into independent Compose volume", flush=True)


if __name__ == "__main__":
    main()
