# 性能矩阵 bw10q-ef52e19

2026-12-23T21:25:57+00:00 至 2026-12-23T21:29:09+00:00 · 精简档 · 每格 6 轮 · 每轮重启三端进程

- 接入端：`WhaleBridge 0.3.0 (ef52e19cd8fc) linux arm64`，SHA-256 `f98b0d710255da63…`，不支持 `run -debug`
- 中继：`WhaleBridge 0.3.0 (ef52e19cd8fc) linux arm64`，SHA-256 `f98b0d710255da63…`，不支持 `run -debug`
- 设备端：`WhaleBridge 0.3.0 (ef52e19cd8fc) linux arm64`，SHA-256 `f98b0d710255da63…`，不支持 `run -debug`
- 容器环境 8 核，拥塞控制 cubic。中继限制 cpus 0.7、内存 160m、pids 96
- 宿主机 Darwin arm64，12 核。
- 中继配置 pool 8，burst_pool 16，burst_hold 45s，limit 256，queue 32，wait 12s，heartbeat 15s，pong 6s，retry_min 500ms，retry_max 5s

分位数取升序第 ceil(p×n) 项。表中为各轮分位数的中位数，括号内是各轮的最小–最大值。样本数为各轮合计。

## RTT 50 ms 下的弱网（默认配置）：延迟

| 格子 | 场景 | 网络 | 并发 | 样本数 | 失败 | P50 ms | P95 ms | P99 ms | 最大 ms |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `bw10/mixed` | 混合：下载 + 逐字符 | RTT 50 ms，带宽 10 Mbit/s，瓶颈缓冲 100 ms | 4 | 2286 | 0 | 110.7（110.4–112.0） | 118.9（118.4–119.9） | 133.9（132.5–135.9） | 173.8 |

## RTT 50 ms 下的弱网（默认配置）：吞吐

| 格子 | 场景 | 网络 | 方向 | 全程 MiB/s | 后半程 MiB/s | 首字节 ms | 中继 CPU 秒/GiB |
| --- | --- | --- | --- | ---: | ---: | ---: | ---: |
| `bw10/mixed` | 混合：下载 + 逐字符 | RTT 50 ms，带宽 10 Mbit/s，瓶颈缓冲 100 ms | 下行 | 1.13 | 1.13 | 172.0（171.7–179.5） | — |

## 资源（测量窗口内）

CPU 为单核百分比，RSS 为峰值 MiB，中继受 cgroup 限速的时间单列。

| 格子 | 接入 CPU% | RSS | FD | 中继 CPU% | RSS | FD | 设备 CPU% | RSS | FD | 中继被限速 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `bw10/mixed` | 3.0（2.8–3.3） | 16.0 | 26 | 1.0（0.9–1.1） | 16.7 | 37 | 0.9（0.9–1.1） | 15.8 | 25 | 0 |

## netem 与实测 ping

| 网络 | client↔relay P50 / P95 ms | relay↔device P50 / P95 ms | ping 丢失 | 生效的 netem（client 端 / device 端，relay 两块网卡相同） |
| --- | ---: | ---: | ---: | --- |
| RTT 50 ms，带宽 10 Mbit/s，瓶颈缓冲 100 ms | 53.4 / 58.3 | 5.46 / 6.18 | 0/20 | `netem limit 104 delay 25ms rate 10Mbit` / `netem limit 200000 delay 2ms` |

## 记账核对

共发起 36 次带唯一编号的请求或会话，目标端收到 36 个不同编号。重复投递 0，客户端认为成功但目标端没有记录 0，客户端失败但目标端已收到 0。
