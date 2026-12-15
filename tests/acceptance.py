"""Compose end-to-end checks using only a disposable, isolated protocol fixture."""

import base64
import hashlib
import http.cookiejar
import json
import re
import secrets
import socket
import ssl
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timezone
from pathlib import Path
from uuid import UUID

from snapshot_acceptance import check_snapshot_compatibility


env = Path(sys.argv[1])
settings = dict(line.split("=", 1) for line in env.read_text().splitlines())
console = settings["CONSOLE_ORIGIN"]
portal = settings["PORTAL_ORIGIN"]
public = settings["AUTH_ISSUER"]
tls_proxy = "PROXY_HTTPS_PORT" in settings
compose_files = ["-f", "compose.yaml", "-f", "tests/compose.acceptance.yaml"]
tls_context = None
if tls_proxy:
    compose_files += ["-f", "tests/compose.tls.yaml"]
    tls_context = ssl.create_default_context(cafile=settings["PROXY_CERT"])
    public_hosts = {urllib.parse.urlsplit(origin).hostname for origin in (console, portal, public)}
    open_socket = socket.create_connection

    def open_fixture_connection(address, *args, **kwargs):
        if address[0] in public_hosts:
            port_key = "PROXY_HTTPS_PORT" if address[1] == 443 else "PROXY_HTTP_PORT"
            address = ("127.0.0.1", int(settings[port_key]))
        return open_socket(address, *args, **kwargs)

    socket.create_connection = open_fixture_connection

password = secrets.token_urlsafe(26)
admin_email = "admin@sonaops.local"
developer_email = "developer@fixture.invalid"
path = "/openapi/v1/protocol"


def compose(*args, check=True, capture=False):
    return subprocess.run(
        ["docker", "compose", "-p", sys.argv[2], "--env-file", str(env),
         *compose_files, *args],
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
            urllib.request.ProxyHandler({}), urllib.request.HTTPSHandler(context=tls_context),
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
            response = self.opener.open(req, timeout=22)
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

    def login_form(self, authorize_url, email, *, secret=None, new_password=None, status=303):
        form = self.json(authorize_url).decode()
        nonce = re.search(r'name="flow" value="([A-Za-z0-9_-]+)"', form)[1]
        fields = {"flow": nonce, "email": email, "password": secret or password}
        if new_password is not None:
            page, headers = self.send(public, "/oauth/authorize", method="POST", form=fields)
            assert "Change initial password" in page.decode() and "Location" not in headers
            self.json(console, "/manage/session", status=401)
            fields.update(new_password=new_password, confirm_password=new_password)
        _, headers = self.send(public, "/oauth/authorize", status=status, method="POST", form=fields)
        return headers.get("Location")

    def login(self, origin, email, **credentials):
        _, headers = self.send(origin, "/auth/login", status=303)
        if tls_proxy:
            assert "__Host-sonaops_flow_" in headers["Set-Cookie"] and "Secure" in headers["Set-Cookie"]
        returned = self.login_form(headers["Location"], email, **credentials)
        assert returned.startswith(origin + "/auth/return?")
        _, headers = self.send(returned, status=303)
        if tls_proxy:
            assert any("__Host-sonaops_session_" in cookie and "Secure" in cookie
                       for cookie in headers.get_all("Set-Cookie"))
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


admin_password_line = re.compile(r"^[ \t]*Initial password[ \t]+([A-Za-z0-9_-]{24})[ \t]*$", re.MULTILINE)


def admin_password_from_output(output):
    passwords = admin_password_line.findall(output)
    assert len(passwords) == 1, "expected one administrator password in console output"
    return passwords[0]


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
    for ingress in (console, portal, public):
        for name in ("/readyz", "/metrics"):
            anon.json(ingress, name, status=404)
    page = anon.json(portal, "/").decode()
    asset = re.search(r'src="(/assets/[^"]+)"', page)[1]
    assert anon.json(portal, asset)
    unknown_origin = "http://127.0.0.1:" + settings["API_PORT"]
    if tls_proxy:
        # Explicit API Host on the console's port must still be rejected.
        wrong_port = "http://127.0.0.1:" + settings["CONSOLE_PORT"]
        anon.json(wrong_port, "/.well-known/openid-configuration", status=421,
                  headers={"Host": urllib.parse.urlsplit(public).netloc})
    anon.json(unknown_origin, "/", status=421, headers={"Host": "unknown.fixture.invalid"})
    anon.json(console, "/auth/bootstrap", status=404)
    anon.post(console, "/auth/bootstrap", {}, 404)
    initial_password = admin_password_from_output(sys.stdin.read())
    assert admin.login(console, admin_email, secret=initial_password, new_password=password)["role"] == "admin"
    _, headers = anon.send(console, "/auth/login", status=303)
    assert anon.login_form(headers["Location"], admin_email, secret=initial_password, status=401) is None
    assert admin.login(console, admin_email)["role"] == "admin"
    if not tls_proxy:
        session_name = "sonaops_session_sonaops-console"
        current_name = session_name + "_" + settings["CONSOLE_PORT"]
        old_port = "42185" if settings["CONSOLE_PORT"] != "42185" else "42186"
        old_port_name = session_name + "_" + old_port
        jar = next(handler.cookiejar for handler in admin.opener.handlers
                   if isinstance(handler, urllib.request.HTTPCookieProcessor))
        current = next(cookie for cookie in jar if cookie.name == current_name)
        for name in (session_name, old_port_name):
            anon.json(console, "/manage/session", status=401, headers={"Cookie": f"{name}={current.value}"})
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


def assert_request_id(body, headers):
    request_id = body["request_id"]
    parsed = UUID(request_id)
    assert parsed.version == 4 and str(parsed) == request_id
    assert headers.get_all("X-Request-ID") == [request_id]
    return request_id


def call(browser, token, *, origin=public, expected=200, variant="plain", payload=None, headers=None):
    auth = {"Authorization": "Bearer " + token, **(headers or {})}
    body, response_headers = browser.send(
        origin, path + "/" + variant + "?in=protocol", status=expected, method="POST",
        headers=auth, payload={"input": 12, "ignored": True} if payload is None else payload,
    )
    assert_request_id(body, response_headers)
    return body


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
    print("PASS empty stack, automatic admin and password change, OIDC PKCE, one-time code and invitation", flush=True)
    app, api, upstream, release, spec = add_api(admin, dev)
    credential = dev.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, basic = token_for(anon, credential)
    eventually(lambda: call(anon, token, expected=403))
    call(anon, oidc["access_token"], expected=401)
    call(anon, oidc["id_token"], expected=401)
    dev.post(portal, "/manage/portal/permissions", options(app, api), 201)
    admin.post(console, "/manage/admin/permissions", options(app, api, "granted"), 200)
    forged_id = "07070707-0707-4707-8707-070707070707"
    response = call(anon, token, headers={"X-Request-ID": forged_id})
    assert response["request_id"] != forged_id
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
    for service in ("edge", "fixture"):
        rows = compose("logs", "--no-color", "--no-log-prefix", service, capture=True).stdout
        assert request_id in rows and forged_id not in rows
    print("PASS request ID links Edge, Gateway audit, response and signed upstream request", flush=True)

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
    compose("up", "-d", "--no-deps", "--force-recreate", "--wait", "edge")
    anon.json(console, "/manage/session", status=502)
    token, basic = token_for(anon, credential)
    call(anon, token)
    compose("up", "-d", "--wait", "server")
    eventually(lambda: admin.json(console, "/manage/session"))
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
    print("PASS Edge cold start during Server outage, recovery, revocation and rollback", flush=True)
    check_edge_errors(anon)

    restart_time = datetime.now(timezone.utc).isoformat()
    compose("stop")
    compose("up", "-d", "--wait")
    assert_no_admin_password_since(restart_time)
    versions = admin.json(console, "/manage/admin/versions")
    assert any(v["id"] == release["version_id"] and v["active"] for v in versions)
    token, _ = token_for(anon, next_credential)
    call(anon, token)
    print("PASS Compose restart preserves sessions, release, permissions and credentials", flush=True)
    check_restore(release["version_id"], app["id"], api["id"])
    check_admin_account_update_and_reset(admin)


def check_admin_account_update_and_reset(admin):
    pending = Browser()
    _, headers = pending.send(console, "/auth/login", status=303)
    callback = pending.login_form(headers["Location"], admin_email)
    original_id = admin.json(console, "/manage/session")["id"]
    updated_email = "operator@fixture.invalid"
    updated_password = secrets.token_urlsafe(26)
    edit = {"email": updated_email, "current_password": password, "new_password": updated_password}
    Browser().json(console, "/auth/account", method="PATCH", payload=edit, status=401)
    admin.json(console, "/auth/account", method="PATCH", payload=dict(edit, current_password="wrong"), status=403)
    admin.json(console, "/auth/account", method="PATCH", payload=dict(edit, email=developer_email), status=409)
    admin.json(console, "/auth/account", method="PATCH", payload=edit, status=204)
    admin.json(console, "/manage/session", status=401)
    pending.send(callback, status=401)
    _, headers = admin.send(console, "/auth/login", status=303)
    assert admin.login_form(headers["Location"], admin_email, status=401) is None
    assert admin.login(console, updated_email, secret=updated_password)["id"] == original_id
    restart_time = datetime.now(timezone.utc).isoformat()
    compose("restart", "auth")
    compose("up", "-d", "--no-deps", "--wait", "auth")
    assert admin.json(console, "/manage/session")["email"] == updated_email
    assert_no_admin_password_since(restart_time)
    print("PASS administrator can change email and password, keeps their identity and invalidates old credentials", flush=True)

    _, headers = pending.send(console, "/auth/login", status=303)
    callback = pending.login_form(headers["Location"], updated_email, secret=updated_password)
    result = compose("exec", "-T", "auth", "/usr/local/bin/go-entrypoint", "sonaops",
                     "reset-admin-password", capture=True)
    temporary = admin_password_from_output(result.stdout)
    assert temporary != updated_password
    admin.json(console, "/manage/session", status=401)
    pending.send(callback, status=401)
    fresh = Browser()
    _, headers = fresh.send(console, "/auth/login", status=303)
    assert fresh.login_form(headers["Location"], updated_email, secret=updated_password, status=401) is None
    assert fresh.login(console, updated_email, secret=temporary, new_password=secrets.token_urlsafe(26))["id"] == original_id
    print("PASS admin password reset revokes sessions and unused codes and requires a password change", flush=True)


def assert_no_admin_password_since(timestamp):
    output = compose("logs", "--no-color", "--no-log-prefix", "--since", timestamp, "auth", capture=True).stdout
    assert not admin_password_line.search(output), "administrator password was printed again"


def check_edge_errors(browser):
    oversized, headers = browser.send(
        public, "/openapi/unknown", method="POST", status=413, payload={"input": "a" * (2 << 20)},
    )
    assert oversized["code"] == "PAYLOAD_TOO_LARGE"
    assert_request_id(oversized, headers)
    unavailable, headers = browser.send(public, "/metrics", status=404)
    assert unavailable["code"] == "API_NOT_FOUND"
    assert_request_id(unavailable, headers)

    compose("pause", "gateway")
    try:
        timeout, headers = browser.send(public, "/openapi/unknown", status=504)
        assert timeout["code"] == "GATEWAY_TIMEOUT"
        assert_request_id(timeout, headers)
    finally:
        compose("unpause", "gateway")

    compose("stop", "gateway")
    bad_gateway, headers = browser.send(public, "/openapi/unknown", status=502)
    assert bad_gateway["code"] == "BAD_GATEWAY"
    assert_request_id(bad_gateway, headers)
    compose("up", "-d", "--wait", "gateway")
    print("PASS Edge 404, 413, 502 and 504 use the public envelope and a matching request ID", flush=True)


def check_tls_proxy():
    admin, dev, anon, _ = setup()
    check_oidc()
    origin_url = urllib.parse.urlsplit(public)
    _, headers = anon.send("http://" + origin_url.netloc, "/openapi/unknown", status=308)
    assert headers["Location"] == public + "/openapi/unknown"
    _, headers = anon.send(public, "/.well-known/openid-configuration")
    assert headers["Strict-Transport-Security"] == "max-age=31536000"
    app, api, _, _, _ = add_api(admin, dev)
    credential = dev.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = token_for(anon, credential)
    admin.post(console, "/manage/admin/permissions", options(app, api, "granted"))
    response = eventually(lambda: call(anon, token, headers={
        "X-Real-IP": "192.0.2.90", "X-Forwarded-For": "192.0.2.90",
        "X-Forwarded-Proto": "http", "X-Forwarded-Host": "unknown.fixture.invalid",
    }))
    logs = compose("logs", "--no-color", "--no-log-prefix", "edge", capture=True).stdout
    observed = next(row.split()[0] for row in logs.splitlines() if row.endswith(response["request_id"]))
    assert observed != settings["EDGE_TRUSTED_PROXY"] and observed != "192.0.2.90"
    assert observed in compose("logs", "--no-color", "--no-log-prefix", "tls_proxy", capture=True).stdout
    segment = f"applications/{app['id']}"
    prefix = "/128" if ":" in observed else "/32"
    patch(admin, segment, {"ip_allowlist": [observed + prefix]})
    call(anon, token, headers={"X-Real-IP": "192.0.2.90"})
    patch(admin, segment, {"ip_allowlist": ["192.0.2.90/32"]})
    assert call(anon, token, expected=403, headers={
        "X-Real-IP": "192.0.2.90", "X-Forwarded-For": "192.0.2.90",
    })["code"] == "IP_NOT_ALLOWED"
    print("PASS TLS proxy, full HTTPS OIDC callback, secure cookies, route and Host isolation, trusted client IP", flush=True)


def check_restore(release_id, app_id, api_id):
    project = sys.argv[2] + "-restore"
    dump = env.parent / "restore.dump"
    base = ["docker", "compose", "-p", sys.argv[2], "--env-file", str(env),
            "-f", "compose.yaml",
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
    if tls_proxy:
        check_tls_proxy()
    else:
        main()
