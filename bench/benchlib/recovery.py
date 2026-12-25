"""Fault scenarios and their evaluation. All times come from inside the lab."""
from __future__ import annotations

import collections
import dataclasses

from . import core
from .core import spread
from .report import CHANCE, chance, num, ranged, sides, table

# v0.2.0 only looks at idle connections on this rhythm. Faults start at a
# random point of one period, otherwise every round would hit the same phase.
HEARTBEAT = 15.0
# The reported state may change its mind one heartbeat plus one answer timeout
# after the fault, long after requests work again. Every round keeps watching
# for that time.
SETTLE = 21.0


@dataclasses.dataclass(frozen=True)
class Scenario:
    id: str
    title: str
    node: str        # where the chaos command runs: device, ops or client
    steps: tuple     # must contain mark:fault and mark:clear
    clear: str       # what "fault removed" means here
    tunnels: int = 1
    busy: bool = False  # expand the burst pool with a load spike beforehand


def S(id, title, node, steps, clear, tunnels=1, busy=False):
    return Scenario(id, title, node, tuple(steps.split(" ")), clear, tunnels, busy)


SCENARIOS = {s.id: s for s in [
    S("device-term", "设备正常关闭（SIGTERM），退出 10 秒后重启", "device", "mark:fault stop:device wait:10s start:device mark:clear", "设备进程重新启动"),
    S("device-kill", "设备进程被 kill -9，20 秒后重启", "device", "mark:fault kill:device wait:20s start:device mark:clear", "设备进程重新启动"),
    S("device-kill-fast", "设备进程被 kill -9，1 秒后由服务管理器拉起", "device", "mark:fault kill:device wait:1s start:device mark:clear", "设备进程重新启动"),
    S("device-kill-busy", "突发流量使弹性池扩容后设备被 kill -9，1 秒后拉起", "device", "mark:fault kill:device wait:1s start:device mark:clear", "设备进程重新启动", busy=True),
    S("link-blip", "设备侧短暂断网 2 秒（网卡 down）", "device", "mark:fault down:jp wait:2s up:jp mark:clear", "网卡恢复"),
    S("link-outage", "设备侧长时间断网 60 秒（网卡 down）", "device", "mark:fault down:jp wait:60s up:jp mark:clear", "网卡恢复"),
    S("link-flap", "设备侧网络抖断：断 3 秒通 4 秒，共 3 次", "device", "mark:fault down:jp wait:3s up:jp wait:4s down:jp wait:3s up:jp wait:4s down:jp wait:3s up:jp mark:clear", "最后一次网卡恢复"),
    S("blackhole", "设备侧网络黑洞 45 秒（双向静默丢包，进程不动）", "device", "mark:fault dark:jp wait:45s heal:jp mark:clear", "停止丢包"),
    S("blackhole-far", "设备侧第一跳之外的网络黑洞 45 秒（只丢 IP 包，ARP 照常，进程不动）", "device", "mark:fault dark:jp:ip wait:45s heal:jp mark:clear", "停止丢包"),
    S("blackhole-brief", "设备侧第一跳之外的网络黑洞 12 秒（只丢 IP 包）：够让一端察觉，不够让各处的时限全部到期", "device", "mark:fault dark:jp:ip wait:12s heal:jp mark:clear", "停止丢包"),
    S("half-open", "连接半开：出口全丢后 kill -9 并销毁内核套接字，5 秒后恢复网络并重启设备", "device", "mark:fault dark:jp:egress kill:device forget:jp wait:5s heal:jp start:device mark:clear", "网络恢复且设备进程重启"),
    S("nat-reset", "设备的出口换了地址（本机多出一个新地址，如连上 VPN）：旧连接双向静默失效，新连接可用，进程不动", "device", "mark:fault renumber:jp mark:clear", "与故障同时，新连接立即可用"),
    S("nat-silent", "设备侧的路由器忘了映射或换了公网 IP：旧连接双向静默失效，新连接可用，本机地址不变，进程不动", "device", "mark:fault silence:jp mark:clear", "与故障同时，新连接立即可用"),
    S("net-switch", "设备切换网络（如 Wi-Fi 换热点）：旧地址消失，新地址立即可用，进程不动", "device", "mark:fault readdress:jp mark:clear", "与故障同时，新连接立即可用"),
    S("latency-spike", "中继—设备延迟突增：RTT 4 → 约 500 毫秒，持续 20 秒", "device", "mark:fault shape:jp:delay_498ms_limit_200000 wait:20s heal:jp mark:clear", "延迟恢复"),
    S("relay-term", "中继正常重启（SIGTERM，退出后立即启动）", "ops", "mark:fault stop:relay start:relay mark:clear", "中继进程重新启动"),
    S("relay-kill", "中继被 kill -9，1 秒后拉起", "ops", "mark:fault kill:relay wait:1s start:relay mark:clear", "中继进程重新启动"),
    S("relay-crash", "中继整机掉电：两端收不到 FIN/RST，5 秒后网络恢复并重启中继", "ops", "mark:fault dark:cn:egress dark:jp:egress kill:relay forget:cn forget:jp wait:5s heal:cn heal:jp start:relay mark:clear", "中继进程重新启动"),
    S("target-restart", "目标服务被 kill -9，5 秒后重启", "device", "mark:fault kill:target wait:5s start:target mark:clear", "目标进程重新启动"),
    S("access-blip", "国内侧短暂断网 2 秒（网卡 down）", "client", "mark:fault down:cn wait:2s up:cn mark:clear", "网卡恢复"),
    S("access-blackhole", "国内侧网络黑洞 20 秒（双向静默丢包）", "client", "mark:fault dark:cn wait:20s heal:cn mark:clear", "停止丢包"),
    S("access-blackhole-far", "国内侧第一跳之外的网络黑洞 20 秒（只丢 IP 包，ARP 照常）", "client", "mark:fault dark:cn:ip wait:20s heal:cn mark:clear", "停止丢包"),
    S("access-blackhole-brief", "国内侧第一跳之外的网络黑洞 12 秒（只丢 IP 包）", "client", "mark:fault dark:cn:ip wait:12s heal:cn mark:clear", "停止丢包"),
    S("access-nat-reset", "国内侧的出口换了地址（本机多出一个新地址）：旧连接双向静默失效，新连接可用", "client", "mark:fault renumber:cn mark:clear", "与故障同时，新连接立即可用"),
    S("access-nat-silent", "国内侧的路由器忘了映射或换了公网 IP：旧连接双向静默失效，新连接可用，本机地址不变", "client", "mark:fault silence:cn mark:clear", "与故障同时，新连接立即可用"),
    S("access-net-switch", "国内侧切换网络：旧地址消失，新地址立即可用，进程不动", "client", "mark:fault readdress:cn mark:clear", "与故障同时，新连接立即可用"),
    S("multi-kill", "8 台设备同时被 kill -9，5 秒后同时重启", "device", "mark:fault kill:device* wait:5s start:device* mark:clear", "全部设备进程重新启动", 8),
    S("multi-outage", "8 台设备同时断网 30 秒", "device", "mark:fault down:jp wait:30s up:jp mark:clear", "网卡恢复", 8),
]}


def moments(chaos):
    marks = {row["step"].split(":", 1)[1]: row["t"] for row in chaos if row["step"].startswith("mark:")}
    return marks["fault"], marks["clear"]


def consecutive(requests, clear, need=3):
    """Completion time of the first run of successes among requests that were
    started after the fault was removed, or None."""
    rows = sorted((r for r in requests if r["start"] >= clear and r.get("err") != "abandoned"), key=lambda r: r["start"])
    for i in range(len(rows) - need + 1):
        if all(r.get("ok") for r in rows[i:i + need]):
            return max(r["t"] for r in rows[i:i + need])
    return None


def ready_at(watch, route, t):
    """State from the last poll before t. None while the relay gave no answer."""
    state = None
    for row in watch:
        if row["t"] > t:
            break
        if row.get("k") == "watch":
            state = row["routes"][route].get("Ready") if "routes" in row else None
    return state


def settled(watch, route, clear):
    """When the relay last changed its mind towards Ready, at the earliest when
    the fault was removed. None if it does not report Ready at the end."""
    at, state = clear, None
    for row in watch:
        if row.get("k") != "watch":
            continue
        now = bool("routes" in row and row["routes"][route].get("Ready"))
        if now != state and row["t"] > clear:
            at = row["t"]
        state = now
    return at if state else None


def longest_gap(requests, fault, end):
    """Longest time around or after the fault in which no request completed,
    in milliseconds. Requests that hang for 13 s and then succeed never fail,
    but nobody got an answer meanwhile. Undisturbed, this is one interval."""
    good = sorted(r["t"] for r in requests if r.get("ok") and r["t"] <= end)
    points = [max((t for t in good if t < fault), default=fault), *(t for t in good if t >= fault), end]
    return max(b - a for a, b in zip(points, points[1:]))


def all_ready(watch):
    """The latest poll reports every route as Ready."""
    last = next((w for w in reversed(watch) if w.get("k") == "watch"), {})
    return bool(last.get("routes")) and all(r.get("Ready") for r in last["routes"])


def evaluate_route(route, fault, clear, probe, watch):
    requests = [r for r in probe if r.get("k") == "req" and r["route"] == route and r.get("err") != "abandoned"]
    since = lambda t, base: None if t is None else round((t - base) / 1000, 3)
    out = {}
    online = next((w["t"] for w in watch if w["t"] >= fault and "routes" in w and w["routes"][route].get("Online") is False), None)
    offered = next((w["t"] for w in watch if w["t"] >= fault and "routes" in w and w["routes"][route].get("Ready") is False), None)
    silent = next((w["t"] for w in watch if w["t"] >= fault and "error" in w), None)
    out["detect_online_s"], out["detect_ready_s"], out["relay_unreachable_s"] = since(online, fault), since(offered, fault), since(silent, fault)
    out["settled_s"] = since(settled(watch, route, clear), clear)
    # A request from before the fault may have been all but answered already.
    first = min((r["t"] for r in requests if r.get("ok") and r["start"] >= fault and r["t"] >= clear), default=None)
    out["first_ok_s"], out["stable_ok_s"] = since(first, clear), since(consecutive(requests, clear), clear)
    disturbed = [r for r in requests if r["start"] >= fault or r["t"] >= fault]
    failed = [r for r in disturbed if not r.get("ok")]
    out["last_fail_s"] = since(max((r["start"] for r in failed if r["start"] >= clear), default=None), clear)
    out["gap_s"] = round(longest_gap(requests, fault, max(r["start"] for r in requests)) / 1000, 3)
    for name, rows in (("during", [r for r in disturbed if r["start"] < clear]), ("after", [r for r in disturbed if r["start"] >= clear])):
        out[name] = {"requests": len(rows), "failed": sum(not r.get("ok") for r in rows), "errors": dict(collections.Counter(r["err"] for r in rows if not r.get("ok")))}
    lying = [r for r in failed if ready_at(watch, route, r["start"])]
    out["ready_but_failed"] = len(lying)
    # How long the relay kept advertising a route on which requests were dying.
    out["ready_but_failed_s"] = since(max((r["start"] for r in lying), default=None), fault) if lying else 0.0
    # The opposite error: requests work while the relay calls the route down.
    denied = [r for r in disturbed if r.get("ok") and r["start"] >= clear and ready_at(watch, route, r["start"]) is False]
    out["ok_but_not_ready"] = len(denied)
    good = [r["total_ms"] for r in disturbed if r.get("ok")]
    out["slow_ok"], out["max_ok_ms"] = sum(v > 1000 for v in good), max(good, default=None)
    out["fail_ms"] = core.nearest_rank([r["total_ms"] for r in failed], .5)
    out["session"] = evaluate_session([r for r in probe if r.get("k") == "ses" and r["route"] == route], fault, clear)
    return out


def session_works(row, fault, clear):
    """Whether this event proves that a long session carries data after the
    fault. A quick echo of a key typed before the fault was already on its way
    and proves nothing, which matters when fault and clear are one moment."""
    if row.get("k") != "ses" or row["t"] < clear:
        return False
    return row["ev"] in ("open", "stall") or row["ev"] == "alive" and row["start"] >= fault


def evaluate_session(rows, fault, clear):
    lost = next((r for r in rows if r["ev"] == "lost" and r["t"] >= fault), None)
    stall = max((r["ms"] for r in rows if r["ev"] == "stall" and r["t"] >= fault), default=None)
    back = next((r["t"] for r in rows if session_works(r, fault, clear)), None)
    # Neither closed nor working again when the observation ended: the user
    # stares at a frozen terminal.
    state = "lost" if lost else "hanging" if back is None else "survived"
    return {"state": state, "lost_after_s": None if lost is None else round((lost["t"] - fault) / 1000, 3),
            "stall_s": None if stall is None else round(stall / 1000, 3), "usable_again_s": None if back is None else round((back - clear) / 1000, 3)}


WORST = ("detect_online_s", "detect_ready_s", "relay_unreachable_s", "settled_s", "first_ok_s", "stable_ok_s", "last_fail_s", "gap_s", "ready_but_failed_s", "max_ok_ms", "fail_ms")
# These may be missing without meaning "never recovered".
OPTIONAL = {"detect_online_s", "detect_ready_s", "relay_unreachable_s", "last_fail_s", "max_ok_ms", "fail_ms"}


def evaluate(scenario, chaos, probe, watch, ledger):
    """One round. With several tunnels every time is that of the slowest one,
    and None stays None as soon as any tunnel never got there."""
    fault, clear = moments(chaos)
    routes = [evaluate_route(i, fault, clear, probe, watch) for i in range(scenario.tunnels)]
    out = {"fault_to_clear_s": round((clear - fault) / 1000, 3), "never_recovered": sum(r["stable_ok_s"] is None for r in routes)}
    for key in WORST:
        values = [r[key] for r in routes]
        out[key] = max((v for v in values if v is not None), default=None) if key in OPTIONAL or None not in values else None
    for name in ("during", "after"):
        errors = collections.Counter()
        for r in routes:
            errors.update(r[name]["errors"])
        out[name] = {"requests": sum(r[name]["requests"] for r in routes), "failed": sum(r[name]["failed"] for r in routes), "errors": dict(errors)}
    for key in ("ready_but_failed", "ok_but_not_ready", "slow_ok"):
        out[key] = sum(r[key] for r in routes)
    if scenario.node == "client":
        # The relay's Ready describes the device side, which is healthy here.
        out["ready_but_failed"], out["ready_but_failed_s"] = None, None
    sessions = [r["session"] for r in routes]
    slowest = {key: max((s[key] for s in sessions if s[key] is not None), default=None) for key in ("lost_after_s", "stall_s", "usable_again_s")}
    if any(s["usable_again_s"] is None for s in sessions):
        slowest["usable_again_s"] = None
    out["session"] = {"states": dict(collections.Counter(s["state"] for s in sessions)), **slowest}
    if scenario.tunnels > 1:
        out["stable_ok_each_s"] = sorted((r["stable_ok_s"] for r in routes), key=lambda v: (v is None, v))
    exits = [d for row in chaos if row["step"].startswith("stop:") for d in row.get("detail") or []]
    if exits:
        begin = next(row["begin"] for row in chaos if row["step"].startswith("stop:"))
        out["exit_s"] = round((max(d["exited"] for d in exits) - begin) / 1000, 3)
    out["ledger"] = ledger
    return out


def summarize(rounds):
    out = {}
    for name, scenario in SCENARIOS.items():
        rows = [r for r in rounds if r["scenario"] == name]
        if not rows:
            continue
        m = {key: spread([r["result"].get(key) for r in rows]) for key in (*WORST, "exit_s", "fault_to_clear_s")}
        m["session_lost_after_s"] = spread([r["result"]["session"]["lost_after_s"] for r in rows])
        m["session_usable_again_s"] = spread([r["result"]["session"]["usable_again_s"] for r in rows])
        m["session_stall_s"] = spread([r["result"]["session"]["stall_s"] for r in rows])
        total = lambda part, key: sum(r["result"][part][key] for r in rows)
        errors = {part: dict(sum((collections.Counter(r["result"][part]["errors"]) for r in rows), collections.Counter())) for part in ("during", "after")}
        book = sum((collections.Counter(r["result"]["ledger"]) for r in rows), collections.Counter())
        out[name] = {"title": scenario.title, "steps": list(scenario.steps), "clear": scenario.clear, "tunnels": scenario.tunnels, "rounds": len(rows), "metrics": m,
                     "during": {"requests": total("during", "requests"), "failed": total("during", "failed"), "errors": errors["during"]},
                     "after": {"requests": total("after", "requests"), "failed": total("after", "failed"), "errors": errors["after"]},
                     "ready_but_failed": None if scenario.node == "client" else sum(r["result"]["ready_but_failed"] for r in rows),
                     "rounds_with_ready_but_failed": sum((r["result"]["ready_but_failed"] or 0) > 0 for r in rows),
                     "ok_but_not_ready": sum(r["result"]["ok_but_not_ready"] for r in rows), "rounds_with_ok_but_not_ready": sum(r["result"]["ok_but_not_ready"] > 0 for r in rows),
                     "slow_ok": sum(r["result"]["slow_ok"] for r in rows), "never_recovered": sum(r["result"]["never_recovered"] for r in rows),
                     "repeated": sum(bool(r.get("repeated")) for r in rows),
                     "sessions": {state: sum(r["result"]["session"]["states"].get(state, 0) for r in rows) for state in ("survived", "lost", "hanging")},
                     "ledger": {k: book[k] for k in ("attempted", "client_failed", "delivered", "replayed", "lost_after_success", "delivered_failed", "partial")}}
    return out


def seen(s, count):
    """A time that only some rounds have, for example a flag that never flipped."""
    if not s:
        return "未发生"
    have = sum(v is not None for v in s["rounds"])
    return ranged(s) + ("" if have == count else f"，{have}/{count} 轮")


def errors(part):
    if not part["failed"]:
        return f"0 / {part['requests']}"
    return f"{part['failed']} / {part['requests']}（" + "、".join(f"{k} {v}" for k, v in sorted(part["errors"].items())) + "）"


def markdown(summary, environment):
    cells = summary["scenarios"]
    out = [f"# 恢复测试 {summary['label']}\n",
           f"{summary['started']} 至 {summary['ended']} · 每场景 {summary['rounds']} 轮 · {summary['jobs']} 个实验台并行 · 随机种子 {summary['seed']}\n", environment,
           f"网络：client↔relay RTT {summary['net']['rtt']:g} ms，relay↔device RTT {summary['net']['jp_rtt']:g} ms，无额外丢包。每条隧道每 {summary['probe']['interval_ms']:g} ms 发起一个独立的 64 字节请求（单个最多等 {summary['probe']['timeout_ms'] / 1000:g} 秒），另有一个每 {summary['probe']['typing_ms']:g} ms 输入一个字符的长会话。诊断每 100 ms 轮询一次。每轮重启三端进程，并在 0–{HEARTBEAT:g} 秒内随机等待后注入故障，避免总是落在同一个心跳相位。\n",
           "时间单位为秒，数值为各轮中位数，括号内为最小–最大。\n",
           "## 发现与恢复\n",
           table(["场景", "轮数", "Online 翻转", "Ready 翻转", "首次成功", "连续 3 次成功", "解除后最后一次失败", "最长无成功间隔", "状态收敛"],
                 [[f"`{k}` {c['title']}", c["rounds"], seen(c["metrics"]["detect_online_s"], c["rounds"]), seen(c["metrics"]["detect_ready_s"], c["rounds"]),
                   ranged(c["metrics"]["first_ok_s"]), ranged(c["metrics"]["stable_ok_s"]) + (f"，{c['never_recovered']} 次未恢复" if c["never_recovered"] else ""),
                   seen(c["metrics"]["last_fail_s"], c["rounds"]) if c["metrics"]["last_fail_s"] else "无失败", ranged(c["metrics"]["gap_s"]),
                   seen(c["metrics"]["settled_s"], c["rounds"]) if c["metrics"]["settled_s"] else "观察期末仍非 Ready"] for k, c in cells.items()]),
           f"翻转时间从故障注入开始计，恢复时间从故障解除开始计。最长无成功间隔是故障前后没有任何请求完成的最长时间，包含请求只是挂起、最终成功的情况，正常时约 {summary['probe']['interval_ms'] / 1000:g} 秒。状态收敛指诊断最后一次变为 Ready=true 并保持到观察结束，观察至少持续到解除后 {SETTLE:g} 秒。多设备场景取最慢的一条隧道。\n",
           "## 请求与状态一致性\n",
           table(["场景", "故障期间失败 / 请求", "解除后失败 / 请求", "Ready=true 却失败", "涉及轮数", "Ready=false 却成功", "涉及轮数", "失败耗时中位数 ms", "成功但超过 1 秒"],
                 [[f"`{k}`", errors(c["during"]), errors(c["after"]), *((c["ready_but_failed"], f"{c['rounds_with_ready_but_failed']}/{c['rounds']}") if c["ready_but_failed"] is not None else ("不适用", "—")), c["ok_but_not_ready"], f"{c['rounds_with_ok_but_not_ready']}/{c['rounds']}", ranged(c["metrics"]["fail_ms"]), c["slow_ok"]] for k, c in cells.items()]),
           "## 已建立的长会话\n",
           "会话结果分三种：存活，断开，以及观察期内既没有断开也没有恢复的“挂起”。断开的会话由客户端立即重连，恢复可用包含重连后的新会话。\n",
           table(["场景", "存活", "断开", "挂起", "断开被客户端看到", "最长停顿", "解除后恢复可用", "进程退出耗时"],
                 [[f"`{k}`", *(c["sessions"][state] for state in ("survived", "lost", "hanging")), seen(c["metrics"]["session_lost_after_s"], c["rounds"]), seen(c["metrics"]["session_stall_s"], c["rounds"]) if c["metrics"]["session_stall_s"] else "—",
                   seen(c["metrics"]["session_usable_again_s"], c["rounds"]) if c["metrics"]["session_usable_again_s"] else "观察期内未恢复", ranged(c["metrics"]["exit_s"])] for k, c in cells.items()]),
           "## 记账核对\n",
           table(["场景", "发起", "送达", "重复投递", "客户端成功但未送达", "客户端失败但已送达"],
                 [[f"`{k}`", *(c["ledger"][x] for x in ("attempted", "delivered", "replayed", "lost_after_success", "delivered_failed"))] for k, c in cells.items()]),
           "重复投递与“客户端成功但未送达”必须为 0。“客户端失败但已送达”是中断请求的正常不确定性，隧道没有重放它们。\n"]
    if again := {k: c["repeated"] for k, c in cells.items() if c["repeated"]}:
        out.append("**有轮次因注入故障前没有达到稳定、或观察中断而重做：" + "，".join(f"`{k}` {n} 轮" for k, n in again.items()) + "。原因见 recovery-rounds.json 的 repeated 字段。**\n")
    if summary.get("crashes"):
        out.append(f"**有进程意外退出：{summary['crashes']}**\n")
    return "\n".join(out)


COMPARED = [("detect_online_s", "Online 翻转"), ("detect_ready_s", "Ready 翻转"), ("first_ok_s", "首次成功"), ("stable_ok_s", "连续 3 次成功"), ("gap_s", "最长无成功间隔"), ("settled_s", "状态收敛"), ("session_usable_again_s", "长会话恢复可用")]


def compare(a, b):
    rows, counts, data = [], [], {}
    for name, x in a["scenarios"].items():
        y = b["scenarios"].get(name)
        if not y or x["steps"] != y["steps"]:
            continue
        data[name] = {}
        for i, (key, title) in enumerate(COMPARED):
            p, q = x["metrics"].get(key), y["metrics"].get(key)
            data[name][key] = {"before": p, "after": q}
            rows.append([f"`{name}` {x['title']}" if i == 0 else "", title, seen(p, x["rounds"]), seen(q, y["rounds"]), num(q["median"] - p["median"]) if p and q else "—", chance(p, q), f"{x['rounds']} / {y['rounds']}" if i == 0 else ""])
        counts.append([f"`{name}`", errors(x["during"]), errors(y["during"]), errors(x["after"]), errors(y["after"]), "不适用" if x["ready_but_failed"] is None else f"{x['ready_but_failed']} / {y['ready_but_failed']}", f"{x['ok_but_not_ready']} / {y['ok_but_not_ready']}", *(" / ".join(str(c["sessions"][state]) for state in ("survived", "lost", "hanging")) for c in (x, y)), f"{x['ledger']['replayed']} / {y['ledger']['replayed']}"])
        data[name]["counts"] = {side: {k: c[k] for k in ("during", "after", "ready_but_failed", "ok_but_not_ready", "never_recovered", "sessions", "ledger")} for side, c in (("before", x), ("after", y))}
    return rows, counts, data


def compare_markdown(a, b):
    rows, counts, data = compare(a, b)
    warnings = [text for wrong, text in ((a["seed"] != b["seed"], "随机种子不同，故障相位不对应"), (a["net"] != b["net"], "网络参数不同"), (a["probe"] != b["probe"], "探针参数不同")) if wrong]
    if left := [k for k in {**a["scenarios"], **b["scenarios"]} if k not in data]:
        warnings.append("未比较只在一侧存在或步骤不同的场景：" + "、".join(left))
    return "\n".join([
        f"# 恢复对照：{a['label']} → {b['label']}\n", sides(a, b), "单位秒，数值为各轮中位数，括号内为最小–最大。\n", CHANCE + "某一轮没有这个时刻（状态没有翻转、会话一直挂着），那一轮不进入检验。\n", *(f"**{w}**\n" for w in warnings),
        table(["场景", "指标", a["label"], b["label"], "差值", "p", "轮数 前/后"], rows),
        "## 失败与状态一致性\n",
        table(["场景", f"故障期间失败 {a['label']}", f"故障期间失败 {b['label']}", f"解除后失败 {a['label']}", f"解除后失败 {b['label']}", "Ready=true 却失败 前/后", "Ready=false 却成功 前/后", f"长会话 存活/断开/挂起 {a['label']}", f"长会话 存活/断开/挂起 {b['label']}", "重复投递 前/后"], counts)]), data
