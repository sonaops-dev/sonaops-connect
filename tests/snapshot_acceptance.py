"""Release integrity and polling checks for the disposable Compose stack."""

import time


VERSION = "sonaops_gateway_release_version"
GENERATION = "sonaops_gateway_release_generation"
DESIRED_GENERATION = "sonaops_gateway_desired_generation"
SCHEMA = "sonaops_gateway_release_schema_version"
FAILURES = "sonaops_gateway_release_load_failures_total"
CURRENT_SCHEMA = 14


def _release_metrics(compose):
    result = compose(
        "exec",
        "-T",
        "gateway",
        "wget",
        "-qO-",
        "http://127.0.0.1:28410/metrics",
        capture=True,
    )
    keys = {VERSION, GENERATION, DESIRED_GENERATION, SCHEMA, FAILURES}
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
            INSERT INTO gateway.versions(snapshot, kind, actor, actor_type, actor_name, note)
            SELECT {snapshot_expression}, 'system', actor, actor_type, actor_name, 'Isolated snapshot acceptance'
            FROM gateway.versions
            WHERE id = {original} AND snapshot->>'schema_version' = '{CURRENT_SCHEMA}'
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


def check_snapshot_integrity(
    sql, compose, call, anon, token, release_id, read_status=None, assert_policy=None
):
    original = int(release_id)
    baseline = sql(f"""
        SELECT current.generation
        FROM gateway.active AS current
        JOIN gateway.versions AS version ON version.id = current.version_id
        WHERE current.singleton AND version.id = {original}
        AND version.snapshot->>'schema_version' = '{CURRENT_SCHEMA}'
    """).stdout.strip()
    assert baseline
    _wait_for_release(compose, original, int(baseline), CURRENT_SCHEMA)
    expected = call(anon, token)

    # Activate an otherwise equivalent release permanently without any Redis notification.
    equivalent, generation = _inject_release(sql, original, "snapshot")
    loaded = _wait_for_release(compose, equivalent, generation, CURRENT_SCHEMA)

    try:
        _, rejected = _inject_release(sql, original, "jsonb_set(snapshot, '{schema_version}', '1')")
        rejected_metrics = _wait_for_metrics(
            compose,
            lambda metrics: (
                metrics[DESIRED_GENERATION] == rejected and metrics[FAILURES] > loaded[FAILURES]
            ),
            "a rejected schema version",
        )
        if read_status:
            assert read_status()["attempted_generation"] == rejected
            assert read_status()["error"]
        _, damaged = _inject_release(
            sql,
            original,
            "jsonb_set(snapshot, '{payload_hash}', to_jsonb(repeat('g', 64)))",
        )
        retained = _wait_for_metrics(
            compose,
            lambda metrics: (
                metrics[DESIRED_GENERATION] == damaged
                and metrics[FAILURES] > rejected_metrics[FAILURES]
            ),
            "a rejected snapshot digest",
        )
        assert (retained[VERSION], retained[GENERATION], retained[SCHEMA]) == (
            equivalent,
            generation,
            CURRENT_SCHEMA,
        )
        if read_status:
            assert read_status()["attempted_generation"] == damaged
            assert read_status()["error"]
        _, bad_policy = _inject_release(
            sql,
            original,
            "jsonb_set(snapshot, '{payload,policy,token_seconds}', '777')",
        )
        _wait_for_metrics(
            compose,
            lambda metrics: (
                metrics[DESIRED_GENERATION] == bad_policy and metrics[FAILURES] > retained[FAILURES]
            ),
            "a rejected policy digest",
        )
        if read_status:
            assert read_status()["attempted_generation"] == bad_policy
        if assert_policy:
            assert_policy()
        response = call(anon, token)
        assert (response["code"], response["data"]) == (expected["code"], expected["data"])
        # A running peer must withdraw readiness immediately, then stop serving
        # its retained plan after the convergence grace period. Repeated polls
        # and different invalid generations must not reset that deadline.
        not_ready = compose(
            "exec",
            "-T",
            "gateway",
            "wget",
            "-q",
            "-T",
            "3",
            "-O",
            "-",
            "http://127.0.0.1:28410/readyz",
            capture=True,
            check=False,
        )
        assert not_ready.returncode != 0
        deadline = time.monotonic() + 35
        while True:
            try:
                fenced = call(anon, token, expected=503)
                assert fenced["code"] == "RELEASE_NOT_CONVERGED", fenced
                break
            except AssertionError:
                if time.monotonic() >= deadline:
                    raise
                time.sleep(0.5)
        retained = _release_metrics(compose)
        assert (retained[VERSION], retained[GENERATION]) == (equivalent, generation)
        print(
            "PASS live invalid-load Gateway withdraws readiness and fences calls after bounded convergence grace",
            flush=True,
        )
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
        _wait_for_release(compose, original, int(restored.stdout.strip()), CURRENT_SCHEMA)

    assert call(anon, token)["data"] == expected["data"]
    print(
        "PASS polling without notification, rejected schema and digest, last valid snapshot retention",
        flush=True,
    )
