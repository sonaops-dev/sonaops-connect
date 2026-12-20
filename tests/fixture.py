"""HTTP/JSON protocol fixture. It runs only in the standalone acceptance stack."""

import base64
import hashlib
import hmac
import json
import re
import select
import socket
import sqlite3
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from threading import Event, Lock
from urllib.parse import parse_qs, urlsplit
from uuid import uuid4

from raw_fixture import raw_route
from task_fixture import start_task_fixture, task_route
from websocket_fixture import socket_route


def base64url(value):
    return base64.urlsafe_b64decode(value + "=" * (-len(value) % 4))


keys = Path("/run/fixture-keys")
streams = {}
stream_lock = Lock()
inbound_webhook_release = Event()
cursor_key = uuid4().bytes


class Handler(BaseHTTPRequestHandler):
    def send_json(self, status, payload):
        body = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def claims(self, webhook=False):
        header, payload, signature = (
            self.headers["Authorization"].removeprefix("Bearer ").split(".")
        )
        metadata = json.loads(base64url(header))
        accepted_types = (
            {"sonaops-service-webhook+jwt"}
            if webhook
            else {
                "sonaops-service+jwt",
                "sonaops-service-test+jwt",
            }
        )
        if metadata["alg"] != "HS256" or metadata["typ"] not in accepted_types:
            raise ValueError("unexpected token type or algorithm")
        kid = metadata["kid"]
        if not re.fullmatch(r"[0-9a-f-]{36}", kid):
            raise ValueError("unexpected key ID")
        credential = json.loads((keys / kid).read_text())
        key = base64url(credential["secret"])
        expected = hmac.digest(key, f"{header}.{payload}".encode(), hashlib.sha256)
        if not hmac.compare_digest(expected, base64url(signature)):
            raise ValueError("unexpected signature")
        claims = json.loads(base64url(payload))
        audience = claims["aud"]
        if (audience != credential["audience"] and audience != [credential["audience"]]) or claims[
            "iss"
        ] != "sonaops-gateway":
            raise ValueError("unexpected audience or issuer")
        if claims["exp"] <= time.time() or claims["request_id"] != self.headers["X-Request-ID"]:
            raise ValueError("expired identity or request mismatch")
        if (metadata["typ"] == "sonaops-service-test+jwt") != claims.get("test", False):
            raise ValueError("wrong identity type")
        return claims

    def receive_webhook(self):
        try:
            claims = self.claims(webhook=True)
            event = self.headers["X-Sonaops-Webhook-ID"]
            assert claims["webhook_event_id"] == self.headers["Idempotency-Key"] == event
            data = self.rfile.read(int(self.headers["Content-Length"]))
            mode = json.loads(data)["event"]
            if mode == "exact":
                assert data == b'{ "event": "exact" }\n'
            assert self.headers.get("Webhook-Signature") is None
        except (AssertionError, KeyError, OSError, TypeError, ValueError):
            self.send_json(403, {})
            return
        with sqlite3.connect("/tmp/sonaops-inbound-webhooks.db", timeout=5) as db:
            db.execute(
                "CREATE TABLE IF NOT EXISTS applied (api TEXT, event TEXT, attempts INTEGER, PRIMARY KEY(api,event))"
            )
            created = db.execute(
                "INSERT OR IGNORE INTO applied VALUES (?,?,0)", (claims["api_id"], event)
            ).rowcount
            db.execute(
                "UPDATE applied SET attempts=attempts+1 WHERE api=? AND event=?",
                (claims["api_id"], event),
            )
        if created and mode == "unknown":
            self.connection.shutdown(socket.SHUT_RDWR)
            self.connection.close()
            return
        if created and mode == "latch" and not inbound_webhook_release.wait(timeout=8):
            self.send_json(503, {})
            return
        self.send_response(204)
        self.end_headers()

    def do_HEAD(self):
        self.send_response(204 if self.path == "/health" else 404)
        self.end_headers()

    def stream(self, mode):
        try:
            claims = self.claims()
        except (AssertionError, KeyError, OSError, TypeError, ValueError):
            self.send_json(403, {"private": "identity rejected"})
            return
        request_id = claims["request_id"]
        acknowledge = Event()
        with stream_lock:
            streams[request_id] = {"active": True, "acknowledge": acknowledge, "mode": mode}
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Cache-Control", "no-store")
        self.end_headers()

        def event(name, content):
            self.wfile.write(
                (
                    "event: "
                    + name
                    + "\ndata: "
                    + json.dumps({"content": content, "private": "must-not-leak"})
                    + "\n\n"
                ).encode()
            )
            self.wfile.flush()

        def heartbeat():
            self.wfile.write(b": service-alive\n\n")
            self.wfile.flush()

        try:
            if mode == "finite":
                event("token", "first")
                # The consumer must observe the first event before generation continues.
                if not acknowledge.wait(25):
                    return
                until = time.monotonic() + 61
                while time.monotonic() < until:
                    heartbeat()
                    time.sleep(0.5)
                event("finish", "complete")
            elif mode == "subscription":
                until = time.monotonic() + 91
                while time.monotonic() < until:
                    heartbeat()
                    time.sleep(0.5)
                event("token", "after-silence")
            elif mode == "unknown":
                event("internal-unknown", "private-error")
            elif mode == "partial":
                self.wfile.write(b'event: token\ndata: {"content":"partial"}')
                self.wfile.flush()
            else:
                event("token", "connected")
                until = time.monotonic() + 120
                while time.monotonic() < until:
                    heartbeat()
                    if mode == "cancel" and self.command == "GET":
                        # Observe the peer's FIN directly instead of waiting for a
                        # later heartbeat write to report a broken connection.
                        readable, _, _ = select.select([self.connection], [], [], 0.25)
                        if readable and not self.connection.recv(1, socket.MSG_PEEK):
                            break
                    else:
                        time.sleep(0.25)
        except (BrokenPipeError, ConnectionResetError):
            pass
        finally:
            with stream_lock:
                streams[request_id]["active"] = False

    def idempotent_write(self):
        try:
            claims = self.claims()
            key = self.headers["Idempotency-Key"]
            digest = self.headers["X-Sonaops-Request-Digest"]
            assert re.fullmatch(r"sha256:[0-9a-f]{64}", digest)
            body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))))
            namespace = claims["developer_id"] + "/" + claims["sub"]
            with sqlite3.connect("/tmp/sonaops-fixture-idempotency.db", timeout=10) as db:
                db.execute(
                    "CREATE TABLE IF NOT EXISTS operations(namespace TEXT, key TEXT, digest TEXT, result TEXT, PRIMARY KEY(namespace,key))"
                )
                db.execute("BEGIN IMMEDIATE")
                row = db.execute(
                    "SELECT digest,result FROM operations WHERE namespace=? AND key=?",
                    (namespace, key),
                ).fetchone()
                if row:
                    if row[0] != digest:
                        self.send_json(409, {"private": "digest mismatch"})
                        return
                    result = json.loads(row[1])
                else:
                    result = {"value": body["value"], "executions": 1}
                    db.execute(
                        "INSERT INTO operations VALUES(?,?,?,?)",
                        (namespace, key, digest, json.dumps(result)),
                    )
                db.commit()
            if row is None:
                # Commit durable state, then lose the response on purpose.
                self.connection.shutdown(socket.SHUT_RDWR)
                self.connection.close()
                return
            self.send_json(200, result)
        except (AssertionError, KeyError, OSError, TypeError, ValueError):
            self.send_json(400, {"private": "idempotency fixture rejected request"})

    def tenant_task(self, path, create=False):
        try:
            claims = self.claims()
            developer, application = claims["developer_id"], claims["sub"]
            with sqlite3.connect("/tmp/sonaops-fixture-tasks.db", timeout=10) as db:
                db.execute(
                    "CREATE TABLE IF NOT EXISTS tasks(id TEXT PRIMARY KEY,developer TEXT,application TEXT,value INTEGER)"
                )
                if create:
                    body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))))
                    task = str(uuid4())
                    value = body["value"]
                    db.execute(
                        "INSERT INTO tasks VALUES(?,?,?,?)", (task, developer, application, value)
                    )
                    db.commit()
                    self.send_json(201, {"id": task, "value": value, "private": "task-internal"})
                    return
                parts = path.path.split("/")
                task = parts[3]
                row = db.execute(
                    "SELECT developer,application,value FROM tasks WHERE id=?", (task,)
                ).fetchone()
            if row is None or row[0] != developer or row[1] != application:
                self.send_json(403, {"private": "object ownership rejected"})
                return
            mode = parts[4] if len(parts) > 4 else "result"
            if mode == "cursor":
                self.send_json(200, {"cursor": task + ":0"})
            elif mode == "events":
                cursors = parse_qs(path.query).get("cursor", [])
                if len(cursors) > 1 or (cursors and cursors[0] not in {task + ":0", task + ":1"}):
                    self.send_json(403, {"private": "cursor ownership rejected"})
                    return
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.end_headers()
                for event, data in (
                    ("token", {"content": "own task", "cursor": task + ":1"}),
                    ("finish", {"content": "complete"}),
                ):
                    self.wfile.write(
                        ("event: " + event + "\ndata: " + json.dumps(data) + "\n\n").encode()
                    )
                    self.wfile.flush()
            else:
                self.send_json(200, {"id": task, "value": row[2], "private": "task-internal"})
        except (AssertionError, KeyError, OSError, TypeError, ValueError, sqlite3.Error):
            self.send_json(403, {"private": "trusted identity rejected"})

    def cursor_stream(self):
        try:
            claims = self.claims()
            scope = "/".join(claims[field] for field in ("developer_id", "sub", "api_id"))
        except (KeyError, ValueError, OSError):
            self.send_json(403, {"private": "invalid identity"})
            return

        def cursor(position, expiry):
            payload = f"{position}.{expiry}"
            tag = hmac.digest(cursor_key, f"{scope}/{payload}".encode(), hashlib.sha256).hex()
            return f"{payload}.{tag}"

        start, expiry = 0, int(time.time()) + 6
        previous = self.headers.get("Last-Event-ID")
        if previous is not None:
            try:
                position, valid_until, _ = previous.split(".")
                start, expiry = int(position), int(valid_until)
            except ValueError:
                self.send_json(400, {"private": "invalid cursor"})
                return
            if not hmac.compare_digest(cursor(start, expiry), previous):
                self.send_json(403, {"private": "cursor scope mismatch"})
                return
            if expiry < time.time():
                self.send_json(410, {"private": "cursor expired"})
                return

        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        try:
            for position in range(start, start + 2):
                data = json.dumps({"content": str(position), "private": "hidden"})
                self.wfile.write(
                    f"id: {cursor(position, expiry)}\nevent: token\ndata: {data}\n\n".encode()
                )
                self.wfile.flush()
        except (BrokenPipeError, ConnectionResetError):
            pass

    def do_GET(self):
        path = urlsplit(self.path)
        if path.path == "/fixture-websocket":
            socket_route(self)
            return
        if task_route(self, path):
            return
        if raw_route(self, path):
            return
        if path.path == "/sse-cursor":
            self.cursor_stream()
            return
        if path.path.startswith("/ndjson/"):
            if self.headers.get("Accept") != "application/x-ndjson":
                self.send_json(406, {})
                return
            self.send_response(200)
            self.send_header("Content-Type", "application/x-ndjson; charset=utf-8")
            self.end_headers()
            row = b'{"type":"entry","text":"\xf0\x9f\x8c\x8a","private":"not public"}\r\n'
            fragment = row.index(b"\xf0") + 1
            try:
                self.wfile.write(row[:fragment])
                self.wfile.flush()
                self.wfile.write(row[fragment:])
                self.wfile.flush()
                if path.path == "/ndjson/complete":
                    time.sleep(0.9)
                    self.wfile.write(b'{"type":"done","text":"complete"}\n')
                if path.path == "/ndjson/truncated":
                    self.wfile.write(b'{"type":"entry","text":"missing newline"}')
                self.wfile.flush()
            except (BrokenPipeError, ConnectionResetError):
                pass
            return
        if path.path.startswith("/tenant/tasks/"):
            self.tenant_task(path)
            return
        if path.path.startswith("/idempotency-result/"):
            try:
                claims = self.claims()
                namespace = claims["developer_id"] + "/" + claims["sub"]
                key = path.path.rsplit("/", 1)[1]
                with sqlite3.connect("/tmp/sonaops-fixture-idempotency.db") as db:
                    row = db.execute(
                        "SELECT result FROM operations WHERE namespace=? AND key=?",
                        (namespace, key),
                    ).fetchone()
                self.send_json(200, json.loads(row[0])) if row else self.send_json(
                    404, {"private": "not found"}
                )
            except (KeyError, OSError, TypeError, ValueError, sqlite3.Error):
                self.send_json(403, {"private": "identity rejected"})
            return
        if path.path == "/sse-control/state":
            ids = parse_qs(path.query).get("id")
            with stream_lock:
                state = {
                    key: {"active": streams[key]["active"], "mode": streams[key]["mode"]}
                    for key in (ids if ids else streams)
                    if key in streams
                }
            self.send_json(200, state)
            return
        if path.path.startswith("/sse/"):
            self.stream(path.path.removeprefix("/sse/"))
            return
        if path.path != "/mcp-read":
            self.send_json(404, {"private": "not exposed"})
            return
        try:
            assert self.claims()["test"] is True
            requested = parse_qs(path.query)["requested"][0]
        except (AssertionError, KeyError, OSError, TypeError, ValueError):
            self.send_json(400, {"private": "not exposed"})
            return
        self.send_json(200, {"label": requested, "private": "private MCP live fixture"})

    def do_DELETE(self):
        if not task_route(self, urlsplit(self.path)):
            self.send_json(404, {})

    def do_POST(self):
        path = urlsplit(self.path)
        if path.path == "/inbound-webhook-control/release":
            if self.client_address[0] != "127.0.0.1":
                self.send_json(404, {})
                return
            inbound_webhook_release.set()
            self.send_response(204)
            self.end_headers()
            return
        if path.path == "/body-modes":
            claims = self.claims()
            data = self.rfile.read(int(self.headers["Content-Length"]))
            value = json.loads(data)["value"]
            status = {4: 409, 5: 503, 6: 204}.get(value, 200)
            if value == 7:
                data = b'{"value":"not an integer"}'
            if status == 204:
                data = b""
            print(f"echo request_id={claims['request_id']}", flush=True)
            self.send_response(status)
            if data:
                self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            return
        if path.path == "/inbound-webhooks":
            self.receive_webhook()
            return
        if task_route(self, path):
            return
        if raw_route(self, path):
            return
        if path.path == "/tenant/tasks":
            self.tenant_task(path, create=True)
            return
        if path.path == "/idempotent/drop":
            self.idempotent_write()
            return
        if path.path.startswith("/sse-control/ack/"):
            with stream_lock:
                entry = streams.get(path.path.rsplit("/", 1)[1])
                if entry:
                    entry["acknowledge"].set()
            self.send_json(200, {"acknowledged": entry is not None})
            return
        if path.path.startswith("/sse/"):
            self.stream(path.path.removeprefix("/sse/"))
            return
        match = re.fullmatch(r"/protocol/([A-Za-z0-9_-]+)", path.path)
        if match is None:
            self.send_json(404, {"private": "not exposed"})
            return
        if match[1] == "business":
            self.send_json(
                200,
                {
                    "ok": False,
                    "error": {"code": "business-conflict", "private": "raw service error"},
                },
            )
            return
        if match[1] == "unrecognized":
            self.send_json(
                200, {"ok": False, "error": {"code": "other", "private": "raw service error"}}
            )
            return
        if match[1] == "conflict":
            self.send_json(409, {"private": "not exposed"})
            return
        try:
            claims = self.claims()
            body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            result = {
                "type": match[1],
                "value": body["value"],
                "query": parse_qs(path.query)["out"][0],
                "application": claims["sub"],
                "developer": claims.get("developer_id"),
            }
            if claims.get("test"):
                result["application"] = "00000000-0000-4000-8000-000000000001"
                result["developer"] = "00000000-0000-4000-8000-000000000002"
            if "provider" in body:
                assert body["provider"] == "internal-fixture-value"
                assert self.headers["X-Api-Param-Context"] == result["application"]
                assert (
                    self.headers["Authorization"]
                    == "Bearer " + self.headers["X-Api-Param-Credential"]
                )
                result["flag"] = body["flag"]
                for key in ("comment", "tags"):
                    if key in body:
                        result[key] = body[key]
                result["items"] = [{"name": "listed", "sensitive": "rotated value"}]
                if match[1] == "drift":
                    result["items"][0]["name"] = {"private": "raw service object"}
        except (AssertionError, KeyError, OSError, TypeError, ValueError):
            self.send_json(400, {"private": "not exposed"})
            return
        print(f"verified request_id={claims['request_id']}", flush=True)
        self.send_json(200, {"ok": True, "result": result, "private": "not exposed"})


class FixtureServer(ThreadingHTTPServer):
    # A five-entry development backlog introduces TCP retransmission delays in
    # the declared 20-connection workload before the gateway sees the traffic.
    request_queue_size = 128


start_task_fixture()
FixtureServer(("", 8080), Handler).serve_forever()
