"""Turns raw runs into a summary, Markdown tables and before/after tables."""
from __future__ import annotations

import collections
import re

from . import matrix
from .core import nearest_rank, rank_test, spread

STATS = ("p50", "p95", "p99", "max")
ROLE_NAMES = {"access": "接入端", "relay": "中继", "device": "设备端"}


def usage_of(rows, start, end):
    """Condenses the samples of one process to the measuring window."""
    before = [r for r in rows if r["t"] <= start]
    inside = [r for r in rows if start < r["t"] < end]
    after = [r for r in rows if r["t"] >= end]
    window = before[-1:] + inside + after[:1]
    if len(window) < 2:
        return None
    first, last = window[0], window[-1]
    seconds = (last["t"] - first["t"]) / 1000
    out = {"cpu_s": round(last["cpu_s"] - first["cpu_s"], 3), "seconds": round(seconds, 3), "cpu_pct": round(100 * (last["cpu_s"] - first["cpu_s"]) / seconds, 1)}
    for key in ("rss_kb", "fds", "threads"):
        values = [r[key] for r in window if r.get(key, -1) >= 0]
        out[key + "_peak"] = max(values, default=None)
    cg = [r["cgroup"] for r in window if r.get("cgroup")]
    if len(cg) > 1:
        out["throttled_ms"] = round((cg[-1].get("cpu_throttled_usec", 0) - cg[0].get("cpu_throttled_usec", 0)) / 1000, 1)
        out["cgroup_mem_peak_kb"] = max(c.get("mem_bytes", 0) for c in cg) // 1024
        out["oom_kills"] = cg[-1].get("memory.events_oom_kill", 0) - cg[0].get("memory.events_oom_kill", 0)
    go = [r["go"] for r in window if r.get("go")]
    if go:
        for key in ("goroutines", "heapBytes"):
            values = [g[key] for g in go if isinstance(g.get(key), (int, float))]
            if values:
                out["go_" + key + "_peak"] = max(values)
        for key in ("gcCount", "gcPauseTotalMs"):
            if all(isinstance(g.get(key), (int, float)) for g in (go[0], go[-1])):
                out["go_" + key] = round(go[-1][key] - go[0][key], 3)
    return out


def flatten(run):
    """One flat metric table per run, the unit of comparison between rounds."""
    out = {}
    for name, c in run["load"]["components"].items():
        for metric, s in c["latency"].items():
            if not s["n"]:
                continue
            for stat in STATS:
                out[f"{name}.{metric}.{stat}"] = s[stat]
        out[f"{name}.failure_rate"] = c["failure_rate"]
        out[f"{name}.ok_per_second"] = c["ok_per_second"]
    parts = run["load"]["components"].values()
    done = sum(c["ok"] for c in parts)
    gib = sum(c["bytes_up"] + c["bytes_down"] for c in parts) / 2**30
    for role, u in run["usage"].items():
        if not u:
            continue
        for key in ("cpu_pct", "rss_kb_peak", "fds_peak", "threads_peak", "throttled_ms", "go_goroutines_peak", "go_heapBytes_peak", "go_gcCount", "go_gcPauseTotalMs"):
            if u.get(key) is not None:
                out[f"{role}.{key}"] = u[key]
        if done:
            out[f"{role}.cpu_ms_per_op"] = round(1000 * u["cpu_s"] / done, 4)
        if gib > .01:
            out[f"{role}.cpu_s_per_gib"] = round(u["cpu_s"] / gib, 3)
    return out


def summarize(runs, raw):
    """runs: list of run records, raw: {(cell, round): {component: {metric: [..]}}}"""
    cells = collections.OrderedDict()
    for r in runs:
        cells.setdefault(r["cell"], []).append(r)
    out = collections.OrderedDict()
    for name, rows in cells.items():
        rows.sort(key=lambda r: r["round"])
        flat = [flatten(r) for r in rows]
        metrics = {k: spread([f.get(k) for f in flat]) for k in sorted({k for f in flat for k in f})}
        samples, counts = {}, collections.Counter()
        for r in rows:
            for part, c in r["load"]["components"].items():
                counts.update({f"{part}.{metric}": s["n"] for metric, s in c["latency"].items()})
            for part, dists in raw.get((name, r["round"]), {}).items():
                for metric, values in dists.items():
                    samples.setdefault(f"{part}.{metric}", []).extend(values)
        # Quantiles over all rounds need every single sample. After resuming a
        # finished label only the counts of the older rounds may be left.
        pooled = {k: {"n": n} | ({**{s: nearest_rank(v, p) for s, p in (("p50", .5), ("p95", .95), ("p99", .99))}, "max": max(v)} if len(v := samples.get(k, [])) == n else {}) for k, n in sorted(counts.items()) if n}
        errors = collections.Counter()
        attempts = failed = 0
        for r in rows:
            for c in r["load"]["components"].values():
                attempts += c["attempts"]
                failed += c["failed"]
                errors.update({k: v for k, v in c["errors"].items() if v})
        book = collections.Counter()
        for r in rows:
            book.update(r["ledger"])
        first = rows[0]
        out[name] = {
            "group": first["group"], "scenario": first["scenario"], "net": first["net"], "concurrency": first["load"]["params"]["concurrency"],
            "params": first["load"]["params"], "wide": first["wide"], "rounds": len(rows), "attempts": attempts, "failed": failed, "errors": dict(errors),
            "ledger": dict(book), "ping_p50_ms": spread([(r["ping"].get("cn") or {}).get("p50_ms") for r in rows]),
            "pooled": pooled, "metrics": metrics,
        }
    return out


# Markdown

def num(v, digits=None):
    if v is None:
        return "—"
    if digits is None:
        digits = 0 if abs(v) >= 1000 else 1 if abs(v) >= 20 else 2
    return f"{v:.{digits}f}"


def ranged(s, digits=None):
    """Median of the rounds with their range."""
    if not s:
        return "—"
    if s["min"] == s["max"]:
        return num(s["median"], digits)
    return f"{num(s['median'], digits)}（{num(s['min'], digits)}–{num(s['max'], digits)}）"


def table(head, rows):
    # Columns with names are read from the left, everything else is a number or
    # the note that there is none.
    named = lambda i: any(re.match(r"[`A-Za-z]|下行|上行|RTT|短|逐|大|混|小|双|静|空|半|本|周|RSS|文件|线程|接入|中继|设备", str(row[i])) for row in rows)
    align = ["---" if i == 0 or named(i) else "---:" for i in range(len(head))]
    return "\n".join("| " + " | ".join(str(v) for v in row) + " |" for row in (head, align, *rows)) + "\n"


def net_title(cell):
    n = matrix.NETS.get(cell["net"])
    return n.title if n else "本机回环"


def failures(c):
    if not c["attempts"]:
        return "—"
    if not c["failed"]:
        return "0"
    kinds = "、".join(f"{k} {v}" for k, v in sorted(c["errors"].items()))
    return f"{c['failed']}（{100 * c['failed'] / c['attempts']:.2f}%：{kinds}）"


def latency_rows(cells):
    rows = []
    for name, c in cells.items():
        if c["scenario"] not in matrix.LATENCY:
            continue
        key = ".".join(matrix.LATENCY[c["scenario"]])
        if f"{key}.p50" not in c["metrics"]:
            rows.append([name, matrix.SCENARIOS[c["scenario"]], net_title(c), c["concurrency"], 0, failures(c), *["—"] * 4])
            continue
        n = c["pooled"].get(key, {}).get("n", "—")
        rows.append([f"`{name}`", matrix.SCENARIOS[c["scenario"]], net_title(c), c["concurrency"], n, failures(c), *(ranged(c["metrics"][f"{key}.{s}"]) for s in ("p50", "p95", "p99")), num(c["metrics"][f"{key}.max"]["max"])])
    return rows


LATENCY_HEAD = ["格子", "场景", "网络", "并发", "样本数", "失败", "P50 ms", "P95 ms", "P99 ms", "最大 ms"]


def throughput_rows(cells):
    rows = []
    for name, c in cells.items():
        for part in matrix.THROUGHPUT.get(c["scenario"], ()):
            m = c["metrics"]
            rows.append([f"`{name}`", matrix.SCENARIOS[c["scenario"]], net_title(c), {"down": "下行", "up": "上行"}[part], ranged(m.get(f"{part}.mib_s.p50")), ranged(m.get(f"{part}.steady_mib_s.p50")), ranged(m.get(f"{part}.first_byte_ms.p50")), ranged(m.get("relay.cpu_s_per_gib"))])
    return rows


def resource_rows(cells):
    rows = []
    for name, c in cells.items():
        m = c["metrics"]
        if "relay.cpu_pct" not in m:
            continue
        row = [f"`{name}`"]
        for role in ("access", "relay", "device"):
            row += [ranged(m.get(f"{role}.cpu_pct"), 1), num((m.get(f"{role}.rss_kb_peak") or {}).get("max", 0) / 1024, 1), num((m.get(f"{role}.fds_peak") or {}).get("max"), 0)]
        rows.append([*row, ranged(m.get("relay.throttled_ms"), 0)])
    return rows


def environment(env):
    lines = []
    for role, b in env["binaries"].items():
        lines.append(f"- {ROLE_NAMES[role]}：`{b['version']}`，SHA-256 `{b['sha256'][:16]}…`，{'支持' if b['debug_stats'] else '不支持'} `run -debug`")
    if d := env.get("docker"):
        limits = env["relay_limits"]
        lines.append(f"- 容器环境 {d.get('arch', '')}，{d.get('cpus', '?')} 核，拥塞控制 {env['tcp']['congestion_control']}。中继限制 cpus {limits['cpus']}、内存 {limits['memory']}、pids {limits['pids']}")
    h = env["host"]
    lines.append(f"- 宿主机 {h.get('os', '')} {h.get('arch', '')}，{h.get('cpus', '?')} 核。测量期间{noise(env)}")
    keys = ("pool", "burst_pool", "burst_hold", "limit", "queue", "wait", "heartbeat", "pong", "retry_min", "retry_max")
    lines.append("- 中继配置 " + "，".join(f"{k} {env['config']['relay'][k]}" for k in keys if k in env["config"]["relay"]))
    return "\n".join(lines) + "\n"


def noise(env):
    """Competing load, because all roles share one machine with other work."""
    names = (("host_load", "宿主机 1 分钟负载", ""), ("vm_load", "虚拟机 1 分钟负载", ""), ("vm_cpu_wait_pct", "虚拟机内有任务等待 CPU 的时间占比", "%"))
    return "，".join(f"{title} {num(s['median'], 1)}{unit}（{num(s['min'], 1)}–{num(s['max'], 1)}{unit}）" for key, title, unit in names if (s := env.get("noise", {}).get(key))) or "负载未记录"


def markdown(summary):
    s = summary
    cells = s["cells"]
    out = [f"# 性能矩阵 {s['label']}\n", f"{s['started']} 至 {s['ended']} · {'精简档' if s['profile'] == 'quick' else '完整档' if s['profile'] == 'full' else '本机快速模式'} · 每格 {s['rounds']} 轮 · 每轮重启三端进程\n", environment(s["env"])]
    if any(c["wide"] for c in cells.values()):
        out.append("并发扫描的格子三端另设 limit 1024、queue 512，其余格子使用上述配置。\n")
    out.append("分位数取升序第 ceil(p×n) 项。表中为各轮分位数的中位数，括号内是各轮的最小–最大值。样本数为各轮合计。\n")
    for group, title in matrix.GROUPS.items():
        part = {k: c for k, c in cells.items() if c["group"] == group}
        if rows := latency_rows(part):
            out += [f"## {title}：延迟\n", table(LATENCY_HEAD, rows)]
        if rows := throughput_rows(part):
            out += [f"## {title}：吞吐\n", table(["格子", "场景", "网络", "方向", "全程 MiB/s", "后半程 MiB/s", "首字节 ms", "中继 CPU 秒/GiB"], rows)]
    setups = [[f"`{k}`", ranged(c["metrics"]["ws.setup_ms.p50"]), ranged(c["metrics"]["ws.setup_ms.p95"]), ranged(c["metrics"]["ws.setup_ms.max"])] for k, c in cells.items() if "ws.setup_ms.p50" in c["metrics"]]
    if setups:
        out += ["## WebSocket 同时建立全部会话的耗时\n", table(["格子", "P50 ms", "P95 ms", "最大 ms"], setups)]
    if rows := resource_rows(cells):
        out += ["## 资源（测量窗口内）\n", "CPU 为单核百分比，RSS 为峰值 MiB，中继受 cgroup 限速的时间单列。\n", table(["格子", "接入 CPU%", "RSS", "FD", "中继 CPU%", "RSS", "FD", "设备 CPU%", "RSS", "FD", "中继被限速 ms"], rows)]
    if pings := s.get("pings"):
        out += ["## netem 与实测 ping\n", table(["网络", "client↔relay P50 / P95 ms", "relay↔device P50 / P95 ms", "ping 丢失", "生效的 netem（client 端 / device 端，relay 两块网卡相同）"], [
            [matrix.NETS[k].title, f"{num(p['cn']['p50_ms'])} / {num(p['cn']['p95_ms'])}", f"{num(p['jp']['p50_ms'])} / {num(p['jp']['p95_ms'])}", f"{p['cn']['sent'] - p['cn']['received']}/{p['cn']['sent']}", f"`{s['netem_active'][k]['cn/client']}` / `{s['netem_active'][k]['jp/device']}`"] for k, p in pings.items()])]
    book = collections.Counter()
    for c in cells.values():
        book.update(c["ledger"])
    out += ["## 记账核对\n", f"共发起 {book['attempted']} 次带唯一编号的请求或会话，目标端收到 {book['delivered']} 个不同编号。重复投递 {book['replayed']}，客户端认为成功但目标端没有记录 {book['lost_after_success']}，客户端失败但目标端已收到 {book['delivered_failed']}。\n"]
    if s.get("crashes"):
        out.append(f"**有进程意外退出：{s['crashes']}**\n")
    return "\n".join(out)


# Comparison

def change(before, after):
    if not before or not after or not before["median"]:
        return "—"
    v = 100 * (after["median"] / before["median"] - 1)
    # Overlapping ranges mean the rounds themselves differ as much.
    overlap = before["min"] <= after["max"] and after["min"] <= before["max"]
    return f"{v:+.1f}%" + ("（波动区间重叠）" if overlap else "")


def chance(before, after):
    """The rank test over the rounds of both sides, as a table cell."""
    t = rank_test(before["rounds"], after["rounds"]) if before and after else None
    if not t:
        return "—"
    if t["p"] < .001:
        return "<0.001"
    return ("" if t["exact"] else "≈") + (f"{t['p']:.3f}" if t["p"] < .1 else f"{t['p']:.2f}")


CHANCE = "“p”是假设两边没有差别时，各轮的名次偶然差到这个程度的概率（Mann-Whitney 秩检验，双侧；有并列值时是近似值，记作 ≈）。轮数少时它小不下去：各 3 轮最小是 0.10，也就是两个相同的程序有一成的机会区间完全不重叠；各 5 轮最小是 0.008。一页有上百行，其中一行的 p 小，要另做一次重复才算数。"


def sides(a, b):
    """What a reader has to know before trusting a difference: which builds were
    measured under which load, and what else was not the same."""
    lines = []
    for s in (a, b):
        builds = {}
        for role, v in s["env"]["binaries"].items():
            builds.setdefault(f"`{v['version']}`，SHA-256 `{v['sha256'][:16]}…`", []).append(ROLE_NAMES[role])
        who = "；".join(("三端均为 " if len(roles) == 3 else "、".join(roles) + " ") + build for build, roles in builds.items())
        lines.append(f"- {s['label']}：{who}。{s['started'][:16]}（UTC）开始，{s['rounds']} 轮，{noise(s['env'])}")
    for role, title in ROLE_NAMES.items():
        p, q = (s["env"]["config"][role] for s in (a, b))
        if changed := [f"{k} {p.get(k, '无')} → {q.get(k, '无')}" for k in sorted(p.keys() | q.keys()) if p.get(k) != q.get(k)]:
            lines.append(f"- {title}配置不同：" + "，".join(changed))
    known = lambda s, key: {k: v for k, v in (s["env"].get(key) or {}).items() if k != "python"} if key != "mode" else s["env"].get(key)
    if different := [title for key, title in (("mode", "运行方式"), ("docker", "Docker"), ("relay_limits", "中继资源限制"), ("tcp", "内核 TCP 参数"), ("host", "宿主机")) if known(a, key) != known(b, key)]:
        lines.append(f"- **环境不同（{'、'.join(different)}），数值不可直接对比**")
    if min(a["rounds"], b["rounds"]) < 3:
        lines.append("- **至少一侧不足 3 轮，看不出波动，变化只能作为线索**")
    return "\n".join(lines) + "\n"


def compare(a, b):
    """Rows for all cells that both summaries contain with equal parameters."""
    latency, throughput, resources, skipped, data = [], [], [], [], {}
    for name, x in a["cells"].items():
        y = b["cells"].get(name)
        if not y:
            skipped.append(name)
            continue
        if x["params"] != y["params"] or x["wide"] != y["wide"] or a["nets"].get(x["net"]) != b["nets"].get(y["net"]):
            skipped.append(name + "（参数不同）")
            continue
        entry = data.setdefault(name, {"before": {"attempts": x["attempts"], "failed": x["failed"]}, "after": {"attempts": y["attempts"], "failed": y["failed"]}})
        if x["scenario"] in matrix.LATENCY:
            key = ".".join(matrix.LATENCY[x["scenario"]])
            for stat in ("p50", "p95", "p99"):
                p, q = x["metrics"].get(f"{key}.{stat}"), y["metrics"].get(f"{key}.{stat}")
                entry[f"{key}.{stat}"] = {"before": p, "after": q}
                n = lambda c: c["pooled"].get(key, {}).get("n", 0)
                latency.append([f"`{name}`" if stat == "p50" else "", net_title(x) if stat == "p50" else "", stat.upper(), ranged(p), ranged(q), change(p, q), chance(p, q), f"{n(x)} / {n(y)}" if stat == "p50" else "", f"{x['failed']} / {y['failed']}" if stat == "p50" else ""])
        for part in matrix.THROUGHPUT.get(x["scenario"], ()):
            p, q = x["metrics"].get(f"{part}.mib_s.p50"), y["metrics"].get(f"{part}.mib_s.p50")
            entry[f"{part}.mib_s"] = {"before": p, "after": q}
            throughput.append([f"`{name}`", net_title(x), {"down": "下行", "up": "上行"}[part], ranged(p), ranged(q), change(p, q), chance(p, q)])
        for role in ("access", "relay", "device"):
            for key, title in (("cpu_ms_per_op", "CPU ms/次"), ("cpu_s_per_gib", "CPU 秒/GiB"), ("rss_kb_peak", "RSS 峰值 KiB")):
                p, q = x["metrics"].get(f"{role}.{key}"), y["metrics"].get(f"{role}.{key}")
                entry[f"{role}.{key}"] = {"before": p, "after": q}
                if role == "relay" and p and q:
                    resources.append([f"`{name}`", title, ranged(p), ranged(q), change(p, q), chance(p, q)])
    return {"latency": latency, "throughput": throughput, "resources": resources, "skipped": skipped, "data": data}


def compare_markdown(a, b, result):
    out = [f"# 前后对照：{a['label']} → {b['label']}\n", sides(a, b), "数值为各轮的中位数，括号内为各轮最小–最大值。变化按中位数计算。两组区间重叠时单独标注，这类变化不能当作结论。\n", CHANCE + "\n",
           "## 延迟\n", table(["格子", "网络", "分位", a["label"], b["label"], "变化", "p", "样本数 前/后", "失败 前/后"], result["latency"])]
    if result["throughput"]:
        out += ["## 吞吐 MiB/s\n", table(["格子", "网络", "方向", a["label"], b["label"], "变化", "p"], result["throughput"])]
    if result["resources"]:
        out += ["## 中继资源\n", table(["格子", "指标", a["label"], b["label"], "变化", "p"], result["resources"])]
    if result["skipped"]:
        out.append("未比较：" + "、".join(result["skipped"]) + "\n")
    return "\n".join(out)
