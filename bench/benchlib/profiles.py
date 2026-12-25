"""Network conditions of the lab, expressed as netem arguments.

Each condition describes the client-relay line ("cn"). Delay is split evenly
over the egress of both ends. Loss, jitter and bandwidth apply to each
direction on its own, so one round trip meets the loss probability twice.
"""
from __future__ import annotations

import dataclasses
import math

WIRE_PACKET = 1514
# Without a bandwidth limit the queue only has to be larger than any window.
UNLIMITED = 200_000


@dataclasses.dataclass(frozen=True)
class Net:
    id: str
    title: str
    rtt: float                      # ms, client-relay
    jitter: float = 0               # ms, standard deviation per direction
    loss: float = 0                 # percent per direction, independent
    bursts: tuple | None = None     # Gilbert-Elliott p, r, 1-h, 1-k in percent
    rate: float = 0                 # Mbit/s per direction
    queue_ms: float = 100           # bottleneck buffer when rate is set
    jp_rtt: float = 4               # ms, relay-device

    def shape(self):
        """netem arguments for each end of the cn line, plus the blackhole."""
        return netem(self.rtt / 2, self.jitter, self.loss, self.bursts, self.rate, self.queue_ms)

    def jp_shape(self):
        return netem(self.jp_rtt / 2)

    def facts(self):
        return {k: v for k, v in dataclasses.asdict(self).items() if v not in (0, None) or k in ("rtt", "jp_rtt")} | {
            "netem_cn_each_end": self.shape()[0], "netem_jp_each_end": self.jp_shape()[0]}


def netem(delay, jitter=0, loss=0, bursts=None, rate=0, queue_ms=100):
    if not delay and not jitter and not loss and not bursts and not rate:
        return "", "loss 100% limit 1000"
    limit = UNLIMITED
    if rate:
        limit = math.ceil(rate * 1e6 / 8 * (delay + queue_ms) / 1000 / WIRE_PACKET)
    parts = [f"delay {delay:g}ms"]
    if jitter:
        parts[0] += f" {jitter:g}ms distribution normal"
    if bursts:
        parts.append("loss gemodel " + " ".join(f"{v:g}%" for v in bursts))
    elif loss:
        parts.append(f"loss {loss:g}%")
    if rate:
        parts.append(f"rate {rate:g}mbit")
    elif jitter:
        # netem reorders packets when only jitter is given. With any rate it
        # keeps their order, which is how queueing jitter behaves in reality.
        parts.append("rate 1gbit")
    parts.append(f"limit {limit}")
    return " ".join(parts), f"delay {delay:g}ms loss 100% limit {limit}"


RTTS = (10, 30, 50, 100, 200, 300)
NETS = {n.id: n for n in [
    *(Net(f"rtt{r:03d}", f"RTT {r} ms", r) for r in RTTS),
    Net("jitter", "RTT 50 ms，每方向抖动 σ=8 ms", 50, jitter=8),
    Net("loss05", "RTT 50 ms，每方向丢包 0.5%", 50, loss=.5),
    Net("loss2", "RTT 50 ms，每方向丢包 2%", 50, loss=2),
    # Mean 1% loss in runs of about five packets.
    Net("lossburst", "RTT 50 ms，突发丢包（平均 1%，约 5 个包一串）", 50, bursts=(.2, 20, 100, 0)),
    Net("bw10", "RTT 50 ms，带宽 10 Mbit/s，瓶颈缓冲 100 ms", 50, rate=10),
]}
