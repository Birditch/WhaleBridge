# `latency-spike` 的“长会话恢复可用”：一行候选差别和它的重复

2026-12-24。结论和解读在[性能对照](../../../performance.md#引擎03-对-04)，这里是它引用的数字和判读的过程。

这是模拟服务测试：目标是测量工具自带的回显服务，延迟是 `tc netem` 加的。

## 为什么有这一份

[引擎的恢复对照](../compare-engine-0.3-engine-0.4/compare.md)里有 196 行时间。两边都有 5 轮数据而范围不重叠的只有一行：

| `latency-spike` 的“长会话恢复可用”，秒 | 各轮 | 中位数 |
|---|---|---:|
| 0.3（`a9eedb3`） | 0.648、0.120、0.114、0.098、0.518 | 0.120 |
| 0.4（`8da8be0`） | 0.817、1.004、0.840、0.954、0.885 | 0.885 |

判据是看到对照表之前定下的：

- 两边 5 轮的范围不重叠（各 5 轮时 p = 0.008），并且中位数相差超过 0.10 秒的，算候选差别；
- 两个相同的程序比 196 行，预期偶然会有一两行范围不重叠，所以候选不直接写进结论；
- 候选涉及的场景单独重复 10 轮，两个版本逐轮交替，重复里方向相同并且 p < 0.05 才算差别。

这一行够得上候选，所以有下面的重复。

## 重复

只跑 `latency-spike`，两个版本逐轮交替，各 10 轮，结果在 [lsrep-0.3](../lsrep-0.3/)、[lsrep-0.4](../lsrep-0.4/) 和[它们的对照](../compare-lsrep-0.3-lsrep-0.4/compare.md)。程序还是第一次的那两个文件。种子换成 20261224（第一次是 20261223），所以每一轮注入故障的相位是另外一组。

```sh
OUT=docs/results/v0.4.0
for n in 1 2 3 4 5 6 7 8 9 10; do
  python3 bench/recover.py --label lsrep-0.3 --bin $OLD --only latency-spike --seed 20261224 --rounds $n --resume --out $OUT
  python3 bench/recover.py --label lsrep-0.4 --bin $NEW --only latency-spike --seed 20261224 --rounds $n --resume --out $OUT
done
python3 bench/compare.py lsrep-0.3 lsrep-0.4 --results $OUT --write
```

| `latency-spike` 的“长会话恢复可用”，秒 | 各轮 | 中位数（范围） |
|---|---|---:|
| 0.3 | 0.134、0.017、0.661、1.083、0.591、0.659、0.850、1.090、1.046、0.657 | 0.660（0.017–1.090） |
| 0.4 | 0.148、0.191、1.038、0.513、0.779、0.342、0.520、0.879、0.123、1.081 | 0.516（0.123–1.081） |

p = 0.44。两边的范围重叠，方向也反了过来，这一次是 0.4 的中位数小。**没有重现。**

同一次重复里，这个场景其余的几行也没有差别：首次成功 0.117 对 0.105 秒（p = 0.57），连续 3 次成功 1.153 对 1.139 秒（p = 0.74），最长无成功间隔 1.352 对 1.353 秒（p = 0.88）。两边的 1,030 和 1,031 个请求没有一个失败，各 10 条会话都存活，没有重复投递。

## 这个数字量的是什么

探针（`bench/wbbench/probe.go`）在长会话里每 200 毫秒敲一个字符，核对每一个回显。会话开着的时候，它写下来的记录只有两种：

- 会话活着时，每秒最多记一条“有回显”，带着那个字符敲下的时刻和回显到达的时刻；
- 某个字符的回显慢过 1 秒，另记一条“停顿后恢复”。

“长会话恢复可用”取的是故障解除之后的第一条记录。`latency-spike` 把中继到设备的往返从 4 毫秒加到约 500 毫秒，持续 20 秒：会话没有断，回显变慢了但没有哪一次慢过 1 秒，所以探针手里只有每秒一条的那种记录。这个数字于是成了“解除之后，下一条每秒一次的记录落在哪里”，而不是恢复花了多久。

下表是从每一轮的原始记录里读出来的，用的是[文末的脚本](#读原始记录的脚本)。原始记录体积大，没有入库，重新测量之后才能重算。时刻以故障解除为零点，单位秒：

| 标签 | 轮 | 会话 | 超过 1 秒的停顿 | 解除前最后一条 | 解除后第一条 | 两条相隔 | 故障期间的回显 | 解除后敲下的第一个字符的回显 |
|---|---:|---|---:|---:|---:|---:|---:|---:|
| `engine-0.3` | 1 | 存活 | 0 | -0.452 | +0.648 | 1.100 | 552 ms | 55 ms |
| `engine-0.3` | 2 | 存活 | 0 | -1.078 | +0.120 | 1.198 | 552 ms | 55 ms |
| `engine-0.3` | 3 | 存活 | 0 | -0.888 | +0.114 | 1.002 | 553 ms | 55 ms |
| `engine-0.3` | 4 | 存活 | 0 | -0.903 | +0.098 | 1.001 | 553 ms | 56 ms |
| `engine-0.3` | 5 | 存活 | 0 | -0.483 | +0.518 | 1.001 | 552 ms | 56 ms |
| `engine-0.3` | 中位数 | | | | +0.120（+0.098 到 +0.648） | | | |
| `engine-0.4` | 1 | 存活 | 0 | -0.275 | +0.817 | 1.092 | 554 ms | 57 ms |
| `engine-0.4` | 2 | 存活 | 0 | -0.099 | +1.004 | 1.103 | 552 ms | 56 ms |
| `engine-0.4` | 3 | 存活 | 0 | -0.264 | +0.840 | 1.104 | 552 ms | 56 ms |
| `engine-0.4` | 4 | 存活 | 0 | -0.147 | +0.954 | 1.100 | 553 ms | 55 ms |
| `engine-0.4` | 5 | 存活 | 0 | -0.220 | +0.885 | 1.105 | 553 ms | 57 ms |
| `engine-0.4` | 中位数 | | | | +0.885（+0.817 到 +1.004） | | | |
| `lsrep-0.3` | 1 | 存活 | 0 | -0.868 | +0.134 | 1.002 | 556 ms | 56 ms |
| `lsrep-0.3` | 2 | 存活 | 0 | -1.188 | +0.017 | 1.206 | 560 ms | 56 ms |
| `lsrep-0.3` | 3 | 存活 | 0 | -0.442 | +0.661 | 1.103 | 556 ms | 65 ms |
| `lsrep-0.3` | 4 | 存活 | 0 | -0.006 | +1.083 | 1.090 | 559 ms | 56 ms |
| `lsrep-0.3` | 5 | 存活 | 0 | -0.516 | +0.591 | 1.108 | 556 ms | 61 ms |
| `lsrep-0.3` | 6 | 存活 | 0 | -0.436 | +0.659 | 1.095 | 557 ms | 57 ms |
| `lsrep-0.3` | 7 | 存活 | 0 | -0.258 | +0.850 | 1.109 | 558 ms | 62 ms |
| `lsrep-0.3` | 8 | 存活 | 0 | -0.005 | +1.090 | 1.095 | 558 ms | 58 ms |
| `lsrep-0.3` | 9 | 存活 | 0 | -0.059 | +1.046 | 1.105 | 557 ms | 66 ms |
| `lsrep-0.3` | 10 | 存活 | 0 | -0.440 | +0.657 | 1.096 | 557 ms | 54 ms |
| `lsrep-0.3` | 中位数 | | | | +0.660（+0.017 到 +1.090） | | | |
| `lsrep-0.4` | 1 | 存活 | 0 | -1.049 | +0.148 | 1.198 | 558 ms | 58 ms |
| `lsrep-0.4` | 2 | 存活 | 0 | -1.000 | +0.191 | 1.191 | 559 ms | 66 ms |
| `lsrep-0.4` | 3 | 存活 | 0 | -0.073 | +1.038 | 1.110 | 556 ms | 64 ms |
| `lsrep-0.4` | 4 | 存活 | 0 | -0.687 | +0.513 | 1.199 | 556 ms | 59 ms |
| `lsrep-0.4` | 5 | 存活 | 0 | -0.320 | +0.779 | 1.099 | 557 ms | 55 ms |
| `lsrep-0.4` | 6 | 存活 | 0 | -0.658 | +0.342 | 1.000 | 558 ms | 55 ms |
| `lsrep-0.4` | 7 | 存活 | 0 | -0.673 | +0.520 | 1.194 | 557 ms | 64 ms |
| `lsrep-0.4` | 8 | 存活 | 0 | -0.217 | +0.879 | 1.096 | 557 ms | 56 ms |
| `lsrep-0.4` | 9 | 存活 | 0 | -1.066 | +0.123 | 1.189 | 558 ms | 58 ms |
| `lsrep-0.4` | 10 | 存活 | 0 | -0.032 | +1.081 | 1.113 | 557 ms | 64 ms |
| `lsrep-0.4` | 中位数 | | | | +0.516（+0.123 到 +1.081） | | | |

`engine-*` 是第一次的各 5 轮，`lsrep-*` 是重复的各 10 轮。

- 30 轮里会话都没有断，没有一次回显慢过 1 秒。
- 解除前的最后一条记录和解除后的第一条，总是相隔 1.0 到 1.2 秒：每 200 毫秒敲一个字符，每秒最多记一条。解除前的最后一条落在解除前 0.005 到 1.19 秒之间的哪里，解除后的第一条就相应地落在 0.02 到 1.09 秒。
- 故障期间的回显是 552 到 560 毫秒，也就是加上去的 498 毫秒再加平时的五十几毫秒，两个版本相同。
- 故障解除之后敲下的字符里，头一个被记下来的，回显是 54 到 66 毫秒，两个版本相同，和故障之前一样。

## 所以

- 第一次 5 轮对 5 轮的不重叠，重复里没有出现。按事先定的判据，它不算差别。两个相同的程序比 196 行，偶然有一两行这样的，在预料之中。
- 这一行本来也说明不了恢复的快慢。会话没有中断的场景里，“长会话恢复可用”是每秒一次的记录落在哪里，分辨不出 1 秒以内的差别。判据里“相差超过 0.10 秒”的门槛，是按诊断每 100 毫秒读一次、新请求每 400 毫秒一个定的，定的时候没有想到这一行的分辨率只有 1 秒左右。[bench/README.md](../../../../bench/README.md) 里这个指标的定义已经补上这一点。
- 能说明这个场景的是别的几行和上表的最后两列：延迟突增的 20 秒里请求没有失败，会话没有断；解除之后，新请求和已有会话的回显都回到平时的水平。两个版本在这些地方相同。

## 读原始记录的脚本

```sh
python3 ticks.py docs/results/v0.4.0 engine-0.3 engine-0.4 lsrep-0.3 lsrep-0.4
```

```python
#!/usr/bin/env python3
"""Where the long session's once-a-second records fall around the end of the latency spike.

usage: ticks.py <results directory> <label>...

Reads <label>/raw/recovery/latency-spike-NN.jsonl.gz, the raw lines of each round. Those files are
not in the repository: they exist after a measurement on the machine that made it. For each round it
prints the last record before the fault was cleared, the first one after it (which is what the bench
reports as the moment the session is usable again), the time between the two, and the echo time of
the first key that was typed after the fault was cleared.
"""
import gzip
import json
import pathlib
import statistics
import sys


def rounds(directory):
    for path in sorted(directory.glob("latency-spike-[0-9][0-9].jsonl.gz")):
        with gzip.open(path, "rt") as f:
            yield path.name[len("latency-spike-"):-len(".jsonl.gz")], [json.loads(line) for line in f if line.strip()]


def main():
    root = pathlib.Path(sys.argv[1])
    print("| 标签 | 轮 | 会话 | 超过 1 秒的停顿 | 解除前最后一条 | 解除后第一条 | 两条相隔 | 故障期间的回显 | 解除后敲下的第一个字符的回显 |")
    print("|---|---:|---|---:|---:|---:|---:|---:|---:|")
    for label in sys.argv[2:]:
        after = []
        for number, rows in rounds(root / label / "raw" / "recovery"):
            mark = {r["step"]: r["t"] for r in rows if str(r.get("step", "")).startswith("mark:")}
            fault, clear = mark["mark:fault"], mark["mark:clear"]
            ses = [r for r in rows if r.get("k") == "ses"]
            alive = [r for r in ses if r["ev"] == "alive"]
            lost = any(r["ev"] == "lost" and r["t"] >= fault for r in ses)
            stalls = sum(r["ev"] == "stall" and r["t"] >= fault for r in ses)
            last = max((r for r in alive if r["t"] < clear), key=lambda r: r["t"])
            first = min((r for r in alive if r["t"] >= clear), key=lambda r: r["t"])
            during = statistics.median(r["t"] - r["start"] for r in alive if r["start"] >= fault + 1000 and r["t"] < clear)
            typed = min((r for r in alive if r["start"] >= clear), key=lambda r: r["t"])
            after.append((first["t"] - clear) / 1000)
            print(f"| `{label}` | {int(number)} | {'断开' if lost else '存活'} | {stalls} | {(last['t'] - clear) / 1000:+.3f} | {(first['t'] - clear) / 1000:+.3f} | "
                  f"{(first['t'] - last['t']) / 1000:.3f} | {during:.0f} ms | {typed['t'] - typed['start']:.0f} ms |")
        print(f"| `{label}` | 中位数 | | | | {statistics.median(after):+.3f}（{min(after):+.3f} 到 {max(after):+.3f}） | | | |")


if __name__ == "__main__":
    main()
```
