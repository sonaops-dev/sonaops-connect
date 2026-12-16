"""HTTP/JSON protocol fixture. It runs only in the standalone acceptance stack."""

import base64
import hashlib
import hmac
import json
import re
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from threading import Event, Lock
from urllib.parse import parse_qs, urlsplit


def base64url(value):
    return base64.urlsafe_b64decode(value + "=" * (-len(value) % 4))


keys = Path("/run/fixture-keys")
streams = {}
stream_lock = Lock()


class Handler(BaseHTTPRequestHandler):
    def send_json(self, status, payload):
        body = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def claims(self):
        header, payload, signature = self.headers["Authorization"].removeprefix("Bearer ").split(".")
        metadata = json.loads(base64url(header))
        if metadata["alg"] != "HS256" or metadata["typ"] not in {"sonaops-upstream+jwt", "sonaops-upstream-test+jwt"}:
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
        if (audience != credential["audience"] and audience != [credential["audience"]]) or claims["iss"] != "sonaops-gateway":
            raise ValueError("unexpected audience or issuer")
        if claims["exp"] <= time.time() or claims["request_id"] != self.headers["X-Request-ID"]:
            raise ValueError("expired identity or request mismatch")
        if (metadata["typ"] == "sonaops-upstream-test+jwt") != claims.get("test", False):
            raise ValueError("wrong identity type")
        return claims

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
            self.wfile.write(("event: " + name + "\ndata: " + json.dumps({"content": content, "private": "must-not-leak"}) + "\n\n").encode())
            self.wfile.flush()
        def heartbeat():
            self.wfile.write(b": upstream-alive\n\n")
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
                    time.sleep(0.25)
        except (BrokenPipeError, ConnectionResetError):
            pass
        finally:
            with stream_lock:
                streams[request_id]["active"] = False

    def do_GET(self):
        path = urlsplit(self.path)
        if path.path == "/sse-control/state":
            with stream_lock:
                state = {key: {"active": value["active"], "mode": value["mode"]} for key, value in streams.items()}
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

    def do_POST(self):
        path = urlsplit(self.path)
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
            self.send_json(200, {"ok": False, "error": {"code": "business-conflict", "private": "raw upstream error"}})
            return
        if match[1] == "unrecognized":
            self.send_json(200, {"ok": False, "error": {"code": "other", "private": "raw upstream error"}})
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
                assert self.headers["Authorization"] == "Bearer " + self.headers["X-Api-Param-Credential"]
                result["flag"] = body["flag"]
                for key in ("comment", "tags"):
                    if key in body:
                        result[key] = body[key]
                result["items"] = [{"name": "listed", "sensitive": "rotated value"}]
                if match[1] == "drift":
                    result["items"][0]["name"] = {"private": "raw upstream object"}
        except (AssertionError, KeyError, OSError, TypeError, ValueError):
            self.send_json(400, {"private": "not exposed"})
            return
        print(f"verified request_id={claims['request_id']}", flush=True)
        self.send_json(200, {"ok": True, "result": result, "private": "not exposed"})


ThreadingHTTPServer(("", 8080), Handler).serve_forever()
