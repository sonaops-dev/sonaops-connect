"""Minimal WebSocket fixture used only by the isolated acceptance stack."""

import base64
import hashlib
import json
import os
import struct
import threading

lock = threading.Lock()
opened = active = 0


def accept_key(key):
    challenge = (key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode()
    return base64.b64encode(hashlib.sha1(challenge).digest()).decode()


def read_frame(stream, masked):
    header = stream.read(2)
    if not header:
        return None, b""
    first, second = header
    assert first & 0xF0 == 0x80 and bool(second & 0x80) == masked
    length = second & 0x7F
    if length == 126:
        length = struct.unpack("!H", stream.read(2))[0]
    assert length < 8192
    mask = stream.read(4) if masked else b""
    content = stream.read(length)
    assert len(content) == length
    if mask:
        content = bytes(value ^ mask[i % 4] for i, value in enumerate(content))
    return first & 0x0F, content


def write_frame(stream, opcode, content, masked=False):
    packet = bytes([0x80 | opcode])
    length = len(content)
    flag = 0x80 if masked else 0
    if length < 126:
        packet += bytes([flag | length])
    else:
        packet += bytes([flag | 126]) + struct.pack("!H", length)
    if masked:
        mask = os.urandom(4)
        packet += mask + bytes(value ^ mask[i % 4] for i, value in enumerate(content))
    else:
        packet += content
    stream.write(packet)
    stream.flush()


def socket_route(handler):
    try:
        claims = handler.claims()
        assert claims["sub"] and claims["developer_id"] and claims["api_id"]
        assert "Cookie" not in handler.headers and "Origin" not in handler.headers
        key = handler.headers["Sec-WebSocket-Key"]
        assert handler.headers["Upgrade"].lower() == "websocket"
    except (AssertionError, KeyError, ValueError, OSError):
        handler.send_json(403, {})
        return
    global opened, active
    with lock:
        opened += 1
        active += 1
    try:
        exchange(handler, key)
    finally:
        with lock:
            active -= 1


def exchange(handler, key):
    handler.protocol_version = "HTTP/1.1"
    handler.send_response(101)
    handler.send_header("Connection", "Upgrade")
    handler.send_header("Upgrade", "websocket")
    handler.send_header("Sec-WebSocket-Accept", accept_key(key))
    handler.end_headers()
    handler.wfile.flush()
    try:
        while True:
            opcode, data = read_frame(handler.rfile, True)
            if opcode is None:
                return
            if opcode == 8:
                write_frame(handler.wfile, 8, data)
                return
            if opcode == 9:
                write_frame(handler.wfile, 10, data)
            if opcode == 1:
                message = json.loads(data)
                assert set(message) == {"value"}
                if message["value"] == "fixture-counts":
                    with lock:
                        message["value"] = f"{opened}/{active}"
                reply = {"data": message["value"], "private": "upstream-only"}
                write_frame(handler.wfile, 1, json.dumps(reply).encode())
    except (AssertionError, BrokenPipeError, ConnectionResetError, ValueError):
        return
