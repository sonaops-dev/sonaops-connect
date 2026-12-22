"""Verify reviewed WebSocket publication and public WS/WSS upgrades through Edge."""

import base64
import json
import os
import secrets
import socket
import struct
import urllib.request
from functools import partial
from urllib.parse import urlsplit

from sample_fixtures import api_draft, exchange_case, sample_for
from websocket_fixture import accept_key, read_frame, write_frame


def publish_socket(a, admin, base, service):
    prefix = "/manage/admin"
    path = "/api/v1/socket"
    origin = "https://ws-client.fixture.invalid"

    def schema(*fields):
        return a.object_schema({field: {"type": "string"} for field in fields}, *fields)

    route = admin.post(
        a.console,
        prefix + "/apis",
        api_draft(
            {
                "name": "Protected WebSocket session",
                "group_id": base["group_id"],
                "service_id": service["id"],
                "method": "GET",
                "path": path,
                "service_method": "GET",
                "service_path": "/fixture-websocket",
                "request_mode": "transform",
                "response_mode": "transform",
                "public_request": {"format": "none"},
                "service_request": {"format": "none"},
                "bindings": [],
                "public_response": {"mode": "session", "format": "websocket", "status": 101},
                "outcome": {"success_statuses": [101], "errors": []},
                "websocket_policy": {
                    "allowed_origins": [origin, a.portal]
                    if a.portal.startswith("https:")
                    else [origin],
                    "max_message_bytes": 512,
                    "max_messages": 10,
                    "max_bytes": 4096,
                    "max_duration_ms": 15000,
                    "idle_timeout_ms": 3000,
                    "heartbeat_interval_ms": 500,
                    "write_timeout_ms": 2000,
                    "client_to_service": {
                        "input": schema("text"),
                        "output": schema("value"),
                        "mapping": {"properties": {"value": {"from": "text"}}},
                    },
                    "service_to_client": {
                        "input": schema("data", "private"),
                        "output": schema("text"),
                        "mapping": {"properties": {"text": {"from": "data"}}},
                    },
                },
            }
        ),
        201,
    )
    preview = admin.post(
        a.console, prefix + "/publish/plan", {"api_ids": [base["id"], route["id"]]}, 201
    )
    changes = prefix + f"/change-sets/{preview['id']}"
    for candidate in preview["candidates"]:
        if candidate["api_id"] == base["id"]:
            sample = sample_for(candidate)
        else:
            sample = exchange_case(
                route["id"],
                {},
                {
                    "status": 101,
                    "messages": [
                        {"direction": "client_to_service", "data": {"text": "sample"}},
                        {
                            "direction": "service_to_client",
                            "data": {"data": "sample", "private": "hidden"},
                        },
                    ],
                },
                {"path": {}, "query": {}, "headers": {}, "has_body": False},
                {
                    "status": 101,
                    "code": "OK",
                    "data": {
                        "messages": [
                            {"direction": "client_to_service", "data": {"value": "sample"}},
                            {"direction": "service_to_client", "data": {"text": "sample"}},
                        ]
                    },
                },
                "success",
            )
        result = admin.post(a.console, changes + "/test", sample)
        assert result["passed"], result
    reviewed = admin.post(a.console, changes + "/review", {"revision": preview["revision"]}, 201)
    release = admin.post(a.console, changes + "/publish", {"revision": reviewed["revision"]})

    def loaded():
        assert (
            admin.json(a.console, prefix + "/gateway-status")["generation"] == release["generation"]
        )

    a.eventually(loaded)
    return route, release


def open_socket(a, access, site, expected, *, overrides=None, url, path):
    connection = socket.create_connection(
        (url.hostname, url.port or (443 if url.scheme == "https" else 80)), timeout=8
    )
    if url.scheme == "https":
        connection = a.tls_context.wrap_socket(connection, server_hostname=url.hostname)
    stream = connection.makefile("rwb")
    key = base64.b64encode(os.urandom(16)).decode()
    headers = {
        "Host": url.netloc,
        "Upgrade": "websocket",
        "Connection": "Upgrade",
        "Sec-WebSocket-Version": "13",
        "Sec-WebSocket-Key": key,
    }
    if access:
        headers["Authorization"] = "Bearer " + access
    if site:
        headers["Origin"] = site
    headers.update(overrides or {})
    request = f"GET {path} HTTP/1.1\r\n"
    request += "".join(f"{name}: {value}\r\n" for name, value in headers.items()) + "\r\n"
    stream.write(request.encode())
    stream.flush()
    status = int(stream.readline().split()[1])
    response = {}
    for line in stream:
        if line == b"\r\n":
            break
        name, value = line.decode().split(":", 1)
        response[name.lower()] = value.strip()
    assert status == expected, status
    if expected == 101:
        assert response.get("sec-websocket-accept") == accept_key(key)
    return connection, stream


def receive(stream):
    while True:
        opcode, data = read_frame(stream, False)
        if opcode != 9:
            return opcode, data
        write_frame(stream, 10, data, masked=True)


def check_websocket(a):
    admin, developer, client = a.setup()
    base, service, _, _ = a.add_api(admin)
    prefix = "/manage/admin"
    route, release = publish_socket(a, admin, base, service)
    path = route["path"]
    origin = "https://ws-client.fixture.invalid"
    owner = a.provision(admin, api_ids=[base["id"], route["id"]])
    a.activate(developer, owner)
    app = developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("Socket client", base, route), 201
    )
    credential = developer.post(a.portal, f"/auth/apps/{app['id']}/credentials", {}, 201)
    token, _ = a.token_for(client, credential)
    other_owner = a.provision(
        admin,
        email="ws-peer-" + secrets.token_hex(4) + "@fixture.invalid",
        api_ids=[route["id"]],
    )
    other_developer, other_client = a.Browser(), a.Browser()
    a.activate(other_developer, other_owner)
    other_app = other_developer.post(
        a.portal, "/manage/portal/applications", a.app_spec("Socket peer", route), 201
    )
    other_credential = other_developer.post(
        a.portal, f"/auth/apps/{other_app['id']}/credentials", {}, 201
    )
    other_token, _ = a.token_for(other_client, other_credential)
    url = urlsplit(a.public)

    connect = partial(open_socket, a, url=url, path=path)
    for access, site, status in ((None, None, 401), (token, "https://denied.invalid", 403)):
        connection, stream = connect(access, site, status)
        stream.close()
        connection.close()
    for header, value, code in (
        ("Connection", "keep-alive", 426),
        ("Sec-WebSocket-Version", "12", 400),
        ("Sec-WebSocket-Key", "invalid", 400),
    ):
        connection, stream = connect(token, origin, code, overrides={header: value})
        stream.close()
        connection.close()
    client.send(a.public, path, headers={"Authorization": "Bearer " + token}, status=426)

    def debug(status=101, site=a.portal, session=developer, suffix="", **headers):
        if session:
            req = urllib.request.Request(a.portal + "/debug/websocket")
            for handler in session.opener.handlers:
                if isinstance(handler, urllib.request.HTTPCookieProcessor):
                    handler.cookiejar.add_cookie_header(req)
            headers["Cookie"] = req.get_header("Cookie")
        return connect(
            None,
            site,
            status,
            overrides=headers,
            url=urlsplit(a.portal),
            path="/debug/websocket" + suffix,
        )

    def send(stream, frame):
        write_frame(stream, 1, json.dumps(frame).encode(), masked=True)

    def event(stream, kind):
        opcode, data = receive(stream)
        assert opcode == 1, opcode
        result = json.loads(data)
        assert (
            result["type"] == kind
            and token.encode() not in data
            and other_token.encode() not in data
        )
        return result

    def message(stream, ready, text):
        send(stream, {"type": "message", "channel": ready["channel"], "data": {"text": text}})

    def leases(application, expected):
        count = a.compose(
            "exec",
            "-T",
            "redis",
            "sh",
            "-c",
            'REDISCLI_AUTH="$(cat /run/secrets/redis_password)" redis-cli --raw ZCARD sonaops:streams:app:"$1"',
            "sh",
            application["id"],
            capture=True,
        ).stdout
        assert int(count) == expected, count

    def closed(stream):
        opcode, data = receive(stream)
        assert opcode == 8
        write_frame(stream, 8, data, masked=True)
        return struct.unpack("!H", data[:2])[0]

    if url.scheme == "https":
        for status, options in [
            (401, {"session": None}),
            (403, {"site": origin}),
            (400, {"suffix": "?x=1"}),
            (400, {"Sec-WebSocket-Protocol": "test"}),
        ]:
            with debug(status, **options)[0]:
                pass
        opening = {
            "type": "open",
            "api_id": route["id"],
            "path": {},
            "headers": {},
            "query": {},
            "access_token": token,
        }
        with_pending, first = debug()
        second, pending = debug()
        with with_pending, first, second, pending:
            with debug(429)[0]:
                pass
            assert receive(first)[0] is None
            assert receive(pending)[0] is None
        connection, stream = debug()
        with connection, stream:
            write_frame(stream, 1, b"x" * 16385, masked=True)
            assert closed(stream) == 1009
        for invalid in [
            {"type": "message"},
            {**opening, "url": a.public},
            {**opening, "access_token": other_token},
            {**opening, "headers": {"Authorization": "bad"}},
        ]:
            connection, stream = debug()
            with connection, stream:
                send(stream, invalid)
                event(stream, "closed")
                assert closed(stream) == 1008
        connection, stream = debug()
        with connection, stream:
            send(stream, opening)
            ready = event(stream, "ready")
            message(stream, ready, "fixture-counts")
            assert event(stream, "message")["data"] == {"text": "1/1"}
            message(stream, ready, "x" * 515)
            event(stream, "closed")
            assert closed(stream) == 1009
        a.eventually(lambda: leases(app, 0))

        def debug_log():
            query = "?request_id=" + ready["request_id"]
            row = developer.json(a.portal, "/manage/portal/logs" + query)[0:1]
            assert row and row[0]["can_debug"] and row[0]["status"] == 101
            assert row[0]["protocol"] == "websocket" and "diagnostics" not in row[0]
            assert token not in json.dumps(row) and ready["channel"] not in json.dumps(row)

        a.eventually(debug_log)
        connection, stream = debug(session=other_developer)
        with connection, stream:
            send(stream, {**opening, "access_token": other_token})
            ready = event(stream, "ready")
            message(stream, ready, "fixture-counts")
            assert event(stream, "message")["data"] == {"text": "2/1"}
            leases(other_app, 1)
            other_developer.send(a.portal, "/auth/logout", method="POST", payload={}, status=204)
            assert event(stream, "closed")["request_id"] == ready["request_id"]
            assert closed(stream) == 1008
        a.eventually(lambda: leases(other_app, 0))
        for service in ("edge", "gateway"):
            logs = a.compose("logs", "--no-color", service, capture=True).stdout
            assert all(secret not in logs for secret in (token, other_token, ready["channel"]))
    else:
        with debug(404)[0]:
            pass

    connection, stream = connect(token, origin, 101)
    peer, peer_stream = connect(other_token, origin, 101)
    try:
        if url.scheme == "https":
            write_frame(peer_stream, 1, b'{"text":"fixture-counts"}', masked=True)
            assert json.loads(receive(peer_stream)[1]) == {"text": "4/2"}
        write_frame(stream, 1, b'{"text":"hello"}', masked=True)
        opcode, data = receive(stream)
        assert opcode == 1 and json.loads(data) == {"text": "hello"}
        a.set_grants(admin, owner, base)
        opcode, data = receive(stream)
        assert opcode == 8 and struct.unpack("!H", data[:2])[0] == 1008
        write_frame(stream, 8, data, masked=True)
        write_frame(peer_stream, 1, b'{"text":"authorized"}', masked=True)
        opcode, data = receive(peer_stream)
        assert opcode == 1 and json.loads(data) == {"text": "authorized"}
        write_frame(peer_stream, 8, struct.pack("!H", 1000), masked=True)
        assert receive(peer_stream)[0] == 8
    finally:
        stream.close()
        connection.close()
        peer_stream.close()
        peer.close()

    def check_socket_timing():
        rows = admin.json(a.console, prefix + "/logs?api_id=" + route["id"] + "&outcome=revoked")
        assert rows
        detail = admin.json(a.console, prefix + "/logs?request_id=" + rows[0]["request_id"])[0]
        assert detail["status"] == 101 and detail["event_count"] == 1
        assert detail["diagnostics"]["version_id"] == release["version_id"]
        timing = detail["diagnostics"]["timing"]
        assert timing["attempts"][0]["status"] == 101
        assert timing["response_mapping_us"] >= 0 and timing["downstream_write_us"] >= 0

    a.eventually(check_socket_timing)
    print(
        "PASS D02 "
        + ("WSS" if url.scheme == "https" else "WS")
        + " reviewed publication, protected upgrade, bidirectional projection and live revocation",
        flush=True,
    )
