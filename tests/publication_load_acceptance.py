"""Measure live traffic through an ordinary reviewed API publication."""

import json
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from threading import Event
from uuid import UUID

from capacity_acceptance import TARGET, host_resources, latency_percentiles
from sample_fixtures import api_draft, review_change_set

API_COUNT = 100
CALL_COUNT = 300
CONCURRENCY = 10


def check_publication_load(a, admin, base, token, open_stream, event, fixture):
    assert a.tls_proxy
    directory = Path(".local") / ("publication-load-" + a.env.parent.name)
    directory.mkdir(mode=0o700)
    report = host_resources() | {
        "apis": API_COUNT,
        "calls_per_phase": CALL_COUNT,
        "concurrency": CONCURRENCY,
        "target_json_p95_ms": TARGET["json_p95_ms"],
    }

    def save():
        (directory / "report.json").write_text(json.dumps(report, indent=2) + "\n")

    print("Publication load evidence:", directory, flush=True)
    root = "/manage/admin"
    copies = [
        admin.post(
            a.console,
            root + "/apis",
            api_draft(
                dict(
                    base,
                    name=f"Publication load {i}",
                    path=f"/api/v1/publication-load-{i}/{{type}}",
                )
            ),
            201,
        )
        for i in range(API_COUNT)
    ]
    preview = admin.post(
        a.console, root + "/publish/plan", {"api_ids": [item["id"] for item in copies]}, 201
    )
    assert len(preview["candidates"]) == API_COUNT
    review = review_change_set(admin, a.console, preview)
    previous = admin.json(a.console, root + "/gateway-status")["release_id"]

    def call(started=None):
        begin = time.monotonic()
        if started is not None:
            started.set()
        result = a.call(a.Browser(), token)
        finished = time.monotonic()
        assert result["code"] == "OK" and result["data"]["query"] == "protocol"
        return begin, finished, UUID(result["request_id"])

    def summarize(name, samples):
        assert len({request_id for _, _, request_id in samples}) == CALL_COUNT
        latencies = [(end - start) * 1000 for start, end, _ in samples]
        report[name] = {"json_ms": latency_percentiles(latencies), "samples_ms": latencies}
        save()
        assert report[name]["json_ms"]["p95"] < TARGET["json_p95_ms"], report[name]["json_ms"]

    for _ in range(TARGET["warmup_json_calls"]):
        call()
    with open_stream("cancel", access_token=token) as stream:
        stream_id = UUID(stream.headers["X-Request-ID"])
        assert event(stream) == ("delta", {"text": "connected"})
        with ThreadPoolExecutor(max_workers=CONCURRENCY) as workers:
            baseline = list(workers.map(lambda _: call(), range(CALL_COUNT)))
            summarize("baseline", baseline)
            started = Event()
            pending = [workers.submit(call, started) for _ in range(CALL_COUNT)]
            assert started.wait(timeout=5), "no request entered the publication window"
            begin = time.monotonic()
            release = admin.post(
                a.console,
                root + f"/change-sets/{preview['id']}/publish",
                {"revision": review["revision"], "note": "Publish with live TLS traffic"},
            )
            finished = time.monotonic()
            during = [future.result() for future in pending]
            report["publish_ms"] = (finished - begin) * 1000
            report["overlapping_calls"] = sum(
                start < finished and end > begin for start, end, _ in during
            )
            summarize("publication", during)
            assert report["overlapping_calls"] > 0, "publication ran outside the traffic window"

        def deployed():
            versions = admin.json(a.console, root + "/versions")
            old = next(row for row in versions if row["id"] == previous)
            new = next(row for row in versions if row["id"] == release["version_id"])
            assert new["deployment"]["status"] == "effective"
            assert new["route_count"] == old["route_count"] + API_COUNT

        a.eventually(deployed)
        assert fixture("/sse-control/state")[str(stream_id)]["active"]
        _, _, after = call()

    def stream_released():
        assert not fixture("/sse-control/state")[str(stream_id)]["active"]

    a.eventually(stream_released, timeout=TARGET["release_seconds"])
    calls = {request_id for _, _, request_id in baseline + during} | {after}
    assert len(calls) == 2 * CALL_COUNT + 1
    ids = ",".join(f"'{request_id}'" for request_id in calls | {stream_id})

    def audited():
        rows = a.sql(
            f"SELECT request_id,version_id,status,outcome FROM audit.calls WHERE request_id IN ({ids})"
        ).stdout.splitlines()
        assert len(rows) == len(calls) + 1, "one audit entry is required per request"
        audit = {
            UUID(key): (int(version), int(status), outcome)
            for key, version, status, outcome in (row.split("|") for row in rows)
        }
        assert set(audit) == calls | {stream_id}
        assert audit[stream_id][:2] == (previous, 200)
        assert audit[stream_id][2] in ("cancelled", "disconnected")
        assert audit[after] == (release["version_id"], 200, "success")
        for request_id in calls:
            version, status, outcome = audit[request_id]
            assert version in (previous, release["version_id"])
            assert (status, outcome) == (200, "success")

    a.eventually(audited)
    report["previous_release"] = previous
    report["release"] = release["version_id"]
    report["audited_requests"] = len(calls) + 1
    save()
    print(
        f"PASS {API_COUNT} APIs published with {report['overlapping_calls']} overlapping HTTPS "
        f"calls, publish {report['publish_ms']:.1f} ms, "
        f"JSON percentiles {report['publication']['json_ms']}, in-flight SSE retained its release",
        flush=True,
    )
