#!/usr/bin/env python3
"""Prints one stored recovery round as a readable timeline."""
import argparse
from pathlib import Path

from benchlib import core, recovery

STATE = ("Online", "Ready", "Target", "Spare", "Waiting")


def lines(rows, route, everything):
    """Yields (seconds since the fault, column, text) in order of time."""
    fault, _ = recovery.moments([r for r in rows if r.get("k") == "chaos"])
    shown = None
    # A request belongs where it started, that is what the user experiences.
    for r in sorted(rows, key=lambda r: r["start"] if r.get("k") == "req" else r["t"]):
        kind, at = r.get("k"), ((r["start"] if r.get("k") == "req" else r["t"]) - fault) / 1000
        if kind == "chaos":
            yield at, "故障", r["step"] + (f" 失败：{r['error']}" if "error" in r else "")
        elif kind == "watch":
            state = r["error"] if "error" in r else "  ".join(f"{k}={r['routes'][route].get(k)}" for k in STATE)
            if state != shown or everything:
                yield at, "诊断", state
            shown = state
        elif kind == "req" and r["route"] == route:
            yield at, "请求", ("成功" if r.get("ok") else f"失败 {r['err']}") + f"，{r['total_ms']:.0f} ms"
        elif kind == "ses" and r["route"] == route and (r["ev"] != "alive" or everything):
            text = {"open": "建立", "lost": "断开", "refused": "无法建立", "stall": "停顿后恢复", "alive": "有回显"}[r["ev"]]
            yield at, "长会话", text + (f" {r['err']}" if "err" in r else "") + (f"，{r['ms']:.0f} ms" if r["ev"] == "stall" else "")


def main():
    p = argparse.ArgumentParser(description="按时间顺序打印恢复测试的一轮。时间从注入故障起算，单位秒。")
    p.add_argument("file", type=Path, help="结果目录 raw/recovery/ 中的一个 .jsonl.gz 文件")
    p.add_argument("--route", type=int, default=0, help="多设备场景的隧道序号，从 0 开始")
    p.add_argument("--from", dest="begin", type=float, default=-2)
    p.add_argument("--to", type=float, default=1e9)
    p.add_argument("--all", action="store_true", help="包括没有变化的诊断和会话心跳")
    a = p.parse_args()
    if not a.file.is_file():
        raise core.BenchError(f"no such file: {a.file.name}")
    for at, column, text in lines(core.read_lines(a.file), a.route, a.all):
        if a.begin <= at <= a.to:
            print(f"{at:8.2f}  {column}\t{text}")


if __name__ == "__main__":
    core.cli(main)
