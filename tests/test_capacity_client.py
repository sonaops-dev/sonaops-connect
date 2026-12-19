"""Exercise load guardrails before any Compose deployment."""

import unittest
from unittest.mock import patch

from capacity_client import run, workload


class CapacityClientTest(unittest.TestCase):
    def test_budgets(self):
        self.assertEqual(workload({})["json_calls"], 100)
        self.assertEqual(
            workload(
                {"CAPACITY_STREAMS": "64", "CAPACITY_CALLS": "400", "CAPACITY_CONCURRENCY": "32"}
            )["baseline_json_concurrency"],
            32,
        )
        for name, value in (
            ("CALLS", "401"),
            ("CALLS", "0"),
            ("CONCURRENCY", "33"),
            ("STREAMS", "65"),
            ("STREAMS", "1e1"),
        ):
            with self.subTest(name=name, value=value), self.assertRaises(ValueError):
                workload({"CAPACITY_" + name: value})
        with self.assertRaises(ValueError):
            workload({"CAPACITY_CALLS": "10", "CAPACITY_CONCURRENCY": "11"})

    def test_loopback_only(self):
        job = dict(count=1, concurrency=1, token="sentinel", ca="", port=4242)
        with patch("socket.create_connection", side_effect=TimeoutError) as dial:
            for extra in (
                dict(origin="https://example.org"),
                dict(port=0),
                dict(count=401),
                dict(concurrency=True),
                dict(token="x\nheader"),
            ):
                with self.assertRaises(ValueError):
                    run(job | extra)
            dial.assert_not_called()
            result = run(job)
            dial.assert_called_once_with(("127.0.0.1", 4242), timeout=5)
            self.assertEqual(result["samples"], [{"error": "TimeoutError"}])
            self.assertNotIn("sentinel", str(result))
