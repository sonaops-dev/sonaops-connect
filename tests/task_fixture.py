"""Durable, owner-scoped asynchronous business fixture, independent of the gateway."""

import base64
import hashlib
import json
import socket
import sqlite3
import time
from threading import Thread
from urllib.parse import unquote
from uuid import uuid4

from raw_fixture import PDF, read_body

DATABASE = "/tmp/sonaops-async-jobs.db"
TERMINAL = {"succeeded", "failed", "cancelled"}
KEY_RETENTION = 86400
RESULT_RETENTION = 3 * 86400
STATUS_RETENTION = 7 * 86400


def connect():
    db = sqlite3.connect(DATABASE, timeout=10)
    db.row_factory = sqlite3.Row
    return db


def start_task_fixture():
    with connect() as db:
        db.execute("PRAGMA journal_mode=WAL")
        db.execute("""CREATE TABLE IF NOT EXISTS jobs (
            id TEXT PRIMARY KEY, owner TEXT NOT NULL, idem_key TEXT NOT NULL,
            digest TEXT NOT NULL, input TEXT NOT NULL, state TEXT NOT NULL,
            created REAL NOT NULL, finish REAL, UNIQUE(owner,idem_key))""")
    Thread(target=advance, daemon=True).start()


def advance():
    while True:
        with connect() as db:
            now = time.time()
            db.execute(
                "UPDATE jobs SET state='running' WHERE state='queued' AND created<?", (now - 0.3,)
            )
            db.execute(
                """UPDATE jobs SET state=CASE WHEN input='fail' THEN 'failed' ELSE 'succeeded' END
                WHERE state='running' AND finish<=?""",
                (now,),
            )
        time.sleep(0.1)


def representation(row):
    state = row["state"]
    progress = 100 if state == "succeeded" else 0
    if state == "running" and row["finish"] is not None:
        progress = min(
            99, int(100 * (time.time() - row["created"]) / (row["finish"] - row["created"]))
        )
    return {"task_id": row["id"], "state": state, "progress": progress}


def task_route(handler, path):
    base = "/" + path.path.split("/", 2)[1]
    if base not in {"/jobs", "/file-jobs"}:
        return False
    try:
        claims = handler.claims()
        owner = base + "/" + claims["developer_id"] + "/" + claims["sub"]
    except (KeyError, ValueError, OSError):
        handler.send_json(403, {"private": "untrusted identity"})
        return True
    if path.path == base and handler.command == "POST":
        raw = read_body(handler)
        key = handler.headers.get("Idempotency-Key", "")
        if base == "/file-jobs":
            computed = base64.b64encode(hashlib.sha256(raw).digest()).decode()
            declared = handler.headers.get("Content-Digest", "")
            digest = handler.headers.get("X-Sonaops-Request-Digest", "")
            length = handler.headers.get("Content-Length")
            if (
                (length is not None and int(length) != len(raw))
                or declared != f"sha-256=:{computed}:"
                or not digest.startswith("sha256:")
            ):
                handler.send_json(400, {"private": "invalid content digest"})
                return True
            payload = {"input": "verified-file"}
        else:
            payload = json.loads(raw)
            digest = hashlib.sha256(raw).hexdigest()
        if not key:
            handler.send_json(400, {"private": "missing durable key"})
            return True
        with connect() as db:
            db.execute("BEGIN IMMEDIATE")
            row = db.execute(
                "SELECT * FROM jobs WHERE owner=? AND idem_key=?", (owner, key)
            ).fetchone()
            if row and row["digest"] != digest:
                handler.send_json(409, {"private": "idempotency conflict"})
                return True
            created = row is None
            if created:
                now = time.time()
                duration = 10 if payload["input"] == "unknown" else 1.5
                if payload["input"] == "expired-result":
                    # Seed a completed task whose status outlives its result and key.
                    now -= 4 * 86400
                state = "succeeded" if payload["input"] == "expired-result" else "queued"
                finish = None if payload["input"] == "wait-for-cancel" else now + duration
                db.execute(
                    "INSERT INTO jobs VALUES(?,?,?,?,?,?,?,?)",
                    (
                        str(uuid4()),
                        owner,
                        key,
                        digest,
                        payload["input"],
                        state,
                        now,
                        finish,
                    ),
                )
                row = db.execute(
                    "SELECT * FROM jobs WHERE owner=? AND idem_key=?", (owner, key)
                ).fetchone()
        # Persist before a deliberately lost response. A retry with the same key
        # can only recover this task, never execute the business operation twice.
        if created and payload["input"] == "unknown":
            handler.connection.shutdown(socket.SHUT_RDWR)
            handler.connection.close()
            return True
        handler.send_json(202, {**representation(row), "private": "not public"})
        return True
    suffix = path.path.removeprefix(base + "/")
    lookup = suffix.startswith("requests/")
    with connect() as db:
        if handler.command == "DELETE":
            db.execute("BEGIN IMMEDIATE")
        if lookup:
            key = unquote(suffix.removeprefix("requests/").removesuffix("/task"))
            row = db.execute(
                "SELECT * FROM jobs WHERE owner=? AND idem_key=?", (owner, key)
            ).fetchone()
        else:
            task_id = unquote(suffix.split("/", 1)[0])
            row = db.execute("SELECT * FROM jobs WHERE id=?", (task_id,)).fetchone()
            if row and row["owner"] != owner:
                handler.send_json(403, {"private": "task belongs to another application"})
                return True
        if not row:
            handler.send_json(404, {"private": "not found"})
            return True
        now = time.time()
        if (lookup and now - row["created"] >= KEY_RETENTION) or (
            row["state"] in TERMINAL and now - row["finish"] >= STATUS_RETENTION
        ):
            handler.send_json(410, {"private": "task or recovery key expired"})
            return True
        if handler.command == "DELETE":
            if row["state"] in {"succeeded", "failed"}:
                handler.send_json(409, {"private": "terminal task cannot be cancelled"})
                return True
            if row["state"] != "cancelled":
                db.execute(
                    "UPDATE jobs SET state='cancelled', finish=? WHERE id=?", (now, row["id"])
                )
                row = db.execute("SELECT * FROM jobs WHERE id=?", (row["id"],)).fetchone()
    if suffix.endswith("/result"):
        if row["state"] != "succeeded":
            status = {"failed": 422, "cancelled": 424}.get(row["state"], 409)
            handler.send_json(status, {"private": "task result unavailable"})
        elif time.time() - row["finish"] >= RESULT_RETENTION:
            handler.send_json(410, {"private": "result expired"})
        else:
            handler.send_response(200)
            handler.send_header("Content-Type", "application/pdf")
            handler.send_header("Content-Length", str(len(PDF)))
            handler.end_headers()
            handler.wfile.write(PDF)
        return True
    if suffix.endswith("/events"):
        handler.send_response(200)
        handler.send_header("Content-Type", "text/event-stream")
        handler.end_headers()
        try:
            while True:
                with connect() as db:
                    row = db.execute(
                        "SELECT * FROM jobs WHERE id=? AND owner=?", (row["id"], owner)
                    ).fetchone()
                event = "done" if row["state"] in TERMINAL else "progress"
                handler.wfile.write(
                    (
                        "event: "
                        + event
                        + "\ndata: "
                        + json.dumps({**representation(row), "private": "hidden"})
                        + "\n\n"
                    ).encode()
                )
                handler.wfile.flush()
                if event == "done":
                    break
                time.sleep(0.2)
        except (BrokenPipeError, ConnectionResetError):
            pass
        return True
    handler.send_json(200, {**representation(row), "private": "hidden"})
    return True
