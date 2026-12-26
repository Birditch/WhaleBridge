# 性能、弱网恢复与长稳测试

这套工具把 `whalebridge` 当黑盒，用同一组场景分别测量不同版本，给出可对照的数字。它只使用临时生成的证书和模拟服务，不连接任何真实中继、设备或 Orca。

两台电脑在各种路由器后面能不能直连，是另一个独立的实验，在 [natlab/](natlab/README.md)。

```mermaid
flowchart LR
  subgraph client[client 容器]
    L[wbbench load / probe] -->|回环| A[access]
  end
  subgraph relay[relay 容器 · 0.7 核 160m 96 pids]
    R[relay]
  end
  subgraph device[device 容器]
    D[device] -->|回环| T[wbbench target]
  end
  A ==>|cn 网络 · 主要延迟与丢包| R
  D ==>|jp 网络 · 默认 RTT 4 ms| R
  O[relay-ops 边车<br>整形、采样、轮询诊断] -.共享网络和进程命名空间.- R
```

## 快速开始

在仓库根目录执行。需要 Docker（或 Colima）、Go 1.26+、Python 3.11+，在开发机上跑，不要在生产中继或设备上跑。首次运行会联网构建一个约 20 MB 的工具镜像，之后实验台完全离线。

```sh
NEW=bench/bin/whalebridge-linux-arm64
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o $NEW ./cmd/whale

python3 bench/run.py     --label v0.3.0 --bin $NEW --quick      # 性能矩阵精简档，约 6 分钟
python3 bench/recover.py --label v0.3.0 --bin $NEW --rounds 5   # 恢复测试，28 个场景，约 45 分钟
python3 bench/compare.py baseline-0.2.0 v0.3.0 --write
```

0.2.0 的基线已经保存在 `docs/results/v0.3.0/baseline-0.2.0/`：矩阵精简档 3 轮，恢复测试 5 轮，2 分钟长稳冒烟。重测请换一个标签。

二进制的架构要和 Docker 虚拟机一致，Apple 芯片上是 `linux-arm64`。程序启动时会复制一份二进制，测量期间重新构建不影响正在进行的测试。`bench/bin/` 已被忽略，适合放临时构建。

### 公平的前后对照：交替运行

三端、压测端和本机其他工作共用 CPU，隔几小时各跑一遍，差异里会混入负载的变化。同一个 0.2.0 程序的并发 256 短连接，P50 在不同时段相差近一倍（169–334 ms）。需要写进结论的对照，请让两个版本逐轮交替：

```sh
OLD=dist/github-v0.2.0/whalebridge-linux-arm64
for n in 1 2 3 4 5; do
  python3 bench/run.py --label before --bin $OLD --quick --rounds $n --resume
  python3 bench/run.py --label after  --bin $NEW --quick --rounds $n --resume
done
python3 bench/compare.py before after --write
```

`recover.py` 同样支持 `--rounds $n --resume`。对比表会列出两侧的程序、负载和配置差异，两组波动区间重叠的变化会单独标注，不能当作结论。

### 区间不重叠也不等于有差别

对比表的“p”一列是 Mann-Whitney 秩检验：假设两个版本没有差别，各轮的名次偶然差到这个程度的概率。各跑 3 轮时它最小只能到 0.10，也就是两个相同的程序有一成的机会区间完全不重叠；各跑 5 轮最小是 0.008。一张对比表有上百行，其中总会有几行碰巧不重叠。

0.3.0 开发过程中的一次对照里就有一例。`loss2/mixed` 的下载，3 轮对 3 轮是 0.32 对 0.24 MiB/s，区间不重叠。把这一格单独拿出来，两个版本交替各跑 20 轮，中位数是 0.268 对 0.258 MiB/s，p = 0.47。

5 轮也不保险。0.3.0 的发布对照里，`loss2/keys` 的 P99 是 316.8 对 159.7 毫秒，5 轮对 5 轮区间不重叠，p = 0.008，是 48 行延迟里唯一这样的一行。单独重复 20 轮之后是 159.0 对 160.1 毫秒，p = 0.23。

所以某一行的差别要写进结论，先单独重复这一格，判据在重复之前定下：

```sh
for n in 4 8 12 16 20; do
  python3 bench/run.py --label repeat-old --bin $OLD --quick --only loss2/mixed --rounds $n --resume
  python3 bench/run.py --label repeat-new --bin $NEW --quick --only loss2/mixed --rounds $n --resume
done
python3 bench/compare.py repeat-old repeat-new --write
```

幅度远大于各轮出入的差别（几秒对零点几秒），或者几次独立的对照里方向都一致的差别，不需要这一步。

## 命令一览

| 命令 | 在哪里跑 | 时长 | 输出，位于 `docs/results/v0.3.0/<标签>/` |
|---|---|---|---|
| `run.py --quick` | Docker | 约 6 分钟（16 格 × 3 轮） | `summary.md`、`summary.json`、`runs/` |
| `run.py` | Docker | 约 40 分钟（61 格 × 3 轮，每轮实测 13 分钟） | 同上 |
| `run.py --local` | 本机，不需要 Docker | 约 4 分钟（14 格 × 3 轮） | 同上 |
| `recover.py` | Docker | 每轮全部场景约 5–6 分钟（`--jobs 4`），默认 10 轮约 1 小时 | `recovery.md`、`recovery.json`、`recovery-rounds.json` |
| `soak.py --duration 30m` | Docker，`--local` 改用本机 | 等于时长加约 1 分钟 | `soak-30m/` |
| `compare.py 前 后` | 任意 | 立即 | 打印，加 `--write` 写入 `compare-<前>-<后>/` |
| `timeline.py 文件` | 任意 | 立即 | 打印恢复测试某一轮的逐事件时间线 |
| `cleanup.py` | 任意 | 立即 | 列出或清理中断后的残留 |

所有脚本都支持 `-h`。发现重复投递、进程意外退出或长稳问题时返回非零。

- `--list` 列出格子或场景，`--only` 只跑其中一部分，`--rounds` 改轮数，`--out` 改结果目录。
- 标签已有结果时拒绝覆盖。`--resume` 补齐缺少的轮次，但只接受相同的程序和参数，避免把两个构建混在一个标签里。`recover.py --analyze-only` 用当前代码重新计算已保存的轮次，不重新测量。精简档与完整档的格子时长不同，请用不同标签。
- `--access-bin`、`--relay-bin`、`--device-bin` 分别指定三端程序，用于混合版本互通。每端使用自己那个版本 `init` 生成的默认配置，证书来自同一个临时 CA。新中继配旧两端写作 `--bin $OLD --relay-bin $NEW`，反过来写作 `--bin $NEW --relay-bin $OLD`。
- `--set KEY=VALUE` 或 `--set relay.KEY=VALUE` 覆盖配置键，例如 `--set burst_pool=0`。旧版本拒绝未知键，此时启动前的 `check` 会直接报错。
- `run.py` 的 `--relay-cpus`、`--relay-memory`、`--relay-pids` 改变中继资源限制，默认 0.7、160m、96。

## 性能矩阵

不做全叉乘，只取四组切片。`python3 bench/run.py --label x --list` 可以看到每格的确切参数。

| 组 | 网络 | 场景 |
|---|---|---|
| RTT 扫描 | RTT 10、30、50、100、200、300 ms，无丢包 | 短连接（4 并发）、逐字符、大文件 |
| 弱网 | RTT 50 ms 加抖动、每方向丢包 0.5% 或 2%、限速 10 Mbit/s | 短连接（8 并发）、逐字符、WebSocket、混合、大文件 |
| 突发丢包 | RTT 50 ms，平均 1%，约 5 个包一串 | 短连接（8 并发）、逐字符 |
| 并发扫描 | RTT 30 ms，三端 limit 1024、queue 512 | 短连接与 WebSocket，1、8、32、64、128、256 并发 |
| 其他形态 | RTT 50 ms | 静默后突发 24 和 64、小消息高频、双向持续、空闲 30 秒后回显、半关闭 |

精简档从中取 16 格并缩短时长。每格每轮都重新启动三端进程并清空内核缓存的 TCP 路径指标，连接池、扩容状态、TLS 缓存和拥塞窗口都不会带入下一格。按轮次整体循环，本机某一分钟的干扰只影响一轮。

### 指标定义

| 指标 | 定义 |
|---|---|
| 短连接延迟 `total_ms` | 从本机 TCP 拨号到收到并核对完整 64 字节回显 |
| 首字节 `first_byte_ms` | 从拨号到收到第一个回显字节，是端到端建连是否变快的主要依据 |
| 建连 `connect_ms` | 只是到 access 回环监听的握手，恒接近 0，**不代表隧道建连** |
| 会话建立 `setup_ms` | 长会话从拨号到收到目标端确认，WebSocket 为升级完成 |
| 回显 `echo_ms` | 长会话中单条消息从写入到收到并核对回显。按固定时间表发送，不等上一条回来，隧道停顿期间的每条消息都会计入 |
| 混合场景 | 一条下载占满隧道 1 秒后开始逐字符输入，两者分别统计 |
| 吞吐 | 接收端从首字节到末字节的速率。上行按目标端自己的计数和时钟计算，不把停在缓冲里的数据算进去。“后半程”基本排除慢启动 |
| 分位数 | 升序第 `ceil(p × n)` 项。表格为各轮分位数的中位数，括号为各轮最小–最大。`summary.json` 的 `pooled` 另有全部样本合并后的分位数 |
| 失败分类 | `refused` 拒绝、`eof` 对端关闭、`reset` 连接重置、`timeout` 超时、`mismatch` 数据不一致、`local` 压测机自身端口或描述符不足（与隧道无关） |
| CPU | 测量窗口内进程的用户加系统时间。`cpu_ms_per_op` 为每次成功请求的毫秒数，`cpu_s_per_gib` 为每 GiB 业务数据的秒数 |
| 被限速 | 中继 cgroup 的 `throttled_usec` 增量。不为 0 说明 0.7 核已不够用，此时的延迟主要由 CPU 决定 |
| 噪声 | 宿主机负载、虚拟机负载，以及虚拟机内“有任务等待 CPU”的时间占比（`/proc/pressure/cpu`，含实验台自身） |

0.2.0 预热充足时，一次短连接约为 2 倍 client↔relay RTT 加 1 倍 relay↔device RTT：激活预热连接一个往返，业务数据一个往返。冷连接约 4 倍。用它可以快速判断数字是否合理。

每条业务数据都做核对。大流量由 64 KiB 的带序号数据块组成，丢失、重复、换位或改动任意字节都会报告为 `mismatch`。

## 恢复测试

`python3 bench/recover.py --list` 列出全部场景和确切步骤。故障由容器内的命令执行并记录时间戳，所有容器共用一个内核时钟，结果不含 `docker exec` 的延迟。

| 类别 | 场景 |
|---|---|
| 设备进程 | 正常关闭、kill -9 后 20 秒重启、kill -9 后 1 秒拉起、弹性池扩容后被 kill |
| 设备网络 | 断网 2 秒、断网 60 秒、抖断、黑洞 45 秒、第一跳之外的黑洞 45 秒和 12 秒、连接半开、出口换了地址、映射丢失、切换网络、延迟突增 |
| 中继 | 正常重启、kill -9、整机掉电 |
| 目标服务 | 重启 |
| 国内侧 | 断网 2 秒、黑洞 20 秒、第一跳之外的黑洞 20 秒和 12 秒、出口换了地址、映射丢失、切换网络 |
| 多设备 | 8 台设备同时被 kill、同时断网 30 秒 |

- **断网**：网卡 down，本机拨号立即失败。
- **黑洞**（`blackhole`、`access-blackhole`）：网卡正常但双向静默丢包，拨号只能等超时。网卡上的报文全部丢掉，ARP 也在内，相当于交换机的那个端口不通了。
- **第一跳之外的黑洞**（`blackhole-far`、`access-blackhole-far`）：只丢 IP 包，ARP 照常，相当于路由器还在、它后面的线路不通了。家里的宽带断了、运营商的线路出了问题，多半是这一种。两种黑洞的差别见[下面的局限](#网络模拟方式与局限)。
- **12 秒的黑洞**（`blackhole-brief`、`access-blackhole-brief`）：做法同上一种，只是短。12 秒够让盯得最紧的那条连接察觉线路不通，却不够让各处的心跳和读超时全部到期：线路回来的时候，一端已经知道出过事，另一端和大部分连接还不知道。几十秒的黑洞测不到这一段，那时两端早已各自认定断线。
- **连接半开**：设备消失且没有发出 FIN 或 RST，5 秒后网络恢复、设备重启。
- **映射丢失**（`nat-silent`）：此刻已有的连接双向静默失效，新连接立即可用，进程都没有退出，本机的地址也没有任何变化。相当于路由器忘了映射、公网 IP 变了，或者途中的防火墙丢了状态。本机没有任何迹象，只能靠心跳和重传发现。
- **出口换了地址**（`nat-reset`）：对端看到的情况与上一种相同，但本机多出了一个新地址，新连接从新地址发出，旧地址还在。相当于连上 VPN、插上另一块网卡。会留意本机地址的程序有机会自己发现，0.3.0 就是这样；所以这个场景的结果不能代表上一种。
- **切换网络**（`net-switch`）：本机的旧地址消失，换成新地址，相当于从 Wi-Fi 换到热点。

每轮流程：重启三端，等连接池填满，确认连续成功，在 0–15 秒内随机等待（覆盖 0.2.0 的一个心跳周期），注入故障，解除故障，观察到恢复且至少过去 21 秒。长会话还没有结果时最多再等 60 秒，诊断还没有恢复 Ready 时最多再等 45 秒。随机相位由 `--seed` 决定，两个版本使用相同种子就会在相同相位注入。没有达到稳定的轮次会重做一次，并在报告中写明。

期间持续运行三种观察：

- 每 400 ms 发起一个独立的 64 字节请求，不等前一个返回，单个最多等 15 秒。选 400 ms 是为了不让探针自己占满默认的 `queue: 32`。探针会消耗空闲槽，因此 0.2.0 中失效连接被清空的速度与这个频率有关。
- 一个每 200 ms 输入一个字符的长会话，断开后自动重连，停顿时不主动放弃。
- 每 100 ms 读取一次中继诊断。

| 指标 | 定义 |
|---|---|
| Online / Ready 翻转 | 从注入故障到诊断首次显示 false。Ready 也可能因为空闲槽被探针用尽而翻转，判断真正的故障发现请看 Online |
| 首次成功 | 从解除故障到首个请求完成，包括故障期间就在排队的请求，不包括故障前已经发出的请求 |
| 连续 3 次成功 | 从解除故障到解除后发起的请求首次连续三个成功 |
| 最长无成功间隔 | 故障前后没有任何请求完成的最长时间，代表用户感受到的中断。请求只是挂起、最终成功的情况也算在内，正常时约 0.4 秒 |
| 状态收敛 | 从解除故障到诊断最后一次变为 Ready=true 并保持到观察结束 |
| Ready=true 却失败 | 请求发起时诊断显示可用，但请求失败。国内侧故障不适用，中继的 Ready 描述的是设备一侧 |
| Ready=false 却成功 | 故障解除后请求已成功，但诊断仍显示不可用 |
| 长会话结果 | 存活、断开（客户端看到错误后立即重连），或挂起（观察结束时既没有断开也没有恢复，用户看到的是冻住的终端） |
| 长会话恢复可用 | 从解除故障到长会话再次传回数据，或断开后重新连上。故障前按下、当时已在途中的字符不算。会话没有断、也没有哪一次回显慢过 1 秒时（`latency-spike` 就是这样），探针手里只有每秒一次的“有回显”记录，这个数字是解除故障后下一次记录的时刻，在 0 到 1.2 秒之间随记录的相位变化，分辨不出更小的差别 |
| 重复投递 | 目标端收到同一编号两次以上，必须为 0 |

## 记账核对

每个请求和会话都有唯一编号（运行、通道、序号）。目标端记录每个编号到达的次数，并写入只追加的日志，被 kill 后重启也不会丢。客户端记录自己发起和失败的编号。每次运行结束自动核对：

- **重复投递**：目标端见到同一编号多次。不为 0 表示隧道重放了业务数据。
- **客户端成功但未送达**：不为 0 表示记账或隧道有错误。
- **客户端失败但已送达**：允许出现。中断的请求结果不确定，隧道没有替应用重试。

## 长稳测试

```sh
python3 bench/soak.py --label v0.3.0 --bin $NEW --duration 30m
python3 bench/soak.py --label v0.3.0 --bin $NEW --duration 24h --chaos-every 20m
python3 bench/soak.py --label v0.3.0 --duration 24h --analyze-only   # 中断后只分析已保存的数据
```

`2h`、`72h` 用法相同。负载为 4 个逐字符会话、4 个 WebSocket 会话、每 2 秒一个短连接和周期性 16 MiB 传输，网络默认 RTT 50 ms，可用 `--net` 更换。负载和采样在容器内独立运行，脚本至少每分钟把增量数据复制出来一次，脚本中断后已复制的数据仍可分析。

`--chaos-every` 按顺序轮换设备重启、设备 kill、两侧各 2 秒断网，`--chaos` 可以指定其中几种。重启会让设备进程的内存曲线从头开始，查设备端泄漏时请只注入断网：`--chaos link-blip,access-blip`。

超过数小时的运行请防止电脑休眠，例如 `caffeinate -is python3 bench/soak.py …`。休眠会让虚拟机时钟跳变，表现为一次停顿。

泄漏判定对每个进程的 RSS、文件描述符、线程以及可用时的 goroutine 和 Go 堆做线性回归，先去掉前 10% 的预热段。同时满足以下条件才判为持续上升：回归增长超过绝对阈值和起始值的 10%，首尾各五分之一样本的中位数差超过阈值的一半，R² 不低于 0.5。进程重启过时只分析持续最久的一段。**短于 30 分钟的运行只标记为冒烟，不给出泄漏结论。**

goroutine、Go 堆和 GC 数据来自 `run -debug` 的 `/debug/stats`。工具从 `run -h` 判断程序是否支持，不支持时只做外部采样。

## 本机快速模式

```sh
CGO_ENABLED=0 go build -trimpath -o bench/bin/whalebridge-darwin ./cmd/whale
python3 bench/run.py --local --label local-old --bin dist/github-v0.2.0/whalebridge-darwin-arm64 --out bench/.work/local
python3 bench/run.py --local --label local-new --bin bench/bin/whalebridge-darwin --out bench/.work/local
python3 bench/compare.py local-old local-new --results bench/.work/local
```

只使用动态回环端口，避开本机保留端口，不改动系统网络。`rtt050` 格子通过用户态代理给 access→relay 增加 50 ms 往返，能反映往返次数的变化，但没有丢包和拥塞控制，**不能代替 Docker 弱网结果**。macOS 会让关闭的端口占用约 30 秒，因此短连接按次数而不是按时间运行。

## 网络模拟方式与局限

延迟、丢包和限速由容器内的 `tc netem` 完成，只作用于实验台自己的网络命名空间，不影响宿主机和其他容器。延迟平均加在链路两端的出口。每次切换网络后都从内核读回生效的设置并核对，再用 ping 实测，两者都写入结果。

- **静默丢包对本机不可见**：黑洞用 netem 丢包，映射丢失和出口换地址用 tc 的 `trap` 动作吞掉旧连接的报文，本机 TCP 都认为已经发出，只能靠重传超时或应用层心跳发现。改用 `drop` 会让内核当作本地拥塞，约 8 秒后主动关闭连接，结果比真实网络乐观。
- **全丢的黑洞会让邻居表过期**：`blackhole` 把 ARP 也丢了。实验台里设备端的下一跳就是中继，黑洞持续几十秒之后，内核里这一项已经失效；黑洞解除后要发的第一个报文得先等一次 ARP 往返，而内核每秒只重发一次 ARP 请求。所以这两个场景的恢复时间里混有 0 到 1 秒与被测程序无关的等待，落在哪里取决于解除的那一刻离下一次 ARP 请求有多远。在设备容器里采样过一轮：邻居项在解除前 2.5 秒变成 INCOMPLETE，解除后 0.97 秒才回到 REACHABLE，新连接在那之后才建立。`blackhole-far` 不丢 ARP，没有这个成分，要比较两个版本在静默断线之后谁恢复得快，看它。
- **丢包按方向计算**：“每方向 2%”意味着一个往返约有 4% 的概率遇到丢包。默认是独立随机丢包，真实跨境线路更常见成串丢包。`lossburst` 用 Gilbert–Elliott 模型近似，但参数是假设值，没有用真实线路校准。
- **按 MTU 包计算丢包**：设置了 `gso_max_segs 1`。否则内核会把最多 64 KiB 的聚合包当作一个包来丢，丢包率会失真。代价是大流量的 CPU 开销高于开启网卡卸载的真实主机。
- **抖动不乱序**：netem 只设抖动时会打乱包序。工具同时设置 1 Gbit/s 速率以保持顺序，抖动格子的吞吐因此有这个上限。
- **限速格子**使用 100 ms 的先进先出缓冲。真实瓶颈的缓冲可能大得多，也可能有主动队列管理。
- **拥塞控制**是虚拟机内核的 cubic。服务器若启用 BBR，丢包下的吞吐会不同，这里测不到。
- **定时精度**：在 macOS 的虚拟机里，每次往返会多出 0–4 ms，偶尔更多，随宿主机负载变化。两组结果差距在几毫秒以内时不要下结论。
- **共享一台机器**：并发 256 的短连接会用满中继的 0.7 核，结果对 CPU 争用最敏感。同一个 0.2.0 程序连跑 6 轮，等待 CPU 的时间占比在 25%–56% 之间时，P50 在 169–334 ms 之间变化。
- **没有模拟**：运营商限速策略、GFW 行为、MTU 黑洞、IPv6、真实 Orca 协议、Windows 与 macOS 网络栈的差异。

实验台与生产的差别：中继以 uid 65532、只读根文件系统、无 capability 运行，与生产一致，但它是进程管理器 `wbbench agent` 的子进程，后者占用同一 cgroup 约 6 MiB 内存和 8 个线程。client 与 device 容器不限资源，并放宽了临时端口范围和 TIME_WAIT 复用，避免先测到压测机的端口耗尽。

## 结果文件

| 文件 | 内容 |
|---|---|
| `summary.json`、`recovery.json`、`soak-*/soak.json` | 汇总、逐轮数值、环境（程序 SHA-256 与版本、内核、资源限制、实际生效的配置、netem 参数、实测 ping、噪声、起止时间）。长稳结果另含约 120 个点的资源曲线 |
| `runs/round-NN.json`、`recovery-rounds.json` | 每次运行一行，矩阵含每秒时间序列和当时的噪声 |
| `raw/` | 逐请求延迟、恢复测试每轮的完整事件、长稳的全部采样。体积较大，只留在本机，目录自带 `.gitignore`，不会被提交 |

除 `raw/` 外都是 `scripts/package.py` 允许发布的格式。换机器后没有 `raw/`，已提交的结果仍可对比，但 `--analyze-only`、`timeline.py` 不可用，`--resume` 后也不再给出跨轮合并的分位数（各轮分位数不受影响）。

恢复测试的汇总数字异常时，先看那一轮的时间线：

```sh
python3 bench/timeline.py docs/results/v0.3.0/baseline-0.2.0/raw/recovery/nat-reset-01.jsonl.gz --to 25
```

写入后会检查结果目录，发现私钥、管理口令、证书指纹、用户名或本机路径就报错退出。临时密钥包只存在于 `bench/.work/<项目>/`，随实验台一起删除。

## 清理

正常结束、报错、Ctrl+C 或 SIGTERM 都会删除自己的容器、网络、数据卷和临时目录，没有观察完整的轮次不会写入结果。脚本被 `kill -9` 后：

```sh
python3 bench/cleanup.py                      # 只列出
python3 bench/cleanup.py wbbench-1a2b3c4d     # 清理一个项目
python3 bench/cleanup.py --all --image --cache  # 全部清理，包括工具镜像和编译缓存
```

它只处理项目名形如 `wbbench-<8 位十六进制>` 的资源，不会触碰其他容器。`--all` 前请确认没有别的压测正在运行。

## 工具自身的检查

```sh
(cd bench/wbbench && go vet ./... && go test -race ./...)
python3 -m compileall -q bench/*.py bench/benchlib && python3 -m unittest discover -s bench/tests
```

Go 测试包含会断流、会丢字符和会重放请求的代理，确认这些故障确实会被发现。Python 测试用已知答案的人工数据检查分位数、对账、恢复时间、续跑、对比和泄漏判定。

## 故障处理

| 现象 | 处理 |
|---|---|
| `tunnel not usable before the measurement` | 三端没有连通。错误信息附有各进程最后几行日志，常见原因是二进制架构不符 |
| 启动前 `check` 报 YAML 字段错误 | `--set` 使用了该版本不认识的键 |
| `not ready after 1m0s` | 中继没有在 60 秒内报告 Ready，先看随后的日志。也可能是该版本的 `/diagnose` 不再提供 `Routes[].Ready` |
| `the existing results come from other binaries or options` | 续跑时程序或参数变了，换一个标签 |
| 出现 `local` 类失败 | 压测机端口或描述符不足，结果无效，请降低并发 |
| 构建工具镜像失败 | 需要能访问 Alpine 软件源，只需成功一次 |
