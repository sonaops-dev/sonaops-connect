"""Real private-CA backend authentication and credential lifecycle acceptance."""

from sample_fixtures import exchange_case
import base64
import json
import secrets
import time
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path


def check_m7_auth(a, admin, base_api, service, spec):
    console, portal = a.console, a.portal
    material = Path(a.settings["M7_AUTH_DIR"])
    credentials = json.loads((material / "config.json").read_text())
    identity = {"type": "signed_jwt"}
    public = {"type": "none"}
    prefix = "/api/m7-auth-" + secrets.token_hex(4)
    service_name = "M7 authentication " + secrets.token_hex(4)

    def config(name, auth, caller=identity, port=8443, host="m7-auth"):
        return {
            "name": service_name + " " + name,
            **a.service_pool("https", host, port),
            "description": "Private TLS fixture",
            "health_path": "/health",
            "allow_cidrs": [a.settings["M7_AUTH_IP"] + "/32"],
            "authentication": auth,
            "caller_identity": caller,
        }

    def register(name, caller):
        draft = config(name, public, public)
        draft["owner_product_id"] = service["owner_product_id"]
        item = admin.post(console, "/manage/admin/services", draft, 201)
        assert not item.get("credential")
        if caller == identity:
            a.issue_service_key(admin, item)
        return item

    def profile_endpoint(item):
        return f"/manage/admin/services/{item['service_id']}/auth-profiles/{item['id']}"

    def profile(service, kind, secret):
        item = admin.post(
            console,
            f"/manage/admin/services/{service['id']}/auth-profiles",
            {"kind": kind, "name": kind},
            201,
        )
        item["service_id"] = service["id"]
        version = stage(item, secret)
        activate(item, version)
        return item, version

    def stage(item, secret, status=201):
        return admin.post(
            console, profile_endpoint(item) + "/credentials", {"secret": secret}, status
        )

    def activate(item, version):
        admin.post(
            console, profile_endpoint(item) + f"/credentials/{version['id']}/activate", {}, 204
        )

    def revoke(item, version):
        admin.post(
            console, profile_endpoint(item) + f"/credentials/{version['id']}/revoke", {}, 204
        )

    def certificate(number):
        return {
            "certificate_pem": (material / f"client-{number}.pem").read_text(),
            "private_key_pem": (material / f"client-{number}-key.pem").read_text(),
            "ca_pem": (material / "ca.pem").read_text(),
        }

    profile_secrets = {
        "basic": {"username": credentials["username"], "password": credentials["password"]},
        "bearer": {"token": credentials["bearer"]},
        "api_key": {"value": credentials["api_key"]},
        "oauth2_client_credentials": {
            "client_id": credentials["client_id"],
            "client_secret": credentials["client_secret"],
        },
    }
    profiles, services = {}, {}
    oauth = {
        "type": "oauth2_client_credentials",
        "token_endpoint": "https://m7-auth:8443/oauth/token/basic",
        "token_allow_cidrs": [a.settings["M7_AUTH_IP"] + "/32"],
        "client_authentication": "client_secret_basic",
        "scopes": ["read"],
    }

    def prepare(name, auth, caller=identity, port=8443, host="m7-auth", profile_kind=None):
        target = services[name] = register(name, caller)
        auth = dict(auth)
        if auth["type"] in profile_secrets:
            kind = profile_kind or auth["type"]
            profiles[name] = profile(target, kind, profile_secrets[kind])
            auth["profile_id"] = profiles[name][0]["id"]
        tls_profile, _ = profile(target, "client_certificate", certificate(1))
        a.update_service(
            admin,
            target,
            {
                **config(name, auth, caller, port, host),
                "client_tls": {"profile_id": tls_profile["id"]},
            },
        )
        return target, tls_profile

    schema = a.object_schema(
        {
            "value": {"type": "string"},
            "echo": {"type": "string"},
            "caller_identity": {"type": "boolean"},
        },
        "value",
        "echo",
        "caller_identity",
    )
    mapping = {
        "properties": {name: {"from": name} for name in ("value", "echo", "caller_identity")}
    }
    routes = {}

    def create_route(name, target, mode=None, stream=False):
        mode = mode or name
        route = {
            "name": prefix + " " + name,
            "group_id": base_api["group_id"],
            "service_id": target["id"],
            "method": "GET",
            "path": prefix + "/" + name,
            "service_method": "GET",
            "service_path": ("/events/" if stream else "/auth/") + mode,
            "timeout_ms": 5000,
            "rate_per_minute": 1000,
            "request_mode": "transform",
            "response_mode": "transform",
            "public_request": {"format": "none"},
            "service_request": {"format": "none"},
            "bindings": [],
            "outcome": {"success_statuses": [200], "errors": []},
            "public_response": {
                "mode": "single",
                "format": "json",
                "status": 200,
                "schema": schema,
                "mapping": mapping,
            },
        }
        if stream:
            route["public_response"] = {
                "mode": "events",
                "format": "sse",
                "status": 200,
                "events": {"delta": {"from": "token", "schema": schema, "mapping": mapping}},
            }
            route["stream_policy"] = {
                "kind": "subscription",
                "resume": "none",
                "idle_timeout_ms": 10000,
                "heartbeat_interval_ms": 1000,
                "max_duration_ms": 40000,
                "max_event_bytes": 8192,
                "max_events": 100,
                "max_bytes": 100000,
                "error_event": "stream_error",
            }
        result = admin.post(console, "/manage/admin/apis", route, 201)
        routes[name] = result
        return result

    bad, _ = prepare("wrong-profile-kind", {"type": "basic"}, profile_kind="bearer")
    assert a.service_action(admin, bad, "test", {})["code"] == "credential_unavailable"
    assert a.preview_service(admin, bad, 200)["status"] == "failed"
    blocked, _ = prepare(
        "blocked-token-host",
        {**oauth, "token_endpoint": "https://127.0.0.1:8443/oauth/token/basic"},
    )
    assert a.preview_service(admin, blocked, 200)["status"] == "failed"
    for mode in (
        "none",
        "signed_identity",
        "basic",
        "bearer",
        "api_key",
        "oauth2_client_credentials",
    ):
        auth = {"type": mode}
        if mode == "api_key":
            auth["header"] = "X-Backend-Key"
        if mode == "oauth2_client_credentials":
            auth = oauth
        target, _ = prepare(mode, auth, public if mode == "none" else identity)
        a.apply_service(admin, target, "M7 explicit authentication")
        create_route(mode, target)
    create_route("identity-stream", services["basic"], "basic", True)
    create_route("bearer-stream", services["bearer"], "bearer", True)

    mtls, tls_profile = prepare("mtls", public, public, 9443)
    a.apply_service(admin, mtls, "M7 mTLS")
    create_route("mtls", mtls)
    for name, suffix, method in (
        ("oauth-post", "/post", "client_secret_post"),
        ("oauth-short", "/short", "client_secret_basic"),
    ):
        target, _ = prepare(
            name,
            {
                **oauth,
                "token_endpoint": "https://m7-auth:8443/oauth/token" + suffix,
                "client_authentication": method,
            },
        )
        a.apply_service(admin, target, "M7 OAuth authentication")
        create_route(name, target, "oauth2_client_credentials")

    wrong, _ = prepare("wrong-hostname", public, public, host="m7-wrong-host")
    assert a.service_action(admin, wrong, "test", {})["code"] == "tls_failed"
    assert a.preview_service(admin, wrong, 200)["status"] == "failed"
    for suffix in ("/failure", "/redirect", "/slow"):
        target, _ = prepare(
            "oauth" + suffix.replace("/", "-"),
            {
                **oauth,
                "token_endpoint": "https://m7-auth:8443/oauth/token" + suffix,
            },
        )
        started = time.monotonic()
        result = a.service_action(admin, target, "test", {})
        assert result["code"] == "credential_unavailable", result
        assert time.monotonic() - started < 5
        assert a.preview_service(admin, target, 200)["status"] == "failed"

    preview = admin.post(
        console, "/manage/admin/publish/plan", {"api_ids": [r["id"] for r in routes.values()]}, 201
    )
    synthetic = {"value": "safe", "echo": "synthetic", "caller_identity": True}
    for candidate in preview["candidates"]:
        sample = exchange_case(
            candidate["api_id"],
            {},
            {"status": 200, "body": {**synthetic, "private": "unexposed"}},
            {"path": {}, "query": {}, "headers": {}, "has_body": False},
            {"status": 200, "code": "OK", "data": synthetic},
            "independent-auth-contract",
        )
        if candidate["definition"]["public_response"]["mode"] == "events":
            sample["source"]["definition"]["fixture"] = {
                "status": 200,
                "events": [{"event": "token", "data": {**synthetic, "private": "unexposed"}}],
            }
            sample["source"]["definition"]["expectation"]["response"]["data"] = {
                "events": [{"event": "delta", "data": synthetic}]
            }
        tested = admin.post(console, "/manage/admin/change-sets/" + preview["id"] + "/test", sample)
        assert tested["passed"], tested
    reviewed = admin.post(
        console,
        "/manage/admin/change-sets/" + preview["id"] + "/review",
        {"revision": preview["revision"]},
        201,
    )
    release = admin.post(
        console,
        "/manage/admin/change-sets/" + preview["id"] + "/publish",
        {"revision": reviewed["revision"], "note": "M7 typed authentication matrix"},
    )

    def loaded():
        assert (
            admin.json(console, "/manage/admin/gateway-status")["generation"]
            == release["generation"]
        )

    a.eventually(loaded)
    owner = a.provision(
        admin,
        "m7-auth-" + secrets.token_hex(4) + "@fixture.invalid",
        [r["id"] for r in routes.values()],
    )
    developer = a.Browser()
    a.activate(developer, owner)
    app = developer.post(
        portal, "/manage/portal/applications", a.app_spec("M7 auth client", *routes.values()), 201
    )
    credential = developer.post(portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    browser = a.Browser()
    token, _ = a.token_for(browser, credential)

    def call(name, status=200):
        result = browser.json(
            a.public,
            routes[name]["path"],
            status=status,
            headers={"Authorization": "Bearer " + token, "X-Sonaops-Identity": "forged-caller"},
        )
        if status == 200:
            serialized = json.dumps(result)
            basic_encoded = base64.b64encode(
                (credentials["username"] + ":" + credentials["password"]).encode()
            ).decode()
            for value in (*credentials.values(), token, basic_encoded):
                assert value not in serialized, "backend or caller credential leaked"
            assert "private" not in result["data"]
        return result

    def stats():
        code = """
import ssl
import urllib.request

context = ssl.create_default_context(cafile="/run/m7-auth/ca.pem")
with urllib.request.urlopen("https://m7-auth:8443/stats", context=context) as response:
    print(response.read().decode())
"""
        return json.loads(
            a.compose("exec", "-T", "m7-auth", "python", "-c", code, capture=True).stdout
        )

    for name in ("none", "signed_identity", "basic", "bearer", "api_key", "mtls"):
        result = call(name)["data"]
        assert result["value"] == ("m7-client-1" if name == "mtls" else name), result
        assert result["caller_identity"] == (name not in ("none", "signed_identity", "mtls"))
        if name not in ("none", "mtls"):
            assert result["echo"] == ("Basic [redacted]" if name == "basic" else "[redacted]"), (
                result
            )
    print(
        "PASS M7 six typed service authentication schemes, independent trusted identity and private-CA mTLS",
        flush=True,
    )
    # Probe exercised the same token injection path. Rotate the profile before
    # the concurrent cold-cache check so a previously cached token cannot mask it.
    oauth_profile, _ = profiles["oauth2_client_credentials"]
    cold_version = stage(
        oauth_profile,
        {
            "client_id": credentials["client_id"],
            "client_secret": credentials["client_secret"],
        },
    )
    activate(oauth_profile, cold_version)
    before = stats()["token_requests"].get("/oauth/token/basic", 0)
    with ThreadPoolExecutor(max_workers=8) as pool:
        list(pool.map(lambda _: call("oauth2_client_credentials"), range(8)))
    assert stats()["token_requests"].get("/oauth/token/basic", 0) == before + 1, (
        "OAuth refresh did not coalesce"
    )
    call("oauth-post")
    call("oauth-short")
    first = stats()["token_requests"]["/oauth/token/short"]
    time.sleep(4.3)
    call("oauth-short")
    assert stats()["token_requests"]["/oauth/token/short"] == first + 1
    print(
        "PASS M7 OAuth basic/post, single-flight refresh, expiry, failure/redirect refusal and bounded timeout",
        flush=True,
    )

    second_certificate = stage(tls_profile, certificate(2))
    activate(tls_profile, second_certificate)
    assert call("mtls")["data"]["value"] == "m7-client-2", (
        "old authenticated connection reused after rotation"
    )
    wrong = certificate(1)
    wrong["private_key_pem"] = certificate(2)["private_key_pem"]
    stage(tls_profile, wrong, 400)
    raw = json.dumps(admin.json(console, f"/manage/admin/services/{mtls['id']}/auth-profiles"))
    assert credentials["password"] not in raw and "PRIVATE KEY" not in raw
    print(
        "PASS M7 certificate version selects new connection pool and mismatched private keys are rejected",
        flush=True,
    )

    # Dedicated caller signing keys obey the same active-stream invalidation rule.
    identity_stream = browser.opener.open(
        urllib.request.Request(
            a.public + routes["identity-stream"]["path"],
            headers={"Authorization": "Bearer " + token, "Accept": "text/event-stream"},
        ),
        timeout=20,
    )

    def read_event(stream):
        name, data = "", []
        while True:
            raw = stream.readline()
            if not raw:
                return None
            line = raw.decode().rstrip("\r\n")
            if not line and data:
                return name, json.loads("\n".join(data))
            if line.startswith("event:"):
                name = line[6:].strip()
            elif line.startswith("data:"):
                data.append(line[5:].lstrip())

    assert read_event(identity_stream)[0] == "delta"
    started = time.monotonic()
    a.issue_service_key(admin, services["basic"])
    event_name, closed = read_event(identity_stream)
    identity_stream.close()
    assert event_name == "stream_error" and closed["code"] == "STREAM_AUTHORIZATION_LOST", closed
    assert time.monotonic() - started < 5
    call("basic")
    print(
        "PASS M7 dedicated caller signing-key rotation invalidates active streams and new calls use the new key",
        flush=True,
    )

    # Live credential revocation interrupts a stream and never revives old cache.
    response = browser.opener.open(
        urllib.request.Request(
            a.public + routes["bearer-stream"]["path"],
            headers={"Authorization": "Bearer " + token, "Accept": "text/event-stream"},
        ),
        timeout=20,
    )

    def event():
        name, data = "", []
        while True:
            raw = response.readline()
            if not raw:
                return None
            line = raw.decode().rstrip("\r\n")
            if not line and data:
                return name, json.loads("\n".join(data))
            if line.startswith("event:"):
                name = line[6:].strip()
            elif line.startswith("data:"):
                data.append(line[5:].lstrip())

    assert event()[0] == "delta"
    started = time.monotonic()
    revoke(*profiles["bearer"])
    name, error = event()
    response.close()
    assert name == "stream_error" and error["code"] == "STREAM_AUTHORIZATION_LOST", error
    assert time.monotonic() - started < 5
    assert call("bearer", 503)["code"] == "SERVICE_AUTH_UNAVAILABLE"
    diagnostic = a.service_action(admin, services["bearer"], "test", {})
    assert diagnostic["code"] == "credential_unavailable", diagnostic

    # An unrelated revoked profile cannot prevent selecting an independent service.
    none = routes["none"]
    draft = next(r for r in admin.json(console, "/manage/admin/apis") if r["id"] == none["id"])
    fields = set(spec) | {"stream_policy", "governance", "call_policy"}
    update = {k: v for k, v in draft.items() if k in fields}
    update["description"] = "Unrelated credential revocation does not block selected publication"
    a.update_api(admin, none, update)
    only = admin.post(console, "/manage/admin/publish/plan", {"api_ids": [none["id"]]}, 201)
    candidate = only["candidates"][0]
    sample = exchange_case(
        candidate["api_id"],
        {},
        {"status": 200, "body": synthetic},
        {"path": {}, "query": {}, "headers": {}, "has_body": False},
        {"status": 200, "code": "OK", "data": synthetic},
        "selected-none",
    )
    assert admin.post(console, "/manage/admin/change-sets/" + only["id"] + "/test", sample)[
        "passed"
    ]
    reviewed = admin.post(
        console,
        "/manage/admin/change-sets/" + only["id"] + "/review",
        {"revision": only["revision"]},
        201,
    )
    admin.post(
        console,
        "/manage/admin/change-sets/" + only["id"] + "/publish",
        {"revision": reviewed["revision"]},
    )
    call("none")
    oauth_profile, _ = profiles["oauth2_client_credentials"]
    broken = stage(
        oauth_profile,
        {"client_id": credentials["client_id"], "client_secret": "wrong-active-secret"},
    )
    activate(oauth_profile, broken)
    assert call("oauth2_client_credentials", 503)["code"] == "SERVICE_AUTH_UNAVAILABLE"
    call("basic")
    admin.json(
        console,
        profile_endpoint(profiles["basic"][0]),
        method="PATCH",
        payload={"enabled": False},
        status=204,
    )
    assert call("basic", 503)["code"] == "SERVICE_AUTH_UNAVAILABLE"
    basic_profile, _ = profiles["basic"]
    admin.json(
        console,
        profile_endpoint(basic_profile),
        method="PATCH",
        payload={"enabled": True},
        status=204,
    )
    bearer_profile, _ = profiles["bearer"]
    activate(bearer_profile, stage(bearer_profile, {"token": credentials["bearer"]}))
    activate(
        oauth_profile,
        stage(
            oauth_profile,
            {"client_id": credentials["client_id"], "client_secret": credentials["client_secret"]},
        ),
    )
    for mode in ("basic", "bearer", "oauth2_client_credentials"):
        a.eventually(lambda mode=mode: call(mode))
    print(
        "PASS M7 live revocation, no old credential/token fallback, profile isolation and selected publication",
        flush=True,
    )
