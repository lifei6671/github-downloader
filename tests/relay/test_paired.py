import unittest
from datetime import date, timedelta

from paired import evaluate


def window(day):
    rows = []
    for i in range(30):
        current = str(day + timedelta(days=i // 10))
        base = dict(ok=True, verified=True, published=True, sole_group="stable", requests=1, bytes=1024,
                    first_ms=100, total_ms=1000, fallbacks=0)
        evidence = dict(Comparable=True, Exclusion="", Static="a", Proposed="b")
        times = [current + "T09:00:00", current + "T09:01:00"]
        row = dict(network=str(i % 2), asset=str(i % 10), cache="cold", comparable=True, violation=False,
                   reproduced_failure=False, day=current,
                   b=dict(base, start=times[i % 2], RelayRound=dict(evidence, FirstAttempt="a", FirstSend="a")),
                   c=dict(base, start=times[1 - i % 2], first_ms=80, total_ms=800,
                          RelayRound=dict(evidence, FirstAttempt="b", FirstSend="b")))
        rows.append(row)
    return dict(start=str(day), pairs=rows)


class Gates(unittest.TestCase):
    def test_expansion(self):
        limits = dict(minimum=10, first_ms=10, total_ratio=.1, requests=1, bytes=1024)
        sample = window(date(2026, 12, 1))
        plan = dict(stage="P0", frozen="fixture", registered=True, windows=[sample],
                    independent_new=["new"], baseline_groups=["stable"],
                    limits={"0/cold": limits, "1/cold": limits})
        rows = sample["pairs"]
        with self.assertRaises(ValueError):
            evaluate(plan)
        rows[0]["b"]["ok"] = False
        with self.assertRaises(ValueError):
            evaluate(plan)
        rows[0]["c"]["sole_group"] = "new"
        report = evaluate(plan)[0]["outcome"]
        self.assertEqual(report["rescued"], 1)
        self.assertEqual(report["strata"]["0/cold"]["b"]["failures"], 1)
        self.assertEqual(report["strata"]["0/cold"]["c"]["total_ms"]["p95"], 800)
        rows[2]["b"]["ok"] = False
        rows[2]["c"]["sole_group"] = "new"
        rows[1]["c"]["ok"] = False
        with self.assertRaisesRegex(ValueError, "1/cold success"):
            evaluate(plan)
        rows[1]["c"]["ok"] = rows[2]["b"]["ok"] = True
        rows[0]["injected"] = True
        with self.assertRaisesRegex(ValueError, "injected"):
            evaluate(plan)
        del rows[0]["injected"]
        for row in rows[1:]:
            row["c"]["total_ms"] += 5000
        with self.assertRaises(ValueError):
            evaluate(plan)

    def test_attempt_and_send_are_independent(self):
        samples = [window(date(2026, 12, n)) for n in (1, 8)]
        plan = dict(stage="P2", frozen="fixture", registered=True, windows=samples, metric="first_ms",
                    minimum=dict(scored=10, proposed=5, attempt=3, send=3))
        self.assertEqual(len(evaluate(plan)), 2)
        samples[1] = window(date(2026, 12, 5))
        with self.assertRaisesRegex(ValueError, "overlapping"):
            evaluate(plan)
        samples[1] = window(date(2026, 12, 8))
        for row in samples[0]["pairs"]:
            row["c"]["RelayRound"]["FirstSend"] = "a"
        with self.assertRaisesRegex(ValueError, "send"):
            evaluate(plan)
        for row in samples[0]["pairs"][:3]:
            row["c"]["RelayRound"]["FirstSend"], row["c"]["first_ms"] = "b", 102
        with self.assertRaisesRegex(ValueError, "send"):
            evaluate(plan)

    def test_attempt_without_send_and_exclusions(self):
        samples = [window(date(2026, 12, n)) for n in (1, 8)]
        plan = dict(stage="P2", frozen="fixture", registered=True, windows=samples, metric="first_ms",
                    minimum=dict(scored=10, proposed=5, attempt=3, send=3))
        rows = samples[0]["pairs"]
        for row in rows[:28]:
            row["b"].update(ok=False, requests=0, first_ms=None, bytes=0)
            row["b"]["RelayRound"]["FirstSend"] = None
        with self.assertRaisesRegex(ValueError, "send sample count"):
            evaluate(plan)
        rows[27] = window(date(2026, 12, 1))["pairs"][27]
        report = evaluate(plan)[0]["outcome"]
        self.assertEqual((report["attempt"]["pairs"], report["send"]["pairs"]), (30, 3))
        rows[27]["c"]["RelayRound"]["Exclusion"] = "rotation"
        with self.assertRaisesRegex(ValueError, "send sample count"):
            evaluate(plan)
        rows[27]["c"]["RelayRound"]["Exclusion"] = ""
        rows[27]["b"]["requests"] = 0
        with self.assertRaisesRegex(ValueError, "request"):
            evaluate(plan)

    def test_first_send_after_dns_failure_still_counts(self):
        samples = [window(date(2026, 12, n)) for n in (1, 8)]
        plan = dict(stage="P2", frozen="fixture", registered=True, windows=samples, metric="first_ms",
                    minimum=dict(scored=10, proposed=5, attempt=3, send=3))
        for sample in samples:
            for row in sample["pairs"][3:7]:
                row["b"]["RelayRound"]["FirstSend"] = "d"
                row["c"]["first_ms"] = 103
            for row in sample["pairs"][7:]:
                row["c"]["RelayRound"]["FirstSend"] = "a"
        with self.assertRaisesRegex(ValueError, "send median"):
            evaluate(plan)


if __name__ == "__main__":
    unittest.main()
