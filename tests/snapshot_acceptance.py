"""Release compatibility and integrity checks for the disposable Compose stack."""

import time


VERSION = "sonaops_gateway_release_version"
GENERATION = "sonaops_gateway_release_generation"
SCHEMA = "sonaops_gateway_release_schema_version"
FAILURES = "sonaops_gateway_release_load_failures_total"


def _release_metrics(compose):
    result = compose(
        "exec", "-T", "gateway", "wget", "-qO-", "http://127.0.0.1:28410/metrics",
        capture=True,
    )
    keys = {VERSION, GENERATION, SCHEMA, FAILURES}
    metrics = {}
    for line in result.stdout.splitlines():
        name, separator, value = line.partition(" ")
        if separator and name in keys:
            metrics[name] = int(value)
    assert metrics.keys() == keys, f"missing release metrics: {sorted(keys - metrics.keys())}"
    return metrics


def _wait_for_metrics(compose, predicate, expected):
    deadline = time.monotonic() + 20
    while True:
        metrics = _release_metrics(compose)
        if predicate(metrics):
            return metrics
        if time.monotonic() >= deadline:
            raise AssertionError(f"expected {expected}, gateway reports {metrics}")
        time.sleep(0.35)


def _wait_for_release(compose, version, generation, schema):
    return _wait_for_metrics(
        compose,
        lambda m: (m[VERSION], m[GENERATION], m[SCHEMA]) == (version, generation, schema),
        f"loaded release {version}, generation {generation}, schema {schema}",
    )


def _inject_release(sql, original, snapshot_expression):
    chosen = sql(f"""
        WITH replacement AS (
            INSERT INTO gateway.versions(snapshot, actor, note)
            SELECT {snapshot_expression}, actor, 'Isolated snapshot acceptance'
            FROM gateway.versions
            WHERE id = {original} AND snapshot->>'schema_version' = '1'
            RETURNING id
        ), activated AS (
            UPDATE gateway.active AS current
            SET version_id = replacement.id, generation = current.generation + 1
            FROM replacement
            WHERE current.singleton
            RETURNING current.version_id, current.generation
        )
        SELECT version_id, generation FROM activated
    """)
    return tuple(map(int, chosen.stdout.strip().split("|")))


def check_snapshot_compatibility(sql, compose, call, anon, token, release_id):
    original = int(release_id)
    baseline = sql(f"""
        SELECT current.generation
        FROM gateway.active AS current
        JOIN gateway.versions AS version ON version.id = current.version_id
        WHERE current.singleton AND version.id = {original}
        AND version.snapshot->>'schema_version' = '1'
    """).stdout.strip()
    assert baseline, f"published V1 release {original} must be active before this check"
    _wait_for_release(compose, original, int(baseline), 1)
    expected = call(anon, token)
    inserted = []

    def assert_call_still_served():
        response = call(anon, token)
        assert (response["code"], response["data"]) == (expected["code"], expected["data"])

    try:
        legacy, legacy_generation = _inject_release(sql, original, "snapshot->'routes'")
        inserted.append(legacy)
        loaded = _wait_for_release(compose, legacy, legacy_generation, 0)
        assert_call_still_served()

        damaged, damaged_generation = _inject_release(
            sql, original,
            """jsonb_set(snapshot, '{payload_hash}', to_jsonb(
                CASE WHEN snapshot->>'payload_hash' = repeat('0', 64)
                     THEN repeat('f', 64) ELSE repeat('0', 64) END
            ))""",
        )
        inserted.append(damaged)
        assert damaged_generation > legacy_generation
        retained = _wait_for_metrics(
            compose,
            lambda metrics: metrics[FAILURES] > loaded[FAILURES],
            "a rejected snapshot recorded by the gateway",
        )
        assert (retained[VERSION], retained[GENERATION], retained[SCHEMA]) == (
            legacy, legacy_generation, 0,
        ), f"gateway switched away from the last valid snapshot: {retained}"
        assert_call_still_served()
    finally:
        restored = sql(f"""
            WITH activated AS (
                UPDATE gateway.active
                SET version_id = {original}, generation = generation + 1
                WHERE singleton
                RETURNING generation
            )
            SELECT generation FROM activated
        """)
        _wait_for_release(compose, original, int(restored.stdout.strip()), 1)
        if inserted:
            ids = ", ".join(str(version_id) for version_id in inserted)
            sql(f"DELETE FROM gateway.versions WHERE id IN ({ids})")

    assert_call_still_served()
    print("PASS snapshot polling, legacy compatibility, damaged V1 retention and recovery", flush=True)
