"""Evaluation of long runs: failures, latency drift and resource trends."""
from __future__ import annotations

import collections
import math
import statistics

from .core import slope, spread
from .report import ROLE_NAMES, num, table

# Below this length a trend says nothing about leaks.
SHORT = 30 * 60
# Growth must exceed both the absolute value and 10% of the starting level.
LIMITS = {"rss_kb": 8 * 1024, "fds": 8, "threads": 4, "goroutines": 16, "heapBytes": 4 << 20}
TITLES = {"rss_kb": "RSS KiB", "fds": "文件描述符", "threads": "线程", "goroutines": "goroutine", "heapBytes": "Go 堆字节"}
PARTS = {"keys": "逐字符长会话", "ws": "WebSocket 长会话", "short": "周期短连接", "down": "大文件下行", "up": "大文件上行"}


def trend(points, limit, warmup):
    """points: (seconds, value) of one process life. Regression over everything
    after the warm-up, cross-checked with the medians of both ends, because a
    single late spike can bend a regression line but not both medians."""
    if not points:
        return None
    start = points[0][0]
    rows = [(t, v) for t, v in points if t - start >= warmup]
    if len(rows) < 10:
        return None
    fit = slope([(t / 3600, v) for t, v in rows])
    fifth = max(len(rows) // 5, 1)
    first, last = statistics.median(v for _, v in rows[:fifth]), statistics.median(v for _, v in rows[-fifth:])
    hours = (rows[-1][0] - rows[0][0]) / 3600
    growth = fit["slope"] * hours
    allowed = max(limit, .1 * first)
    return {"points": len(rows), "hours": round(hours, 3), "first": round(first, 1), "last": round(last, 1), "max": max(v for _, v in rows), "slope_per_hour": round(fit["slope"], 3),
            "r2": round(fit["r2"], 3), "growth": round(growth, 1), "allowed": round(allowed, 1), "rising": growth > allowed and last - first > allowed / 2 and fit["r2"] >= .5}


def lives(rows):
    """Splits samples at restarts and returns the longest process life."""
    groups = collections.OrderedDict()
    for r in rows:
        groups.setdefault(r["pid"], []).append(r)
    return max(groups.values(), key=lambda g: g[-1]["t"] - g[0]["t"], default=[]), len(groups)


def curve(rows, origin, count=120):
    """Evenly thinned samples. The full series stays on the machine that ran
    the test, this much is enough to draw the course of 72 hours."""
    step = max(len(rows) / count, 1)
    fields = {"rss_kb": lambda r: r["rss_kb"], "fds": lambda r: r["fds"], "threads": lambda r: r["threads"],
              "goroutines": lambda r: (r.get("go") or {}).get("goroutines"), "heapBytes": lambda r: (r.get("go") or {}).get("heapBytes")}
    some = [rows[int(i * step)] for i in range(math.ceil(len(rows) / step))]
    out = {"minutes": [round((r["t"] - origin) / 60000, 2) for r in some], **{k: [pick(r) for r in some] for k, pick in fields.items()}}
    return {k: v for k, v in out.items() if any(x is not None for x in v)}


def analyze(meta, windows, samples, faults, ledger, crashes, finished):
    seconds = (windows[-1]["t"] - meta["t"]) / 1000 if windows else 0
    long_enough = seconds >= SHORT
    warmup = min(max(.1 * seconds, 30), 1800) if long_enough else min(.1 * seconds, 30)
    resources = {}
    for role, rows in samples.items():
        longest, count = lives(rows)
        entry = {"process_lives": count, "samples": len(rows), "trends": {}, "curve": curve(rows, meta["t"])}
        if len(rows) > 1:
            entry["cpu_pct"] = round(statistics.fmean(r["cpu_pct"] for r in rows), 2)
            entry["rss_peak_kb"], entry["fds_peak"] = max(r["rss_kb"] for r in rows), max(r["fds"] for r in rows)
        for key, limit in LIMITS.items():
            pick = (lambda r: (r.get("go") or {}).get(key)) if key in ("goroutines", "heapBytes") else (lambda r: r.get(key))
            t = trend([(r["t"] / 1000, pick(r)) for r in longest if isinstance(pick(r), (int, float)) and pick(r) >= 0], limit, warmup)
            if t:
                entry["trends"][key] = t
        resources[role] = entry
    # A window counts as disturbed when a fault was active in it or shortly before.
    span = meta["window_s"] * 1000
    disturbed = lambda w: any(f["fault"] <= w["t"] and f["clear"] + 60_000 >= w["t"] - span for f in faults)
    parts, problems = {}, []
    for part in PARTS:
        rows = [(w, w["parts"][part]) for w in windows if part in w["parts"]]
        if not rows:
            continue
        calm = [p for w, p in rows if not disturbed(w)]
        errors = collections.Counter()
        for _, p in rows:
            errors.update(p.get("errors") or {})
        quarter = max(len(calm) // 4, 1)
        level = lambda some, key: statistics.median(p[key] for p in some) if (some := [p for p in some if p["n"]]) else None
        parts[part] = {"ok": sum(p["ok"] for _, p in rows), "failed": sum(p["failed"] for _, p in rows), "failed_without_fault": sum(p["failed"] for p in calm), "errors": dict(errors),
                       "stalls": sum(p.get("stalls", 0) for _, p in rows), "stalls_without_fault": sum(p.get("stalls", 0) for p in calm), "broken_sessions": sum(p.get("broken", 0) for _, p in rows),
                       "p50": spread([p["p50"] for p in calm if p["n"]]), "p95": spread([p["p95"] for p in calm if p["n"]]), "p99": spread([p["p99"] for p in calm if p["n"]]),
                       "first_quarter_p95": level(calm[:quarter], "p95"), "last_quarter_p95": level(calm[-quarter:], "p95")}
        if parts[part]["failed_without_fault"]:
            problems.append(f"{PARTS[part]}在没有注入故障的时段失败 {parts[part]['failed_without_fault']} 次")
    for role, entry in resources.items():
        for key, t in entry["trends"].items():
            if t["rising"] and long_enough:
                problems.append(f"{ROLE_NAMES[role]} {TITLES[key]} 持续上升，{num(t['slope_per_hour'])}/小时（R²={t['r2']}）")
    if ledger and (ledger["replayed"] or ledger["lost_after_success"]):
        problems.append(f"记账异常：重复投递 {ledger['replayed']}，成功但未送达 {ledger['lost_after_success']}")
    if ledger is None:
        problems.append("没有完成记账核对（运行被中断，或目标端不可用）")
    if broken := [f for f in faults if "error" in f]:
        problems.append(f"{len(broken)} 次故障没有成功注入，例如 {broken[0]['name']}：{broken[0]['error']}")
    if crashes:
        problems.append(f"进程意外退出：{crashes}")
    if not finished:
        problems.append("负载没有运行到计划时长")
    if long_enough:
        verdict = "未发现问题" if not problems else "有问题"
        leak = "未见持续上升趋势" if not any(t["rising"] for e in resources.values() for t in e["trends"].values()) else "存在持续上升趋势"
    else:
        verdict = ("冒烟通过" if not problems else "冒烟有问题") + "，时长不足以判断稳定性"
        leak = "时长不足，不作判断"
    return {"seconds": round(seconds), "planned_seconds": meta["duration_s"], "finished": finished, "smoke_only": not long_enough, "verdict": verdict, "leak_verdict": leak, "problems": problems,
            "parts": parts, "resources": resources, "ledger": ledger, "faults": len(faults), "crashes": crashes}


def markdown(label, a, environment, net_title, meta):
    hours = a["seconds"] / 3600
    out = [f"# 长稳测试 {label}\n", f"实际运行 {hours:.2f} 小时（计划 {a['planned_seconds'] / 3600:.2f} 小时），网络 {net_title}，注入故障 {a['faults']} 次。\n"]
    if a["smoke_only"]:
        out.append("**这只是冒烟运行，不是 30 分钟及以上的长稳结果。**\n")
    out += [f"结论：{a['verdict']}。资源趋势：{a['leak_verdict']}。\n", *(f"- {p}" for p in a["problems"]), "" if a["problems"] else None, environment,
            f"负载：{meta['terminals']} 个逐字符会话（每 {meta['typing_ms']:g} ms 一键），{meta['sockets']} 个 WebSocket 会话（每 {meta['message_ms']:g} ms 一条），每 {meta['short_ms']:g} ms 一个短连接，每 {meta['bulk_s']:g} 秒一次 {meta['bulk_mib']} MiB 传输（下行、上行交替）。\n",
            "## 负载\n", table(["类别", "成功", "失败", "无故障时段失败", "停顿超过 1 秒", "P50", "P95", "P99", "P95 首四分之一 → 末四分之一"], [
                [PARTS[k] + ("（MiB/s）" if k in ("down", "up") else "（ms）"), p["ok"], p["failed"], p["failed_without_fault"], p["stalls"], *(num((p[q] or {}).get("median")) for q in ("p50", "p95", "p99")), f"{num(p['first_quarter_p95'])} → {num(p['last_quarter_p95'])}"] for k, p in a["parts"].items()]),
            "分位数为各统计窗口分位数的中位数，不含注入故障的窗口。\n",
            "## 资源趋势\n", table(["进程", "指标", "起始中位数", "结束中位数", "最大值", "斜率 / 小时", "R²", "判定"], [
                [ROLE_NAMES[role] if i == 0 else "", TITLES[key], num(t["first"]), num(t["last"]), num(t["max"]), num(t["slope_per_hour"]), num(t["r2"]), ("上升" if t["rising"] else "平稳") if not a["smoke_only"] else "不判定"]
                for role, e in a["resources"].items() for i, (key, t) in enumerate(e["trends"].items())]),
            "线性回归去掉前 10% 的预热段。判为上升需同时满足：回归增长超过绝对阈值和起始值的 10%，首尾各五分之一样本的中位数差超过阈值的一半，R² 不低于 0.5。\n"]
    if a["ledger"]:
        b = a["ledger"]
        out.append(f"记账核对：发起 {b['attempted']}，送达 {b['delivered']}，重复投递 {b['replayed']}，客户端成功但未送达 {b['lost_after_success']}，客户端失败但已送达 {b['delivered_failed']}。\n")
    return "\n".join(v for v in out if v is not None)
