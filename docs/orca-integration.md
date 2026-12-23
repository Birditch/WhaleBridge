# Orca 远程服务器集成

本文记录鲸桥对接 Orca 远程服务器所需的事实：当前版本实际支持什么，怎样用最少的步骤接上，断线后各部分由谁恢复。安装、启停和迁移窗口的安排仍以[运维手册](operations.md)为准。

## 先看结论

- **接法。** 日本的 Orca 生成一条通告地址为 `ws://127.0.0.1:17681` 的访问链接。国内的 Orca 粘贴链接，勾选“我通过 SSH 隧道访问此地址”，再点添加。不勾选时按钮不可用。这套流程依据帮助、文档和源码整理，还没有做过真实配对。
- **生成链接会影响日本的机器。** 监听地址没有固定的 Orca，会从只听本机改为监听所有网络接口，并短暂断开已有客户端。
- **旧条目会被覆盖。** 同一台日本服务器在国内的 Orca 里只有一个条目，再次添加会换掉旧地址。切换前要先准备好恢复旧地址的办法。
- **断线后。** Orca 会自动重连，日本的终端和智能体在断线期间继续运行。官方文档没有写重连节奏，本文的秒数都来自源码。
- **性能重点。** Orca 以长连接为主，键入和回显走一条终端长连接。鲸桥应先保证长连接的稳定延迟，再优化建立连接的速度。

## 核对范围

| 项目 | 内容 |
|---|---|
| 核对日期 | 2026-12-23 |
| 本机版本 | Orca 1.4.319，macOS arm64 |
| 官方最新版本 | [1.4.321](https://github.com/stablyai/orca/releases/tag/v1.4.321)，核对当天发布。从 1.4.320 和 1.4.321 的更新标题里没有看到远程配对、传输或重连的变化，没有逐行比对代码 |
| 没有做的操作 | 没有运行真实的配对、启动和服务器列表命令，没有连接 6768 端口，没有读取 Orca 的配置、日志和钥匙串 |

每条结论都标了出处，可靠程度不同。

| 标记 | 含义 |
|---|---|
| 帮助 | 本机 1.4.319 命令行的 `--help` 原文，收在文末[附录](#附录) |
| 文档 | orca.dev 官方文档 |
| 源码 | 官方仓库 [stablyai/orca](https://github.com/stablyai/orca/tree/v1.4.319) 的 `v1.4.319` 标签。这是实现细节，不是官方承诺，升级后可能变化，也没有与本机安装包逐一比对 |
| 推断 | 由以上事实推出，还没有验证 |

官方文档没有写的内容，直接注明“未找到官方说明”。

## 逐项结论

| 问题 | 已核实的事实 | 仍需真机确认 |
|---|---|---|
| 1. 自定义地址 | `orca serve` 用 `--bind <ip>` 指定监听地址，用 `--pairing-address <host>` 指定链接里通告的地址，端口默认 6768（[帮助][h-serve]）。已经在运行的 Orca 用 `orca pair --address <host>` 指定通告地址（[帮助][h-pair]） | 日本实例现在的监听范围和端口 |
| 2. WS 和 WSS | 客户端只接受 `ws://` 和 `wss://`，地址可以带端口和路径（[源码][s-url]）。帮助里有 `wss://` 示例（[帮助][h-serve]）。Orca 服务端自己不提供 TLS，WSS 要由前面的代理处理（[源码][s-ws]） | 具体域名、端口和证书链是否被接受 |
| 3. 反向代理和隧道 | 文档支持 SSH 隧道和反向代理，要求服务端只监听本机地址，并要求不要把 Orca 端口直接转发到公网（[文档][d-remote]）。Host、路径、Upgrade 和超时：未找到官方说明 | 经过代理时的实际表现 |
| 4. 添加服务器 | 桌面端在 **Settings → Remote Orca Servers → Add server** 粘贴访问链接（[文档][d-remote]）。链接是回环地址时必须勾选隧道选项（[源码][s-form]）。命令行是 `orca environment add --name <name> --pairing-code <code>`（[帮助][h-env-add]） | 勾选后经鲸桥连接是否正常，因为鲸桥不是 SSH |
| 5. 配对 | 命令是 `orca pair [--mobile [--relay]] [--address <host>] [--grant-desktop-control] [--rotate] [--json]`（[帮助][h-pair]）。`--allow-public` 是 `serve` 的选项，`pair` 没有这个选项（[帮助][h-serve]）。链接里有地址、访问令牌和服务器公钥（[源码][s-offer]），要当密码保管（[文档][d-remote]） | 生成后核对实际通告的地址 |
| 6. 命令行能做什么 | 生成、列出和撤销配对，增加、查看和删除服务器条目，启动服务端，都有命令。勾选隧道、连接、断开、设为默认服务器，只在桌面界面里找到。见[分工表](#命令行和桌面界面的分工) | 无 |
| 7. 已保存的服务器 | 再次添加同一台服务器会原地更新，名称和 ID 不变（[帮助][h-env-add]）。桌面界面没有编辑地址的入口（[源码][s-rowmenu]） | 现有条目保存的是哪个地址 |
| 8. 断线重连 | 客户端断开后智能体继续运行，重连后回到原来的工作区、标签和窗格（[文档][d-remote]）。重连节奏、心跳和未完成的请求：未找到官方说明，源码里的数值见[断线后的三层恢复](#断线后的三层恢复) | 经鲸桥断开后的实际恢复时间 |
| 9. 平台差异 | macOS 和 Windows 的命令叫 `orca`，Linux 叫 `orca-ide`（[文档][d-install]），开发版叫 `orca-dev`（[附录][h-skill]）。见[平台差异](#平台差异) | 无 |
| 10. 连接形态 | 未找到官方说明。源码显示每台服务器有一条控制长连接，每个窗口有一条终端长连接，其他连接按需建立。见[连接形态](#连接形态) | 真实会话中的连接数量 |

## 推荐的集成方式

### 为什么默认用本机回环入口

- 国内的 Orca 在连接时没有客户端证书、自定义请求头或私有 CA 的设置（[源码][s-connect]）。由鲸桥在两端用 mTLS 完成身份认证和授权，Orca 只需要连接本机地址。
- Orca 服务端自己不提供 TLS（[源码][s-ws]）。直连就要另外配置 TLS 代理和网络准入。
- 通告域名或公网 IP 时，`orca serve` 会接受来自公网的连接，除非加上 `--refuse-public`（[帮助][h-serve]）。
- 官方要求不要把 Orca 端口直接转发到公网，建议使用 Tailscale、WireGuard、可信局域网、SSH 转发或带认证的隧道（[文档][d-remote]）。鲸桥属于带认证的隧道。
- 通告回环地址是官方给隧道场景的写法，文档的示例是 `orca-ide serve --bind 127.0.0.1 --pairing-address 127.0.0.1`（[文档][d-remote]）。

### 开始前先看监听范围

生成链接可能改变日本 Orca 的监听范围，所以先在**日本 Mac mini** 上查看现状。这条命令只读。

```sh
lsof -nP -iTCP:6768 -sTCP:LISTEN
```

系统命令，示意，未在日本的机器上运行。

| 看到的监听地址 | 含义 | 生成链接之后 |
|---|---|---|
| `*:6768` | 已经在监听所有接口 | 监听范围不变。是否接受这个现状，要单独决定 |
| `127.0.0.1:6768`，由桌面应用启动 | 还没有对外开放过 | 改为监听所有接口，并短暂断开已有客户端 |
| `127.0.0.1:6768`，由 `orca serve --bind 127.0.0.1` 启动 | 监听地址已经固定 | 保持只听回环 |
| 没有结果 | Orca 没有运行，或者用了别的端口 | 先查清原因，再填写 device 的目标地址 |

依据是帮助原文：“The first network pairing makes a loopback-only Orca listen on every interface”，用 `--bind` 固定过地址的实例除外（[帮助][h-pair]）。源码里，通告地址写成回环地址也会触发这个改变（[源码][s-offer-req]），改变时会先停掉旧监听再重新打开（[源码][s-widen]）。此后只要有其他设备连接过，桌面应用重启后仍会监听所有接口（[源码][s-bindhost]）。

如果不接受监听范围扩大，就先停在这里，或者先[把监听固定在回环](#把日本的监听固定在回环可选)。

### 最少步骤

前提是鲸桥已按[快速开始](../README.md)装好：日本 device 的目标是 `127.0.0.1:6768`，国内 access 监听 `127.0.0.1:17681`，`doctor` 检查通过。隧道必须先通，因为国内的 Orca 会先连上服务器验证，通过后才保存（[源码][s-replace]）。

如果国内的 Orca 已经添加过这台日本服务器，第 2 步会覆盖原来的条目。先看[切换前准备好回退](#切换前准备好回退)，再开始操作。

1. **日本 Mac mini：生成链接。** 下面两种方法选一种。

   - **桌面界面。** 打开 **Settings → Remote Orca Servers**，在 **This computer** 下点 **Share**，已有链接时按钮显示为 **Manage**。在 **Who will open the link** 里选 **Custom address（自定义地址）**，填入 `127.0.0.1:17681`，点 **Create link**，复制 **Access link**。界面流程见[文档][d-remote]，自定义地址这个选项文档没有写，来自[源码][s-custom]。
   - **终端。** 命令和参数名**已由本机帮助核实**，带协议和端口的写法由[源码][s-endpoint]核实。整条命令是**示意，未在真实实例上运行**。

     ```sh
     orca pair --address ws://127.0.0.1:17681
     ```

     输出末尾应有一行 `The client will connect to ws://127.0.0.1:17681.`（[源码][s-pair-out]）。地址不对就不要使用这条链接。

2. **国内电脑：添加服务器。** 打开 **Settings → Remote Orca Servers → Add server**，把链接粘贴到 **Access link**。界面会提示 **This link points back to this device（此链接指向此设备）**，这是正常现象。勾选 **I reach this address through an SSH tunnel（我通过 SSH 隧道访问此地址）**，再点 **Add via tunnel（通过隧道添加）**（[源码][s-form]）。条目显示 **Disconnected** 时点 **Connect**（[文档][d-remote]）。

3. **国内电脑：核对。** 打开一个已知项目，确认终端、目录和账户都在日本的机器上。

国内的使用者只需要粘贴、勾选、点添加。

勾选项写的是 SSH，但在源码里它只做两件事：放行回环地址，并给条目加一个标记。没有配置 SSH 的条目不会让 Orca 自己去建 SSH 隧道（[源码][s-tunnel]），所以鲸桥可以使用这个选项。这一点还要在真机上确认。

### 切换前准备好回退

Orca 按服务器公钥识别同一台服务器（[源码][s-keymatch]）。再次添加时，旧条目的地址和令牌会被原地换掉，因此没有“旧条目”可以切回去。要回到旧线路，需要在日本再生成一条通告旧地址的新链接，在国内重新添加一次。

切换前先做两件事：

- 在国内 Orca 的服务器列表里记下现在的地址。每一行都直接显示主机和端口（[源码][s-row-address]）。
- 确认到时仍能操作日本的 Orca，而且旧线路没有停用。

### 可能不用重新配对的做法

这一节是推断，还没有验证。

如果现有条目保存的本来就是国内电脑的回环地址，例如 `127.0.0.1:21006`，可以停掉旧隧道在国内的入口，让鲸桥 access 监听同一个地址和端口。Orca 看到的地址、令牌和服务器公钥都没有变化，所以不需要新链接，日本的监听范围也不会改变。回退时把旧入口换回来即可。

如果保存的是中继的公网地址，这个做法不适用。停掉旧入口等于停用旧线路，需要单独授权。

### 把日本的监听固定在回环（可选）

要让日本的 Orca 始终只听本机，官方支持的方式是改用 `orca serve`，并用 `--bind 127.0.0.1` 固定监听地址。它可以装成后台服务。下面的命令只打印将要安装的服务文件，不会安装。

```sh
orca serve service install --port 6768 --bind 127.0.0.1 --dry-run
```

这是[帮助][h-service-install]里的示例原文，**已由本机帮助核实，未在真实实例上运行**。

正式安装会改变 Mac mini 运行 Orca 的方式，需要单独授权。文档要求同一时间只用一种运行方式：桌面应用已经在共享这台电脑时，不要再为同一套配置启动 `orca serve`（[文档][d-remote]）。换过去以后，现有终端和会话能否延续，未核实。

### 什么情况下可以改用 WSS 直连

直连可以省去国内电脑上的 access，但要同时满足下面几条。有一条做不到，就继续用回环入口。

1. 网络层能挡住未授权的设备，例如带设备认证的专用网络。Orca 客户端不能出示客户端证书，也不能带自定义请求头（[源码][s-connect]）。
2. 网关使用公认 CA 签发的完整证书链。私有 CA 即使加进系统钥匙串，也不能假定 Orca 会接受。源码里读取系统证书的只有服务端自己发出的 HTTPS 请求（[源码][s-ca]）。
3. 网关支持 WebSocket Upgrade，空闲超时明显大于 15 秒。Orca 两端每 10 到 15 秒发一次心跳（[源码][s-liveness]）。
4. 日本的 Orca 固定监听回环，只有网关能访问。
5. 已经用真实配对测过添加、断线重连、长时间空闲和大量输出。

网关配置见[可选 WSS 直连](operations.md#可选-wss-直连)。

## 断线后的三层恢复

断线以后有三件事分别恢复，由不同的程序负责。前一层恢复了，不代表后一层也恢复了。

| 层 | 由谁负责 | 断线后做什么 | 在哪里观察 | 不能承诺什么 |
|---|---|---|---|---|
| 1. 鲸桥隧道 | 鲸桥的 device、relay 和 access | 重新连上中继，补齐空闲通道 | 管理页的 Online、Target、Ready、Warm、LastOK | 已经断开的 TCP 连接无法续接。隧道恢复时，Orca 可能还在等下一次重试 |
| 2. WebSocket 连接 | 国内的 Orca | 建立新连接，重新认证，恢复订阅，重新接上终端 | 服务器行的 Reconnecting 和 Connected，终端里的 “Reconnecting to …” 提示 | 官方没有承诺恢复时间。断线时未完成的普通请求会失败，不会自动重发 |
| 3. 原有会话 | 日本的 Orca 和它的终端守护进程 | 终端和智能体继续运行 | 直接在日本的机器上看，或重连后在国内看 | 日本机器必须保持唤醒和联网（[文档][d-remote]）。主机重启、守护进程崩溃或选择 **Quit Completely** 会结束会话（[文档][d-restore]）。连上了也不代表任务已经成功 |

### Orca 的重连节奏

未找到官方说明。下面的数值来自 1.4.319 源码，升级后要重新核对。

| 情形 | 行为 | 出处 |
|---|---|---|
| 连接被明确关闭 | 马上开始重连 | [源码][s-backoff] |
| 连接静默中断，没有收到关闭 | 国内客户端每 10 秒探测一次，大约 30 到 40 秒后判定断开。日本服务端每 15 秒探测一次，连续 3 次没有回应就断开，大约 45 到 60 秒 | [客户端][s-liveness]、[服务端][s-ws]、[次数][s-server-hb] |
| 控制连接重连 | 依次等待 250 毫秒、500 毫秒、1、2、4、8、15、30 秒，之后一直每 30 秒试一次。没有活动订阅时会继续拉长到 60、120、300 秒 | [源码][s-backoff] |
| 等待时间的随机量 | 每次另加 0 到 20% | [源码][s-jitter] |
| 重连成功后 | 稳定 30 秒，等待时间才重新从 250 毫秒算起 | [源码][s-stable] |
| 终端重新接上 | 先立即试一次，再按同样的间隔重试，自动重试约 3 分钟。之后在控制连接恢复、网络恢复、电脑唤醒或点 **Reconnect** 时再试 | [源码][s-pty] |
| 电脑唤醒或网络恢复 | 立即重试，不等下一次间隔 | [源码][s-wake] |
| 手动断开 | 不自动重连 | [源码][s-manual] |

### 重连后能恢复什么

| 内容 | 结果 | 出处 |
|---|---|---|
| 工作区、标签和窗格 | 回到服务器保存的状态，不会出现重复标签 | [文档][d-remote] |
| 远程浏览器标签 | 网络恢复后回来 | [文档][d-remote] |
| 终端画面 | 服务端重新发送终端快照，每个终端最多 2 MiB | [源码][s-snapshot] |
| 断线期间在终端里的键入 | 最多保留 5 分钟、约 100 万个字符，重连后按顺序补发，服务端会去重。终端已经换成新进程时丢弃，不会打进新终端 | [保留时长][s-grace]、[数量上限][s-journal]。官方文档只对 [SSH 主机][d-ssh]写了这个行为 |
| 断线时未完成的其他请求 | 失败，不会自动重发 | [源码][s-pending] |
| 启动智能体时丢了回复 | 不要当成新任务再启动一次。用同一条命令加 `--retry-launch <operationId>`，由服务端返回原来的结果 | [附录][h-skill] |

鲸桥不缓存、不重放 Orca 的数据。任务状态不明时，先在日本的机器上确认，再决定要不要重做。

## 连接形态

未找到官方说明。1.4.319 源码显示，直接配对的服务器没有启用单连接复用（[源码][s-onelink]），会同时使用下面几类 WebSocket 连接。

| 连接 | 数量 | 保持多久 | 用途 |
|---|---|---|---|
| 控制连接 | 每台服务器 1 条 | 长连接 | 大部分请求，以及标签页、文件变化、通知和账户等订阅（[源码][s-routing]） |
| 终端连接 | 每个窗口、每台服务器 1 条 | 有远程终端打开时一直保持 | 所有远程终端的输出、键入和回显（[源码][s-mux]） |
| 请求连接 | 每台服务器最多 1 条 | 空闲 60 秒后关闭 | 聊天输入框发送、控制键，以及终端连接不可用时的键入（[用途][s-cached]、[空闲时间][s-idle]） |
| 专用流 | 每项功能 1 条 | 功能打开期间 | 远程浏览器画面等（[源码][s-routing]） |
| 一次性连接 | 每次 1 条 | 用完即关 | 连接就绪前的[状态探测][s-routing]、添加服务器时的[验证][s-replace]、命令行的[每条远程命令][s-cli-ws] |

没有找到桌面端对配对地址发普通 HTTP 请求的代码。服务端的 HTTP 页面只给浏览器客户端使用（[源码][s-static]）。

每条新连接在 TCP 建立以后，还要完成 WebSocket 升级、加密握手和令牌认证，一共 3 个往返，第 4 个往返才拿到第一个回复（[源码][s-auth]）。

日本项目里的开发端口，可以用 Orca 的 **Ports** 面板转发到国内电脑（[文档][d-ssh]），不必为它们另开鲸桥隧道。

### 对鲸桥的含义

这一节是推断，用来决定优化的先后顺序。

1. **先保证长连接的稳定延迟。** 键入和回显都在终端连接上。不要为了凑大包而推迟发送，小数据要立即转发。Orca 服务端自己也关闭了 Nagle 算法（[源码][s-ws]）。
2. **其次优化建立连接的速度。** 它影响打开应用、断线恢复、闲置一分钟后的聊天发送和命令行。一次恢复会同时重建好几条连接，预热的通道要够用。
3. **确认隧道断开后，立即关闭受影响的本机连接。** 这样 Orca 会在大约 250 毫秒后开始重连。否则它要等自己的探测超时，也就是 30 到 40 秒。
4. **access 的等候时间要短于 Orca 的握手超时。** Orca 连上以后 12 秒收不到回应就放弃（[源码][s-connect]）。access 按默认值最多等 `wait + dial + handshake`，合计 25 秒（[配置说明](configuration.md)）。超过 12 秒才等到的通道，Orca 已经不用了。在 12 秒以内等一等，可能比立即拒绝恢复得更快，这一点需要实测。
5. **不同的 Orca 连接要各走各的通道。** 读文件等请求走控制连接，键入走终端连接。两者不共用一条传输通道时，大文件不会直接堵住键入。
6. **终端大量输出时的回显变慢，不一定是隧道的问题。** Orca 源码注释提到，线路低于约 32 Mbit/s 时，2 MB 的发送窗口会让回显排队超过 0.5 秒（[源码][s-link]）。同一条连接内部的先后顺序由 Orca 决定，鲸桥看不到也改不了。
7. **不需要压缩。** 数据在进入隧道前已经加密，服务端会在加密前自行压缩一部分数据（[源码][s-gzip]）。
8. **空闲回收时间要远大于 15 秒。** 鲸桥默认 12 小时，满足要求。

## 分项细节

### 监听地址和通告地址

监听地址决定哪些机器能连上，通告地址只决定链接里写什么。两者互不替代。

| 参数 | 所属命令 | 取值 | 默认 |
|---|---|---|---|
| `--bind <ip>` | `serve` | 只能写 IP，例如 `127.0.0.1`、Tailscale 地址或 `0.0.0.0`（[帮助][h-serve]） | 所有接口（[源码][s-launch]） |
| `--port <port>` | `serve` | 端口号。写明以后，端口被占用就报错退出（[帮助][h-serve]） | 6768，被占用时自动换端口（[帮助][h-serve]） |
| `--pairing-address <host>` | `serve` | 主机名、`host:port`、IPv4、IPv6 或完整的 `ws(s)://` 地址（[源码][s-endpoint]） | 不写时用监听的 IP，监听所有接口时写成 `127.0.0.1`（[源码][s-endpoint]） |
| `--address <host>` | `pair` | 同上。帮助里只写了主机名或 IP（[帮助][h-pair]） | 这台机器默认的局域网地址（[帮助][h-pair]） |

端口的规则来自[源码][s-endpoint]：

- 只写主机名或 IP，端口跟随服务端实际监听的端口。
- 写 `host:port`，用写明的端口。
- 写完整的 `ws://` 或 `wss://` 地址但不带端口，按 80 或 443 处理。

所以鲸桥的 17681 必须写出来。只写 `--address 127.0.0.1` 时，链接会指向 `ws://127.0.0.1:6768`，国内的 Orca 很可能连到国内电脑自己的 Orca。

桌面应用和 `serve` 的默认行为不同：桌面应用在给其他设备配对之前只听 `127.0.0.1`，`serve` 默认监听所有接口（[监听规则][s-bindhost]、[启动参数][s-launch]）。

### 传输和加密

- 客户端连接时没有设置代理，不使用 `HTTP_PROXY`（[源码][s-connect]）。
- 服务端是明文的 HTTP 和 WebSocket，不限定路径，不检查 Host 和 Origin。最多 128 条 WebSocket 连接、256 条 TCP 连接，10 秒内没有完成认证的连接会被断开（[源码][s-ws]）。
- WebSocket 里面另有一层端到端加密，客户端会核对服务器公钥。鲸桥看不到内容。官方说明这层加密“does not conceal all service metadata”，也就是不会隐藏全部元数据（[文档][d-telemetry]）。
- 经过鲸桥的连接，在日本的 Orca 看来都来自 `127.0.0.1`。Orca 自己的来源地址过滤分辨不出国内的设备，准入要靠鲸桥的 mTLS 和授权，再加上 Orca 的令牌。

### `orca pair` 的选项

| 选项 | 作用 | 建议 |
|---|---|---|
| `--address <host>` | 链接里通告的地址 | 写 `ws://127.0.0.1:17681`，并核对输出末尾的地址 |
| `--rotate` | 换一条新链接，还没使用的旧链接作废。已经配对的客户端不受影响（[帮助][h-pair]） | 平时不需要。怀疑未使用的链接外泄时应该用 |
| `--mobile`、`--relay` | 给手机生成配对，`--relay` 经官方中继连接（[帮助][h-pair]） | 不用于电脑 |
| `--grant-desktop-control` | 允许 Orca 替配对的客户端操作这台机器的桌面（[帮助][h-pair]） | 不需要就不加 |
| `--json` | 机器可读的输出 | 输出同样包含链接，不要写入日志 |

`--allow-public` 和 `--refuse-public` 只属于 `serve`，决定是否接受公网来源（[帮助][h-serve]）。源码里这层来源过滤只在 `serve` 模式启用，桌面应用监听所有接口时没有这层过滤，只靠令牌和加密（[源码][s-launch]）。

### 配对链接

- **内容。** 地址、访问令牌、服务器公钥、设备 ID 和权限范围（[源码][s-offer]）。`orca pair` 的输出里除了 `orca://` 链接，还可能有一个带配对信息的浏览器地址（[源码][s-pair-out]），同样要保密。
- **有效期。** 桌面界面生成的链接 1 小时后过期（[文档][d-mobile]）。`orca pair` 生成的链接没有过期时间（[源码][s-ttl]），没用上就要用 `--rotate` 换掉，或者撤销。
- **使用次数。** 源码里客户端第一次连上后会换成自己的令牌，原链接随后失效（[源码][s-ticket]）。官方提醒不要假定每条链接都只能用一次（[文档][d-mobile]），所以用过的链接也要保密。
- **撤销。** 桌面界面在 **Share this computer** 的 **Active links** 里点 **Revoke**，或者在日本运行 `orca pair devices` 查到 ID，再运行 `orca pair revoke <id>`。撤销会立即断开该设备，并撤销它创建的链接（[帮助][h-revoke]）。

### 命令行和桌面界面的分工

| 事情 | 命令行 | 桌面界面 |
|---|---|---|
| 让一台电脑充当服务器 | `orca serve`、`orca serve service install` | 打开应用并共享 |
| 生成访问链接 | `orca pair --address …` | Share → Create link |
| 查看和撤销授权 | `orca pair devices`、`orca pair revoke <id>` | Active links → Revoke |
| 添加服务器 | `orca environment add` | Add server |
| 查看和删除服务器 | `orca environment list`、`show`、`rm` | 服务器列表和行菜单 |
| 对某台服务器运行命令 | 加 `--environment <名称或 ID>`，或设置 `ORCA_ENVIRONMENT`、`ORCA_PAIRING_CODE`（[帮助][h-top]） | 选中该服务器 |
| 声明经隧道访问回环地址 | 没有对应选项 | 勾选隧道选项 |
| 连接、断开、设为默认服务器 | 帮助里没有找到 | 服务器行菜单（[源码][s-rowmenu]） |

国内电脑推荐用桌面界面添加，不推荐 `orca environment add`：

- 链接要写在命令参数里，会留在命令历史中。
- 命令行不提示回环地址，也不会给新条目加上隧道标记（[源码][s-env-cli]）。
- 新服务器连不上时，命令行仍会把没有验证过的条目保存下来（[源码][s-env-cli]）。

### 已保存的服务器

- 同一台服务器按公钥识别，与名称和地址无关（[源码][s-keymatch]）。
- 桌面界面添加时先验证，验证失败不会改动旧条目（[源码][s-replace]）。
- 行菜单有连接、断开、在此打开新项目、通过 SSH 连接、检查更新、详情和移除，没有编辑地址（[源码][s-rowmenu]）。**重新配对**只在访问被撤销以后出现（[源码][s-repair]）。
- 不要对鲸桥的条目使用 **Connect through SSH…（通过 SSH 连接…）**。关联 SSH 以后，再次添加或重新配对会被拒绝（[源码][s-guard]）。

## 平台差异

| 项目 | macOS | Windows | Linux |
|---|---|---|---|
| 命令名 | `orca` | `orca` | `orca-ide`。`orca` 被 GNOME 屏幕阅读器占用，只有 Orca 自己打开的终端里能直接用 `orca` |
| 安装 | 安装包，或 `brew install --cask stablyai/orca/orca`。需要 macOS 13.4 以上 | x64 和 ARM64 安装程序 | `.deb`、`.rpm`、AppImage，或只含服务端的压缩包 |
| 命令的位置 | 在 **Settings → General → Orca CLI** 注册。本机是 `/usr/local/bin/orca`，指向应用包内的程序 | 安装程序加入 PATH | 安装包为 `/usr/bin/orca-ide`，AppImage 注册后为 `~/.local/bin/orca-ide` |
| 后台服务 | LaunchAgent | 暂不支持 | systemd 用户服务。退出登录后要继续运行，需执行 `loginctl enable-linger` |
| 只能用 SSH 登录的主机 | `orca serve` 默认需要有人登录桌面，否则设置 `ORCA_SERVE_RUNTIME=orcad` | 不适用 | 不需要桌面 |
| 默认数据目录 | `~/Library/Application Support/orca` | `%APPDATA%\orca` | `$XDG_CONFIG_HOME/orca`，未设置时为 `~/.config/orca` |
| 作为服务端时 | 保持唤醒 | 保持唤醒和应用打开，防火墙可能拦截 | 保持运行 |

安装和命令名见[安装文档][d-install]，服务和防火墙见[远程服务器文档][d-remote]，数据目录见[源码][s-datadir]。数据目录可以用 `ORCA_USER_DATA_PATH` 改变（[帮助][h-serve]）。鲸桥不读取这些目录。

开发版在 `pnpm build:cli` 之后的命令叫 `orca-dev`，直接运行 `orca` 会连到已安装的正式版（[附录][h-skill]）。

两台电脑的 Orca 版本不必完全相同，但服务器行提示协议版本不兼容时，两边都要更新（[文档][d-remote]）。1.4.321 的[发布说明](https://github.com/stablyai/orca/releases/tag/v1.4.321)注明，Windows ARM64 版暂时停在 1.4.317。

## 风险和禁止事项

1. **不要把生成链接当成只读操作。** 它可能让日本的 Orca 监听所有接口，见[开始前先看监听范围](#开始前先看监听范围)。
2. **不要泄露链接。** 不放进聊天、工单、日志、命令历史和鲸桥配置，不用脚本解码或改写。
3. **不要省略端口。** `--address 127.0.0.1` 会让国内的 Orca 连到 6768，而不是鲸桥的 17681。
4. **不要使用 `--allow-public`，不要把 Orca 端口转发到公网**（[文档][d-remote]）。
5. **不要同时运行两种服务端。** 桌面应用在共享时，不再启动 `orca serve`（[文档][d-remote]）。
6. **不要运行 `orca serve reset-identity`。** 它会更换服务器身份，并删除全部已配对设备（[帮助][h-reset]）。
7. **不要把旧授权当成已经失效。** 生成新链接不会撤销已经配对的客户端（[文档][d-remote]）。要不要撤销旧授权，由维护人员核对后决定。
8. **不要自动运行会改变状态的 Orca 命令。** 鲸桥的脚本只读取 Orca 的帮助和随附说明。真实配对由用户在自己的终端里完成。
9. **远程服务器仍是测试版功能。** 官方标为 Beta，要求放在自己控制的专用网络里（[文档][d-remote]）。升级 Orca 前后都要重新核对。

## 仍未核实

- 日本 Orca 现在的启动方式、监听范围和端口。
- 国内现有条目保存的地址，以及能否不重新配对、直接换掉隧道。
- 勾选隧道选项后，经鲸桥添加、断线重连和长时间空闲是否都正常。
- 断线后的真实恢复时间，以及断线期间的键入是否按源码所写补发。
- 真实会话中同时存在的连接数量。
- WSS 对具体证书链、路径和反向代理超时的兼容性。
- 从桌面应用换成 `orca serve` 后台服务以后，现有会话能否延续。
- 本机安装包与 `v1.4.319` 标签源码是否完全一致，1.4.320 和 1.4.321 是否改变了本文引用的数值。

## 升级后怎样重新核对

1. 运行 `python3 scripts/setup.py orca-check`。它只读取版本对应的说明和帮助。
2. 用下面的命令取得新版本的帮助，与附录比对。把 `pair` 换成其他子命令即可。

   ```sh
   env -u ORCA_PAIRING_CODE -u ORCA_ENVIRONMENT orca pair --help
   ```

3. 参数或说明有变化时，更新[逐项结论](#逐项结论)。标为“源码”的数值要对照新版本标签重新查看。

## 附录

以下是本机 Orca 1.4.319 的输出原文，2026-12-23 取得。运行时清除了 `ORCA_PAIRING_CODE` 和 `ORCA_ENVIRONMENT`。只收录与本文有关的命令，标为“节选”的有删减，其余为完整输出。

### orca --help

节选，省略号处有删减。顶层帮助没有列出 `orca pair`，要直接运行 `orca pair --help` 查看。

```text
orca

Usage: orca <command> [options]

Startup:
  open                      Launch Orca and wait for the runtime to be reachable
  serve                     Start a headless Orca runtime server
  status                    Show app/runtime/graph readiness

...

Hosts:
  host list                 List targetable machines and how to name each one
  host rm                   Remove a saved SSH target

Environments:
  environment add           Save a remote Orca runtime from a pairing code
  environment list          List saved remote Orca runtimes
  environment show          Show one saved remote Orca runtime
  environment rm            Remove a saved remote Orca runtime

...

Output Options:
  --json                    Emit machine-readable JSON instead of human text
  --pairing-code <code>      Connect to a remote Orca runtime using an orca://pair?... code
  --environment <selector>   Connect using a saved environment id or name; `local` is this machine's own Orca
  --help                    Show this help message

Behavior:
  Most commands require a running Orca runtime. If Orca is not open yet, run `orca open` first.
  Remote runtime access can also be supplied with ORCA_PAIRING_CODE or ORCA_ENVIRONMENT.
  Use selectors for discovery and handles for repeated live terminal operations.
```

### orca serve --help

```text
orca serve

Usage: orca serve [--port <port>] [--bind <ip>] [--pairing-address <host>] [--allow-public | --refuse-public] [--mobile-pairing] [--no-pairing] [--grant-desktop-control] [--project-root <path>] [--recipe-json] [--supervise] [--force] [--reclaim-stale-lock [--data-root <dir>] [--yes]] [--json]

Start an Orca runtime server without opening a desktop window

Options:
  --help                 Show this help message
  --json                 Emit machine-readable JSON
  --port
  --bind
  --pairing-address
  --allow-public
  --refuse-public
  --mobile-pairing
  --no-pairing
  --grant-desktop-control
  --project-root
  --recipe-json
  --supervise
  --force                Try to start anyway when serve refuses because an earlier start failed (see Notes)
  --reclaim-stale-lock
  --data-root
  --yes

Notes:
  Runs in the foreground and prints the bound endpoint, advertised endpoint, and pairing status. Stop it with Ctrl+C.
  Set ORCA_USER_DATA_PATH to a private, persistent directory on local disk if your home filesystem cannot host Unix sockets or SQLite shared memory. This selects a separate profile. --data-root only applies to --reclaim-stale-lock.
  With --port, serve exits with an error when that port is already in use. Without it, serve uses 6768 and moves to another port when 6768 is taken.
  --pairing-address changes only the client-advertised address; use a reachable LAN, Tailscale, SSH-forward, or reverse-proxy endpoint.
  --bind controls the interface the runtime listens on; it accepts a literal IP such as 127.0.0.1, a Tailscale address, or 0.0.0.0. --mobile-pairing needs no --bind, --bind 0.0.0.0, or a network interface address such as a Tailscale IP; it never widens a pinned --bind.
  Serve accepts clients from localhost, LAN (10/8, 172.16/12, 192.168/16, link-local, fc00::/7) and Tailscale (100.64/10, fd7a:115c:a1e0::/48) addresses. Public addresses are also accepted with --allow-public, when --pairing-address is a hostname or public IP, once a paired device has connected from one, or while devices paired before this check existed remain paired. Addresses inside a network prefix of one of this host interfaces (for example same-network global IPv6) count as LAN. --refuse-public refuses public addresses in every case and cannot be combined with --allow-public. The startup log states which applies.
  Use --recipe-json with --project-root from VM recipes to print the recipe result JSON and leave the server running.
  Use --mobile-pairing to print a mobile-scoped pairing QR/link instead of the default runtime-environment pairing link. Without --pairing-address it advertises the LAN or Tailscale address `orca pair --mobile` picks. To pair later without restarting, run `orca pair`.
  Each start prints a new link and retires the unused one the previous start printed.
  On a packaged macOS app serve runs Electron, which needs a desktop login; over SSH with nobody logged in, set ORCA_SERVE_RUNTIME=orcad to run the Node server instead (it has no in-app updater).
  Without --grant-desktop-control, Orca won't drive this machine's desktop (orca computer) for a paired client. Anything with a terminal here can, and a paired client can open terminals.
  When the web client bundle is available, the server also prints a browser URL with the pairing data embedded.
  Exits with code 3, without starting anything, when another Orca already serves this profile or cannot be shown to have stopped.
  --reclaim-stale-lock starts nothing. When a start refuses because this profile's lock may belong to an Orca on another machine sharing this home (for example after a reboot, on a network home), it checks that the lock was written on a host with this name in an earlier boot, was last written or refreshed at least 5 minutes ago, and that nothing answers on this machine at its holder's endpoints. Those checks cannot rule out another machine with the same host name, so it then only prints what it found (exit 2); add --yes, once you are sure no other machine sharing this home runs Orca for this profile, to clear it (exit 0). It exits 1 when a check fails and 4 when there is no lock. --data-root names the data root the refusal printed. --json prints the status (none, eligible, refused or reclaimed). Linux only.
  On macOS, after Orca serve aborts at startup (it could not register with Launch Services), later runs from the same environment refuse for 30 minutes with exit code 78. Use --force to try anyway.
  --supervise is for service managers (launchd, systemd). Orca serve then restarts the server itself with growing delays instead of exiting when it stops, waits while an update replaces the app, and waits while another Orca serves this profile. On the orcad runtime (the default), a supervised server does not start without its terminal daemon, because terminals outside it would not survive a restart; that counts as a failure. After 6 failures in 15 minutes it gives up and exits with code 0 so the manager stops too, and later supervised runs refuse until a new build is installed or --force is passed. Not available on Windows yet.
  Copies of a machine image share the server's pairing identity. Set ORCA_INSTANCE_ID to a value unique to each instance, or run `orca serve reset-identity` on each copy.
  Experimental and off by default: set ORCA_TERMINAL_PROCESS_CEILING=<n> (64 or more) before the terminal host starts to have the OS cap how many processes each terminal may run (Linux, through a systemd user scope per terminal, which needs a user manager that outlives logout; Windows, through a job per terminal). `orca serve` reports the ceiling as on or off, with the reason.
  Off by default: set ORCA_TERMINAL_MEMORY_MAX=<size> (256M or more) and ORCA_TERMINAL_MEMORY_SWAP_MAX=<size> (0 for no swap) before the terminal host starts to cap the memory and swap of each terminal on Linux, through the same per-terminal systemd user scope. A terminal over its limit has its largest process OOM-killed; the host and other terminals keep running. Sizes take K, M, G or T. A limit the host cannot enforce is skipped and logged in the terminal host log. No effect on macOS or Windows.
  The orcad server adds the host OS certificate store to its own HTTPS calls unless Node certificate settings are configured; set NODE_USE_SYSTEM_CA=0 to stop Orca from adding them (does not remove the runtime's own trust).

Examples:
  $ orca serve
  $ orca serve --json
  $ orca serve --project-root /workspace/repo --pairing-address wss://sandbox.example.com --recipe-json
  $ orca serve --port 6768 --bind 100.64.1.20 --pairing-address 100.64.1.20
  $ orca serve --pairing-address 100.64.1.20 --mobile-pairing
  $ orca serve --reclaim-stale-lock
```

### orca serve service install --help

```text
orca serve service install

Usage: orca serve service install [--port <port>] [--bind <ip>] [--pairing-address <host>] [--allow-public | --refuse-public] [--command <path>] [--dry-run] [--json]

Run orca serve as a per-user background service that restarts itself

Options:
  --help                 Show this help message
  --json                 Emit machine-readable JSON
  --port
  --bind
  --pairing-address
  --allow-public
  --refuse-public
  --command <text>       Command to run in the terminal on startup
  --dry-run

Notes:
  macOS writes a LaunchAgent; Linux writes a systemd user unit. Both run `orca serve --supervise --no-pairing` for this profile, so the server restarts with growing delays and gives up after repeated failures instead of looping.
  The service never prints a pairing link to its log. Pair clients with `orca pair` while it runs, or from the desktop app.
  On Linux the service stops at logout unless lingering is on (`loginctl enable-linger`); install reports it.
  Reinstalling replaces the unit and clears a previous give-up. --command defaults to the installed Orca app's `orca` command on PATH (`orca-ide` on Linux) and must not be a launcher tied to one Orca version. --dry-run prints the unit without installing it.
  Needs the Orca app installed on this machine. The `orca` command in an Orca terminal on an SSH host belongs to that connection's server and cannot install a service.
  Not available on Windows yet.

Examples:
  $ orca serve service install
  $ orca serve service install --port 6768 --bind 127.0.0.1 --dry-run
```

### orca serve reset-identity --help

```text
orca serve reset-identity

Usage: orca serve reset-identity [--yes] [--json]

Give this machine's Orca server a new pairing identity

Options:
  --help                 Show this help message
  --json                 Emit machine-readable JSON
  --yes

Notes:
  Replaces the pairing key and installation id and removes every paired device, so clients must pair again. Use it on each copy of a machine image that was made after Orca had run, so the copies stop sharing one identity.
  Asks for confirmation in a terminal; pass --yes to skip it. Stop Orca (the desktop app or `orca serve`) for this profile first; the command refuses while it runs.
  To have each copy rotate on its own instead, start `orca serve` with ORCA_INSTANCE_ID set to a value unique to that instance (for example the cloud-init instance id). When the value differs from the one recorded with the current identity, Orca rotates it at startup. The first value seen is only recorded, and an unset variable never rotates anything.

Examples:
  $ orca serve reset-identity
  $ orca serve reset-identity --yes
```

### orca pair --help

```text
orca pair

Usage: orca pair [--mobile [--relay]] [--address <host>] [--grant-desktop-control] [--rotate] [--json]

Pair a phone or another Orca with the Orca already running here, without restarting it

Options:
  --help                 Show this help message
  --json                 Emit machine-readable JSON
  --pairing-code <code>  Run against a remote Orca server using an orca://pair?... code
  --environment <selector> Run against a saved paired Orca server (id or name), a WSL host it relays (the `relayed-wsl:` selector `orca host list --include-wsl` prints), or `local` for this machine's own Orca over ORCA_ENVIRONMENT/ORCA_PAIRING_CODE; terminal handles belong to the server that issued them
  --mobile
  --relay
  --address
  --grant-desktop-control
  --rotate

Notes:
  Asks the Orca running for this profile (desktop app, `orca serve`, or its service) for a pairing offer. Nothing restarts and existing clients stay connected.
  Without --mobile it prints an access link for another Orca (Settings → Remote Orca Servers → Add Server). --mobile prints a QR code and link for Orca Mobile.
  --address is the host or IP the client should dial, such as a Tailscale address. Without it Orca picks this machine’s default LAN address.
  The first network pairing makes a loopback-only Orca listen on every interface, as pairing from the desktop app does. An Orca started on a fixed address (`orca serve --bind`, or an SSH-managed server) keeps it; on loopback, phones pair only through --relay or an --address that forwards to it.
  Mobile pairing is LAN-only (same network or tailnet) unless --relay is given; Relay needs this host’s Orca signed in (`orca auth login`).
  An unused offer is reused until --rotate replaces it. After Orca restarts it can’t be printed again, so a new one is made and the earlier link keeps working until --rotate. Clients that already paired keep their access.
  Use `orca pair devices` to find the device ID and `orca pair revoke <id>` to remove access.
  --grant-desktop-control lets Orca drive this machine's desktop (orca computer) for the paired Orca. Off, Orca won't do it for the client; anything with a terminal here can. It applies only to an access link, not to a phone.
  Paired clients and phones can’t create offers through Orca, but anything with a terminal here can. Revoking a paired client also revokes links made from terminals it opened.

Examples:
  $ orca pair --mobile
  $ orca pair --mobile --address 100.64.1.20
  $ orca pair --address 100.64.1.20
  $ orca pair --mobile --rotate --json
```

### orca pair devices --help

```text
orca pair devices

Usage: orca pair devices [--json]

List paired devices and access links on this Orca server

Options:
  --help                 Show this help message
  --json                 Emit machine-readable JSON
  --pairing-code <code>  Run against a remote Orca server using an orca://pair?... code
  --environment <selector> Run against a saved paired Orca server (id or name), a WSL host it relays (the `relayed-wsl:` selector `orca host list --include-wsl` prints), or `local` for this machine's own Orca over ORCA_ENVIRONMENT/ORCA_PAIRING_CODE; terminal handles belong to the server that issued them

Notes:
  Run as the user running Orca on the server. A paired connection cannot manage access.
```

### orca pair revoke --help

```text
orca pair revoke

Usage: orca pair revoke <id> [--json]

Revoke access for a device or access link by ID

Options:
  --help                 Show this help message
  --json                 Emit machine-readable JSON
  --pairing-code <code>  Run against a remote Orca server using an orca://pair?... code
  --environment <selector> Run against a saved paired Orca server (id or name), a WSL host it relays (the `relayed-wsl:` selector `orca host list --include-wsl` prints), or `local` for this machine's own Orca over ORCA_ENVIRONMENT/ORCA_PAIRING_CODE; terminal handles belong to the server that issued them
  --device-id

Notes:
  Run as the user running Orca on the server. Use an ID from `orca pair devices`.
  Revocation immediately disconnects the device and revokes any links it created.
```

### orca environment add --help

```text
orca environment add

Usage: orca environment add --name <name> --pairing-code <code> [--json]

Save a remote Orca runtime environment from a pairing code

Options:
  --help                 Show this help message
  --json                 Emit machine-readable JSON
  --pairing-code <code>  Pairing code for the server you want to save
  --name <name>          Local name for this server, used with --environment

Notes:
  A code for a server that is already saved updates that server in place, keeping its name and id, once the server answers and accepts the code. Use this to pick up a new grant such as `orca pair --grant-desktop-control`.

Examples:
  $ orca environment add --name work-laptop --pairing-code orca://pair?code=...
```

### orca environment list --help

```text
orca environment list

Usage: orca environment list [--json]

List saved Orca runtime environments

Options:
  --help                 Show this help message
  --json                 Emit machine-readable JSON

Notes:
  Answers from this machine’s pairing store. --environment and --pairing-code are rejected rather than ignored, because there is no other host that could answer.
```

### orca environment show --help

```text
orca environment show

Usage: orca environment show --environment <selector> [--json]

Show one saved Orca runtime environment

Options:
  --help                 Show this help message
  --json                 Emit machine-readable JSON
  --environment <selector> Run against a saved paired Orca server (id or name), a WSL host it relays (the `relayed-wsl:` selector `orca host list --include-wsl` prints), or `local` for this machine's own Orca over ORCA_ENVIRONMENT/ORCA_PAIRING_CODE; terminal handles belong to the server that issued them
```

### orca environment rm --help

```text
orca environment rm

Usage: orca environment rm --environment <selector> [--json]

Remove one saved Orca runtime environment

Options:
  --help                 Show this help message
  --json                 Emit machine-readable JSON
  --environment <selector> Run against a saved paired Orca server (id or name), a WSL host it relays (the `relayed-wsl:` selector `orca host list --include-wsl` prints), or `local` for this machine's own Orca over ORCA_ENVIRONMENT/ORCA_PAIRING_CODE; terminal handles belong to the server that issued them
```

### orca skills get orca-cli

节选四段。原文用 `ORCA` 代表实际的命令名。

```text
**Dev builds (`pnpm dev`):** after `pnpm build:cli` the dev CLI is `orca-dev`, and `./config/scripts/orca-dev.mjs` invokes it worktree-locally without depending on the /usr/local/bin symlink. Plain `orca` targets any installed production Orca.

- `--environment` selects which Orca receives the command (`local` is this machine's own Orca); `host` is that Orca's stored location metadata. Never derive an environment from `host`.

If a launch reply is lost, use the returned `operationId` to re-issue the exact same command from the same directory against the same execution host with `--retry-launch <operationId>`. Keep that ID on every retry: the host replays the accepted launch instead of starting another agent or submitting the brief twice. Do not retry as a fresh launch. If replay says the outcome is unknown or expired, or an older host gives no replay ID, inspect the workspace and agent without sending input before deciding whether another launch is needed. A host that cannot safely carry prompts or honor background/focus requests is refused before launch; update Orca on that execution host.

- `--wait-submit <seconds>` only observes the same accepted prompt. A timeout returns queued/input-accepted truth without resending; after an ambiguous transport failure, repeat the exact command with the reported `--retry-request <id>`. Both text and `--json` receipts carry the same `warnings`.
```

[d-remote]: https://orca.dev/docs/remote-servers
[d-install]: https://orca.dev/docs/install
[d-mobile]: https://orca.dev/docs/mobile
[d-restore]: https://orca.dev/docs/model/session-restore
[d-ssh]: https://orca.dev/docs/ssh
[d-telemetry]: https://orca.dev/docs/telemetry
[h-top]: #orca---help
[h-serve]: #orca-serve---help
[h-service-install]: #orca-serve-service-install---help
[h-reset]: #orca-serve-reset-identity---help
[h-pair]: #orca-pair---help
[h-revoke]: #orca-pair-revoke---help
[h-env-add]: #orca-environment-add---help
[h-skill]: #orca-skills-get-orca-cli
[s-url]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/network/pairing-url.ts#L3-L30
[s-endpoint]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/server/pairing/network/pairing-endpoint.ts#L19-L47
[s-ws]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/transports/websocket/ws-transport.ts#L35-L42
[s-connect]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/remote-runtime-connect-bound.ts#L3-L34
[s-ca]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/network/node-system-ca.ts#L98
[s-form]: https://github.com/stablyai/orca/blob/v1.4.319/src/renderer/src/components/runtime-access/RuntimeHostAccessForm.tsx#L129-L180
[s-custom]: https://github.com/stablyai/orca/blob/v1.4.319/src/renderer/src/components/settings/runtime-environments/pairing/RuntimePairingGeneratorForm.tsx#L94
[s-tunnel]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/managed-server/lifecycle/orcad-managed-tunnel-manager.ts#L86-L96
[s-offer]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/pairing/mobile-relay-pairing-offer.ts
[s-offer-req]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/server/pairing/pairing-offer-requests.ts#L139-L151
[s-widen]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/server/runtime-rpc-network-exposure.ts#L17-L57
[s-bindhost]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/server/runtime-rpc-lifecycle.ts#L163-L176
[s-launch]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/startup/runtime-startup/main-process-runtime-launch.ts#L65-L86
[s-pair-out]: https://github.com/stablyai/orca/blob/v1.4.319/src/cli/server/pair.ts#L35-L60
[s-ttl]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/server/pairing/pairing-offer-expiry.ts#L13-L15
[s-ticket]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/server/pairing/pairing-ticket-exchange.ts#L13-L20
[s-keymatch]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/host-catalog/runtime-environment-host-key-match.ts
[s-replace]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/ipc/runtime-environments/pairing/runtime-environment-pairing-verification.ts
[s-guard]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/host-store/runtime-environment-pairing-replace-guards.ts
[s-repair]: https://github.com/stablyai/orca/blob/v1.4.319/src/renderer/src/components/runtime-access/RuntimeRepairDialog.tsx
[s-rowmenu]: https://github.com/stablyai/orca/blob/v1.4.319/src/renderer/src/components/settings/runtime-environments/server-rows/runtime-server-row-menu.tsx#L75-L133
[s-row-address]: https://github.com/stablyai/orca/blob/v1.4.319/src/renderer/src/components/settings/runtime-environments/server-rows/runtime-server-row-presentation.ts#L162-L172
[s-env-cli]: https://github.com/stablyai/orca/blob/v1.4.319/src/cli/hosts/environment.ts#L56-L96
[s-backoff]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/control/remote-runtime-shared-control-reconnect.ts#L3-L4
[s-jitter]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/network/reconnect-jitter.ts#L1-L5
[s-stable]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/control/remote-runtime-shared-control-stability.ts#L120
[s-liveness]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/remote-runtime-socket-liveness.ts#L1-L16
[s-server-hb]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/transports/websocket/remote-runtime-server-heartbeat.ts#L4-L5
[s-wake]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/ipc/runtime-environments/connectivity/runtime-environment-recovery-handler.ts#L10-L22
[s-manual]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/ipc/runtime-environments/connectivity/runtime-environment-manual-disconnect.ts
[s-pty]: https://github.com/stablyai/orca/blob/v1.4.319/src/renderer/src/components/terminal-pane/pty-transport/remote-runtime/recovery/remote-runtime-pty-recovery-limits.ts
[s-grace]: https://github.com/stablyai/orca/blob/v1.4.319/src/renderer/src/components/terminal-pane/pty-transport/remote-runtime/input/remote-runtime-disconnected-input-grace.ts#L1-L2
[s-journal]: https://github.com/stablyai/orca/blob/v1.4.319/src/renderer/src/components/terminal-pane/pty-transport/remote-runtime/input/remote-runtime-input-journal.ts#L10
[s-pending]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/control/remote-runtime-shared-control-state.ts#L56-L67
[s-snapshot]: https://github.com/stablyai/orca/blob/v1.4.319/src/renderer/src/runtime/hosted-terminals/snapshots/remote-terminal-snapshot-policy.ts
[s-onelink]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/ipc/runtime-environments/connections/runtime-environment-one-link.ts#L14-L36
[s-routing]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/ipc/runtime-environments/requests/runtime-environment-support-routing.ts#L53-L79
[s-mux]: https://github.com/stablyai/orca/blob/v1.4.319/src/renderer/src/runtime/hosted-terminals/streams/registry/remote-runtime-terminal-multiplexer-registry.ts
[s-cached]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/ipc/runtime-environments/requests/runtime-environment-usage-response.ts#L16-L18
[s-idle]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/requests/remote-runtime-request-connection.ts#L38
[s-cli-ws]: https://github.com/stablyai/orca/blob/v1.4.319/src/cli/runtime/connection/websocket-transport.ts
[s-static]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/transports/websocket/static-web-client-handler.ts
[s-auth]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/control/remote-runtime-direct-authenticated-channel.ts
[s-link]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/methods/terminal/terminal-multiplex-link-estimate.ts#L4
[s-gzip]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/e2ee/paired-e2ee-compressed-frame.ts
[s-datadir]: https://github.com/stablyai/orca/blob/v1.4.319/src/cli/runtime/profile/metadata.ts#L74-L101
