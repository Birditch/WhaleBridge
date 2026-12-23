#!/usr/bin/env python3
"""Recovery suite: kills, restarts and disconnects real processes in the lab."""
import argparse
import concurrent.futures
import json
from pathlib import Path
import queue
import random
import sys
import threading
import time

from benchlib import core, recovery, report
from benchlib.core import BenchError, say
from benchlib.lab import DockerLab
from benchlib.profiles import Net
from run import binaries, continued, overrides

PROBE = {"interval_ms": 400, "timeout_ms": 15000, "typing_ms": 200}


def arguments():
    p = argparse.ArgumentParser(description="WhaleBridge 恢复测试，只在 Docker 弱网实验台中运行。")
    p.add_argument("--label", help="结果目录名，写入 <label>/recovery.*")
    p.add_argument("--bin", type=Path, help="三端使用同一个程序")
    for role in ("access", "relay", "device"):
        p.add_argument(f"--{role}-bin", type=Path)
    p.add_argument("--rounds", type=int, default=10)
    p.add_argument("--jobs", type=int, default=4, help="并行的实验台数量，每个约占 1 核")
    p.add_argument("--only", default="", help="场景编号，逗号分隔")
    p.add_argument("--list", action="store_true")
    p.add_argument("--resume", action="store_true", help="补齐已有结果缺少的轮次")
    p.add_argument("--analyze-only", action="store_true", help="不运行，用当前代码重新计算已保存的轮次")
    p.add_argument("--seed", type=int, default=20261223, help="决定故障注入相位，前后对照请保持一致")
    p.add_argument("--limit", type=float, default=120, help="解除故障后最多等待恢复的秒数")
    p.add_argument("--rtt", type=float, default=50, help="client↔relay RTT，毫秒")
    p.add_argument("--jp-rtt", type=float, default=4)
    p.add_argument("--set", action="append", default=[], metavar="[ROLE.]KEY=VALUE", help="覆盖 YAML 键，可重复")
    p.add_argument("--out", type=Path, default=core.RESULTS)
    return p.parse_args()


def play(lab, scenario, number, options):
    """One round: fresh processes, steady state, random phase, fault, recovery."""
    lab.restart_tunnel()
    lab.ready()
    watch = lab.ops.stream("watch", *lab.diagnose_flags(), "-interval", "100ms")
    probe = lab.client.stream("probe", "-addr", lab.accesses(), "-interval", f"{PROBE['interval_ms']}ms", "-timeout", f"{PROBE['timeout_ms']}ms", "-typing", f"{PROBE['typing_ms']}ms")
    try:
        routes = range(scenario.tunnels)

        def steady(rows):
            good = [sum(1 for r in rows if r.get("k") == "req" and r["route"] == i and r.get("ok")) for i in routes]
            open_ = {r["route"] for r in rows if r.get("k") == "ses" and r["ev"] == "open"}
            return min(good) >= 5 and len(open_) == scenario.tunnels

        if not probe.wait(steady, 40):
            raise BenchError("no steady state before the fault")
        if scenario.busy:
            lab.client.tool("load", "-addr", lab.accesses(), "-scenario", "burst", "-c", 24, "-bursts", 3, "-quiet", "500ms", timeout=60)
        phase = random.Random(f"{options.seed}/{scenario.id}/{number}").uniform(0, recovery.HEARTBEAT)
        if core.stopping.wait(phase):
            raise BenchError("stopped before the fault")
        before = lab.noise()
        steps = [s.replace("_", " ") if s.startswith("shape:") else s for s in scenario.steps]
        injected = getattr(lab, scenario.node).stream("chaos", *steps)
        try:
            finished = injected.wait(lambda rows: rows and rows[-1]["step"] == "mark:clear", 240)
        finally:
            chaos = injected.stop(5)
        if not finished:
            raise BenchError("fault injection did not finish: " + injected.errors.decode(errors="replace")[-300:])
        fault, clear = recovery.moments(chaos)

        def recovered(rows):
            return all(recovery.consecutive([r for r in rows if r.get("k") == "req" and r["route"] == i], clear) for i in routes)

        def sessions(rows):
            return len({r["route"] for r in rows if recovery.session_works(r, fault, clear)}) == scenario.tunnels

        if probe.wait(recovered, options.limit):
            # New requests may work long before an old terminal session resumes
            # or is closed. After an outage of one minute TCP itself waits up
            # to 45 s before it tries again.
            probe.wait(sessions, 60)
            newest = max(r["t"] for r in probe.snapshot())
            core.stopping.wait(max(5, recovery.SETTLE - (newest - clear) / 1000))
            # A relay that still denies a working route gets time to notice.
            watch.wait(recovery.all_ready, 45)
        noise = core.noise_between(before, lab.noise())
        if core.stopping.is_set():
            # A round that was not watched to its end has no verdict. Stored, it
            # would read as "never recovered".
            raise BenchError("stopped while watching the recovery")
    finally:
        rows, states = probe.stop(30), watch.stop(10)
        for step in scenario.steps:
            if step.startswith(("renumber:", "readdress:", "silence:")):
                getattr(lab, scenario.node).tool("chaos", "original:" + step.split(":")[1])
    if not rows or rows[-1].get("k") != "end":
        raise BenchError("probe ended early: " + probe.errors.decode(errors="replace")[-300:])
    run = rows[0]["run"]
    book = core.reconcile(rows[-1]["lanes"], lab.ledger(run)["runs"].get(run))
    result = recovery.evaluate(scenario, chaos, rows, states, book)
    return {"scenario": scenario.id, "round": number, "at": core.utc(), "phase_s": round(phase, 3), "noise": noise, "result": result}, chaos + rows + states


def events_file(directory, scenario, number):
    return directory / "raw" / "recovery" / f"{scenario}-{number:02d}.jsonl.gz"


def again(directory, record):
    """Evaluates a stored round with the current code."""
    scenario = recovery.SCENARIOS[record["scenario"]]
    rows = core.read_lines(events_file(directory, scenario.id, record["round"]))
    pick = lambda *kinds: [r for r in rows if r["k"] in kinds]
    return record | {"result": recovery.evaluate(scenario, pick("chaos"), pick("meta", "req", "ses", "end"), pick("watch", "watch-end"), record["result"]["ledger"])}


def publish(directory, label, done, secrets=(), **facts):
    """Writes the summary of all stored rounds."""
    crashes = {f"{r['scenario']} #{r['round']}": r["crashes"] for r in done if r["crashes"]}
    summary = {"schema": 1, "label": label, **facts, "rounds": max(r["round"] for r in done), "crashes": crashes, "scenarios": recovery.summarize(done)}
    core.write_json(directory / "recovery.json", summary)
    (directory / "recovery.md").write_text(recovery.markdown(summary, report.environment(summary["env"])))
    core.assert_clean(directory, secrets)
    wrong = sum(s["ledger"]["replayed"] + s["ledger"]["lost_after_success"] for s in summary["scenarios"].values())
    say("written:", directory.name + "/recovery.md")
    if wrong or crashes:
        raise BenchError(f"replayed or lost requests: {wrong}, crashes: {crashes}")


def brief(result):
    s = result["session"]
    sessions = "/".join(f"{state} {n}" for state, n in s["states"].items())
    return (f"online↓{result['detect_online_s']} ready↓{result['detect_ready_s']} first_ok {result['first_ok_s']} stable {result['stable_ok_s']} "
            f"fail {result['during']['failed']}/{result['during']['requests']}+{result['after']['failed']}/{result['after']['requests']} lying {result['ready_but_failed']}/{result['ok_but_not_ready']} settled {result['settled_s']} "
            f"gap {result['gap_s']} session {sessions} back {s['usable_again_s']} replayed {result['ledger']['replayed']}")


def main():
    a = arguments()
    if a.list:
        for s in recovery.SCENARIOS.values():
            print(f"{s.id:18} {s.title}\n{'':18} {s.node}: {' '.join(s.steps)}")
        return
    if not a.label:
        raise BenchError("--label is required")
    core.terminate_cleanly()
    if a.analyze_only:
        directory = core.label_directory(a.label, a.out)
        if not (directory / "recovery.json").exists():
            raise BenchError("no finished recovery run under this label, complete it with --resume first")
        done = [again(directory, r) for r in core.read_rows(directory / "recovery-rounds.json")]
        core.write_rows(directory / "recovery-rounds.json", done)
        stored = json.loads((directory / "recovery.json").read_text())
        publish(directory, a.label, done, **{k: stored[k] for k in ("started", "ended", "jobs", "seed", "overrides", "net", "probe", "ping", "env")})
        return
    chosen, custom = binaries(a), overrides(a.set)
    wanted = [recovery.SCENARIOS.get(k) or sys.exit(f"unknown scenario {k}") for k in a.only.split(",")] if a.only else list(recovery.SCENARIOS.values())
    directory = core.label_directory(a.label, a.out)
    rounds_file = directory / "recovery-rounds.json"
    if rounds_file.exists() and not a.resume:
        raise BenchError(f"{a.label} already has recovery results, use --resume or another label")
    setup = core.fingerprint({"binaries": {k: core.sha256(v) for k, v in chosen.items()}, "overrides": custom, "rtt": a.rtt, "jp_rtt": a.jp_rtt, "seed": a.seed, "limit": a.limit})
    done = continued(core.read_rows(rounds_file), setup) if a.resume and rounds_file.exists() else []
    core.raw_directory(directory)
    have = {(r["scenario"], r["round"]) for r in done}
    # All first rounds come before the second ones, so an interrupted suite
    # still covers every scenario.
    tasks = [(s, n) for n in range(1, a.rounds + 1) for s in wanted if (s.id, n) not in have]
    started = min((r["at"] for r in done), default=core.utc())
    net = Net("recovery", f"RTT {a.rtt:g} ms", a.rtt, jp_rtt=a.jp_rtt)
    lock, facts, secrets, clock = threading.Lock(), {}, [], time.monotonic()
    say(f"{a.label}: {len(tasks)} rounds on {a.jobs} labs")

    def worker(tunnels, todo, index):
        try:
            first = todo.get_nowait()
        except queue.Empty:
            return
        with DockerLab(chosen, tunnels=tunnels, overrides=custom, net=net) as lab:
            with lock:
                secrets.extend(lab.secrets)
                facts.setdefault("env", lab.facts())
                facts.setdefault("ping", lab.ping())
            item = first
            while item and not core.stopping.is_set():
                scenario, number = item
                repeated = None
                for attempt in (1, 2):
                    try:
                        record, events = play(lab, scenario, number, a)
                        break
                    except BenchError as e:
                        if core.stopping.is_set():
                            raise
                        # A round without a verdict is repeated once, and the
                        # report says so: it may be a finding of its own.
                        repeated = str(e).splitlines()[0][:200]
                        say(f"[{index}] {scenario.id} round {number} attempt {attempt} not usable: {e}")
                        say(json.dumps(lab.logs(), ensure_ascii=False)[:1500])
                        # Undo whatever the interrupted steps left behind.
                        for node, tag in ((lab.device, "jp"), (lab.client, "cn")):
                            node.tool("chaos", f"up:{tag}", f"heal:{tag}", f"original:{tag}", check=False)
                        lab.device.ctl("start", "target", check=False)
                        lab.shape(net)
                        if attempt == 2:
                            raise
                record |= {"setup": setup, "repeated": repeated, "crashes": lab.crashes()}
                with lock:
                    done.append(record)
                    done.sort(key=lambda r: (list(recovery.SCENARIOS).index(r["scenario"]), r["round"]))
                    core.write_rows(rounds_file, done)
                    core.write_lines(events_file(directory, scenario.id, number), events, compress=True)
                    say(f"[{index}] {scenario.id} #{number}: {brief(record['result'])}  ({int(time.monotonic() - clock)} s)")
                try:
                    item = todo.get_nowait()
                except queue.Empty:
                    item = None

    for tunnels in sorted({s.tunnels for s, _ in tasks}):
        todo = queue.Queue()
        for item in tasks:
            if item[0].tunnels == tunnels:
                todo.put(item)
        jobs = min(a.jobs, todo.qsize()) if tunnels == 1 else min(a.jobs, 2, todo.qsize())
        with concurrent.futures.ThreadPoolExecutor(jobs) as pool:
            try:
                for f in concurrent.futures.as_completed([pool.submit(worker, tunnels, todo, i) for i in range(jobs)]):
                    f.result()
            except BaseException:
                # Leaving the pool waits for its threads. Without this they
                # would first work through the whole queue.
                core.stopping.set()
                say("stopping, removing the labs")
                raise
    if not facts:
        previous = json.loads((directory / "recovery.json").read_text())
        facts = {"env": previous["env"], "ping": previous["ping"]}
    env = facts["env"]
    env["noise"] = core.noise_range(done)
    publish(directory, a.label, done, secrets, started=started, ended=core.utc(), jobs=a.jobs, seed=a.seed, overrides=custom, net=net.facts(), probe=PROBE, ping=facts["ping"], env=env)


if __name__ == "__main__":
    core.cli(main)
