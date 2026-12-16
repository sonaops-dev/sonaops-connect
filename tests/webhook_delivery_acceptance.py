"""Exercise D04 management and queue behavior with an isolated restricted recipient."""

import json
import os
import subprocess
from pathlib import Path
from uuid import UUID


def check_webhook_delivery(a):
    admin, developer, _ = a.setup()
    prefix = "/manage/admin/webhook-delivery"
    target_key = "restricted-fixture"
    url = "https://restricted-webhook.fixture.test/events"
    admin.post(
        a.console, prefix + "/targets", {"key": target_key, "url": "http://example.com/"}, 400
    )
    issued = admin.post(a.console, prefix + "/targets", {"key": target_key, "url": url}, 201)
    target_id = str(UUID(issued["target"]["id"]))
    assert issued["secret"].startswith("whsec_")
    assert issued["target"]["enabled"] is True
    targets = admin.json(a.console, prefix + "/targets")
    assert targets == [issued["target"]]
    rotate = admin.post(a.console, prefix + "/targets/" + target_key + "/rotate", {}, 201)
    assert rotate["target"]["id"] == target_id
    assert rotate["target"]["credential_id"] != issued["target"]["credential_id"]
    assert rotate["secret"] != issued["secret"]
    owner = a.provision(admin, api_ids=[])
    a.activate(developer, owner)
    developer.json(a.portal, prefix + "/targets", status=404)

    original = {
        "id": "delivery-fixture",
        "targets": [target_key],
        "payload": {"sensitive": "fixture-only"},
    }
    accepted = admin.post(a.console, prefix + "/events", original, 202)
    duplicate = admin.post(a.console, prefix + "/events", original, 202)
    assert duplicate["id"] == accepted["id"] and duplicate["replayed"] is True
    event_id = str(UUID(accepted["id"]))
    delivery_id = str(UUID(accepted["deliveries"][0]["id"]))
    admin.post(a.console, prefix + "/events", {**original, "payload": {"different": True}}, 409)

    delivery_path = prefix + "/targets/" + target_key + "/deliveries"
    attempt_path = prefix + "/deliveries/" + delivery_id + "/attempts"

    def assert_failed(count):
        deliveries = admin.json(a.console, delivery_path)
        assert len(deliveries) == 1
        assert deliveries[0]["state"] == "failed" and deliveries[0]["attempts"] == count, deliveries
        assert deliveries[0]["last_reason"] == "target_restricted"
        assert deliveries[0]["event_id"] == event_id
        history = admin.json(a.console, attempt_path)
        assert len(history) == count and history[-1]["reason"] == "target_restricted", history
        assert "fixture-only" not in json.dumps((deliveries, history))

    a.eventually(lambda: assert_failed(1))
    replayed = admin.post(a.console, prefix + "/deliveries/" + delivery_id + "/replay", {}, 202)
    assert replayed["id"] == delivery_id and replayed["replays"] == 1
    a.eventually(lambda: assert_failed(2))
    admin.send(
        a.console,
        prefix + "/targets/" + target_key + "/disable",
        method="POST",
        payload={},
        status=204,
    )
    admin.post(a.console, prefix + "/events", {**original, "id": "must-not-queue"}, 404)
    admin.post(a.console, prefix + "/deliveries/" + delivery_id + "/replay", {}, 409)
    audit = a.sql(
        "SELECT action, subject FROM audit.events WHERE action LIKE 'webhook.%' ORDER BY id"
    ).stdout
    expected = [
        ("webhook.target.create", target_id),
        ("webhook.target.rotate", target_id),
        ("webhook.event.accept", event_id),
        ("webhook.delivery.replay", delivery_id),
        ("webhook.target.disable", target_id),
    ]
    assert audit.splitlines() == ["|".join(item) for item in expected], audit
    metrics = a.compose(
        "exec", "-T", "server", "wget", "-qO-", "http://127.0.0.1:28410/metrics", capture=True
    ).stdout
    assert 'sonaops_webhook_deliveries{state="failed"} 1' in metrics
    assert 'sonaops_webhook_attempts{state="failed"} 2' in metrics
    assert "fixture-only" not in metrics and issued["secret"] not in metrics
    if os.getenv("SONAOPS_WEBHOOK_DELIVERY_BROWSER") == "1":
        credentials = Path(a.env).parent / "webhook-delivery-browser.json"
        try:
            credentials.write_text(json.dumps({"email": a.admin_email, "password": a.password}))
            subprocess.run(
                [
                    "pnpm",
                    "exec",
                    "node",
                    "web/webhook-delivery-browser-acceptance.mjs",
                    str(a.env),
                    str(credentials),
                ],
                check=True,
            )
        finally:
            credentials.unlink(missing_ok=True)
    print(
        "PASS D04 management, target policy, event deduplication, audit, replay and metrics",
        flush=True,
    )
