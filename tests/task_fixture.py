"""Durable, owner-scoped asynchronous business fixture, independent of the gateway."""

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


def connect():
    db = sqlite3.connect(DATABASE, timeout=10)
    db.row_factory = sqlite3.Row
    return db


with connect() as db:
    db.execute("PRAGMA journal_mode=WAL")
    db.execute("""CREATE TABLE IF NOT EXISTS jobs (
        id TEXT PRIMARY KEY, owner TEXT NOT NULL, idem_key TEXT NOT NULL,
        digest TEXT NOT NULL, input TEXT NOT NULL, state TEXT NOT NULL,
        created REAL NOT NULL, finish REAL NOT NULL, UNIQUE(owner,idem_key))""")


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


Thread(target=advance, daemon=True).start()


def representation(row):
    state = row["state"]
    progress = 100 if state == "succeeded" else 0
    if state == "running":
        progress = min(
            99, int(100 * (time.time() - row["created"]) / (row["finish"] - row["created"]))
        )
    return {"task_id": row["id"], "state": state, "progress": progress}


def task_route(handler, path):
    if path.path != "/jobs" and not path.path.startswith("/jobs/"):
        return False
    try:
        claims = handler.claims()
        owner = claims["developer_id"] + "/" + claims["sub"]
    except (KeyError, ValueError, OSError):
        handler.send_json(403, {"private": "untrusted identity"})
        return True
    if path.path == "/jobs" and handler.command == "POST":
        raw = read_body(handler)
        payload = json.loads(raw)
        key = handler.headers.get("Idempotency-Key", "")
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
                duration = 10 if payload["input"] in {"slow", "unknown"} else 1.5
                db.execute(
                    "INSERT INTO jobs VALUES(?,?,?,?,?,'queued',?,?)",
                    (str(uuid4()), owner, key, digest, payload["input"], now, now + duration),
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
    suffix = path.path.removeprefix("/jobs/")
    with connect() as db:
        if suffix.startswith("requests/"):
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
        if handler.command == "DELETE":
            if row["state"] in {"succeeded", "failed"}:
                handler.send_json(409, {"private": "terminal task cannot be cancelled"})
                return True
            db.execute("UPDATE jobs SET state='cancelled' WHERE id=?", (row["id"],))
            row = db.execute("SELECT * FROM jobs WHERE id=?", (row["id"],)).fetchone()
    if suffix.endswith("/result"):
        if row["state"] != "succeeded":
            handler.send_json(409, {"private": "task result is not ready"})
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
