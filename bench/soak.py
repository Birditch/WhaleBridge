#!/usr/bin/env python3
"""Long mixed workload. The same script serves 2 minutes and 72 hours."""
import argparse
import json
from pathlib import Path
import re
import sys
import time

from benchlib import core, longrun, recovery, report
from benchlib.core import BenchError, say
from benchlib.lab import DockerLab, LocalLab
from benchlib.profiles import NETS
from run import binaries, overrides

ROLES = ("access", "relay", "device")
CHAOS = {
    "device-restart": ("device", "mark:fault stop:device start:device mark:clear"),
    "device-kill": ("device", "mark:fault kill:device wait:1s start:device mark:clear"),
    "link-blip": ("device", "mark:fault down:jp wait:2s up:jp mark:clear"),
    "access-blip": ("client", "mark:fault down:cn wait:2s up:cn mark:clear"),
}


def seconds(text):
    m = re.fullmatch(r"(\d+(?:\.\d+)?)([smhd])", text)
    if not m:
        raise argparse.ArgumentTypeError("use 90s, 30m, 2h or 3d")
    return float(m[1]) * {"s": 1, "m": 60, "h": 3600, "d": 86400}[m[2]]


def arguments():
    p = argparse.ArgumentParser(description="WhaleBridge 长稳测试。30m、2h、24h、72h 使用同一脚本。")
    p.add_argument("--label", required=True, help="结果目录名，写入 <label>/soak-<时长>/")
    p.add_argument("--bin", type=Path)
    for role in ROLES:
        p.add_argument(f"--{role}-bin", type=Path)
    p.add_argument("--duration", type=seconds, default=seconds("30m"), help="例如 2m、30m、2h、24h、72h")
    p.add_argument("--net", default="rtt050", choices=sorted(NETS), help="网络档位")
    p.add_argument("--window", type=seconds, help="统计窗口，默认按时长取 10 秒到 5 分钟")
    p.add_argument("--sample-every", type=seconds, help="资源采样间隔，默认按时长取 1 到 60 秒")
    p.add_argument("--bulk-every", type=seconds, help="大文件传输间隔，默认 5 分钟，短时运行按比例缩短")
    p.add_argument("--chaos-every", type=seconds, help="每隔这么久注入一次故障，默认不注入")
    p.add_argument("--chaos", default=",".join(CHAOS), help="依次轮换的故障，逗号分隔，默认 %(default)s")
    p.add_argument("--local", action="store_true", help="不用 Docker，本机原生进程，没有弱网和断网注入")
    p.add_argument("--set", action="append", default=[], metavar="[ROLE.]KEY=VALUE")
    p.add_argument("--analyze-only", action="store_true", help="不运行，只重新分析已经保存的数据")
    p.add_argument("--out", type=Path, default=core.RESULTS)
    return p.parse_args()


class Collector:
    """Copies the growing files out of the lab in small steps. After a crash of
    this script everything up to the last step is still on disk."""

    def __init__(self, directory):
        self.directory, self.offsets = directory, {}

    def pull(self, node, remote, name):
        offset = self.offsets.get(name, 0)
        out = node.run("tail", "-c", f"+{offset + 1}", remote, check=False)
        if out.returncode or not out.stdout:
            return
        # Never store half a line, the rest arrives with the next step.
        text = out.stdout[:out.stdout.rfind("\n") + 1]
        self.offsets[name] = offset + len(text.encode())
        with open(self.directory / name, "a") as f:
            f.write(text)


def inject(lab, name, log):
    place, steps = CHAOS[name]
    node = getattr(lab, place)
    try:
        chaos = node.tool("chaos", "-sock", f"{node.run_dir}/agent.sock", *steps.split(" "), timeout=120)
        fault, clear = recovery.moments(chaos)
        row = {"name": name, "fault": fault, "clear": clear}
    except BenchError as e:
        # The command line would carry a local path into the results.
        row = {"name": name, "fault": time.time() * 1000, "clear": time.time() * 1000, "error": str(e).splitlines()[-1][:200]}
        say("fault injection failed:", e)
    with open(log, "a") as f:
        f.write(json.dumps(row) + "\n")
    if "error" not in row:
        say(f"fault {name} cleared after {(row['clear'] - row['fault']) / 1000:.1f} s")


def analyze(directory, label):
    """Works on whatever was saved, complete or not."""
    def load(name):
        # Compressed after a regular end, plain after an interruption.
        path = next((p for p in (directory / "raw" / name, directory / "raw" / (name + ".gz")) if p.exists()), None)
        return core.read_lines(path) if path else []

    rows = load("windows.jsonl")
    if not rows or rows[0].get("k") != "meta":
        raise BenchError("no usable workload data in this directory")
    state = json.loads((directory / "run.json").read_text())
    windows = [r for r in rows if r["k"] in ("win", "end")]
    result = longrun.analyze(rows[0], windows, {role: load(f"samples-{role}.jsonl") for role in ROLES}, load("faults.jsonl"), state.get("ledger"), state.get("crashes") or {}, any(r["k"] == "end" for r in rows))
    core.write_json(directory / "soak.json", {"schema": 1, "label": label, **{k: state[k] for k in ("started", "net", "env", "overrides") if k in state}, "analysis": result})
    net = NETS[state["net"]["id"]].title if state["env"]["mode"] == "docker" else "本机回环"
    (directory / "soak.md").write_text(longrun.markdown(label, result, report.environment(state["env"]), net, rows[0]))
    core.assert_clean(directory)
    say(f"{result['verdict']}；资源趋势：{result['leak_verdict']}")
    for p in result["problems"]:
        say("-", p)
    return result


def main():
    a = arguments()
    core.terminate_cleanly()
    span = next(f"{a.duration / size:g}{unit}" for unit, size in (("h", 3600), ("m", 60), ("s", 1)) if a.duration >= size and a.duration % size == 0)
    directory = core.label_directory(a.label, a.out) / f"soak-{span}"
    if a.analyze_only:
        sys.exit(1 if analyze(directory, a.label)["problems"] else 0)
    if directory.exists():
        raise BenchError(f"{directory.name} already exists for this label")
    chosen, custom = binaries(a), overrides(a.set)
    clamp = lambda v, lo, hi: max(lo, min(hi, v))
    window = a.window or clamp(a.duration / 60, 10, 300)
    every = a.sample_every or clamp(a.duration / 3000, 1, 60)
    bulk = a.bulk_every or clamp(a.duration / 6, 20, 300)
    kinds = a.chaos.split(",") if a.chaos_every else []
    if unknown := [k for k in kinds if k not in CHAOS]:
        raise BenchError(f"unknown fault {unknown[0]}, choose from {', '.join(CHAOS)}")
    if a.local:
        kinds = [k for k in kinds if k.startswith("device")]
    net = NETS[a.net]
    raw = core.raw_directory(directory)
    windows_file = raw / "windows.jsonl"
    collector = Collector(raw)
    with LocalLab(chosen, overrides=custom) if a.local else DockerLab(chosen, overrides=custom, net=net) as lab:
        lab.ready()
        state = {"started": core.utc(), "net": net.facts() | {"id": net.id}, "env": lab.facts(), "ping": lab.ping(), "overrides": custom}
        core.write_json(directory / "run.json", state)
        nodes = {"access": (lab.client, "access"), "relay": (lab.ops, "relay"), "device": (lab.device, "device")}
        files = [(lab.client, f"{lab.client.run_dir}/windows.jsonl", "windows.jsonl")]
        for role, (node, name) in nodes.items():
            path = f"{node.run_dir}/samples-{role}.jsonl"
            files.append((node, path, f"samples-{role}.jsonl"))
            extra = ["-cgroup"] if role == "relay" and lab.mode == "docker" else []
            if lab.debug[role]:
                extra += ["-debug", f"http://127.0.0.1:{lab.debug_ports[role]}/debug/stats"]
            lab.detach(node, "sample", "-sock", f"{node.run_dir}/agent.sock", "-name", name, "-interval", f"{every:g}s", "-duration", f"{a.duration + 5:g}s", "-out", path, *extra)
        lab.detach(lab.client, "soak", "-addr", lab.accesses(), "-duration", f"{a.duration:g}s", "-window", f"{window:g}s", "-bulk", f"{bulk:g}s",
                   "-out", f"{lab.client.run_dir}/windows.jsonl", "-lanes", f"{lab.client.run_dir}/lanes.json")
        begin, noise, last = time.monotonic(), [], lab.noise()
        say(f"soak for {span}, window {window:g} s, samples every {every:g} s" + (f", a fault every {a.chaos_every:g} s" if kinds else ""))
        faults = 0
        next_fault = begin + a.chaos_every if kinds else float("inf")
        # The last fault leaves two minutes to recover inside the run.
        last_fault = begin + a.duration - 120
        while True:
            left = begin + a.duration - time.monotonic()
            if left <= 0:
                break
            time.sleep(max(.2, min(left, window, 60, max(0, next_fault - time.monotonic()))))
            if next_fault <= time.monotonic() < last_fault:
                inject(lab, kinds[faults % len(kinds)], raw / "faults.jsonl")
                faults += 1
                next_fault += a.chaos_every
            for f in files:
                collector.pull(*f)
            now = lab.noise()
            noise.append({"noise": core.noise_between(last, now)})
            last = now
            rows = core.read_lines(windows_file) if windows_file.exists() else []
            if rows and rows[-1]["k"] == "win" and int(time.monotonic() - begin) % 600 < window:
                say(f"{(time.monotonic() - begin) / 60:.1f} min", " ".join(f"{k}:{v['ok']}/{v['failed']}" for k, v in rows[-1]["parts"].items()))
        # Requests still in flight finish on their own terms.
        end = time.monotonic() + 340
        while time.monotonic() < end:
            collector.pull(*files[0])
            if core.read_lines(windows_file)[-1]["k"] == "end":
                break
            time.sleep(1)
        time.sleep(1)
        for f in files:
            collector.pull(*f)
        try:
            book = json.loads(lab.client.read(f"{lab.client.run_dir}/lanes.json"))
            state["ledger"] = core.reconcile(book["lanes"], lab.ledger(book["run"])["runs"].get(book["run"]))
        except (BenchError, ValueError, KeyError) as e:
            say("ledger not available:", e)
        state["crashes"] = lab.crashes()
        state["env"]["noise"] = core.noise_range(noise)
        state["ended"] = core.utc()
        core.write_json(directory / "run.json", state)
        secrets = lab.secrets
    result = analyze(directory, a.label)
    for role in ROLES:
        path = raw / f"samples-{role}.jsonl"
        if path.exists():
            core.write_lines(raw / (path.name + ".gz"), core.read_lines(path), compress=True)
            path.unlink()
    core.assert_clean(directory, secrets)
    say("written:", f"{a.label}/{directory.name}")
    if result["problems"]:
        sys.exit(1)


if __name__ == "__main__":
    core.cli(main)
