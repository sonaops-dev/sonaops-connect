"""Opaque HTTP body routes served by the existing authenticated upstream fixture."""

import hashlib
import json
import time

PDF = b"%PDF-1.7\nsonaops-file\x00\xff\n%%EOF\n"


def read_body(handler):
    if handler.headers.get("Transfer-Encoding", "").lower() == "chunked":
        output = bytearray()
        while True:
            size = int(handler.rfile.readline().strip().split(b";", 1)[0], 16)
            if size == 0:
                while handler.rfile.readline().strip():
                    pass
                break
            output.extend(handler.rfile.read(size))
            assert handler.rfile.read(2) == b"\r\n"
            if len(output) > 4 << 20:
                raise ValueError("fixture payload exceeded")
        return bytes(output)
    return handler.rfile.read(int(handler.headers.get("Content-Length", "0")))


def raw_route(handler, path):
    if not path.path.startswith("/raw/"):
        return False
    try:
        handler.claims()
        assert not handler.headers.get("Cookie")
        assert handler.headers.get("X-Sonaops-Identity") is None
    except (AssertionError, KeyError, OSError, TypeError, ValueError):
        handler.send_json(403, {"private": "trusted identity rejected"})
        return True
    mode = path.path.removeprefix("/raw/")
    body = read_body(handler) if handler.command == "POST" else b""
    if mode == "inspect":
        handler.send_json(
            200,
            {
                "bytes": len(body),
                "sha256": "sha256:" + hashlib.sha256(body).hexdigest(),
                "content_type": handler.headers.get("Content-Type"),
                "private": "not-exposed",
            },
        )
        return True
    if mode == "events":
        handler.send_response(200)
        handler.send_header("Content-Type", "text/event-stream")
        handler.end_headers()
        handler.wfile.write(b'event: token\ndata: {"content":"uploaded","private":"hidden"}\n\n')
        handler.wfile.flush()
        handler.wfile.write(b'event: finish\ndata: {"content":"complete"}\n\n')
        handler.wfile.flush()
        return True
    if mode == "error":
        handler.send_response(403)
        handler.send_header("Content-Type", "application/pdf")
        handler.end_headers()
        handler.wfile.write(b"private-error-must-not-leak")
        return True
    output = body if mode == "echo" else PDF
    handler.send_response(200)
    handler.send_header("Content-Type", "text/html" if mode == "wrong-type" else "application/pdf")
    handler.send_header("Content-Disposition", 'attachment; filename="../../report.pdf"')
    handler.send_header("Set-Cookie", "upstream_private=must-not-leak")
    handler.send_header("X-Private", "must-not-leak")
    if mode not in ("too-large", "slow"):
        handler.send_header("Content-Length", str(len(output)))
    handler.end_headers()
    try:
        handler.wfile.write(output)
        handler.wfile.flush()
        if mode == "too-large":
            time.sleep(0.2)
            handler.wfile.write(b"x" * 100000)
        elif mode == "slow":
            for _ in range(80):
                time.sleep(0.25)
                handler.wfile.write(b"x" * 1024)
                handler.wfile.flush()
    except (BrokenPipeError, ConnectionResetError):
        pass
    return True
