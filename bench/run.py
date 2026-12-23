#!/usr/bin/env python3
"""Performance matrix: one command measures one set of binaries under one label."""
import argparse
import json
from pathlib import Path
import time

from benchlib import core, matrix, report
from benchlib.core import BenchError, say
from benchlib.lab import DockerLab, LocalLab
from benchlib.profiles import Net


def arguments():
    p = argparse.ArgumentParser(description="WhaleBridge 性能矩阵。默认用 Docker 弱网实验台，--local 改用本机进程。")
    p.add_argument("--label", required=True, help="结果目录名，例如 baseline-0.2.0")
    p.add_argument("--bin", type=Path, help="三端使用同一个程序")
    for role in ("access", "relay", "device"):
        p.add_argument(f"--{role}-bin", type=Path, help=f"单独指定 {role} 的程序，用于混合版本")
    p.add_argument("--quick", action="store_true", help="精简档，约 6 分钟")
    p.add_argument("--local", action="store_true", help="不用 Docker，只比较本机原生程序")
    p.add_argument("--rounds", type=int, default=3)
    p.add_argument("--only", default="", help="只跑编号包含这些片段的格子，逗号分隔")
    p.add_argument("--list", action="store_true", help="列出格子后退出")
    p.add_argument("--resume", action="store_true", help="接着已有的同名结果补齐缺少的轮次")
    p.add_argument("--set", action="append", default=[], metavar="[ROLE.]KEY=VALUE", help="覆盖三端或某一端的 YAML 键，可重复")
    p.add_argument("--jp-rtt", type=float, default=4, help="中继到设备的 RTT，毫秒")
    p.add_argument("--relay-cpus", default="0.7")
    p.add_argument("--relay-memory", default="160m")
    p.add_argument("--relay-pids", default="96")
    p.add_argument("--out", type=Path, default=core.RESULTS, help="结果的上级目录")
    return p.parse_args()


def binaries(a):
    out = {}
    for role in ("access", "relay", "device"):
        path = getattr(a, f"{role}_bin") or a.bin
        if not path:
            raise BenchError(f"missing --{role}-bin or --bin")
        out[role] = path
    return out


def overrides(rows):
    out = {}
    for row in rows:
        key, sep, value = row.partition("=")
        role, _, name = key.rpartition(".")
        if not sep or role not in ("", "access", "relay", "device"):
            raise BenchError(f"bad --set {row}")
        out.setdefault(role or "*", {})[name] = value
    return out


def merged(*layers):
    out = {}
    for layer in layers:
        for role, keys in layer.items():
            out.setdefault(role, {}).update(keys)
    return out


def continued(rows, setup):
    """Refuses to mix two builds or two sets of options under one label."""
    if any(r.get("setup") != setup for r in rows):
        raise BenchError("the existing results come from other binaries or options, use another label")
    return rows


def measure(lab, cell, custom, ping):
    lab.restart_tunnel(merged(matrix.WIDE if cell.wide else {}, custom))
    ready = lab.ready()
    before = lab.noise()
    with lab.sampling("1s" if lab.mode == "local" else "500ms") as samples:
        load = lab.client.tool("load", "-addr", lab.accesses(), "-raw", *cell.command(), timeout=300)[0]
    noise = core.noise_between(before, lab.noise())
    raw = {name: c.pop("raw", None) or {} for name, c in load["components"].items()}
    book = core.reconcile(load.pop("lanes"), lab.ledger(load["run"])["runs"].get(load["run"]))
    usage = {role: report.usage_of(s.snapshot(), load["start_ms"], load["end_ms"]) for role, s in samples.items()}
    lab.device.run(*reset_command(lab), check=False)
    return {"cell": cell.id, "group": cell.group, "scenario": cell.scenario, "net": cell.net, "wide": cell.wide, "at": core.utc(), "ready_ms": ready["ready_after_ms"], "pool_full": ready["full"],
            "ping": ping, "noise": noise, "load": load, "ledger": book, "usage": usage, "crashes": lab.crashes()}, raw


def reset_command(lab):
    url = f"http://{lab.ports['control']}/reset"
    return ["wget", "-q", "-O", "-", "--post-data", "", url] if lab.mode == "docker" else ["curl", "-sf", "-X", "POST", url]


def main():
    a = arguments()
    core.terminate_cleanly()
    profile = "local" if a.local else "quick" if a.quick else "full"
    cells = matrix.select(profile)
    if a.only:
        cells = [c for c in cells if any(part in c.id for part in a.only.split(","))]
    if a.list or not cells:
        for c in cells:
            print(f"{c.id:26} {c.title}", " ".join(str(v) for v in c.command()))
        print(len(cells), "cells")
        return
    chosen, custom = binaries(a), overrides(a.set)
    directory = core.label_directory(a.label, a.out)
    setup = core.fingerprint({"binaries": {k: core.sha256(v) for k, v in chosen.items()}, "profile": profile, "overrides": custom, "jp_rtt": a.jp_rtt, "relay": [a.relay_cpus, a.relay_memory, a.relay_pids]})
    runs, raw = stored(directory), {}
    if runs and not a.resume:
        raise BenchError(f"{a.label} already has results, use --resume or another label")
    continued(runs, setup)
    samples_dir = core.raw_directory(directory) / "samples"
    for r in runs:
        # Quantiles over all rounds need the single measurements.
        path = samples_dir / raw_name(r["cell"], r["round"])
        if path.exists():
            raw[(r["cell"], r["round"])] = core.read_lines(path)[0]
    done = {(r["cell"], r["round"]) for r in runs}
    started = min((r["at"] for r in runs), default=core.utc())
    clock = time.monotonic()
    nets = {n: matrix.NETS.get(n) or Net(n, "本机回环，无时延", 0, jp_rtt=0) for n in dict.fromkeys([r["net"] for r in runs] + [c.net for c in cells])}
    nets = {k: Net(**{**n.__dict__, "jp_rtt": a.jp_rtt}) if not a.local else n for k, n in nets.items()}
    todo = sum((c.id, r) not in done for c in cells for r in range(1, a.rounds + 1))
    say(f"{a.label}: {len(cells)} cells x {a.rounds} rounds, {todo} runs to do")
    lab_type = (lambda: LocalLab(chosen, overrides=custom)) if a.local else (
        lambda: DockerLab(chosen, overrides=custom, relay_cpus=a.relay_cpus, relay_memory=a.relay_memory, relay_pids=a.relay_pids))
    with lab_type() as lab:
        env = lab.facts()
        # Whole rounds one after the other: a noisy minute on this machine then
        # touches one round of many cells instead of all rounds of one cell.
        for number in range(1, a.rounds + 1):
            for (net, _), group in matrix.net_order(cells).items():
                group = [c for c in group if (c.id, number) not in done]
                if not group:
                    continue
                active = lab.shape(nets[net])
                ping = lab.ping()
                for c in group:
                    try:
                        run, samples = measure(lab, c, custom, ping)
                    except BenchError:
                        say("failed:", c.id, json.dumps(lab.logs(), ensure_ascii=False))
                        raise
                    run |= {"round": number, "setup": setup, "netem": active}
                    runs.append(run)
                    raw[(c.id, number)] = samples
                    core.write_rows(directory / "runs" / f"round-{number:02d}.json", [r for r in runs if r["round"] == number])
                    core.write_lines(samples_dir / raw_name(c.id, number), [samples], compress=True)
                    todo -= 1
                    say(f"round {number} {c.id:24} {brief(run)}  ({todo} left, {int(time.monotonic() - clock)} s)")
        lab_secrets = lab.secrets
    env["noise"] = core.noise_range(runs)
    crashes = {f"{r['cell']} #{r['round']}": r["crashes"] for r in runs if r["crashes"]}
    # Everything below is derived from all stored runs, not only from those of
    # this invocation, so that a resumed label reports itself completely.
    pings, active = {}, {}
    for r in runs:
        active.setdefault(r["net"], r["netem"])
        if r["ping"]:
            pings.setdefault(r["net"], r["ping"])
    summary = {"schema": 1, "label": a.label, "profile": profile, "rounds": max(r["round"] for r in runs), "started": started, "ended": core.utc(), "env": env, "pings": pings, "crashes": crashes, "overrides": custom,
               "nets": {k: n.facts() for k, n in nets.items()}, "netem_active": active, "cells": report.summarize(runs, raw)}
    core.write_json(directory / "summary.json", summary)
    (directory / "summary.md").write_text(report.markdown(summary))
    core.assert_clean(directory, lab_secrets)
    say("written:", directory.relative_to(core.ROOT) if directory.is_relative_to(core.ROOT) else directory.name)
    wrong = sum(r["ledger"]["replayed"] + r["ledger"]["lost_after_success"] for r in runs)
    if wrong or crashes:
        raise BenchError(f"replayed or lost requests: {wrong}, crashes: {crashes}")


def stored(directory):
    """All runs of a label. One file per round keeps each of them small."""
    return [r for path in sorted((directory / "runs").glob("round-*.json")) for r in core.read_rows(path)]


def raw_name(cell, number):
    return f"{cell.replace('/', '_')}-{number}.json.gz"


def brief(run):
    out = []
    for name, c in run["load"]["components"].items():
        key = next((k for k in ("total_ms", "echo_ms", "after_idle_ms", "mib_s") if k in c["latency"] and (name not in ("down", "up") or k == "mib_s")), None)
        s = c["latency"].get(key, {})
        out.append(f"{name} n={s.get('n', 0)} p50={s.get('p50')} p95={s.get('p95')}" + (f" FAILED {c['failed']}/{c['attempts']}" if c["failed"] else ""))
    return " | ".join(out)


if __name__ == "__main__":
    core.cli(main)
