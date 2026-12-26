# 直连的实验环境

两台电脑能不能[直连](../../docs/guide.md#直连)取决于它们各自的路由器怎样转换地址。这个目录用容器搭出“两个家用网络加一段公网”，路由器是 Linux 内核自己的地址转换，然后逐种组合启动真正的 `whale`，记下：直连建没建起来、花了多久、数据走的哪条路、建不起来和中途断掉时怎样。

最近一次的结果在 [docs/results/direct/](../../docs/results/direct/README.md)。

**它不是什么**：不是真实的家用路由器，不是运营商的网络，不涉及任何真实的中继、设备或账号。证书是每次运行现生成的，被访问的服务是一个回显程序。

## 怎么跑

需要 Docker（Linux 内核，能建 macvlan 网络）、Go 和 Python 3。全部场景大约 5 分钟。

```sh
python3 bench/natlab/run.py                          # 全部场景
python3 bench/natlab/run.py cone-cone lan            # 只跑这几个
python3 bench/natlab/run.py --out r.json --md r.md   # 把结果留下来
python3 bench/natlab/run.py --keep                   # 跑完不拆，留着进容器看
python3 bench/natlab/run.py --down                   # 拆掉上一次留下的
```

- 它建的东西都叫 `wbnatlab`：7 个容器、3 个网络、一个镜像。不碰别的容器和网络。
- 第一次要构建一个小镜像（Alpine 加 `iptables`、`iproute2`、`conntrack-tools`），需要能访问软件源。
- 网段是 `203.0.113.0/24`、`10.213.1.0/24`、`10.213.2.0/24`。和已有的 Docker 网络重叠时它会报错退出，不会去动别人的网络。
- 程序是从当前工作区现编译的，结果里记着提交号，以及有没有未提交的改动。
- 中间产物在 `bench/.work/natlab/`（已被 git 忽略），每次运行重建。各端的日志在它的 `log/` 里。
- 有场景没跑完时退出码是 1，结果里那一项是 `error`。

## 网络

```mermaid
flowchart LR
  subgraph lanA["家 A · 10.213.1.0/24"]
    home["home<br>被连接的电脑"]
    guest["guest<br>同一个局域网里的另一台"]
  end
  subgraph wan["公网 · 203.0.113.0/24"]
    relay["relay · 中继<br>每个方向加 25 ms"]
    pub["pub<br>有公网地址的电脑"]
  end
  subgraph lanB["家 B · 10.213.2.0/24"]
    away["away<br>在别处的电脑"]
  end
  home --- natA["nat-a<br>路由器"]
  guest --- natA
  natA --- relay
  natA --- pub
  natB["nat-b<br>路由器"] --- relay
  away --- natB
```

- 被连接的电脑总是 `home`。发起连接的是 `away`、`guest` 或 `pub`，看场景。
- 中继发出的每个包延迟 25 毫秒，所以经中继的一次往返比直连多五十几毫秒，一眼看得出数据走的哪条路。
- 路由器有三种行为：

| 行为 | 怎么做的 | 像什么 |
|---|---|---|
| `cone` | `MASQUERADE`。一个内网套接字不管发给谁，出去都是同一个端口；只放行它发过包的对端回来的包 | 大多数家用路由器 |
| `symmetric` | `MASQUERADE --random-fully`。每个对端换一个随机端口 | 对称型 NAT：手机网络、一些公司和校园网络 |
| `no-udp` | 转发时丢掉全部 UDP | 不放行 UDP 的网络 |

## 场景

| 名字 | 做什么 |
|---|---|
| `cone-cone` | 两台电脑各在一个 `cone` 路由器后面 |
| `lan` | 两台电脑在同一个局域网里 |
| `public-cone`、`public-symmetric` | 发起连接的电脑有公网地址，另一台在 `cone` 或 `symmetric` 后面 |
| `symmetric-cone`、`cone-symmetric`、`symmetric-symmetric` | 至少一边是 `symmetric`，另一边也在路由器后面 |
| `no-udp` | 发起连接的电脑所在的网络不放行 UDP |
| `relay-no-udp`、`relay-no-udp-lan` | 中继丢掉收到的全部 UDP，也就是没有开放 UDP 端口。两台电脑在不同的网络，或在同一个局域网 |
| `device-off`、`relay-off` | 被连接的电脑或中继写了 `direct: off` |
| `path-dies` | 直连建立后开着一条 TCP 连接，然后路由器不再放行 UDP，过一阵再恢复 |
| `relay-restarts` | 直连建立后开着一条 TCP 连接，然后中继重启 |

每个场景都启动接入端并立刻发起一个连接，像刚运行 `whale connect` 的人那样。之后各做 30 次 TCP 和 UDP 的回显往返，前后各读一次中继的 `/metrics`，看这些往返有没有经过它。

## 怎样判断“直连了”

- 第一次：接入端的日志里每条路由各有一句 `direct_up` 或 `direct_none`。
- 之后（断开再恢复）：靠测量，做几次往返，中继经手的字节数没有变就是直连。**不看日志**，因为程序对同一条路由的同一种消息 5 秒内只写一次，直连在 5 秒内恢复时日志里没有第二句。

## 搭的时候踩过的坑

留给以后改这个实验的人：

- **不能用 Docker 的桥接网络。** 主机上 `br_netfilter` 打开时，发往别的网段的帧在网桥上就被主机的防火墙规则丢了，路由器容器收不到。这里用的是 `internal: true` 的 macvlan。
- **路由器容器要像真的路由器那样，不接受外面主动发来的包。** 否则内核把一个发给路由器自己、端口还没人用的 UDP 包记成一条连接，随后内网套接字想用这个端口时就被换了一个，`cone` 变成了 `symmetric`，本来打得通的也打不通。所以每个路由器在公网那一侧的 `INPUT` 只放行已有连接的包。
- 每个场景开始前清空路由器的连接跟踪表，不然上一个场景留下的映射会让这个场景的包过去。
- 容器里的 `pkill -x` 是 busybox 的，匹配不到，要用 `killall`。上一个场景的进程没杀干净，下一个场景的数字就是错的，所以脚本会检查。
- “公网”网段不能用私有地址，否则程序会把跨网络的直连标成“同一个网络内”。

## 限度

- 地址转换只有上面三种行为，都是 Linux netfilter 的。真实的路由器五花八门：有的映射几十秒就过期，有的多层转换，有的对 UDP 限速。这些都没有。
- 没有运营商级 NAT，没有 IPv6，没有丢包和抖动（只有中继那一段固定的延迟）。
- 所有容器在一台主机上，“往返时间”里的直连部分几乎是零，只能用来分辨走的哪条路，不代表真实的延迟。
- 每个场景只跑一次，数字是一次的结果，不是统计值。几十毫秒以内的差别不要当真。
- 没有试过 macOS 和 Windows 的防火墙，那要在真机上看。
