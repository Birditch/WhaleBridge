"""Checks of the evaluation code with hand-made data whose answer is known.

Run from the repository root: python3 -m unittest discover -s bench/tests
"""
import json
from pathlib import Path
import random
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from benchlib import core, longrun, matrix, profiles, recovery, report  # noqa: E402
from benchlib.lab import BridgeConfig  # noqa: E402
from run import continued, stored  # noqa: E402

GENERATED = """role: relay
listen: 0.0.0.0:24443
pins:
    home:
        - {a}
    japan:
        - {b}
routes:
    - name: orca
      device: japan
      access:
        - home
pool: 8
burst_hold: 45s
future_key: 3
""".format(a="a" * 64, b="b" * 64)


class Statistics(unittest.TestCase):
    def test_nearest_rank(self):
        rows = list(range(1, 101))
        random.Random(1).shuffle(rows)
        self.assertEqual([core.nearest_rank(rows, p) for p in (.5, .95, .99, 1)], [50, 95, 99, 100])
        self.assertEqual(core.nearest_rank(list(range(1, 25)), .95), 23)
        self.assertIsNone(core.nearest_rank([], .5))

    def test_spread_keeps_missing_rounds_visible(self):
        self.assertEqual(core.spread([3, None, 1]), {"median": 2, "min": 1, "max": 3, "rounds": [3, None, 1]})
        self.assertIsNone(core.spread([None]))

    def test_noise_between_two_readings(self):
        a = {"at": 100.0, "host_load": 3.0, "vm_load": 1.0, "cpu_wait_us": 1_000_000}
        b = {"at": 110.0, "host_load": 5.0, "vm_load": .5, "cpu_wait_us": 1_500_000}
        self.assertEqual(core.noise_between(a, b), {"host_load": 5.0, "vm_load": 1.0, "vm_cpu_wait_pct": 5.0})
        # The local mode has no virtual machine.
        self.assertEqual(core.noise_between({"at": 1, "host_load": 2}, {"at": 2, "host_load": 1}), {"host_load": 2})

    def test_slope(self):
        fit = core.slope([(x, 5 + 2 * x) for x in range(10)])
        self.assertAlmostEqual(fit["slope"], 2)
        self.assertAlmostEqual(fit["r2"], 1)

    def test_rank_test(self):
        # Three rounds a side that do not overlap: 2 of the 20 orderings.
        self.assertEqual(core.rank_test([1, 2, 3], [4, 5, 6]), {"u": 0, "p": .1, "exact": True})
        self.assertAlmostEqual(core.rank_test([6, 7, 8, 9, 10], [1, 2, 3, 4, 5])["p"], 2 / 252)
        # U is 4 here; 12 of the 126 orderings give 4 or less.
        t = core.rank_test([3, 1, 7, 5], [2, 9, 8, 6, 10])
        self.assertEqual(t["u"], 4)
        self.assertAlmostEqual(t["p"], 24 / 126)
        # With ties the normal approximation, values as scipy 1.18 gives them.
        t = core.rank_test([1, 2, 2, 3], [2, 3, 4, 5])
        self.assertEqual((t["u"], t["exact"]), (2.5, False))
        self.assertAlmostEqual(t["p"], .13665824773814744)
        self.assertAlmostEqual(core.rank_test([.2, .3, .3, .4, .5], [.3, .6, .7, .8, .9, 1.0])["p"], .034094293192590455)
        self.assertEqual(core.rank_test([1, 1], [1, 1])["p"], 1)
        # Rounds without a value are left out, a side without any has no test.
        self.assertEqual(core.rank_test([1, None, 2, 3], [4, 5, None, 6])["p"], .1)
        self.assertIsNone(core.rank_test([None], [1, 2]))


class Ledger(unittest.TestCase):
    def test_reconcile(self):
        # 6 requests: 0,1 fine, 2 failed and never arrived, 3 failed but
        # arrived, 4 arrived twice, 5 reported good although it never arrived.
        lanes = {"0": {"attempted": 6, "failed": [2, 3]}}
        seen = {"0": {"next": 5, "unique": 4, "duplicates": 1, "partial": 0, "missing": [[2, 3]]}}
        got = core.reconcile(lanes, seen)
        self.assertEqual((got["delivered"], got["replayed"], got["lost_after_success"], got["delivered_failed"]), (4, 1, 1, 1))

    def test_target_that_saw_nothing(self):
        self.assertEqual(core.reconcile({"0": {"attempted": 2, "failed": [0]}}, None)["lost_after_success"], 1)


class Configuration(unittest.TestCase):
    def test_edit_keeps_unknown_keys(self):
        c = BridgeConfig(GENERATED)
        c.set("pool", 24)
        c.set("routes", [{"name": "t01", "device": "d1", "access": ["home"]}])
        text = c.text()
        self.assertIn("pool: 24\n", text)
        self.assertIn("future_key: 3\n", text)
        self.assertIn('routes: [{"name": "t01"', text)
        self.assertNotIn("orca", text)
        self.assertEqual(c.pins(), {"home": ["a" * 64], "japan": ["b" * 64]})
        self.assertEqual(c.facts(), {"pool": "24", "burst_hold": "45s", "future_key": "3"})

    def test_netem_arguments(self):
        self.assertEqual(profiles.NETS["rtt050"].shape(), ("delay 25ms limit 200000", "delay 25ms loss 100% limit 200000"))
        # Jitter alone would reorder packets, a rate keeps their order.
        self.assertIn("rate 1gbit", profiles.NETS["jitter"].shape()[0])
        # 10 Mbit/s, 25 ms on the wire plus 100 ms of buffer = 104 packets.
        self.assertTrue(profiles.NETS["bw10"].shape()[0].endswith("rate 10mbit limit 104"))

    def test_matrix_ids_are_unique(self):
        for name in ("full", "quick", "local"):
            ids = [c.id for c in matrix.select(name)]
            self.assertEqual(len(ids), len(set(ids)), name)


def request(seq, start, took, ok=True, route=0, err="eof"):
    row = {"k": "req", "route": route, "seq": seq, "start": start, "t": start + took, "total_ms": took}
    return row | ({"ok": True} if ok else {"err": err})


def poll(t, online=True, ready=True, routes=1):
    return {"k": "watch", "t": t, "routes": [{"Online": online, "Ready": ready}] * routes}


class Recovery(unittest.TestCase):
    chaos = [{"step": "mark:fault", "begin": 1000, "t": 1000}, {"step": "mark:clear", "begin": 5000, "t": 5000}]

    def test_one_round(self):
        probe = [request(0, 500, 100), request(1, 1100, 50, ok=False), request(2, 2100, 50, ok=False), request(3, 3100, 3000), request(4, 5100, 50, ok=False),
                 request(5, 6100, 100), request(6, 7100, 100), request(7, 8100, 100),
                 {"k": "ses", "route": 0, "ev": "open", "t": 100}, {"k": "ses", "route": 0, "ev": "lost", "t": 1500, "err": "eof"}, {"k": "ses", "route": 0, "ev": "open", "t": 6500}]
        watch = [poll(0), poll(2000, ready=False), poll(2500, online=False, ready=False), poll(9000)]
        r = recovery.evaluate(recovery.SCENARIOS["device-kill"], self.chaos, probe, watch, {"replayed": 0})
        self.assertEqual((r["detect_ready_s"], r["detect_online_s"], r["settled_s"]), (1.0, 1.5, 4.0))
        # Request 3 was queued during the fault and completed 1.1 s after it.
        self.assertEqual((r["first_ok_s"], r["stable_ok_s"], r["last_fail_s"]), (1.1, 3.2, .1))
        self.assertEqual((r["during"]["failed"], r["after"]["failed"]), (2, 1))
        # The queued request 3 ended the silence that began before the fault.
        self.assertEqual(r["gap_s"], 5.5)
        # Request 1 failed while Ready was true, 5 to 7 worked while it was false.
        self.assertEqual((r["ready_but_failed"], r["ok_but_not_ready"]), (1, 3))
        self.assertEqual((r["session"]["states"], r["session"]["lost_after_s"], r["session"]["usable_again_s"]), ({"lost": 1}, .5, 1.5))
        self.assertEqual(r["slow_ok"], 1)

    def test_never_recovered_is_not_hidden(self):
        probe = [request(0, 500, 100), request(1, 5100, 50, ok=False), request(2, 6100, 50, ok=False)]
        r = recovery.evaluate(recovery.SCENARIOS["device-kill"], self.chaos, probe, [poll(0)], {"replayed": 0})
        self.assertIsNone(r["first_ok_s"])
        self.assertIsNone(r["stable_ok_s"])
        self.assertEqual(r["never_recovered"], 1)
        self.assertEqual((r["session"]["states"], r["session"]["usable_again_s"]), ({"hanging": 1}, None))
        self.assertEqual(r["gap_s"], 5.5)  # nothing worked until the last request started

    def test_untouched_service(self):
        probe = [request(i, i * 1000, 100) for i in range(12)]
        r = recovery.evaluate(recovery.SCENARIOS["link-blip"], self.chaos, probe, [poll(0)], {"replayed": 0})
        self.assertEqual((r["gap_s"], r["detect_ready_s"], r["settled_s"], r["during"]["failed"]), (1.0, None, 0.0, 0))

    def test_slowest_tunnel_counts(self):
        scenario = recovery.SCENARIOS["multi-kill"]
        probe = [request(i, 5000 + i * 100, 50 + route * 10, route=route) for route in range(8) for i in range(5)]
        r = recovery.evaluate(scenario, self.chaos, probe, [poll(0, routes=8)], {"replayed": 0})
        self.assertEqual(r["stable_ok_s"], round((200 + 50 + 70) / 1000, 3))
        self.assertEqual(len(r["stable_ok_each_s"]), 8)

    def test_answer_in_flight_is_no_recovery(self):
        chaos = [{"step": "mark:fault", "begin": 1000, "t": 1000}, {"step": "mark:clear", "begin": 1007, "t": 1007}]
        probe = [request(0, 500, 100), request(1, 900, 115), request(2, 1300, 6200), request(3, 8000, 100), request(4, 8400, 100), request(5, 8800, 100)]
        r = recovery.evaluate(recovery.SCENARIOS["nat-reset"], chaos, probe, [poll(0)], {"replayed": 0})
        self.assertEqual((r["first_ok_s"], r["gap_s"]), (6.493, 6.485))

    def test_echo_in_flight_is_no_recovery(self):
        # Fault and clear are 7 ms apart. The echo typed before the fault still
        # arrives, afterwards the session is silent.
        chaos = [{"step": "mark:fault", "begin": 1000, "t": 1000}, {"step": "mark:clear", "begin": 1007, "t": 1007}]
        ses = lambda ev, t, **more: {"k": "ses", "route": 0, "ev": ev, "t": t, **more}
        probe = [request(i, i * 400, 100) for i in range(12)] + [ses("alive", 1030, start=980)]
        run = lambda rows: recovery.evaluate(recovery.SCENARIOS["nat-reset"], chaos, rows, [poll(0)], {"replayed": 0})["session"]
        self.assertEqual((run(probe)["states"], run(probe)["usable_again_s"]), ({"hanging": 1}, None))
        self.assertEqual(run(probe + [ses("alive", 1230, start=1180)])["usable_again_s"], .223)
        # A key that waited through a real interruption does prove recovery.
        self.assertEqual(run(probe + [ses("stall", 3007, start=990, ms=2017)])["usable_again_s"], 2.0)

    def test_every_scenario_has_marks(self):
        self.assertEqual(len(recovery.SCENARIOS), 24)
        for s in recovery.SCENARIOS.values():
            self.assertIn("mark:fault", s.steps)
            self.assertEqual(s.steps[-1], "mark:clear")


def matrix_run(number, values, setup="a"):
    s = {"n": len(values), "p50": core.nearest_rank(values, .5), "p95": max(values), "p99": max(values), "max": max(values)}
    part = {"attempts": len(values), "ok": len(values), "failed": 0, "errors": {}, "failure_rate": 0, "ok_per_second": 1, "bytes_up": 0, "bytes_down": 0, "latency": {"total_ms": s}}
    return {"cell": "rtt050/short", "round": number, "setup": setup, "group": "rtt", "scenario": "short", "net": "rtt050", "wide": False, "ping": {}, "usage": {}, "ledger": {"attempted": len(values)},
            "load": {"params": {"concurrency": 4}, "components": {"short": part}}}


def label(name, values, sha="b" * 64, **config):
    raw = {("rtt050/short", i + 1): {"short": {"total_ms": v}} for i, v in enumerate(values)}
    env = {"mode": "docker", "binaries": {role: {"version": name, "sha256": sha, "debug_stats": False} for role in report.ROLE_NAMES}, "config": {role: {"pool": "8", **config} for role in report.ROLE_NAMES}, "host": {}}
    return {"label": name, "started": "2026-12-23T00:00:00+00:00", "rounds": len(values), "env": env, "nets": {"rtt050": {"rtt": 50}}, "cells": report.summarize([matrix_run(i + 1, v) for i, v in enumerate(values)], raw)}


class Matrix(unittest.TestCase):
    def test_resuming_never_hides_missing_samples(self):
        runs = [matrix_run(1, [1, 2, 3]), matrix_run(2, [4, 5, 6])]
        late = {("rtt050/short", 2): {"short": {"total_ms": [4, 5, 6]}}}
        self.assertEqual(report.summarize(runs, late)["rtt050/short"]["pooled"], {"short.total_ms": {"n": 6}})
        both = late | {("rtt050/short", 1): {"short": {"total_ms": [1, 2, 3]}}}
        self.assertEqual(report.summarize(runs, both)["rtt050/short"]["pooled"]["short.total_ms"], {"n": 6, "p50": 3, "p95": 6, "p99": 6, "max": 6})

    def test_resuming_refuses_another_build(self):
        rows = [matrix_run(1, [1])]
        self.assertEqual(continued(rows, "a"), rows)
        with self.assertRaises(core.BenchError):
            continued(rows, "b")

    def test_comparison_names_what_differs(self):
        a, b = label("old", [[100, 110], [102, 112]]), label("new", [[50, 60], [52, 62]], sha="c" * 64, pool="12")
        text = report.compare_markdown(a, b, report.compare(a, b))
        self.assertIn("pool 8 → 12", text)
        self.assertIn("不足 3 轮", text)
        self.assertIn("-49.5%", text)
        self.assertNotIn("重叠", text.split("## 延迟")[1])
        # Two rounds a side cannot show more than one chance in three.
        self.assertIn("| -49.5% | 0.33 |", text)
        b["nets"]["rtt050"] = {"rtt": 60}
        self.assertEqual(report.compare(a, b)["skipped"], ["rtt050/short（参数不同）"])


class LongRuns(unittest.TestCase):
    def points(self, f):
        noise = random.Random(2)
        return [(i * 10, f(i * 10) + noise.uniform(-1, 1)) for i in range(720)]  # 2 hours

    def test_leak_is_found(self):
        self.assertTrue(longrun.trend(self.points(lambda t: 20 + t / 200), 8, 600)["rising"])

    def test_plateau_and_late_spike_are_not_leaks(self):
        self.assertFalse(longrun.trend(self.points(lambda t: 20), 8, 600)["rising"])
        self.assertFalse(longrun.trend(self.points(lambda t: 20 + 200 * (t > 7100)), 8, 600)["rising"])
        # Growth that ends inside the warm-up.
        self.assertFalse(longrun.trend(self.points(lambda t: min(60, t / 10)), 8, 720)["rising"])

    def soak(self, faults=(), ledger=None):
        meta = {"t": 0, "window_s": 10, "duration_s": 60}
        part = {"ok": 9, "failed": 1, "errors": {"eof": 1}, "n": 9, "p50": 1, "p95": 2, "p99": 3}
        windows = [{"k": "win", "t": t * 1000, "parts": {"short": part}} for t in range(10, 70, 10)]
        return longrun.analyze(meta, windows, {}, list(faults), ledger or {"replayed": 0, "lost_after_success": 0}, {}, True)

    def test_failures_count_only_outside_faults(self):
        self.assertEqual(self.soak()["parts"]["short"]["failed_without_fault"], 6)
        # The fault at 25 s disturbs its own window and one minute afterwards.
        calm = self.soak([{"name": "x", "fault": 25_000, "clear": 26_000}])
        self.assertEqual(calm["parts"]["short"]["failed_without_fault"], 2)
        self.assertTrue(calm["smoke_only"])

    def test_problems_are_reported(self):
        failed = self.soak([{"name": "link-blip", "fault": 1, "clear": 1, "error": "no agent"}])["problems"]
        self.assertTrue(any("没有成功注入" in p for p in failed))
        self.assertTrue(any("重复投递 1" in p for p in self.soak(ledger={"replayed": 1, "lost_after_success": 0})["problems"]))

    def test_only_one_process_life_is_fitted(self):
        rows = [{"pid": 1, "t": t} for t in range(5)] + [{"pid": 2, "t": t} for t in range(5, 30)]
        longest, count = longrun.lives(rows)
        self.assertEqual((longest[0]["pid"], count), (2, 2))

    def test_curve_covers_the_whole_run(self):
        rows = [{"t": i * 60_000, "rss_kb": i, "fds": 5, "threads": 7} for i in range(4320)]
        c = longrun.curve(rows, 0)
        self.assertEqual((len(c["minutes"]), c["minutes"][0], c["rss_kb"][60]), (120, 0, 2160))
        self.assertGreater(c["minutes"][-1], 4250)
        self.assertNotIn("goroutines", c)  # not measured, not shown as zero
        self.assertEqual(len(longrun.curve(rows[:7], 0)["fds"]), 7)


class Hygiene(unittest.TestCase):
    def test_private_material_is_refused(self):
        with tempfile.TemporaryDirectory() as d:
            file = Path(d) / "a.json"
            file.write_text('{"sha256": "%s"}' % ("c" * 64))
            core.assert_clean(d)
            for bad in (f"path {Path.home()}/x", "d" * 64, "-----BEGIN PRIVATE KEY-----"):
                file.write_text(bad)
                with self.assertRaises(core.BenchError):
                    core.assert_clean(d)

    def test_results_can_be_published(self):
        with tempfile.TemporaryDirectory() as d:
            d = Path(d)
            rows = [{"round": n, "text": "[ 1 ]\n"} for n in (1, 2)]
            for r in rows:
                core.write_rows(d / "runs" / f"round-{r['round']:02d}.json", [r])
            self.assertEqual(stored(d), rows)
            self.assertEqual(stored(d / "missing"), [])
            core.write_rows(d / "none.json", [])
            self.assertEqual(core.read_rows(d / "none.json"), [])
            value = {"list": [1, 2.5, None, "a\n b"], "odd": ["[\n 1\n]"], "empty": [], "rows": [{"a": [1]}]}
            core.write_json(d / "x.json", value)
            self.assertEqual(json.loads((d / "x.json").read_text()), value)
            self.assertIn('[1, 2.5, null, "a\\n b"]', (d / "x.json").read_text())
            self.assertEqual((core.raw_directory(d) / ".gitignore").read_text(), "*\n")

    def test_change_marks_overlap(self):
        a, b = core.spread([10, 11, 12]), core.spread([11, 12, 13])
        self.assertIn("重叠", report.change(a, b))
        self.assertEqual(report.change(a, core.spread([20, 22, 24])), "+100.0%")


if __name__ == "__main__":
    unittest.main()
