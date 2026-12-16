"""Private HTTPS backend, OAuth issuer and mTLS peer for M7 acceptance."""

import base64
import hashlib
import hmac
import json
import secrets
import ssl
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

root = Path("/run/m7-auth")
config = json.loads((root / "config.json").read_text())
lock = threading.Lock()
state = {"token_requests": {}, "business_requests": {}, "tokens": {}}


def decode(value):
    return base64.urlsafe_b64decode(value + "=" * (-len(value) % 4))


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *_):
        pass

    def json(self, status, value):
        data = json.dumps(value).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_HEAD(self):
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def do_POST(self):
        path = urlsplit(self.path).path
        if not path.startswith("/oauth/"):
            self.json(404, {})
            return
        with lock:
            state["token_requests"][path] = state["token_requests"].get(path, 0) + 1
        body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        form = parse_qs(body.decode())
        method = "post" if path.endswith("/post") else "basic"
        if method == "basic":
            expected = (
                "Basic "
                + base64.b64encode(
                    (config["client_id"] + ":" + config["client_secret"]).encode()
                ).decode()
            )
            valid = hmac.compare_digest(self.headers.get("Authorization", ""), expected)
        else:
            valid = form.get("client_id") == [config["client_id"]] and form.get(
                "client_secret"
            ) == [config["client_secret"]]
            valid = valid and "Authorization" not in self.headers
        if (
            not valid
            or form.get("grant_type") != ["client_credentials"]
            or form.get("scope") != ["read"]
        ):
            self.json(401, {"error": "invalid_client"})
            return
        if path.endswith("/redirect"):
            self.send_response(302)
            self.send_header("Location", "https://127.0.0.1:8443/oauth/token")
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        if path.endswith("/failure"):
            self.json(503, {"error": "temporarily_unavailable"})
            return
        if path.endswith("/slow"):
            time.sleep(5)
        token = secrets.token_urlsafe(32)
        ttl = 4 if path.endswith("/short") else 120
        with lock:
            state["tokens"][token] = time.time() + ttl
        try:
            self.json(200, {"access_token": token, "token_type": "Bearer", "expires_in": ttl})
        except (BrokenPipeError, ConnectionResetError):
            pass

    def identity(self, value):
        try:
            header, payload, signature = value.split(".")
            metadata, claims = json.loads(decode(header)), json.loads(decode(payload))
            key = json.loads((Path("/run/fixture-keys") / metadata["kid"]).read_text())
            expected = hmac.digest(
                decode(key["secret"]), (header + "." + payload).encode(), hashlib.sha256
            )
            assert hmac.compare_digest(expected, decode(signature))
            assert metadata["alg"] == "HS256" and claims["iss"] == "sonaops-gateway"
            assert (
                claims["exp"] > time.time() and claims["request_id"] == self.headers["X-Request-ID"]
            )
            assert claims["aud"] in (key["audience"], [key["audience"]])
            return True
        except (ValueError, KeyError, OSError, AssertionError):
            return False

    def do_GET(self):
        path = urlsplit(self.path).path
        if path == "/health":
            self.json(200, {"ok": True})
            return
        if path == "/stats":
            with lock:
                self.json(200, {k: dict(v) for k, v in state.items() if k != "tokens"})
            return
        pieces = path.strip("/").split("/")
        if len(pieces) != 2 or pieces[0] not in ("auth", "events"):
            self.json(404, {})
            return
        mode = pieces[1]
        supplied = self.headers.get("Authorization", "")
        identity = self.headers.get("X-Sonaops-Identity", "")
        echo = ""
        valid = False
        value = mode
        if mode == "none":
            valid, echo = not supplied and not self.headers.get("X-Backend-Key"), "public"
        elif mode == "basic":
            echo = (
                "Basic "
                + base64.b64encode(
                    (config["username"] + ":" + config["password"]).encode()
                ).decode()
            )
            valid = hmac.compare_digest(supplied, echo)
        elif mode == "bearer":
            echo = config["bearer"]
            valid = hmac.compare_digest(supplied, "Bearer " + echo)
        elif mode == "api_key":
            echo = config["api_key"]
            valid = not supplied and hmac.compare_digest(
                self.headers.get("X-Backend-Key", ""), echo
            )
        elif mode == "oauth2_client_credentials":
            echo = supplied.removeprefix("Bearer ")
            with lock:
                valid = (
                    supplied.startswith("Bearer ") and state["tokens"].get(echo, 0) > time.time()
                )
        elif mode == "signed_identity":
            echo = supplied.removeprefix("Bearer ")
            valid = supplied.startswith("Bearer ") and self.identity(echo)
        elif mode == "mtls":
            cert = self.connection.getpeercert()
            names = [v for group in cert.get("subject", ()) for k, v in group if k == "commonName"]
            valid, echo = len(names) == 1 and names[0].startswith("m7-client-"), "public"
            value = names[0] if names else "missing"
        if identity and not self.identity(identity):
            valid = False
        if not valid:
            self.json(401, {"error": "authentication_rejected"})
            return
        with lock:
            state["business_requests"][path] = state["business_requests"].get(path, 0) + 1
        payload = {
            "value": value,
            "echo": echo,
            "caller_identity": bool(identity),
            "private": config["password"],
        }
        if pieces[0] == "auth":
            self.json(200, payload)
            return
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Connection", "close")
        self.end_headers()
        try:
            self.wfile.write(("event: token\ndata: " + json.dumps(payload) + "\n\n").encode())
            self.wfile.flush()
            for _ in range(160):
                time.sleep(0.25)
                self.wfile.write(b": alive\n\n")
                self.wfile.flush()
        except (BrokenPipeError, ConnectionResetError):
            pass
        self.close_connection = True


def serve(port, require_certificate):
    server = ThreadingHTTPServer(("0.0.0.0", port), Handler)
    server.request_queue_size = 128
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.minimum_version = ssl.TLSVersion.TLSv1_2
    tls.load_cert_chain(root / "server.pem", root / "server-key.pem")
    tls.load_verify_locations(root / "ca.pem")
    tls.verify_mode = ssl.CERT_REQUIRED if require_certificate else ssl.CERT_OPTIONAL
    server.socket = tls.wrap_socket(server.socket, server_side=True)
    server.serve_forever()


threading.Thread(target=serve, args=(9443, True), daemon=True).start()
serve(8443, False)
