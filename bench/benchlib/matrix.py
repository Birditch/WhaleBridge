"""The performance matrix: deliberate slices instead of a full cross product."""
from __future__ import annotations

import dataclasses

from .profiles import NETS, RTTS

# Concurrency above the default limit of 256 needs larger budgets. The pool
# sizes stay at the values "init" generates.
WIDE = {"*": {"limit": 1024, "queue": 512}}

GROUPS = {
    "rtt": "RTT 扫描（无丢包，默认配置）",
    "weak": "RTT 50 ms 下的弱网（默认配置）",
    "load": "RTT 30 ms 下的并发扫描（limit 1024、queue 512）",
    "extra": "RTT 50 ms 下的其他会话形态（默认配置）",
}

SCENARIOS = {
    "short": "短连接",
    "keys": "逐字符",
    "ws": "WebSocket 长连接",
    "bulk": "大文件",
    "mixed": "混合：下载 + 逐字符",
    "msgs": "小消息高频",
    "duplex": "双向持续",
    "burst": "静默后突发",
    "idle": "空闲后回显",
    "halfclose": "半关闭 1 MiB",
}


@dataclasses.dataclass(frozen=True)
class Cell:
    group: str
    net: str
    scenario: str
    concurrency: int
    args: tuple
    wide: bool = False
    variant: str = ""

    @property
    def id(self):
        return f"{self.net}/{self.scenario}{self.variant}"

    @property
    def title(self):
        return SCENARIOS[self.scenario]

    def command(self):
        return ["-scenario", self.scenario, "-c", self.concurrency, *self.args]


def cell(group, net, scenario, seconds, concurrency=None, wide=False, small=False):
    d = f"{seconds}s"
    default = {"short": 4, "keys": 4, "ws": 16, "mixed": 4, "msgs": 8, "halfclose": 4, "idle": 8}.get(scenario, 1)
    args = {
        # At 300 ms a round has few requests, -min keeps the percentiles honest.
        "short": ("-duration", d, "-min", 60, "-limit", f"{3 * seconds}s"),
        "keys": ("-duration", d, "-interval", "50ms"),
        "ws": ("-duration", d, "-interval", "200ms" if wide else "100ms"),
        "bulk": ("-duration", d, "-size", 32 if small else 64),
        "mixed": ("-duration", d, "-interval", "50ms", "-streams", 1),
        "msgs": ("-duration", d, "-interval", "5ms", "-size", 256),
        "duplex": ("-duration", d),
        "burst": ("-bursts", 3 if small else 5, "-quiet", "3s"),
        "idle": ("-idle", "10s" if small else "30s"),
        "halfclose": ("-duration", d, "-size", 1024),
    }[scenario]
    variant = f"-c{concurrency}" if concurrency else ""
    return Cell(group, net, scenario, concurrency or default, args, wide, variant)


def full():
    s = 10
    cells = [cell("rtt", f"rtt{r:03d}", kind, s) for r in RTTS for kind in ("short", "keys", "bulk")]
    cells += [cell("weak", "rtt050", kind, s) for kind in ("ws", "mixed")]
    for net in ("jitter", "loss05", "loss2", "bw10"):
        cells += [cell("weak", net, "short", s, 8), *(cell("weak", net, kind, s) for kind in ("keys", "ws", "mixed", "bulk"))]
    cells += [cell("weak", "rtt050", "short", s, 8), *(cell("weak", "lossburst", kind, s, n) for kind, n in (("short", 8), ("keys", None)))]
    cells += [cell("load", "rtt030", kind, s, n, wide=True) for n in (1, 8, 32, 64, 128, 256) for kind in ("short", "ws")]
    cells += [cell("extra", "rtt050", "burst", s, n) for n in (24, 64)]
    cells += [cell("extra", "rtt050", kind, s) for kind in ("msgs", "duplex", "idle", "halfclose")]
    return cells


def quick():
    s = 5
    cells = [cell("rtt", net, kind, s, small=True) for net in ("rtt050", "rtt200") for kind in ("short", "keys", "bulk")]
    cells += [cell("weak", "loss2", "short", s, 8), cell("weak", "loss2", "keys", s), cell("weak", "loss2", "mixed", s), cell("weak", "bw10", "mixed", s)]
    cells += [cell("load", "rtt030", kind, s, n, wide=True) for kind, n in (("short", 1), ("short", 32), ("short", 256), ("ws", 64), ("ws", 256))]
    cells += [cell("extra", "rtt050", "burst", s, 24, small=True)]
    return cells


def local():
    """macOS keeps closed ports busy for 30 s and has 16k of them, so the
    native mode works with counts instead of durations."""
    cells = []
    for net in ("loopback", "rtt050"):
        cells += [
            Cell("rtt", net, "short", 1, ("-count", 200, "-duration", "60s")),
            Cell("rtt", net, "short", 24, ("-count", 480, "-duration", "60s"), variant="-c24"),
            Cell("rtt", net, "keys", 4, ("-duration", "5s", "-interval", "50ms")),
            Cell("rtt", net, "ws", 32, ("-duration", "5s", "-interval", "100ms"), variant="-c32"),
            Cell("rtt", net, "mixed", 4, ("-duration", "5s", "-interval", "50ms", "-streams", 1)),
            Cell("rtt", net, "bulk", 1, ("-duration", "5s", "-size", 512 if net == "loopback" else 64)),
            Cell("rtt", net, "burst", 24, ("-bursts", 3, "-quiet", "2s"), variant="-c24"),
        ]
    return cells


# Which numbers represent a scenario in the tables: component and metric.
LATENCY = {"short": ("short", "total_ms"), "burst": ("burst", "total_ms"), "keys": ("keys", "echo_ms"), "ws": ("ws", "echo_ms"), "msgs": ("msgs", "echo_ms"),
           "mixed": ("keys", "echo_ms"), "idle": ("idle", "after_idle_ms"), "halfclose": ("halfclose", "total_ms")}
THROUGHPUT = {"bulk": ("down", "up"), "duplex": ("down", "up"), "mixed": ("down",)}


def select(name):
    return {"full": full, "quick": quick, "local": local}[name]()


def net_order(cells):
    """Groups cells by condition in order of first appearance."""
    seen = {}
    for c in cells:
        seen.setdefault((c.net, c.wide), []).append(c)
    return seen


__all__ = ["Cell", "GROUPS", "LATENCY", "NETS", "SCENARIOS", "THROUGHPUT", "WIDE", "net_order", "select"]
