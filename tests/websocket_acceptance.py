"""Verify reviewed WebSocket publication and public WS/WSS upgrades through Edge."""

import base64
import json
import os
import secrets
import socket
import struct
from urllib.parse import urlsplit

from sample_fixtures import exchange_case, sample_for
from websocket_fixture import accept_key, read_frame, write_frame


def check_websocket(a):
    admin, developer, client = a.setup()
    base, upstream, _, _ = a.add_api(admin)
    prefix = "/manage/admin"
    path = "/api/socket"
    origin = "https://ws-client.fixture.invalid"

    def schema(*fields):
        return a.object_schema({field: {"type": "string"} for field in fields}, *fields)

    route = admin.post(
        a.console,
        prefix + "/apis",
        {
            "name": "Protected WebSocket session",
            "group_id": base["group_id"],
            "upstream_id": upstream["id"],
            "method": "GET",
            "path": path,
            "upstream_method": "GET",
            "upstream_path": "/fixture-websocket",
            "public_request": {"format": "none"},
            "upstream_request": {"format": "none"},
            "bindings": [],
            "public_response": {"mode": "session", "format": "websocket", "status": 101},
            "outcome": {"success_statuses": [101], "errors": []},
            "websocket_policy": {
                "allowed_origins": [origin],
                "max_message_bytes": 512,
                "max_messages": 10,
                "max_bytes": 4096,
                "max_duration_ms": 15000,
                "idle_timeout_ms": 3000,
                "heartbeat_interval_ms": 500,
                "write_timeout_ms": 2000,
                "client_to_upstream": {
                    "input": schema("text"),
                    "output": schema("value"),
                    "mapping": {"properties": {"value": {"from": "text"}}},
                },
                "upstream_to_client": {
                    "input": schema("data", "private"),
                    "output": schema("text"),
                    "mapping": {"properties": {"text": {"from": "data"}}},
                },
            },
        },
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
                        {"direction": "client_to_upstream", "data": {"text": "sample"}},
                        {
                            "direction": "upstream_to_client",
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
                            {"direction": "client_to_upstream", "data": {"value": "sample"}},
                            {"direction": "upstream_to_client", "data": {"text": "sample"}},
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

    def connect(access, site, expected, *, overrides=None):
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

    def receive(stream):
        while True:
            opcode, data = read_frame(stream, False)
            if opcode != 9:
                return opcode, data
            write_frame(stream, 10, data, masked=True)

    connection, stream = connect(token, origin, 101)
    peer, peer_stream = connect(other_token, origin, 101)
    try:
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
