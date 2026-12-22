"""Compose end-to-end checks using only a disposable, isolated protocol fixture."""

import base64
import hashlib
import http.cookiejar
import json
import os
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
from concurrent.futures import ThreadPoolExecutor
from datetime import UTC, datetime
from pathlib import Path
from threading import Barrier
from uuid import UUID, uuid4

from authz_target_acceptance import check_authz_targets
from bundle_acceptance import check_bundle_source, check_bundle_target, check_bundles
from dependency_acceptance import check_dependencies
from idempotency_acceptance import check_idempotency
from m7_auth_acceptance import check_m7_auth
from m7_schema_acceptance import check_m7_schemas
from management_acceptance import check_management
from multi_gateway_acceptance import check_multi_gateway
from sample_fixtures import api_draft, review_change_set, sample_for
from schema_bundle_acceptance import check_schema_bundle_transfer
from snapshot_acceptance import check_snapshot_integrity
from sse_acceptance import check_sse
from tenant_acceptance import check_tenant_isolation

env = Path(sys.argv[1])
settings = dict(line.split("=", 1) for line in env.read_text().splitlines())
console = settings["CONSOLE_ORIGIN"]
portal = settings["PORTAL_ORIGIN"]
public = settings["AUTH_ISSUER"]
management = settings["MANAGEMENT_ORIGIN"]
tls_proxy = "PROXY_HTTPS_PORT" in settings
compose_files = ["-f", "tests/compose.acceptance.yaml"]
tls_context = None
if tls_proxy:
    compose_files += ["-f", "tests/compose.tls.yaml"]
    tls_context = ssl.create_default_context(cafile=settings["PROXY_CERT"])
    public_hosts = {
        urllib.parse.urlsplit(origin).hostname for origin in (console, portal, public, management)
    }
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
path = "/api/v1/protocol"


def compose(*args, check=True, capture=False):
    return subprocess.run(
        ["./scripts/compose.sh", "-p", sys.argv[2], "--env-file", str(env), *compose_files, *args],
        check=check,
        capture_output=capture,
        text=True,
    )


def owned_containers(service):
    """Bind fault injection to containers in this invocation's disposable project."""
    project = sys.argv[2]
    if not (
        env.name == "settings.env"
        and env.parent.parent.resolve() == Path(".local").resolve()
        and re.fullmatch(r"acceptance\.[a-zA-Z0-9]+", env.parent.name)
        and project == "sonaops-" + env.parent.name.lower().replace(".", "-")
    ):
        raise RuntimeError("Refusing fault injection outside this acceptance project")
    ids = compose("ps", "-q", service, capture=True).stdout.split()
    if not ids:
        raise RuntimeError("Missing fault target")
    fields = '{{index .Config.Labels "com.docker.compose.project"}} {{index .Config.Labels "com.docker.compose.service"}}'
    rows = subprocess.check_output(["docker", "inspect", "--format", fields, *ids], text=True)
    if rows.splitlines() != [f"{project} {service}"] * len(ids):
        raise RuntimeError("Fault target ownership mismatch")
    return ids


def sql(statement, check=True):
    return compose(
        "exec",
        "-T",
        "postgres",
        "psql",
        "-X",
        "-v",
        "ON_ERROR_STOP=1",
        "-U",
        "sona_admin",
        "-d",
        "sonaops",
        "-Atc",
        statement,
        check=check,
        capture=True,
    )


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def explicit_request_formats(value):
    """Build explicit wire contracts from the authored HTTP fixture body declarations."""
    if isinstance(value, dict):
        if "service_method" in value and "public_response" in value:
            for key in ("public_request", "service_request"):
                request = value.setdefault(key, {})
                request.setdefault("format", "json" if request.get("body") is not None else "none")
        for child in value.values():
            explicit_request_formats(child)
    elif isinstance(value, list):
        for child in value:
            explicit_request_formats(child)


class Browser:
    def __init__(self):
        self.opener = urllib.request.build_opener(
            urllib.request.ProxyHandler({}),
            urllib.request.HTTPSHandler(context=tls_context),
            urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()),
            NoRedirect(),
        )

    def send(
        self,
        origin,
        path="",
        *,
        status=200,
        method="GET",
        payload=None,
        form=None,
        headers=None,
        timeout_seconds=22,
    ):
        data = None
        headers = dict(headers or {})
        if payload is not None:
            explicit_request_formats(payload)
            headers["Content-Type"] = "application/json"
            data = json.dumps(payload).encode()
        if form is not None:
            headers["Content-Type"] = "application/x-www-form-urlencoded"
            data = urllib.parse.urlencode(form).encode()
        if method not in {"GET", "HEAD"}:
            headers.setdefault("Origin", origin)
        req = urllib.request.Request(origin + path, data=data, method=method, headers=headers)
        try:
            response = self.opener.open(req, timeout=timeout_seconds)
        except urllib.error.HTTPError as err:
            response = err
        with response:
            raw = response.read()
            if response.status != status:
                raise AssertionError(
                    f"{method} {req.full_url.partition('?')[0]}: "
                    f"expected {status}, got {response.status}: {raw[:350]!r}"
                )
            if raw and response.headers.get_content_type() == "application/json":
                raw = json.loads(raw)
            return raw, response.headers

    def json(self, origin, path="", **kwargs):
        return self.send(origin, path, **kwargs)[0]

    def post(self, origin, path, payload, status=200):
        return self.json(origin, path, method="POST", payload=payload, status=status)

    def sign_in_fields(self, authorize_url, email, secret):
        form = self.json(authorize_url).decode()
        return dict(
            re.findall(r'name="(flow|client|page)" value="([^"]*)"', form),
            email=email,
            password=secret,
        )

    def authorization_result(self, fields, status):
        _, headers = self.send(public, "/oauth/authorize", method="POST", form=fields, status=303)
        location = headers["Location"]
        assert location.startswith("/oauth/authorize?")
        return self.send(public, location, status=status)

    def setup_password_fields(self, fields, status=200):
        page, _ = self.authorization_result(fields, status)
        if status == 200:
            assert "Create your password" in page.decode()
            assert 'name="password"' not in page.decode()
        return dict(re.findall(r'name="(flow|client|page)" value="([^"]*)"', page.decode()))

    def login_form(self, authorize_url, email, *, secret=None, new_password=None, status=303):
        fields = self.sign_in_fields(authorize_url, email, secret or password)
        if new_password is not None:
            fields = self.setup_password_fields(fields)
            callbacks = urllib.parse.parse_qs(urllib.parse.urlsplit(authorize_url).query)
            self.json(
                callbacks["redirect_uri"][0].removesuffix("/auth/return"),
                "/manage/session",
                status=401,
            )
            fields.update(new_password=new_password)
        if status != 303:
            self.authorization_result(fields, status)
            return None
        _, headers = self.send(public, "/oauth/authorize", status=303, method="POST", form=fields)
        return headers["Location"]

    def login(self, origin, email, *, page="", **credentials):
        start = "/auth/login" + ("?" + urllib.parse.urlencode({"page": page}) if page else "")
        _, headers = self.send(origin, start, status=303)
        if tls_proxy:
            assert (
                "__Host-sonaops_flow_" in headers["Set-Cookie"]
                and "Secure" in headers["Set-Cookie"]
            )
        returned = self.login_form(headers["Location"], email, **credentials)
        assert returned.startswith(origin + "/auth/return?")
        _, headers = self.send(returned, status=303)
        assert headers["Location"] == origin + "/" + ("#" + page if page else "")
        if tls_proxy:
            assert any(
                "__Host-sonaops_session_" in cookie and "Secure" in cookie
                for cookie in headers.get_all("Set-Cookie")
            )
        return self.json(origin, "/manage/session")

    def app_oauth(self, auth, path="/oauth/token", status=200, **form):
        return self.json(
            public,
            path,
            method="POST",
            form=form,
            headers={"Authorization": "Basic " + auth},
            status=status,
        )


def eventually(check, timeout=25):
    stop = time.monotonic() + timeout
    while True:
        try:
            return check()
        except AssertionError:
            if time.monotonic() >= stop:
                raise
            time.sleep(0.35)


admin_password_line = re.compile(r"^[ \t]*Password[ \t]+([A-Za-z0-9_-]{24})[ \t]*$", re.MULTILINE)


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
    empty = anon.json(public, "/api/unknown", status=404)
    assert {"code", "message", "data", "timestamp", "request_id"} <= empty.keys()
    assert empty["data"] is None and empty["timestamp"].endswith("Z")
    for obsolete in (
        "/openapi/v1/protocol/plain",
        "/apix/v1/protocol/plain",
        "/api",
        "/api/api/v1/protocol/plain",
        "/api/protocol/plain",
        "/api/v01/protocol/plain",
        "/api/v1/v2/protocol/plain",
    ):
        result, headers = anon.send(public, obsolete, status=404)
        assert result["code"] == "API_NOT_FOUND" and headers.get("Location") is None
    assert anon.json(portal, "/openapi/v1/protocol/plain", status=404)["code"] == "API_NOT_FOUND"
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
        anon.json(
            wrong_port,
            "/.well-known/openid-configuration",
            status=421,
            headers={"Host": urllib.parse.urlsplit(public).netloc},
        )
    anon.json(unknown_origin, "/", status=421, headers={"Host": "unknown.fixture.invalid"})
    anon.json(console, "/auth/bootstrap", status=404)
    anon.post(console, "/auth/bootstrap", {}, 404)
    initial_password = (
        Path(os.environ["CONFIG_DIR"], "secrets", "admin_password").read_text().rstrip("\r\n")
    )
    assert (
        admin.login(console, admin_email, secret=initial_password, page="settings")["role"]
        == "admin"
    )
    admin.json(
        console,
        "/auth/account",
        method="PATCH",
        payload={"current_password": initial_password, "new_password": password},
        status=204,
    )
    _, headers = anon.send(console, "/auth/login", status=303)
    fields = anon.sign_in_fields(headers["Location"], admin_email, initial_password)
    _, headers = anon.send(public, "/oauth/authorize", method="POST", form=fields, status=303)
    login_result = headers["Location"]
    assert login_result.startswith("/oauth/authorize?")
    assert initial_password not in login_result and admin_email not in login_result
    rejected, _ = anon.send(public, login_result, status=401)
    assert anon.send(public, login_result, status=401)[0].count(b'name="flow"') == 1
    assert b'name="flow"' in rejected
    assert b'name="flow"' not in Browser().send(public, login_result, status=400)[0]
    assert admin.login(console, admin_email)["role"] == "admin"
    if not tls_proxy:
        session_name = "sonaops_session_sonaops-console"
        current_name = session_name + "_" + settings["CONSOLE_PORT"]
        old_port = "42185" if settings["CONSOLE_PORT"] != "42185" else "42186"
        old_port_name = session_name + "_" + old_port
        jar = next(
            handler.cookiejar
            for handler in admin.opener.handlers
            if isinstance(handler, urllib.request.HTTPCookieProcessor)
        )
        current = next(cookie for cookie in jar if cookie.name == current_name)
        for name in (session_name, old_port_name):
            anon.json(
                console,
                "/manage/session",
                status=401,
                headers={"Cookie": f"{name}={current.value}"},
            )
    assert admin.json(console, "/manage/admin/apis") == {"items": []}
    assert admin.json(console, "/manage/admin/developers") == []
    dev.json(portal, "/manage/admin/settings", status=404)
    admin.json(console, "/manage/portal/settings", status=404)
    return admin, dev, anon


def provision(admin, email=developer_email, api_ids=(), *, name="Protocol Fixture", status=201):
    return admin.post(
        console,
        "/manage/admin/developers",
        {
            "name": name,
            "email": email,
            "kind": "organization",
            "note": "Isolated test",
            "api_ids": list(api_ids),
        },
        status,
    )


def developer_action(admin, owner, action, status=204, **fields):
    return admin.post(
        console,
        f"/manage/admin/developers/{owner['id']}/account",
        {"action": action, **fields},
        status,
    )


def set_grants(admin, owner, *apis):
    developer_endpoint = f"/manage/admin/developers/{owner['id']}"
    current = set(admin.json(console, developer_endpoint)["api_ids"])
    target = {api["id"] for api in apis}
    if current == target:
        return
    endpoint = developer_endpoint + "/apis"
    change = {}
    if target - current:
        change["add"] = {"api_ids": sorted(target - current)}
    if current - target:
        change["remove"] = {"api_ids": sorted(current - target)}
    preview = admin.post(console, endpoint + "/preview", change, 201)
    return admin.json(
        console,
        endpoint,
        method="PUT",
        payload={"revision": preview["revision"]},
        status=204,
    )


def app_spec(name, *apis):
    return {
        "name": name,
        "description": "",
        "ip_allowlist": [],
        "api_ids": [api["id"] for api in apis],
    }


def set_app_scope(dev, app, *apis, status=200):
    return dev.json(
        portal,
        f"/manage/portal/applications/{app['id']}",
        method="PUT",
        payload=app_spec(app["name"], *apis),
        status=status,
    )


def activate(dev, owner, new_password=password):
    identity = dev.login(
        portal, owner["email"], secret=owner["initial_password"], new_password=new_password
    )
    assert identity["role"] == "developer"
    return identity


def check_oidc():
    browser = Browser()
    verifier = secrets.token_urlsafe(40)
    challenge = (
        base64.urlsafe_b64encode(hashlib.sha256(verifier.encode()).digest()).decode().rstrip("=")
    )
    callback = portal + "/auth/return"
    nonce = secrets.token_urlsafe(32)
    state = secrets.token_urlsafe(32)
    options = {
        "client_id": "sonaops-portal",
        "redirect_uri": callback,
        "response_type": "code",
        "scope": "openid email",
        "state": state,
        "nonce": nonce,
        "code_challenge_method": "S256",
        "code_challenge": challenge,
    }
    bad_options = dict(options, redirect_uri=console + "/auth/return")
    browser.json(public, "/oauth/authorize?" + urllib.parse.urlencode(bad_options), status=400)
    returned = urllib.parse.urlsplit(
        browser.login_form(
            public + "/oauth/authorize?" + urllib.parse.urlencode(options), developer_email
        )
    )
    returned_query = urllib.parse.parse_qs(returned.query)
    assert returned_query["iss"] == [public] and returned_query["state"] == [state]
    form = {
        "client_id": "sonaops-portal",
        "redirect_uri": callback,
        "grant_type": "authorization_code",
        "code": returned_query["code"][0],
        "code_verifier": verifier,
    }
    bad = dict(form, code_verifier=secrets.token_urlsafe(40))
    assert (
        browser.json(public, "/oauth/token", method="POST", status=400, form=bad)["error"]
        == "invalid_grant"
    )
    response = browser.json(public, "/oauth/token", method="POST", form=form)
    assert (
        browser.json(public, "/oauth/token", method="POST", status=400, form=form)["error"]
        == "invalid_grant"
    )
    encoded_claims = response["id_token"].split(".")[1]
    claims = json.loads(base64.urlsafe_b64decode(encoded_claims + "=" * (-len(encoded_claims) % 4)))
    assert (
        claims["iss"] == public and claims["aud"] == ["sonaops-portal"] and claims["nonce"] == nonce
    )
    auth = {"Authorization": "Bearer " + response["access_token"]}
    assert browser.json(public, "/oauth/userinfo", headers=auth)["email"] == developer_email
    return response


def service_pool(scheme, host, port):
    return {
        "scheme": scheme,
        "nodes": [{"host": host, "port": port, "weight": 1, "role": "primary"}],
        "balance": "weighted_round_robin",
        "health_interval_ms": 10000,
        "health_timeout_ms": 2000,
        "unhealthy_threshold": 3,
        "healthy_threshold": 2,
    }


def service_draft(host="fixture", address=None):
    result = {
        "name": "Fixture",
        **service_pool("http", host, 8080),
        "description": "Protocol fixture",
        "authentication": {"type": "signed_identity"},
        "caller_identity": {"type": "signed_jwt"},
    }
    if address is not None:
        result["allow_cidrs"] = [address + "/32"]
    return result


def service_action(admin, service, action, value, status=200):
    return admin.post(console, f"/manage/admin/services/{service['id']}/{action}", value, status)


def read_service(admin, service):
    return next(
        item
        for item in admin.json(console, "/manage/admin/services")
        if item["id"] == service["id"]
    )


def published_service(admin, service):
    return read_service(admin, service)["published_config"]


def update_service(admin, service, configuration):
    edit_generation = read_service(admin, service)["edit_generation"]
    return admin.json(
        console,
        f"/manage/admin/services/{service['id']}",
        method="PUT",
        payload={**configuration, "edit_generation": edit_generation},
    )


def preview_service(admin, service, status=201):
    generation = read_service(admin, service)["draft_generation"]
    return service_action(admin, service, "preview", {"generation": generation}, status)


def apply_service(admin, service, note):
    preview = preview_service(admin, service)
    assert not preview["candidates"]
    if preview["service"]["affected_apis"]:
        path = f"/manage/admin/change-sets/{preview['id']}/regressions"
        run = admin.post(console, path, {"revision": preview["revision"]})
        assert not preview["service"]["regression"]["uncovered"]
        for _ in range(10):
            if run["status"] != "running":
                break
            run = admin.post(console, f"{path}/{run['id']}/batches", {"batch_id": str(uuid4())})
        assert run["status"] == "passed", run
    return service_action(admin, service, "apply", {"preview_id": preview["id"], "note": note})


def publish_apis(admin, apis, note):
    preview = admin.post(
        console, "/manage/admin/publish/plan", {"api_ids": [item["id"] for item in apis]}, 201
    )
    review = review_change_set(admin, console, preview)
    return admin.post(
        console,
        f"/manage/admin/change-sets/{preview['id']}/publish",
        {"revision": review["revision"], "note": note},
    )


def update_api(admin, api, spec):
    current = admin.json(console, f"/manage/admin/apis/{api['id']}")
    return admin.json(
        console,
        f"/manage/admin/apis/{api['id']}",
        method="PUT",
        payload=api_draft({**spec, "generation": current["generation"]}),
    )


def check_product_access(admin, api, service, spec):
    base = "/manage/admin"
    product = admin.post(
        console,
        base + "/products",
        {"key": "product-sharing", "name": "Product sharing", "description": ""},
        201,
    )
    group = admin.post(
        console,
        base + "/api-groups",
        {"key": "product-sharing.protocol", "name": "Protocol", "product_id": product["id"]},
        201,
    )
    sharing = f"{base}/products/{product['id']}/services/{service['id']}"
    draft = dict(spec, group_id=group["id"], path="/api/v1/product-sharing/{type}")
    admin.post(console, base + "/apis", api_draft(draft), 409)
    admin.json(console, sharing, method="PUT", status=204)
    shared_api = admin.post(console, base + "/apis", api_draft(draft), 201)
    admin.json(console, sharing, method="DELETE", status=409)
    publish_apis(admin, [shared_api], "Publish the product sharing fixture")

    consumer = provision(admin, "product-access@fixture.invalid", name="Product access")
    grants = f"{base}/developers/{consumer['id']}/apis"

    def apply_grants(change):
        preview = admin.post(console, grants + "/preview", change, 201)
        admin.json(
            console, grants, method="PUT", payload={"revision": preview["revision"]}, status=204
        )
        return preview

    initial = apply_grants({"add": {"product_ids": [product["id"]], "api_ids": [api["id"]]}})
    assert set(initial["added"]) == {api["id"], shared_api["id"]}
    later_api = admin.post(
        console,
        base + "/apis",
        api_draft(dict(draft, path="/api/v1/product-sharing-later/{type}")),
        201,
    )
    publish_apis(admin, [later_api], "Publish a later addition to the same product")
    owner = Browser()
    activate(owner, consumer)
    catalog = owner.json(portal, "/manage/portal/catalog")
    assert {item["id"] for item in catalog} == {api["id"], shared_api["id"]}
    added = apply_grants({"add": {"group_ids": [group["id"]]}})
    assert added["added"] == [later_api["id"]]
    catalog = owner.json(portal, "/manage/portal/catalog")
    entry = next(item for item in catalog if item["id"] == shared_api["id"])
    assert entry["product_id"] == product["id"] and entry["product"] == product["name"]
    assert "service_id" not in entry
    document_endpoint = "/manage/portal/openapi.json"
    filters = urllib.parse.urlencode({"product_id": product["id"], "group_id": group["id"]})
    document = owner.json(portal, document_endpoint + "?" + filters)
    assert set(document["paths"]) == {draft["path"], later_api["path"]}
    owner.json(portal, document_endpoint + "?product_id=invalid", status=400)
    app = owner.post(
        portal, "/manage/portal/applications", app_spec("Product access", shared_api), 201
    )
    removed = apply_grants({"remove": {"api_ids": [shared_api["id"]]}})
    assert removed["removed"] == [shared_api["id"]]
    applications = owner.json(portal, "/manage/portal/applications")
    assert next(item for item in applications if item["id"] == app["id"])["api_ids"] == []
    print(
        "PASS product ownership, explicit service sharing, bulk grants and application revocation",
        flush=True,
    )


def install_service_key(admin, service, credential):
    file = Path(settings["FIXTURE_KEYS_DIR"]) / str(UUID(credential["id"]))
    file.write_text(json.dumps({"secret": credential["secret"], "audience": service["identifier"]}))
    file.chmod(0o600)
    service_action(admin, service, f"credentials/{credential['id']}/activate", {}, 204)
    return file


def issue_service_key(admin, service):
    return install_service_key(
        admin, service, service_action(admin, service, "credentials", {}, 201)
    )


def parameter(kind, **options):
    return {"schema": {"type": kind}, **options}


def object_schema(properties, *required):
    return {"type": "object", "properties": properties, "required": list(required)}


def binding(target, kind, **values):
    return {"target": target, "source": {"kind": kind, **values}}


def fixture_product(admin):
    endpoint = "/manage/admin/products"
    for product in admin.json(console, endpoint):
        if product["key"] == "protocol-fixture":
            return product
    return admin.post(
        console,
        endpoint,
        {"key": "protocol-fixture", "name": "Protocol fixture", "description": ""},
        201,
    )


def add_api(
    admin,
    *,
    group_key=None,
    group_name="Protocol",
    api_key=None,
    service_identifier=None,
    service_host="fixture",
    public_path=path + "/{type}",
    publish=True,
):
    product_id = fixture_product(admin)["id"]
    group_spec = {"name": group_name, "description": "", "product_id": product_id}
    if group_key is not None:
        group_spec["key"] = group_key
    group = admin.post(console, "/manage/admin/api-groups", group_spec, 201)
    service_spec = service_draft(service_host)
    service_spec["owner_product_id"] = product_id
    if service_identifier is not None:
        service_spec.update(identifier=service_identifier, name=service_identifier)
    service = admin.post(console, "/manage/admin/services", service_spec, 201)
    diagnostic = service_action(admin, service, "test", {})
    assert diagnostic["code"] == "ok", diagnostic
    install_service_key(admin, service, service["credential"])
    apply_service(admin, service, "Apply first service configuration")
    service["owner_product_id"] = read_service(admin, service)["owner_product_id"]
    spec = {
        "name": "Protocol Echo",
        "group_id": group["id"],
        "service_id": service["id"],
        "method": "POST",
        "path": public_path,
        "service_method": "POST",
        "service_path": "/protocol/{segment}",
        "timeout_ms": 3000,
        "rate_per_minute": 100,
        "request_mode": "transform",
        "response_mode": "transform",
        "public_request": {
            "path": {"type": parameter("string", required=True)},
            "query": {"in": parameter("string", default="protocol")},
            "body_required": True,
            "body": object_schema(
                {
                    "input": {"type": "integer", "minimum": 0},
                    "flag": {"type": "boolean", "default": True},
                    "comment": {"type": ["string", "null"]},
                    "tags": {"type": "array", "items": {"type": "string"}},
                },
                "input",
            ),
        },
        "service_request": {
            "path": {"segment": parameter("string", required=True)},
            "query": {"out": parameter("string", required=True)},
            "headers": {
                "X-Api-Param-Context": parameter("string", required=True),
                "X-Api-Param-Credential": parameter("string", required=True),
            },
            "body_required": True,
            "body": object_schema(
                {
                    "value": {"type": "integer"},
                    "flag": {"type": "boolean"},
                    "comment": {"type": ["string", "null"]},
                    "tags": {"type": "array", "items": {"type": "string"}},
                    "provider": {"type": "string"},
                },
                "value",
                "flag",
                "provider",
            ),
        },
        "bindings": [
            binding("path.segment", "public", ref="path.type"),
            binding("query.out", "public", ref="query.in"),
            binding("body.value", "public", ref="body.input"),
            binding("body.flag", "public", ref="body.flag"),
            binding("body.comment", "public", ref="body.comment"),
            binding("body.tags", "public", ref="body.tags"),
            binding("body.provider", "fixed", value="internal-fixture-value"),
            binding("header.X-Api-Param-Context", "context", ref="application_id"),
            binding("header.X-Api-Param-Credential", "credential", ref="service_identity"),
        ],
        "public_response": {
            "mode": "single",
            "format": "json",
            "status": 200,
            "schema": object_schema(
                {
                    "type": {"type": "string"},
                    "value": {"type": "integer"},
                    "query": {"type": "string"},
                    "application": {"type": "string"},
                    "developer": {"type": "string"},
                    "flag": {"type": "boolean"},
                    "comment": {"type": ["string", "null"]},
                    "tags": {"type": "array", "items": {"type": "string"}},
                    "items": {
                        "type": "array",
                        "items": object_schema({"label": {"type": "string"}}, "label"),
                    },
                },
                "type",
                "value",
                "query",
                "application",
                "developer",
                "flag",
                "items",
            ),
            "mapping": {
                "from": "result",
                "properties": {
                    **{
                        key: {"from": key}
                        for key in (
                            "type",
                            "value",
                            "query",
                            "application",
                            "developer",
                            "flag",
                            "comment",
                        )
                    },
                    "tags": {"from": "tags", "items": {}},
                    "items": {
                        "from": "items",
                        "items": {"properties": {"label": {"from": "name"}}},
                    },
                },
            },
        },
        "outcome": {
            "success_statuses": [200],
            "success": {"path": "ok", "equals": True},
            "errors": [
                {
                    "service_status": 409,
                    "status": 422,
                    "code": "FIXTURE_CONFLICT",
                    "message": "Conflict",
                },
                {
                    "service_status": 200,
                    "business": {"path": "error.code", "equals": "business-conflict"},
                    "status": 422,
                    "code": "FIXTURE_BUSINESS_CONFLICT",
                    "message": "Business conflict",
                },
            ],
        },
    }
    if api_key is not None:
        spec["key"] = api_key
    api = admin.post(console, "/manage/admin/apis", api_draft(spec), 201)
    release = publish_apis(admin, [api], "Initial protocol release") if publish else None
    return api, service, release, spec


def assert_request_id(body, headers):
    request_id = body["request_id"]
    parsed = UUID(request_id)
    assert parsed.version == 4 and str(parsed) == request_id
    assert headers.get_all("X-Request-ID") == [request_id]
    return request_id


def call(
    browser,
    token,
    *,
    origin=public,
    expected=200,
    variant="plain",
    payload=None,
    headers=None,
    query="?in=protocol",
):
    auth = {"Authorization": "Bearer " + token, **(headers or {})}
    body, response_headers = browser.send(
        origin,
        path + "/" + variant + query,
        status=expected,
        method="POST",
        headers=auth,
        payload={"input": 12} if payload is None else payload,
    )
    assert_request_id(body, response_headers)
    return body


def token_for(browser, credential, expires_in=300):
    raw = f"{credential['app_key']}:{credential['app_secret']}".encode()
    basic = base64.b64encode(raw).decode()
    result = browser.app_oauth(basic, grant_type="client_credentials")
    assert result["token_type"] == "Bearer" and result["expires_in"] == expires_in
    return result["access_token"], basic


def patch(admin, segment, value):
    admin.json(
        console,
        "/manage/admin/" + segment,
        method="PATCH",
        payload=value,
        status=200 if segment.startswith("applications/") else 204,
    )


def main():
    admin, dev, anon = setup()
    api, service, release, spec = add_api(admin)
    owner = provision(admin, api_ids=[api["id"]])
    assert "initial_password" not in admin.json(console, f"/manage/admin/developers/{owner['id']}")
    provision(admin, name="Duplicate Developer", status=409)
    assert sql("SELECT count(*) FROM management.developers").stdout.strip() == "1"
    activate(dev, owner)
    oidc = check_oidc()
    other = Browser()
    no_grants = provision(admin, "empty@fixture.invalid", name="Empty grants")
    activate(other, no_grants)
    assert other.json(portal, "/manage/portal/catalog") == []
    other.json(portal, f"/manage/portal/catalog/{api['id']}/openapi.json", status=404)
    other.post(portal, "/manage/portal/applications", app_spec("Overscoped app", api), 409)
    doc = dev.json(portal, f"/manage/portal/catalog/{api['id']}/openapi.json")
    assert spec["path"] in doc["paths"] and doc["servers"][0]["url"] == public
    assert doc["openapi"].startswith("3.2.")
    public_data = dev.json(portal, "/manage/portal/catalog")
    for hidden in (
        "service_request",
        "service_identity",
        "internal-fixture-value",
        "X-Api-Param-Context",
        "business-conflict",
    ):
        assert hidden not in json.dumps(doc) and hidden not in json.dumps(public_data), hidden
    draft_target = f"/manage/admin/apis/{api['id']}/test"
    test_input = {"path": {"type": "plain"}, "body": {"input": 12, "flag": False}}
    fixture_data = {
        "ok": True,
        "result": {
            "type": "plain",
            "value": 12,
            "query": "protocol",
            "application": "00000000-0000-4000-8000-000000000001",
            "developer": "00000000-0000-4000-8000-000000000002",
            "flag": False,
            "items": [{"name": "listed", "sensitive": "rotated value"}],
        },
        "private": "raw debug fixture",
    }
    test_route = {
        "mode": "simulate",
        **test_input,
        "service_status": 200,
        "service_body": fixture_data,
    }
    sim = admin.post(console, draft_target, test_route, 200)
    live = admin.post(
        console, draft_target, {"mode": "live", **test_input, "confirm_live": True}, 200
    )
    assert sim["response"] == live["response"], (sim, live)
    assert sim["service_request"]["body"]["flag"] is False
    assert live["response"]["data"]["items"] == [{"label": "listed"}]
    assert "rotated value" not in json.dumps(live) and "raw debug fixture" not in json.dumps(live)
    other.post(portal, draft_target, test_route, 404)
    print(
        "PASS OpenAPI 3.2 and catalog projection, admin simulation/live parity and redacted test output",
        flush=True,
    )
    print(
        "PASS direct account with initial grants, empty grants, duplicate atomicity, password change and OIDC PKCE",
        flush=True,
    )

    app = dev.post(portal, "/manage/portal/applications", app_spec("Protocol Client", api), 201)
    second_app = dev.post(portal, "/manage/portal/applications", app_spec("Isolated Client"), 201)
    other.json(
        portal,
        f"/manage/portal/applications/{app['id']}",
        method="PUT",
        payload=app_spec("Cross owner"),
        status=404,
    )
    credential = dev.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    second_app_credential = dev.post(portal, f"/auth/apps/{second_app['id']}/credentials", {}, 201)
    token, basic = token_for(anon, credential)
    assert dev.json(portal, f"/auth/apps/{app['id']}/credentials")[0]["last_issued_at"]
    assert (
        dev.json(portal, f"/auth/apps/{second_app['id']}/credentials")[0]["last_issued_at"] is None
    )
    check_management(admin, anon, console, management, public, portal, api, spec, token)
    second_token, _ = token_for(anon, second_app_credential)
    eventually(lambda: call(anon, second_token, expected=403))
    call(anon, oidc["access_token"], expected=401)
    call(anon, oidc["id_token"], expected=401)
    forged_id = "07070707-0707-4707-8707-070707070707"
    response = call(anon, token, headers={"X-Request-ID": forged_id})
    assert response["request_id"] != forged_id
    assert response["data"] == {
        "type": "plain",
        "value": 12,
        "query": "protocol",
        "application": app["id"],
        "developer": owner["id"],
        "flag": True,
        "items": [{"label": "listed"}],
    }
    assert call(dev, token, origin=portal)["data"] == response["data"]
    call(anon, token, origin=portal, expected=401)
    call(other, token, origin=portal, expected=403)
    assert call(anon, token, expected=422, variant="conflict")["code"] == "FIXTURE_CONFLICT"
    assert call(anon, token, expected=400, payload={"input": "invalid"})["data"] is None
    rejected = call(anon, token, expected=422, variant="business")
    assert rejected["code"] == "FIXTURE_BUSINESS_CONFLICT"
    for malformed_write in ("drift", "unrecognized"):
        unknown = call(anon, token, expected=504, variant=malformed_write)
        assert unknown["code"] == "OUTCOME_UNKNOWN" and unknown["data"] is None, unknown
    zero = call(
        anon, token, payload={"input": 0, "flag": False, "comment": "", "tags": []}, query=""
    )["data"]
    assert (
        zero["value"] == 0
        and zero["flag"] is False
        and zero["comment"] == ""
        and zero["tags"] == []
    )
    assert call(anon, token, payload={"input": 1, "comment": None})["data"]["comment"] is None
    assert "comment" not in call(anon, token)["data"]
    for bad in (
        {"input": 12, "provider": "overridden"},
        {"input": None},
        {"input": 1, "tags": [{"unknown": True}]},
    ):
        call(anon, token, expected=400, payload=bad)
    call(anon, token, expected=400, query="?in=one&in=two")
    call(anon, token, expected=400, headers={"X-Api-Param-Context": "forged"})
    assert (
        call(anon, token, headers={"X-Forwarded-For": "192.0.2.110", "X-Developer-Id": "forged"})[
            "data"
        ]["developer"]
        == owner["id"]
    )
    print(
        "PASS /api boundary, typed defaults and zero values, restricted inputs, business errors and nested safe output",
        flush=True,
    )

    request_id = response["request_id"]

    def check_log():
        endpoint = "/manage/portal/logs?"
        calls = dev.json(portal, endpoint + urllib.parse.urlencode({"request_id": request_id}))
        assert len(calls) == 1 and calls[0]["status"] == 200
        entry = calls[0]
        assert entry["protocol"] == "http" and entry["response_format"] == "json"
        assert entry["result_group"] == "success" and "service_observation" not in entry
        filters = {
            "application_id": app["id"],
            "api_id": api["id"],
            "request_id": request_id,
            "protocol": "http",
            "result_group": "success",
            "outcome": entry["outcome"],
            "termination_reason": entry["termination_reason"],
            "min_latency_ms": entry["latency_ms"],
            "from": entry["occurred_at"],
        }
        assert dev.json(portal, endpoint + urllib.parse.urlencode(filters)) == calls
        filters["result_group"] = "unsuccessful"
        assert dev.json(portal, endpoint + urllib.parse.urlencode(filters)) == []
        rejected_filter = {
            "request_id": rejected["request_id"],
            "result_group": "rejected",
            "termination_reason": "business_rejected",
        }
        business_log = dev.json(portal, endpoint + urllib.parse.urlencode(rejected_filter))
        assert len(business_log) == 1 and business_log[0]["status"] == 422
        assert other.json(portal, endpoint + urllib.parse.urlencode(rejected_filter)) == []
        assert entry["app_name"] == app["name"]
        assert entry["api_name"] == api["name"] and entry["api_path"] == api["path"]
        query = {"application": entry["app_name"], "api": entry["api_path"], "limit": 2}
        first = dev.json(portal, endpoint + urllib.parse.urlencode(query))
        assert len(first) == 2
        query["before"] = first[0]["cursor"]
        second = dev.json(portal, endpoint + urllib.parse.urlencode(query))
        assert second and second[0]["cursor"] == first[1]["cursor"]
        assert first[0]["cursor"] not in {item["cursor"] for item in second}
        assert dev.json(portal, endpoint + "before=invalid", status=400)

    eventually(check_log)
    for container_service in ("edge", "fixture"):
        rows = compose(
            "logs", "--no-color", "--no-log-prefix", container_service, capture=True
        ).stdout
        assert request_id in rows and forged_id not in rows
    print(
        "PASS request ID links Edge, Gateway audit, response and signed service request",
        flush=True,
    )
    check_operating_settings(admin, other, anon, credential, token)

    added = admin.post(
        console,
        "/manage/admin/apis",
        api_draft(dict(spec, name="New API", path="/api/v1/new/{type}")),
        201,
    )
    publish_apis(admin, [added], "Publish another API")
    dev.json(portal, f"/manage/portal/catalog/{added['id']}/openapi.json", status=404)
    set_grants(admin, owner, api, added)
    assert added["id"] not in next(
        item["api_ids"]
        for item in dev.json(portal, "/manage/portal/applications")
        if item["id"] == app["id"]
    )
    set_grants(admin, owner, api)
    # Check the destination switch on two published references to the same service.
    set_grants(admin, owner, api, added)
    set_app_scope(dev, app, api, added)
    updated = dict(spec, description="Second durable revision")
    update_api(admin, api, updated)
    ids_before = compose("ps", "-q", "gateway", "server", capture=True).stdout
    denied_destination = service_draft("127.0.0.1")
    update_service(admin, service, denied_destination)
    assert service_action(admin, service, "test", {})["code"] == "egress_denied"
    assert preview_service(admin, service, 200)["service"]["probe"]["code"] == "egress_denied"
    call(anon, token)

    update_service(admin, service, service_draft("postgres"))
    assert service_action(admin, service, "test", {})["code"] == "egress_denied"
    update_service(admin, service, service_draft("fixture-secondary", settings["FIXTURE_IP"]))
    assert service_action(admin, service, "test", {})["code"] == "egress_denied"
    update_service(
        admin, service, service_draft("fixture-secondary", settings["FIXTURE_SECONDARY_IP"])
    )
    diagnostic = service_action(admin, service, "test", {})
    assert diagnostic["code"] == "ok", diagnostic
    missing = preview_service(admin, service)
    assert len(missing["service"]["regression"]["uncovered"]) == 2
    service_action(admin, service, "apply", {"preview_id": missing["id"], "note": ""}, 409)
    for item in (api, added):
        case = sample_for({"api_id": item["id"], "definition": spec})
        admin.json(
            console,
            f"/manage/admin/apis/{item['id']}/test-cases/regression",
            method="PUT",
            payload={"generation": 0, "definition": case["source"]["definition"]},
        )
    second = apply_service(admin, service, "Change service address for all published references")
    assert second["generation"] > release["generation"]
    published = sql(f"""SELECT route->>'description' FROM gateway.versions,
      jsonb_array_elements(snapshot->'payload'->'routes') route
      WHERE id={int(second["version_id"])} AND route->>'id'='{UUID(api["id"])}'""").stdout.strip()
    assert published != updated["description"]

    def wait_for_destination(service, second_api=False):
        if second_api:
            response, _ = anon.send(
                public,
                added["path"].replace("{type}", "plain") + "?in=second-api",
                method="POST",
                payload={"input": 12},
                headers={"Authorization": "Bearer " + token},
            )
        else:
            response = call(anon, token)
        logs = compose("logs", "--no-color", "--no-log-prefix", service, capture=True).stdout
        assert response["request_id"] in logs

    # Both API routes resolve the same service ID after the atomic switch.
    eventually(lambda: wait_for_destination("fixture-secondary"))
    eventually(lambda: wait_for_destination("fixture-secondary", second_api=True))
    active_key = issue_service_key(admin, service)
    eventually(lambda: wait_for_destination("fixture-secondary"))
    eventually(lambda: wait_for_destination("fixture-secondary", second_api=True))
    for file in active_key.parent.iterdir():
        if (
            file != active_key
            and json.loads(file.read_text()).get("audience") == service["identifier"]
        ):
            file.unlink()
    call(anon, token)
    wait_for_destination("fixture-secondary", second_api=True)
    patch(admin, f"services/{service['id']}", {"enabled": False})
    anon.send(
        public,
        added["path"].replace("{type}", "plain"),
        method="POST",
        payload={"input": 12},
        headers={"Authorization": "Bearer " + token},
        status=403,
    )
    call(anon, token, expected=403)
    patch(admin, f"services/{service['id']}", {"enabled": True})
    eventually(lambda: wait_for_destination("fixture-secondary"))
    eventually(lambda: wait_for_destination("fixture-secondary", second_api=True))
    set_grants(admin, owner, api)
    assert ids_before == compose("ps", "-q", "gateway", "server", capture=True).stdout
    print(
        "PASS egress denial, scoped release, live destination change and signing key rotation",
        flush=True,
    )

    check_authz_targets(
        a=sys.modules[__name__], admin=admin, base_api=api, service=service, spec=spec
    )
    check_m7_auth(sys.modules[__name__], admin, api, service, spec)

    for segment in (
        f"applications/{app['id']}",
        f"apis/{api['id']}",
        f"services/{service['id']}",
    ):
        patch(admin, segment, {"enabled": False})
        call(anon, token, expected=403)
        patch(admin, segment, {"enabled": True})
        call(anon, token)
    check_developer_account(admin, dev, anon, owner, credential, token)
    patch(admin, f"developers/{owner['id']}", {"enabled": False})
    dev.json(portal, "/manage/session", status=401)
    assert (
        anon.app_oauth(basic, status=401, grant_type="client_credentials")["error"]
        == "invalid_client"
    )
    call(anon, token, expected=403)
    patch(admin, f"developers/{owner['id']}", {"enabled": True})
    dev.json(portal, "/manage/session", status=401)
    dev.login(portal, developer_email)
    call(anon, token)
    denied = sql("SET ROLE sona_gateway; SELECT enabled FROM management.applications", check=False)
    assert denied.returncode and "permission denied" in denied.stderr
    denied = sql("SET ROLE sona_server; SELECT password_hash FROM auth.accounts", check=False)
    assert denied.returncode and "permission denied" in denied.stderr
    denied = sql("SET ROLE sona_auth; UPDATE gateway.active SET generation=9", check=False)
    assert denied.returncode and "permission denied" in denied.stderr
    for role in ("sona_gateway", "sona_auth", "sona_server"):
        denied = sql(
            f"SET ROLE {role}; SELECT ciphertext FROM management.service_credentials", check=False
        )
        assert denied.returncode and "permission denied" in denied.stderr
    print(
        "PASS published API, direct grants, application isolation, signed service identity, projection, errors and database boundaries",
        flush=True,
    )

    compose("stop", "server")
    compose("up", "-d", "--no-deps", "--force-recreate", "--wait", "edge")
    anon.json(console, "/manage/session", status=502)
    token, basic = token_for(anon, credential)
    call(anon, token)
    compose("up", "-d", "--no-deps", "--force-recreate", "--wait", "gateway")
    token, basic = token_for(anon, credential)
    call(anon, token)
    compose("up", "-d", "--wait", "server")
    eventually(lambda: admin.json(console, "/manage/session"))
    update_api(admin, api, updated)
    amended = publish_apis(admin, [api], "Publish the compatible API revision before restoration")
    set_grants(admin, owner)
    dev.json(portal, f"/manage/portal/catalog/{api['id']}/openapi.json", status=404)
    call(dev, token, origin=portal, expected=403)
    call(anon, token, expected=403)
    active_id = next(
        row["id"] for row in admin.json(console, "/manage/admin/versions") if row["active"]
    )
    admin.post(console, f"/manage/admin/versions/{active_id}/plan", {}, 409)
    preview = admin.post(console, f"/manage/admin/versions/{release['version_id']}/plan", {}, 201)
    assert not preview["removed"] and not preview["added"], preview
    assert {item["id"] for item in preview["changed"]} == {api["id"]}, preview
    reviewed = review_change_set(admin, console, preview)
    rolled_back = admin.post(
        console,
        f"/manage/admin/change-sets/{preview['id']}/publish",
        {"revision": reviewed["revision"], "note": "Restore the base API revision"},
    )
    assert (
        rolled_back["version_id"] > amended["version_id"]
        and rolled_back["generation"] > amended["generation"]
    )
    call(anon, token, expected=403)
    set_grants(admin, owner, api)
    call(anon, token, expected=403)
    set_app_scope(dev, app, api)
    call(anon, token)
    eventually(lambda: wait_for_destination("fixture-secondary"))
    check_snapshot_integrity(
        sql,
        compose,
        call,
        anon,
        token,
        rolled_back["version_id"],
        lambda: admin.json(console, "/manage/admin/gateway-status"),
        lambda: token_for(anon, credential),
    )
    anon.app_oauth(basic, path="/oauth/revoke", token=token)
    call(anon, token, expected=403)
    previous, _ = token_for(anon, credential)
    next_credential = dev.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    replacement, _ = token_for(anon, next_credential)
    call(anon, replacement)
    dev.json(
        portal,
        f"/auth/apps/{app['id']}/credentials/{credential['credential_id']}",
        method="DELETE",
        status=204,
    )
    call(anon, previous, expected=403)
    assert (
        anon.app_oauth(basic, status=401, grant_type="client_credentials")["error"]
        == "invalid_client"
    )
    print(
        "PASS Edge cold start during Server outage, recovery, revocation and rollback", flush=True
    )
    check_edge_errors(anon)

    restart_time = datetime.now(UTC).isoformat()
    compose("stop")
    compose("up", "-d", "--wait")
    assert_no_admin_password_since(restart_time)
    versions = admin.json(console, "/manage/admin/versions")
    assert any(v["id"] == rolled_back["version_id"] and v["active"] for v in versions)
    token, _ = token_for(anon, next_credential)
    call(anon, token)
    print(
        "PASS Compose restart preserves sessions, release, permissions and credentials", flush=True
    )
    check_restore(rolled_back["version_id"], app["id"], api["id"])
    check_m7_schemas(sys.modules[__name__], admin, api, service, spec)
    check_bundles(admin, console, api, spec, release, sql)
    check_tenant_isolation(a=sys.modules[__name__], admin=admin, base_api=api, service=service)
    check_sse(a=sys.modules[__name__], admin=admin, base_api=api, service=service)
    check_idempotency(a=sys.modules[__name__], admin=admin, base_api=api, service=service)
    check_dependencies(a=sys.modules[__name__], admin=admin, base_api=api, service=service)
    check_product_access(admin, api, service, spec)
    check_admin_account_update_and_reset(admin)


def check_operating_settings(admin, dev, anon, credential, previous_token):
    endpoint = "/manage/admin/settings"
    original = admin.json(console, endpoint)
    updated = dict(
        original,
        title="Protocol Open API",
        support_email="help@fixture.invalid",
        token_seconds=900,
        session_minutes=45,
        default_rate_per_minute=31,
    )
    status_before = admin.json(console, "/manage/admin/gateway-status")["desired_generation"]
    admin.json(
        console, endpoint, method="PATCH", payload=dict(updated, token_seconds=901), status=400
    )
    assert (
        admin.json(console, "/manage/admin/gateway-status")["desired_generation"] == status_before
    )
    assert admin.json(console, endpoint, method="PATCH", payload=updated) == updated
    assert anon.json(portal, "/platform") == {
        "title": updated["title"],
        "support_email": updated["support_email"],
    }
    assert anon.json(console, "/platform") == anon.json(portal, "/platform")
    new_token, _ = eventually(lambda: token_for(anon, credential, expires_in=900))
    call(anon, new_token)
    call(anon, previous_token)
    dev.login(portal, "empty@fixture.invalid")
    assert (
        sql("""SELECT count(*) FROM auth.sessions WHERE client_id='sonaops-portal'
      AND extract(epoch FROM expires_at-now()) BETWEEN 2600 AND 2700""").stdout.strip()
        != "0"
    )
    admin.json(console, endpoint, method="PATCH", payload=original)
    eventually(lambda: token_for(anon, credential))
    call(anon, new_token)
    print(
        "PASS settings validation, live branding, new session and token lifetimes, existing JWTs remain valid",
        flush=True,
    )


def check_developer_account(admin, dev, anon, owner, credential, token):
    developer_action(admin, owner, "set_enabled", enabled=False)
    dev.json(portal, "/manage/session", status=401)
    call(anon, token)
    token_for(anon, credential)
    developer_action(admin, owner, "set_enabled", enabled=True)
    dev.json(portal, "/manage/session", status=401)
    dev.login(portal, developer_email)

    pending = Browser()
    _, headers = pending.send(portal, "/auth/login", status=303)
    callback = pending.login_form(headers["Location"], developer_email)
    developer_action(admin, owner, "revoke_sessions")
    dev.json(portal, "/manage/session", status=401)
    pending.send(callback, status=401)
    call(anon, token)

    temporary = developer_action(admin, owner, "reset_password", 200)
    sql(f"""UPDATE auth.accounts SET temporary_password_expires_at=now()-interval '1 hour'
            WHERE developer_id='{UUID(owner["id"])}'""")
    _, headers = pending.send(portal, "/auth/login", status=303)
    fields = pending.sign_in_fields(
        headers["Location"], developer_email, temporary["initial_password"]
    )
    expired, _ = pending.authorization_result(fields, 401)
    assert b"Your temporary password expired." in expired
    next_password = developer_action(admin, owner, "reset_password", 200)
    assert temporary["initial_password"] != next_password["initial_password"]

    start_change = Barrier(2, timeout=10)

    def change():
        browser = Browser()
        _, headers = browser.send(portal, "/auth/login", status=303)
        url = headers["Location"]
        fields = browser.sign_in_fields(url, developer_email, next_password["initial_password"])
        fields = browser.setup_password_fields(fields)
        fields.update(new_password=password)
        start_change.wait()
        encoded = urllib.parse.urlencode(fields).encode()
        req = urllib.request.Request(
            public + "/oauth/authorize",
            data=encoded,
            headers={"Content-Type": "application/x-www-form-urlencoded", "Origin": public},
        )
        try:
            response = browser.opener.open(req, timeout=20)
        except urllib.error.HTTPError as err:
            response = err
        with response:
            return response.status, response.headers.get("Location")

    # Both requests carry the same valid initial credential and distinct OIDC flows.
    with ThreadPoolExecutor(max_workers=2) as executor:
        outcomes = list(executor.map(lambda _: change(), range(2)))
    successful = [
        location
        for status, location in outcomes
        if status == 303 and location and "/auth/return?" in location
    ]
    assert len(successful) == 1, [status for status, _ in outcomes]
    dev.login(portal, developer_email)
    token_for(anon, credential)
    call(anon, token)
    print(
        "PASS account-only suspension, session revocation, expired temporary credential and atomic concurrent password change",
        flush=True,
    )


def check_admin_account_update_and_reset(admin):
    pending = Browser()
    _, headers = pending.send(console, "/auth/login", status=303)
    callback = pending.login_form(headers["Location"], admin_email)
    original_id = admin.json(console, "/manage/session")["id"]
    updated_email = "operator@fixture.invalid"
    updated_password = secrets.token_urlsafe(26)
    edit = {"email": updated_email, "current_password": password, "new_password": updated_password}
    Browser().json(console, "/auth/account", method="PATCH", payload=edit, status=401)
    admin.json(
        console,
        "/auth/account",
        method="PATCH",
        payload=dict(edit, current_password="wrong"),
        status=403,
    )
    admin.json(
        console,
        "/auth/account",
        method="PATCH",
        payload=dict(edit, email=developer_email),
        status=409,
    )
    admin.json(console, "/auth/account", method="PATCH", payload=edit, status=204)
    admin.json(console, "/manage/session", status=401)
    pending.send(callback, status=401)
    _, headers = admin.send(console, "/auth/login", status=303)
    assert admin.login_form(headers["Location"], admin_email, status=401) is None
    assert admin.login(console, updated_email, secret=updated_password)["id"] == original_id
    restart_time = datetime.now(UTC).isoformat()
    compose("restart", "auth")
    compose("up", "-d", "--no-deps", "--wait", "auth")
    assert admin.json(console, "/manage/session")["email"] == updated_email
    assert_no_admin_password_since(restart_time)
    print(
        "PASS administrator can change email and password, keeps their identity and invalidates old credentials",
        flush=True,
    )

    _, headers = pending.send(console, "/auth/login", status=303)
    callback = pending.login_form(headers["Location"], updated_email, secret=updated_password)
    result = compose(
        "exec",
        "-T",
        "auth",
        "/usr/local/bin/go-entrypoint",
        "sonaops",
        "reset-admin-password",
        capture=True,
    )
    temporary = admin_password_from_output(result.stdout)
    assert temporary != updated_password
    admin.json(console, "/manage/session", status=401)
    pending.send(callback, status=401)
    fresh = Browser()
    _, headers = fresh.send(console, "/auth/login", status=303)
    assert (
        fresh.login_form(headers["Location"], updated_email, secret=updated_password, status=401)
        is None
    )
    assert fresh.login(console, updated_email, secret=temporary)["id"] == original_id
    print(
        "PASS admin password reset revokes sessions and unused codes and allows immediate sign-in",
        flush=True,
    )


def assert_no_admin_password_since(timestamp):
    output = compose(
        "logs", "--no-color", "--no-log-prefix", "--since", timestamp, "auth", capture=True
    ).stdout
    assert not admin_password_line.search(output), "administrator password was printed again"


def check_edge_errors(browser):
    oversized, headers = browser.send(
        public,
        "/api/unknown",
        method="POST",
        status=413,
        payload={"input": "edge-size-probe"},
        headers={"Content-Length": str((1 << 30) + 1)},
    )
    assert oversized["code"] == "PAYLOAD_TOO_LARGE"
    assert_request_id(oversized, headers)
    unavailable, headers = browser.send(public, "/metrics", status=404)
    assert unavailable["code"] == "API_NOT_FOUND"
    assert_request_id(unavailable, headers)
    private, headers = browser.send(public, "/internal/services/status", status=404)
    assert private["code"] == "API_NOT_FOUND"
    assert_request_id(private, headers)

    compose("pause", "gateway")
    try:
        timeout, headers = browser.send(public, "/api/unknown", status=504, timeout_seconds=75)
        assert timeout["code"] == "GATEWAY_TIMEOUT"
        assert_request_id(timeout, headers)
    finally:
        compose("unpause", "gateway")

    compose("stop", "gateway")

    def check_stopped_gateway(origin):
        bad_gateway, headers = browser.send(origin, "/api/unknown", status=502, timeout_seconds=5)
        assert bad_gateway["code"] == "BAD_GATEWAY"
        assert_request_id(bad_gateway, headers)

    # A request can still reach a previous worker while Edge refreshes its targets.
    eventually(lambda: check_stopped_gateway(public), timeout=10)
    check_stopped_gateway(portal)
    compose("up", "-d", "--wait", "gateway")

    def check_restored_gateway():
        missing, headers = browser.send(public, "/api/unknown", status=404, timeout_seconds=5)
        assert missing["code"] == "API_NOT_FOUND"
        assert_request_id(missing, headers)

    eventually(check_restored_gateway, timeout=10)
    print(
        "PASS Edge 404, 413, 502 and 504 use the public envelope and a matching request ID",
        flush=True,
    )


def check_tls_proxy():
    admin, dev, anon = setup()
    origin_url = urllib.parse.urlsplit(public)
    _, headers = anon.send("http://" + origin_url.netloc, "/api/unknown", status=308)
    assert headers["Location"] == public + "/api/unknown"
    _, headers = anon.send(public, "/.well-known/openid-configuration")
    assert headers["Strict-Transport-Security"] == "max-age=31536000"
    api, service, _, spec = add_api(admin)
    check_tenant_isolation(a=sys.modules[__name__], admin=admin, base_api=api, service=service)
    check_sse(a=sys.modules[__name__], admin=admin, base_api=api, service=service)
    check_idempotency(a=sys.modules[__name__], admin=admin, base_api=api, service=service)
    check_dependencies(a=sys.modules[__name__], admin=admin, base_api=api, service=service)
    # The preceding load test publishes its declared rate budget. Management
    # no-op checks must compare against that current reviewed contract.
    current = admin.json(console, f"/manage/admin/apis/{api['id']}")
    spec = {key: current[key] for key in spec}
    owner = provision(admin, api_ids=[api["id"]])
    activate(dev, owner)
    check_oidc()
    app = dev.post(portal, "/manage/portal/applications", app_spec("Protocol Client", api), 201)
    credential = dev.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = token_for(anon, credential)
    check_authz_targets(
        a=sys.modules[__name__], admin=admin, base_api=api, service=service, spec=spec
    )
    check_m7_auth(sys.modules[__name__], admin, api, service, spec)
    check_m7_schemas(sys.modules[__name__], admin, api, service, spec)
    response = eventually(
        lambda: call(
            anon,
            token,
            headers={
                "X-Real-IP": "192.0.2.90",
                "X-Forwarded-For": "192.0.2.90",
                "X-Forwarded-Proto": "http",
                "X-Forwarded-Host": "unknown.fixture.invalid",
            },
        )
    )
    logs = compose("logs", "--no-color", "--no-log-prefix", "edge", capture=True).stdout
    observed = next(
        row.split()[0] for row in logs.splitlines() if row.endswith(response["request_id"])
    )
    assert observed != settings["EDGE_TRUSTED_PROXY"] and observed != "192.0.2.90"
    assert (
        observed
        in compose("logs", "--no-color", "--no-log-prefix", "tls_proxy", capture=True).stdout
    )
    segment = f"applications/{app['id']}"
    prefix = "/128" if ":" in observed else "/32"
    patch(admin, segment, {"ip_allowlist": [observed + prefix]})
    call(anon, token, headers={"X-Real-IP": "192.0.2.90"})
    patch(admin, segment, {"ip_allowlist": ["192.0.2.90/32"]})
    assert (
        call(
            anon,
            token,
            expected=403,
            headers={
                "X-Real-IP": "192.0.2.90",
                "X-Forwarded-For": "192.0.2.90",
            },
        )["code"]
        == "IP_NOT_ALLOWED"
    )
    print(
        "PASS TLS proxy, full HTTPS OIDC callback, secure cookies, route and Host isolation, trusted client IP",
        flush=True,
    )


def check_restore(release_id, app_id, api_id):
    project = sys.argv[2] + "-restore"
    dump = env.parent / "restore.dump"
    base = ["./scripts/compose.sh", "-p", sys.argv[2], "--env-file", str(env), *compose_files]
    restore = ["./scripts/compose.sh", "-p", project, "--env-file", str(env)]
    with dump.open("wb") as file:
        subprocess.run(
            [*base, "exec", "-T", "postgres", "pg_dump", "-U", "sona_admin", "-Fc", "sonaops"],
            stdout=file,
            check=True,
        )

    subprocess.run([*restore, "up", "-d", "--wait", "postgres"], check=True)
    with dump.open("rb") as file:
        subprocess.run(
            [
                *restore,
                "exec",
                "-T",
                "postgres",
                "pg_restore",
                "-U",
                "sona_admin",
                "-d",
                "sonaops",
                "--exit-on-error",
                "--single-transaction",
            ],
            stdin=file,
            check=True,
        )
    predicates = f"""
SELECT a.version_id = {release_id}
  AND EXISTS (SELECT 1 FROM management.application_apis p
    WHERE p.application_id = '{app_id}' AND p.api_id = '{api_id}')
  AND EXISTS (SELECT 1 FROM auth.accounts WHERE role = 'admin')
  AND EXISTS (SELECT 1 FROM auth.credentials
    WHERE application_id = '{app_id}' AND revoked_at IS NULL)
FROM gateway.active a;
"""
    result = subprocess.run(
        [
            *restore,
            "exec",
            "-T",
            "postgres",
            "psql",
            "-X",
            "-Atc",
            predicates,
            "-U",
            "sona_admin",
            "-d",
            "sonaops",
        ],
        check=True,
        capture_output=True,
        text=True,
    )
    assert result.stdout.strip() == "t"
    print("PASS PostgreSQL backup restored into independent Compose volume", flush=True)


def check_protocol_bundle_transfer(admin, phase, bundle_path):
    anonymous = Browser()
    fixture = {"group_key": "protocol-fixture", "api_key": "protocol-echo"}
    if phase == "source":
        api, service, release, _ = add_api(admin, **fixture, service_identifier="protocol-source")
        check_bundle_source(
            admin, anonymous, console, management, api, service, release, bundle_path
        )
        bundle = json.loads(bundle_path.read_text())
        bundle["apis"][0]["definition"]["public_request"]["query"]["in"]["default"] = (
            "edited-on-disk"
        )
        bundle_path.write_text(json.dumps(bundle, indent=2) + "\n")
        return
    if phase != "target":
        raise ValueError("unknown bundle transfer phase")
    api, service, release, _ = add_api(
        admin, **fixture, service_identifier="protocol-target", service_host="fixture-secondary"
    )
    dev = Browser()
    owner = provision(admin, api_ids=[api["id"]])
    activate(dev, owner)
    app = dev.post(
        portal, "/manage/portal/applications", app_spec("Bundle transfer fixture", api), 201
    )
    credential = dev.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = token_for(anonymous, credential)
    check_bundle_target(
        admin,
        anonymous,
        console,
        management,
        api,
        service,
        release,
        bundle_path,
        gateway_call=lambda: call(anonymous, token, query=""),
        eventually=eventually,
        sql=sql,
    )


def run():
    a = sys.modules[__name__]
    match scenario:
        case "core":
            main()
        case "tls-smoke":
            check_tls_proxy()
        case "bundle-transfer":
            phase, directory = sys.argv[5:]
            browsers = setup()
            transfers = Path(directory)
            check_schema_bundle_transfer(a, browsers, phase, transfers / "schemas.sonaops.json")
            check_protocol_bundle_transfer(browsers[0], phase, transfers / "protocol.sonaops.json")
        case "websocket":
            from websocket_acceptance import check_websocket

            check_websocket(a)
        case "mock":
            from mock_acceptance import check_mock

            check_mock(a)
        case "inbound-webhook":
            from inbound_webhook_acceptance import check_inbound_webhook

            check_inbound_webhook(a)
        case "webhook-delivery":
            from webhook_delivery_acceptance import check_webhook_delivery

            check_webhook_delivery(a)
        case "tasks":
            from task_acceptance import check_tasks

            check_tasks(a)
        case "ndjson":
            from ndjson_acceptance import check_ndjson

            check_ndjson(a)
        case "cursor":
            from cursor_acceptance import check_cursor

            check_cursor(a)
        case "raw":
            from raw_acceptance import check_raw

            check_raw(a)
        case "recovery":
            from recovery_acceptance import check_recovery

            check_recovery(a)
        case "metrics":
            from metrics_acceptance import check_metrics

            check_metrics(a)
        case "service-auth" | "schema" | "authz" | "node-pool" | "body-modes":
            admin, _, _ = setup()
            api, service, _, spec = add_api(admin)
            match scenario:
                case "body-modes":
                    from body_modes_acceptance import check_body_modes

                    check_body_modes(a, admin, service, spec["group_id"])
                case "node-pool":
                    from node_pool_acceptance import check_node_pool

                    check_node_pool(a, admin, api, service, spec)
                case "service-auth":
                    check_m7_auth(a, admin, api, service, spec)
                case "schema":
                    check_m7_schemas(a, admin, api, service, spec)
                case "authz":
                    check_authz_targets(a=a, admin=admin, base_api=api, service=service, spec=spec)
        case (
            "dependency"
            | "multi-gateway"
            | "idempotency"
            | "tenant"
            | "sse"
            | "capacity"
            | "drain"
            | "runtime-comparison"
            | "publication-load"
            | "staircase"
            | "soak"
        ):
            check = {
                "dependency": check_dependencies,
                "multi-gateway": check_multi_gateway,
                "idempotency": check_idempotency,
                "tenant": check_tenant_isolation,
            }.get(scenario, check_sse)
            admin, _, _ = setup()
            api, service, _, _ = add_api(admin)
            check(a=a, admin=admin, base_api=api, service=service)
        case _:
            raise ValueError(f"Unknown acceptance scenario: {scenario}")


if __name__ == "__main__":
    scenario = sys.argv[3]
    run_file_tasks = sys.argv[4] == "1"
    run()
