"""Exercise portal-generated clients against synthetic loopback HTTP and WS peers."""

import hashlib
import base64
import http.server
import json
import os
import pathlib
import secrets
import subprocess
import tempfile
import threading
from websockets.sync.server import serve

root = pathlib.Path(__file__).resolve().parents[1]
work = root / ".local" / "clients"
work.mkdir(parents=True, exist_ok=True)
token = secrets.token_urlsafe()
key = secrets.token_urlsafe()
binary = bytes(range(256))
expected = {"hello": "VALUE"}
schema = {
    "type": "object",
    "required": ["hello"],
    "properties": {"hello": {"type": "string", "default": "DO_NOT_COPY"}},
}


def check(headers):
    assert headers.get("Authorization") == "Bearer " + token
    assert headers.get("X-Test") == "VALUE"


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        check(self.headers)
        assert self.headers["Idempotency-Key"] == key
        data = self.rfile.read(int(self.headers["Content-Length"]))
        if self.path == "/raw?required=VALUE":
            assert data == binary
            assert (
                self.headers["Content-Digest"]
                == "sha-256=:" + base64.b64encode(hashlib.sha256(data).digest()).decode() + ":"
            )
            response = binary
        else:
            assert self.path == "/events?required=VALUE"
            assert json.loads(data) == expected
            response = b"event: done\ndata: {}\n\n"
        self.send_response(200)
        self.end_headers()
        self.wfile.write(response)


def peer(ws):
    check(ws.request.headers)
    assert ws.request.path == "/socket?required=VALUE"
    assert json.loads(ws.recv()) == expected
    ws.send("ok")
    ws.close()


def execute(lang, src, cwd, env):
    filename, cmd = {
        "command": ("call.sh", ["bash", "call.sh"]),
        "go": ("call.go", ["go", "run", str(cwd / "call.go")]),
        "java": ("Client.java", ["java", "Client.java"]),
        "csharp": ("Program.cs", ["dotnet", "run", "--file", "Program.cs"]),
        "python": ("call.py", ["python3", "call.py"]),
        "node": ("call.js", ["node", "--input-type=module", "-"]),
    }[lang]
    (cwd / filename).write_text(src)
    if lang == "go":
        (cwd / "go.mod").write_bytes((root / "go.mod").read_bytes())
        (cwd / "go.sum").write_bytes((root / "go.sum").read_bytes())
    return subprocess.run(
        cmd,
        input=src.encode() if lang == "node" else None,
        cwd=cwd,
        stdout=subprocess.PIPE,
        env=env,
        timeout=90,
        check=True,
    ).stdout


with (
    http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler) as httpd,
    serve(peer, "127.0.0.1", 0) as wsd,
    tempfile.TemporaryDirectory(dir=work) as tmp,
):
    for server in [httpd, wsd]:
        threading.Thread(target=server.serve_forever, daemon=True).start()
    env = dict(
        os.environ,
        API_ORIGIN=f"http://127.0.0.1:{httpd.server_port}",
        WEBSOCKET_ORIGIN=f"ws://127.0.0.1:{wsd.socket.getsockname()[1]}",
        ACCESS_TOKEN=token,
        IDEMPOTENCY_KEY=key,
        NO_PROXY="127.0.0.1",
        no_proxy="127.0.0.1",
    )
    cwd = pathlib.Path(tmp)
    (cwd / "body.bin").write_bytes(binary)
    for mode, response in [
        ("events", b"event: done\ndata: {}\n\n"),
        ("raw", binary),
        ("socket", b"ok"),
    ]:
        req = {"headers": {"X-Test": {"required": True}}, "query": {"required": {"required": True}}}
        api = {
            "method": "POST",
            "path": "/" + mode,
            "request_mode": "transform",
            "response_mode": "transform",
            "public_request": req,
            "public_response": {"mode": "events" if mode == "events" else "single"},
            "call_policy": {"idempotency": {"required": True}},
        }
        if mode == "socket":
            api.update(method="GET", websocket_policy={"client_message": schema})
        elif mode == "raw":
            req["raw"] = {"media_types": ["application/octet-stream"]}
            api["task"] = {"role": "submit", "file_input": "raw_sha256_atomic"}
        else:
            req["body"] = schema
        result = subprocess.check_output(
            [
                "node",
                "--input-type=module",
                "-e",
                "import {publicRequest} from './web/portal/src/publicRequest.ts'; console.log(JSON.stringify(publicRequest(JSON.parse(process.argv[1]))))",
                json.dumps(api),
            ],
            cwd=root,
        )
        assert b"DO_NOT_COPY" not in result
        for lang, src in json.loads(result).items():
            if lang == "http" or not src:
                continue
            out = execute(lang, src, cwd, env)
            assert (out.strip() if mode == "socket" else out) == response, (lang, len(out))
            print(mode, lang, "ok", flush=True)
    wsd.shutdown()
    httpd.shutdown()
