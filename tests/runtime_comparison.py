"""Alternate HTTP and TLS against the same two-hop ingress and application."""

import json
from functools import partial
from pathlib import Path
from urllib.parse import urlsplit

from capacity_acceptance import assert_capacity, host_resources, measure_capacity
from drain_acceptance import check_graceful_gateway_drain, drain_credential


def check_runtime_comparison(
    a, open_stream, event, fixture, fixture_service, developer, base_api, routes
):
    assert a.tls_proxy, "Run ./tests/acceptance.sh runtime-comparison --tls"
    plain = "http://" + urlsplit(a.public).netloc
    https = a.public
    app_id, token = drain_credential(a, developer, base_api, routes, "HTTP TLS paired load")
    # Durations are captured in the same fixture stack. No unrelated acceptance
    # tests run alongside these workloads.
    report = host_resources() | {
        "paired_rounds": [],
        "direct_http_control": None,
        "drain_rounds": [],
    }
    destination = Path(".local/runtime-http-tls-comparison.json")

    def save():
        destination.write_text(json.dumps(report, indent=2) + "\n")

    def capacity(origin, headers=None):
        return measure_capacity(
            a,
            token,
            app_id,
            lambda kind: open_stream(
                kind, origin=origin, access_token=token, extra_headers=headers
            ),
            event,
            fixture,
            origin,
            headers,
        )

    order = [(plain, https), (https, plain), (plain, https)]
    for number, pair in enumerate(order, start=1):
        round_result = {"round": number, "measurements": []}
        report["paired_rounds"].append(round_result)
        for origin in pair:
            measured = capacity(origin)
            round_result["measurements"].append(measured)
            save()
            print(f"R24 round {number} {origin}: {json.dumps(measured)}", flush=True)

    # This targets the original HTTP front door directly, with the same Host
    # needed by the dual-transport deployment. It isolates the additional proxy hop.
    report["direct_http_control"] = capacity(
        "http://127.0.0.1:" + a.settings["API_PORT"], {"Host": urlsplit(https).netloc}
    )
    save()
    print("R24 direct edge HTTP control: " + json.dumps(report["direct_http_control"]), flush=True)

    for number, pair in enumerate(order, start=1):
        for origin in pair:
            scheme = urlsplit(origin).scheme
            drain_app, drain_token = drain_credential(
                a, developer, base_api, routes, f"Drain comparison {number} {scheme}"
            )
            measured = check_graceful_gateway_drain(
                a,
                partial(open_stream, origin=origin, access_token=drain_token),
                event,
                fixture_service,
                drain_app,
                count=3,
            )
            report["drain_rounds"].append({"round": number, "origin": origin, **measured})
            save()
            print(f"R25 round {number} {origin}: {json.dumps(measured)}", flush=True)

    for round_result in report["paired_rounds"]:
        for measured in round_result["measurements"]:
            assert_capacity(measured)
    assert_capacity(report["direct_http_control"])
    assert all(not measured["errors"] for measured in report["drain_rounds"]), report[
        "drain_rounds"
    ]
    print(
        "PASS three alternating HTTP/TLS capacity pairs, direct edge control, and six graceful exits",
        flush=True,
    )
