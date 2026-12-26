# Orca 模板

鲸桥是通用的隧道，Orca 只是它的模板之一。通用的安装、登录和管理见[使用指南](guide.md)，这里只讲 Orca 特有的部分：怎样接上，Orca 自己实际支持什么，断线后各部分由谁恢复。出了问题见[故障排查](troubleshooting.md)。

本文只用两个说法：**被连接的电脑**是装着 Orca、用 `whale` 接出它的那台；**连接的设备**是另一台电脑或手机。

> **未验证：** 用鲸桥的地址添加服务器、连接、断线重连和手机扫码，都没有用真实的 Orca 完整走通过。

## 这个模板做什么

```sh
whale up orca         # 登录，并把本机 6768 端口上的 Orca 接出去
whale pair            # 让 Orca 生成访问链接，给另一台电脑
whale pair --mobile   # 生成二维码，给手机
```

- `whale up orca` 等于 `whale login` 之后运行 `whale service add orca`。`orca` 模板的默认值是：`ws` 协议、`link` 方式、目标 `127.0.0.1:6768`。对中继来说，它和别的 WebSocket 服务没有区别。
- Orca 用别的端口：`whale service add orca 7000`；已经接出的，`whale service update orca --target 7000`。
- `whale pair` 是唯一为 Orca 写的命令。它取出这个服务的地址，交给 Orca 自己的 `orca pair --address`。前提是已经登录、`orca` 服务没有暂停、访问方式是 `link`，并且 Orca 正在运行。它不改动鲸桥的后台服务，也不读取 Orca 的配置、链接和密钥。
- **`whale pair` 会改变 Orca 的状态**：在 Orca 里留下一条配对记录，还可能扩大 Orca 的监听范围。不要拿它做试验，也不要放进脚本。

程序里与 Orca 有关的代码只有 `internal/orca` 这个包（只有命令行引用它）和 `internal/templates` 里的一项。

## 先看结论

- **接法。** `whale pair` 把 `orca` 服务的地址（`wss://<门户>/t/<密钥>`）交给 Orca，由 Orca 生成访问链接。连接的设备在自己的 Orca 里粘贴链接即可，不安装鲸桥。这套流程依据 Orca 的帮助、文档和源码整理，**没有完整验证过**。
- **生成链接会影响被连接的电脑。** 监听地址没有固定的 Orca，会从只听本机改为监听所有网络接口，并短暂断开已有客户端。
- **旧条目会被覆盖。** 同一台服务器在连接的设备的 Orca 里只有一个条目，再次添加会换掉旧地址。
- **公开地址是新的边界。** 拿到地址的人可以向这台电脑的 Orca 发起连接，之后还要过 Orca 自己的令牌和加密。地址就写在访问链接里，所以链接更要当密码保管。见[和早先结论的对照](#和早先结论的对照)。
- **断线后。** Orca 会自动重连，被连接的电脑上的终端和智能体在断线期间继续运行。官方文档没有写重连节奏，本文的秒数都来自源码。
- **性能重点。** Orca 以长连接为主，键入和回显走一条终端长连接。鲸桥先保证长连接的稳定延迟，再优化建立连接的速度。测量数据见[性能对照](performance.md)。
- **两端都装程序的接法**要求连接的一方也出示证书，更严，但手机用不了。见[高级用法：本机回环入口](#高级用法本机回环入口)。
- 本文说的“公开地址”就是这个服务的 `link` 地址：不需要登录就能连，但只有拿到它的人才知道。

## 核对范围

| 项目 | 内容 |
|---|---|
| 核对日期 | 2026-12-23 |
| 本机版本 | Orca 1.4.319，macOS arm64 |
| 官方最新版本 | [1.4.321](https://github.com/stablyai/orca/releases/tag/v1.4.321)，核对当天发布。从 1.4.320 和 1.4.321 的更新标题里没有看到远程配对、传输或重连的变化，没有逐行比对代码 |
| 补充核对 | 2026-12-26，只看源码：`orca pair` 的 JSON 回答、浏览器链接、二维码的画法和两处地址列表。这几处在 `v1.4.323` 里和 `v1.4.319` 一样 |
| 没有做的操作 | 没有运行真实的配对、启动和服务器列表命令，没有连接 6768 端口，没有读取 Orca 的配置、日志和钥匙串 |

每条结论都标了出处，可靠程度不同。

| 标记 | 含义 |
|---|---|
| 帮助 | 本机 1.4.319 命令行的 `--help` 原文，收在文末[附录](#附录) |
| 文档 | orca.dev 官方文档 |
| 源码 | 官方仓库 [stablyai/orca](https://github.com/stablyai/orca/tree/v1.4.319) 的 `v1.4.319` 标签。这是实现细节，不是官方承诺，升级后可能变化，也没有与本机安装包逐一比对 |
| 推断 | 由以上事实推出，还没有验证 |

官方文档没有写的内容，直接注明“未找到官方说明”。鲸桥自己的行为取自本仓库的代码，不另外标注。

## 逐项结论

| 问题 | 已核实的事实 | 仍需真机确认 |
|---|---|---|
| 1. 自定义地址 | `orca serve` 用 `--bind <ip>` 指定监听地址，用 `--pairing-address <host>` 指定链接里通告的地址，端口默认 6768（[帮助][h-serve]）。已经在运行的 Orca 用 `orca pair --address <host>` 指定通告地址（[帮助][h-pair]）。带路径的 `wss://` 地址交给 `--address`，路径会留在链接里（[源码][s-url]） | 无 |
| 2. WS 和 WSS | 客户端只接受 `ws://` 和 `wss://`，地址可以带端口和路径（[源码][s-url]）。帮助里有 `wss://` 示例（[帮助][h-serve]）。Orca 服务端自己不提供 TLS，WSS 要由前面的代理处理（[源码][s-ws]） | 具体域名、端口和证书链是否被接受 |
| 3. 反向代理和隧道 | 文档支持 SSH 隧道和反向代理，要求服务端只监听本机地址，并要求不要把 Orca 端口直接转发到公网（[文档][d-remote]）。Host、路径、Upgrade 和超时：未找到官方说明 | 经过门户和反向代理时的实际表现 |
| 4. 添加服务器 | 桌面端在 **Settings → Remote Orca Servers → Add server** 粘贴访问链接（[文档][d-remote]）。链接是回环地址时必须勾选隧道选项（[源码][s-form]）。命令行是 `orca environment add --name <name> --pairing-code <code>`（[帮助][h-env-add]） | 添加公开地址的链接时界面的实际表现 |
| 5. 配对 | 命令是 `orca pair [--mobile [--relay]] [--address <host>] [--grant-desktop-control] [--rotate] [--json]`（[帮助][h-pair]）。`--allow-public` 是 `serve` 的选项，`pair` 没有这个选项（[帮助][h-serve]）。链接里有地址、访问令牌和服务器公钥（[源码][s-offer]），要当密码保管（[文档][d-remote]） | 真实的回答和源码所写是否一致 |
| 6. 命令行能做什么 | 生成、列出和撤销配对，增加、查看和删除服务器条目，启动服务端，都有命令。勾选隧道、连接、断开、设为默认服务器，只在桌面界面里找到。见[分工表](#命令行和桌面界面的分工) | 无 |
| 7. 已保存的服务器 | 再次添加同一台服务器会原地更新，名称和 ID 不变（[帮助][h-env-add]）。桌面界面没有编辑地址的入口（[源码][s-rowmenu]） | 现有条目保存的是哪个地址 |
| 8. 断线重连 | 客户端断开后智能体继续运行，重连后回到原来的工作区、标签和窗格（[文档][d-remote]）。重连节奏、心跳和未完成的请求：未找到官方说明，源码里的数值见[断线后的三层恢复](#断线后的三层恢复) | 经鲸桥断开后的实际恢复时间 |
| 9. 平台差异 | macOS 和 Windows 的命令叫 `orca`，Linux 叫 `orca-ide`（[文档][d-install]），开发版叫 `orca-dev`（[附录][h-skill]）。见[平台差异](#平台差异) | 无 |
| 10. 连接形态 | 未找到官方说明。源码显示每台服务器有一条控制长连接，每个窗口有一条终端长连接，其他连接按需建立。见[连接形态](#连接形态) | 真实会话中的连接数量 |

## 默认接法：公开地址

### 鲸桥在中间做什么

- 用 `orca` 模板接出的服务有一个公开地址 `wss://<门户>/t/<26 位密钥>`。它只接受 WebSocket 握手，其余请求一律回答 426。
- 门户核对地址里的密钥，再把握手交给那台电脑上的后台服务，后台服务连到本机的 Orca，默认是 6768 端口。
- 转给 Orca 的握手里，路径去掉了 `/t/<密钥>` 这一段，只剩它后面的部分。Cookie 和代理加上的请求头也被去掉，Host 仍然是门户的主机名。
- 握手之后鲸桥只转发字节，不解析、不缓存、不重放。
- 在 Orca 看来，这些连接都来自本机。

### 为什么这样接得上

- `orca pair --address` 的通告地址可以是完整的 `ws(s)://` 地址（[源码][s-endpoint]）。帮助里只写了主机名或 IP（[帮助][h-pair]）。
- 客户端接受 `wss://`，地址可以带端口和路径（[源码][s-url]）。`wss://` 地址不带端口时按 443 处理（[源码][s-endpoint]）。
- Orca 服务端不限定路径，不检查 Host 和 Origin（[源码][s-ws]）。所以门户去掉路径前缀、保留自己的主机名来转发，按源码不会被拒绝。这一句是推断。
- Orca 的客户端在连接时没有客户端证书、自定义请求头或私有 CA 的设置（[源码][s-connect]）。所以公开地址不能要求客户端证书，准入只能放在地址本身；门户的 HTTPS 证书必须由公认的 CA 签发。
- Orca 服务端自己不提供 TLS（[源码][s-ws]）。加密由门户的 HTTPS 提供，里面还有 Orca 自己的端到端加密。
- 公开地址不是回环地址。只有回环地址的链接才要求勾选隧道选项（[源码][s-form]），所以添加时不应该出现这个选项。这一句是推断。

### 开始前先看监听范围

生成链接可能改变 Orca 的监听范围，所以先在被连接的电脑上查看现状。这条命令只读。

```sh
lsof -nP -iTCP:6768 -sTCP:LISTEN
```

系统命令，示意。

| 看到的监听地址 | 含义 | 生成链接之后 |
|---|---|---|
| `*:6768` | 已经在监听所有接口 | 监听范围不变。是否接受这个现状，要单独决定 |
| `127.0.0.1:6768`，由桌面应用启动 | 还没有对外开放过 | 改为监听所有接口，并短暂断开已有客户端 |
| `127.0.0.1:6768`，由 `orca serve --bind 127.0.0.1` 启动 | 监听地址已经固定 | 保持只听回环 |
| 没有结果 | Orca 没有运行，或者用了别的端口 | 先查清原因。端口不是 6768 时用 `whale service update orca --target 端口` |

依据是帮助原文：“The first network pairing makes a loopback-only Orca listen on every interface”，用 `--bind` 固定过地址的实例除外（[帮助][h-pair]）。源码里，通告地址写成回环地址也会触发这个改变（[源码][s-offer-req]），改变时会先停掉旧监听再重新打开（[源码][s-widen]）。此后只要有其他设备连接过，桌面应用重启后仍会监听所有接口（[源码][s-bindhost]）。

鲸桥从本机连接 Orca，并不需要 Orca 监听别的接口。监听范围扩大是 Orca 生成链接时自己的行为，局域网里的其他机器从此能连到它的端口，仍然要过 Orca 的令牌。不接受的话，先[把监听固定在回环](#把监听固定在回环可选)，再生成链接。

### 步骤

前提是被连接的电脑上 `whale status` 显示“已连上中继 …”，并且 `orca` 服务的状态是“可以访问”。隧道必须先通，因为连接的设备的 Orca 会先连上服务器验证，通过后才保存（[源码][s-replace]）。`whale pair` 对已经登记的电脑只查询状态，不启动也不安装后台服务：没有连上中继时它仍然生成链接，并提示要等什么之后链接才打得开。用 `whale stop` 停掉过的，先运行 `whale start`。

如果连接的设备已经添加过这台电脑，第 2 步会覆盖原来的条目，先看[再次添加会覆盖旧条目](#再次添加会覆盖旧条目)。

1. **被连接的电脑：生成链接。**

   ```sh
   whale pair
   ```

   它执行的是 `orca pair --address <公开地址> --json`。命令和参数名**已由本机帮助核实**；把带路径的 `wss://` 地址交给 `--address`，依据是[源码][s-endpoint]；之后在另一台设备上添加和连接，**没有验证过**。

   它显示一条 `orca://` 开头的链接，和粘贴到哪里。如果提醒“这条链接指向别的地址”，就不要用这条链接，它不经过鲸桥。各种情况下显示什么，见[whale pair 显示什么](#whale-pair-显示什么)。

   找不到 Orca 的命令行时，`whale pair` 改为显示界面里的步骤：打开 **Settings → Remote Orca Servers**，在 **This computer** 下点 **Share**，已有链接时按钮显示为 **Manage**。在 **Who will open the link** 里选 **Custom address（自定义地址）**，填入公开地址，点 **Create link**，复制 **Access link（访问链接）**。旁边的 **Browser link（浏览器链接）** 不要用，它经过鲸桥打不开，见[配对链接](#配对链接)。界面流程见[文档][d-remote]，自定义地址这个选项文档没有写，来自[源码][s-custom]。

2. **连接的设备：添加服务器。** 打开 **Settings → Remote Orca Servers → Add server**，粘贴链接，点添加。条目显示 **Disconnected** 时点 **Connect**（[文档][d-remote]）。

3. **连接的设备：核对。** 打开一个已知项目，确认终端、目录和账户都在被连接的电脑上。

### 再次添加会覆盖旧条目

Orca 按服务器公钥识别同一台服务器（[源码][s-keymatch]）。再次添加时，旧条目的地址和令牌会被原地换掉，因此没有“旧条目”可以切回去。要回到旧地址，需要在被连接的电脑上再生成一条通告旧地址的链接，在连接的设备上重新添加一次。

从别的接法（局域网、Tailscale、两端都装程序的入口）换到公开地址之前，先做两件事：

- 在连接的设备的 Orca 服务器列表里记下现在的地址。每一行都直接显示主机和端口（[源码][s-row-address]）。
- 确认到时仍能操作被连接的电脑上的 Orca。

更换地址（`whale service address orca --renew`，或在控制台里）以后也是这个流程：重新运行 `whale pair`，在每台设备上重新添加，条目被原地更新。

### 手机

`whale pair --mobile` 执行的是 `orca pair --mobile --address <公开地址> --json`。二维码由 Orca 生成，`whale` 原样显示，下面附上同一条链接，扫不了时可以粘贴。

帮助原文说，手机配对默认只在局域网或同一个 tailnet 内可用，除非加上 `--relay`；Orca 只听回环时，手机只能经 `--relay`，或者一个能转发到它的 `--address` 配对（[帮助][h-pair]）。公开地址属于后一种。手机经公开地址能否配对和连接，**没有验证**。

`--relay` 是 Orca 官方的中继，需要这台电脑的 Orca 登录官方账号（[帮助][h-pair]），与鲸桥无关。

### Orca 的地址列表里不会自己出现鲸桥的地址

Orca 有两处让你选地址：**Share** 窗口，和手机配对的窗口。列表里只有这台电脑的网络接口（[源码][s-nics]）和你自己在 Orca 里加过的地址（[源码][s-custom-saved]）。Orca 没有给别的程序留下往里面加地址的办法：命令、环境变量、链接格式和插件里都没有找到。所以鲸桥做不到让自己的地址自动出现在那里。

可以这样做：

- **用 `whale pair` 或 `whale pair --mobile`。** 地址由它直接交给 Orca，不经过这两个列表。
- **想在 Orca 的界面里操作，就自己填一次。** 地址从 `whale status` 复制。在 **Share** 窗口里选 **Custom address（自定义地址）**；手机配对选 **配对手机 → 添加自定义地址…**。

手机配对的窗口会记住填过的地址，以后可以直接选（设置项 `mobilePairingCustomAddresses`，[源码][s-custom-saved]）。Share 窗口只在 Orca 开着的时候记得，Orca 重启之后要重新填（[源码][s-share-cache]）。鲸桥的地址换过以后，两处都要填新的。

### 把监听固定在回环（可选）

要让 Orca 始终只听本机，官方支持的方式是改用 `orca serve`，并用 `--bind 127.0.0.1` 固定监听地址。它可以装成后台服务。下面的命令只打印将要安装的服务文件，不会安装。

```sh
orca serve service install --port 6768 --bind 127.0.0.1 --dry-run
```

这是[帮助][h-service-install]里的示例原文，**已由本机帮助核实，未在真实实例上运行**。

正式安装会改变这台电脑运行 Orca 的方式。文档要求同一时间只用一种运行方式：桌面应用已经在共享这台电脑时，不要再为同一套配置启动 `orca serve`（[文档][d-remote]）。换过去以后，现有终端和会话能否延续，未核实。

### 和早先结论的对照

本文早先的版本推荐两端都装程序、让 Orca 只连本机的回环入口，并给“改用 WSS 直连”列了五个条件。公开地址就是 WSS 直连。下面逐条对照，如实写明现状。

| 早先的条件 | 公开地址的现状 |
|---|---|
| 1. 网络层能挡住未授权的设备 | **做法不同。** 没有网络层的设备认证。门户核对地址里的 130 位随机密钥，核对不过的请求到不了这台电脑，同一来源反复试错会被限流。Orca 的客户端不能出示证书，也不能带自定义请求头（[源码][s-connect]），所以准入只能放在地址里 |
| 2. 网关使用公认 CA 签发的完整证书链 | **要求不变。** 门户的 HTTPS 证书必须由公认的 CA 签发。私有 CA 即使加进系统钥匙串，也不能假定 Orca 会接受：源码里读取系统证书的只有服务端自己发出的 HTTPS 请求（[源码][s-ca]） |
| 3. 网关支持 WebSocket Upgrade，空闲超时明显大于 15 秒 | **按设计满足，未实测。** 门户只接受升级请求并原样转发；仓库里的反向代理模板给这条路径的读写超时是 1 小时。Orca 两端每 10 到 15 秒发一次心跳（[源码][s-liveness]） |
| 4. Orca 固定监听回环，只有网关能访问 | **取决于 Orca 的运行方式。** 鲸桥从本机连 Orca，不需要它监听别的接口。但生成链接本身可能让桌面应用改为监听所有接口，见[开始前先看监听范围](#开始前先看监听范围) |
| 5. 已经用真实配对测过添加、断线重连、长时间空闲和大量输出 | **没有做到。** 公开地址的转发在仓库的自动化测试里用模拟的服务测过，没有用真实的 Orca 配对测过 |

这条路换来了什么、让出了什么：

- **换来的。** 连接的设备什么都不用装，手机也可以用同一种办法。
- **让出的。** 两端都装程序时，连接的一方要出示证书，光有 Orca 的访问链接连不上。公开地址下，访问链接里同时有地址和 Orca 的令牌，拿到一条还能用的链接就够了。Orca 的文档要求不要把 Orca 端口直接转发到公网，建议使用 Tailscale、WireGuard、可信局域网、SSH 转发或带认证的隧道（[文档][d-remote]）。公开地址的认证只有地址里的密钥这一层。它是否满足你的要求，请自己判断。
- **补救手段。** 怀疑地址或链接泄露时，用 `whale service address orca --renew` 更换地址，旧地址立即失效；再在被连接的电脑上用 `orca pair devices` 和 `orca pair revoke <id>` 撤销 Orca 一侧的授权（[帮助][h-revoke]）。链接用过以后还能不能再用，见[配对链接](#配对链接)，不要假定它只能用一次。
- **要更严的准入。** 用下一节的接法。

## 高级用法：本机回环入口

两台电脑都安装 `whale` 并登录同一个账号，发起访问的电脑在本机得到一个回环端口，Orca 只连这个端口。连接的一方要出示鲸桥的证书，光有 Orca 的访问链接连不上。代价是两端都要安装，手机用不了。

被访问的电脑上，把服务改为私有。它的公开地址随之永久作废：

```sh
whale service update orca --mode private
```

发起访问的电脑上，打开入口并保持运行：

```sh
whale connect 设备名/orca --listen 127.0.0.1:17681
```

改为私有以后 `whale pair` 不能再用，链接要按下面的步骤手动生成。

下面假定 `whale connect` 已经提示“端到端探测通过”。不用门户、自己签发证书的部署也能提供同样的入口，见[完整包说明](../SETUP.md#不带门户的部署)。

### 依据

- 由鲸桥在两端用 mTLS 完成身份认证和授权，Orca 只需要连接本机地址。Orca 的客户端没有客户端证书、自定义请求头或私有 CA 的设置（[源码][s-connect]）。
- 通告域名或公网 IP 时，`orca serve` 会接受来自公网的连接，除非加上 `--refuse-public`（[帮助][h-serve]）。通告回环地址没有这个问题。
- 通告回环地址是官方给隧道场景的写法，文档的示例是 `orca-ide serve --bind 127.0.0.1 --pairing-address 127.0.0.1`（[文档][d-remote]）。

### 步骤

这套流程同样依据帮助、文档和源码整理，没有做过真实配对。先看[开始前先看监听范围](#开始前先看监听范围)和[再次添加会覆盖旧条目](#再次添加会覆盖旧条目)。

1. **被访问的电脑：生成链接。** 下面两种方法选一种。

   - **桌面界面。** 打开 **Settings → Remote Orca Servers**，在 **This computer** 下点 **Share**。在 **Who will open the link** 里选 **Custom address（自定义地址）**，填入 `127.0.0.1:17681`，点 **Create link**，复制 **Access link**。
   - **终端。** 命令和参数名**已由本机帮助核实**，带协议和端口的写法由[源码][s-endpoint]核实。整条命令是**示意，未在真实实例上运行**。

     ```sh
     orca pair --address ws://127.0.0.1:17681
     ```

     输出末尾应有一行 `The client will connect to ws://127.0.0.1:17681.`（[源码][s-pair-out]）。地址不对就不要使用这条链接。

2. **发起访问的电脑：添加服务器。** 打开 **Settings → Remote Orca Servers → Add server**，把链接粘贴到 **Access link**。界面会提示 **This link points back to this device（此链接指向此设备）**，这是正常现象。勾选 **I reach this address through an SSH tunnel（我通过 SSH 隧道访问此地址）**，再点 **Add via tunnel（通过隧道添加）**（[源码][s-form]）。不勾选时按钮不可用。条目显示 **Disconnected** 时点 **Connect**（[文档][d-remote]）。

3. **发起访问的电脑：核对。** 打开一个已知项目，确认终端、目录和账户都在被访问的电脑上。

勾选项写的是 SSH，但在源码里它只做两件事：放行回环地址，并给条目加一个标记。没有配置 SSH 的条目不会让 Orca 自己去建 SSH 隧道（[源码][s-tunnel]），所以鲸桥可以使用这个选项。这一点还要在真机上确认。

**不要省略端口。** 只写 `--address 127.0.0.1` 时，链接会指向 `ws://127.0.0.1:6768`，发起访问的电脑的 Orca 很可能连到它自己的 Orca。

### 可能不用重新配对的做法

这一节是推断，还没有验证。

如果现有条目保存的本来就是发起访问的电脑上的一个回环地址，可以停掉原来在那个地址上监听的入口，让鲸桥在同一个地址和端口上监听。Orca 看到的地址、令牌和服务器公钥都没有变化，所以不需要新链接，被访问的电脑上 Orca 的监听范围也不会改变。回退时把原来的入口换回来即可。

如果保存的是一个公网地址，这个做法不适用。

## 断线后的三层恢复

断线以后有三件事分别恢复，由不同的程序负责。前一层恢复了，不代表后一层也恢复了。

| 层 | 由谁负责 | 断线后做什么 | 在哪里观察 | 不能承诺什么 |
|---|---|---|---|---|
| 1. 鲸桥隧道 | 被连接的电脑上的后台服务，以及服务器 | 重新连上服务器，补齐空闲通道 | 被连接的电脑上的 `whale status`，控制台里的状态和“端到端检查”。自建中继另有管理页 | 已经断开的 TCP 连接无法续接。隧道恢复时，Orca 可能还在等下一次重试 |
| 2. WebSocket 连接 | 连接的设备上的 Orca | 建立新连接，重新认证，恢复订阅，重新接上终端 | 服务器行的 Reconnecting 和 Connected，终端里的 “Reconnecting to …” 提示 | 官方没有承诺恢复时间。断线时未完成的普通请求会失败，不会自动重发 |
| 3. 原有会话 | 被连接的电脑上的 Orca 和它的终端守护进程 | 终端和智能体继续运行 | 直接在被连接的电脑上看，或重连后在连接的设备上看 | 被连接的电脑必须保持唤醒和联网（[文档][d-remote]）。主机重启、守护进程崩溃或选择 **Quit Completely** 会结束会话（[文档][d-restore]）。连上了也不代表任务已经成功 |

被连接的电脑离线超过 30 秒时，公开地址对新的连接立即回答“不在线”（HTTP 503），不让它空等。Orca 收到这个回答以后怎样表现没有核实。按下面的重连节奏，它应当把这当成一次失败的连接，继续重试。这一句是推断。

### Orca 的重连节奏

未找到官方说明。下面的数值来自 1.4.319 源码，升级后要重新核对。

| 情形 | 行为 | 出处 |
|---|---|---|
| 连接被明确关闭 | 马上开始重连 | [源码][s-backoff] |
| 连接静默中断，没有收到关闭 | 客户端每 10 秒探测一次，大约 30 到 40 秒后判定断开。服务端每 15 秒探测一次，连续 3 次没有回应就断开，大约 45 到 60 秒 | [客户端][s-liveness]、[服务端][s-ws]、[次数][s-server-hb] |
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

鲸桥不缓存、不重放 Orca 的数据。任务状态不明时，先在被连接的电脑上确认，再决定要不要重做。

## 连接形态

未找到官方说明。1.4.319 源码显示，直接配对的服务器没有启用单连接复用（[源码][s-onelink]），会同时使用下面几类 WebSocket 连接。

| 连接 | 数量 | 保持多久 | 用途 |
|---|---|---|---|
| 控制连接 | 每台服务器 1 条 | 长连接 | 大部分请求，以及标签页、文件变化、通知和账户等订阅（[源码][s-routing]） |
| 终端连接 | 每个窗口、每台服务器 1 条 | 有远程终端打开时一直保持 | 所有远程终端的输出、键入和回显（[源码][s-mux]） |
| 请求连接 | 每台服务器最多 1 条 | 空闲 60 秒后关闭 | 聊天输入框发送、控制键，以及终端连接不可用时的键入（[用途][s-cached]、[空闲时间][s-idle]） |
| 专用流 | 每项功能 1 条 | 功能打开期间 | 远程浏览器画面等（[源码][s-routing]） |
| 一次性连接 | 每次 1 条 | 用完即关 | 连接就绪前的[状态探测][s-routing]、添加服务器时的[验证][s-replace]、命令行的[每条远程命令][s-cli-ws] |

没有找到桌面端对配对地址发普通 HTTP 请求的代码。服务端的 HTTP 页面只给浏览器客户端使用（[源码][s-static]）。公开地址只接受 WebSocket 握手，与此相符。

每条新连接在 TCP 建立以后，还要完成 WebSocket 升级、加密握手和令牌认证，一共 3 个往返，第 4 个往返才拿到第一个回复（[源码][s-auth]）。经公开地址时，前面还有一次到门户的 TLS 握手。

被连接的电脑上项目的开发端口，可以用 Orca 的 **Ports** 面板转发到连接的设备（[文档][d-ssh]），不必为它们另开鲸桥隧道。

### 对鲸桥的含义

这一节是推断，用来决定优化的先后顺序。

1. **先保证长连接的稳定延迟。** 键入和回显都在终端连接上。不要为了凑大包而推迟发送，小数据要立即转发。Orca 服务端自己也关闭了 Nagle 算法（[源码][s-ws]）。
2. **其次优化建立连接的速度。** 它影响打开应用、断线恢复、闲置一分钟后的聊天发送和命令行。一次恢复会同时重建好几条连接，预热的通道要够用。
3. **确认隧道断开后，立即关闭受影响的连接。** 这样 Orca 会在大约 250 毫秒后开始重连。否则它要等自己的探测超时，也就是 30 到 40 秒。鲸桥现在这样做：被连接的电脑重新连上中继时，立即复核它之前的流，约 5 秒内仍没有应答的就断开；平时则断开对端长时间不应答的流（默认 30 秒）。见[架构文档](architecture.md#失联的流怎样发现)。
4. **等候时间不要超过 Orca 的握手超时。** Orca 连上以后 12 秒收不到回应就放弃（[源码][s-connect]）。鲸桥等一条可用通道的总预算是 `wait`，默认也是 12 秒，到时就明确回答或关闭连接，不让对方空等（[配置参考](configuration.md)）。电脑离线超过 30 秒时不再等，立即回答不在线。两个 12 秒一样大：等到最后一刻才通的连接，Orca 多半已经放弃了。在这之内等一等，是否比立即拒绝恢复得更快，需要实测。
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

公开地址是完整的 `wss://` 地址，不带端口，按 443 处理。回环入口的端口必须写出来，见[高级用法](#高级用法本机回环入口)。

桌面应用和 `serve` 的默认行为不同：桌面应用在给其他设备配对之前只听 `127.0.0.1`，`serve` 默认监听所有接口（[监听规则][s-bindhost]、[启动参数][s-launch]）。

### 传输和加密

- 客户端连接时没有设置代理，不使用 `HTTP_PROXY`（[源码][s-connect]）。
- 服务端是明文的 HTTP 和 WebSocket，不限定路径，不检查 Host 和 Origin。最多 128 条 WebSocket 连接、256 条 TCP 连接，10 秒内没有完成认证的连接会被断开（[源码][s-ws]）。
- WebSocket 里面另有一层端到端加密，客户端会核对服务器公钥。鲸桥看不到内容。官方说明这层加密“does not conceal all service metadata”，也就是不会隐藏全部元数据（[文档][d-telemetry]）。
- 经过鲸桥的连接，在被连接的电脑的 Orca 看来都来自本机。Orca 自己的来源地址过滤分辨不出连接的设备。准入靠的是公开地址里的密钥，两端都装程序时是两端的证书，此外还有 Orca 的令牌。

### `orca pair` 的选项

| 选项 | 作用 | 建议 |
|---|---|---|
| `--address <host>` | 链接里通告的地址 | `whale pair` 会填上公开地址，并核对 Orca 回答的地址是不是它 |
| `--rotate` | 换一条新链接，还没使用的旧链接作废。已经配对的客户端不受影响（[帮助][h-pair]） | 平时不需要。怀疑未使用的链接外泄时应该用：`whale pair -- --rotate` |
| `--mobile`、`--relay` | 给手机生成配对，`--relay` 经官方中继连接（[帮助][h-pair]） | `whale pair --mobile` 会带上 `--mobile`。`--relay` 与鲸桥无关 |
| `--grant-desktop-control` | 允许 Orca 替配对的客户端操作这台机器的桌面（[帮助][h-pair]） | 不需要就不加 |
| `--json` | 机器可读的输出 | `whale pair` 自己会加上，再用中文说出结果。想要 Orca 的原文：`whale pair -- --json`。原文同样包含链接，不要写入日志 |

`--allow-public` 和 `--refuse-public` 只属于 `serve`，决定是否接受公网来源（[帮助][h-serve]）。源码里这层来源过滤只在 `serve` 模式启用，桌面应用监听所有接口时没有这层过滤，只靠令牌和加密（[源码][s-launch]）。

### 配对链接

- **内容。** 地址、访问令牌、服务器公钥、设备 ID 和权限范围（[源码][s-offer]）。
- **浏览器链接经过鲸桥打不开。** 有的 Orca 版本带着给浏览器用的页面，这时 `orca pair` 和 Share 窗口除了 `orca://` 链接，还会给出一条浏览器链接：把地址的 `wss://` 换成 `https://`，后面接上 `/web-index.html`（[源码][s-web-link]）。门户在 `/t/` 下面只接受 WebSocket 握手，网页请求一律回答 426，所以这条链接打不开。这是有意的：`/t/` 和门户是同一个网站，在那里显示别人电脑上的网页，那个网页就能冒用你在门户上的登录。`whale pair` 不显示它。在 Orca 里看到它时不要用，请用 `orca://` 开头的那一条。它同样带着配对信息，也要保密。
- **有效期。** 桌面界面生成的链接 1 小时后过期（[文档][d-mobile]）。`orca pair` 生成的链接没有过期时间（[源码][s-ttl]），没用上就要用 `--rotate` 换掉，或者撤销。
- **使用次数。** 源码里客户端第一次连上后会换成自己的令牌，原链接随后失效（[源码][s-ticket]）。官方提醒不要假定每条链接都只能用一次（[文档][d-mobile]），所以用过的链接也要保密。
- **撤销。** 桌面界面在 **Share this computer** 的 **Active links** 里点 **Revoke**，或者在被连接的电脑上运行 `orca pair devices` 查到 ID，再运行 `orca pair revoke <id>`。撤销会立即断开该设备，并撤销它创建的链接（[帮助][h-revoke]）。

### whale pair 显示什么

`whale pair` 让 Orca 用 JSON 回答，再自己说出结果。Orca 的回答只留在内存里，不写进文件和日志。

| 情况 | 显示什么 |
|---|---|
| `whale pair` | 粘贴到哪里，和单独一行的 `orca://` 链接。这条链接要粘贴，在电脑上点它不会有反应 |
| `whale pair --mobile` | Orca 画的二维码，用哪个应用扫，和同一条链接 |
| 链接指向的不是交给 Orca 的地址 | 链接照样显示，另外提醒它不经过鲸桥，并写出两个地址。只是大小写不同，或者省略了默认端口，不算不一样 |
| Orca 没有生成链接 | Orca 说的原因，以失败退出 |
| 旧版 Orca 不认识 `--json`，或者回答看不懂 | Orca 的原话，去掉浏览器链接那一段，并说明浏览器链接用不了。不会再运行一次 Orca，因为带着 `--rotate` 时那样会把刚生成的链接换掉 |
| `whale pair -- --json` | 标准输出上只有 Orca 的原文。里面的 `webClientUrl` 就是那条打不开的浏览器链接 |

JSON 回答的格式依据[源码][s-offer-json]，没有见过真实的回答。

### 命令行和桌面界面的分工

| 事情 | 命令行 | 桌面界面 |
|---|---|---|
| 让一台电脑充当服务器 | `orca serve`、`orca serve service install` | 打开应用并共享 |
| 生成访问链接 | `orca pair --address …`，`whale pair` 调用的就是它 | Share → Create link |
| 查看和撤销授权 | `orca pair devices`、`orca pair revoke <id>` | Active links → Revoke |
| 添加服务器 | `orca environment add` | Add server |
| 查看和删除服务器 | `orca environment list`、`show`、`rm` | 服务器列表和行菜单 |
| 对某台服务器运行命令 | 加 `--environment <名称或 ID>`，或设置 `ORCA_ENVIRONMENT`、`ORCA_PAIRING_CODE`（[帮助][h-top]） | 选中该服务器 |
| 声明经隧道访问回环地址 | 没有对应选项 | 勾选隧道选项 |
| 连接、断开、设为默认服务器 | 帮助里没有找到 | 服务器行菜单（[源码][s-rowmenu]） |

连接的设备推荐用桌面界面添加，不推荐 `orca environment add`：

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

`whale pair` 按这个顺序找 Orca 的命令行：环境变量 `WHALE_ORCA`；PATH 里的 `orca`，Linux 上是 `orca-ide`，并且绝不运行 `orca`；macOS 上再看 `/usr/local/bin/orca`。都找不到时，它改为显示界面里的步骤。

开发版在 `pnpm build:cli` 之后的命令叫 `orca-dev`，直接运行 `orca` 会连到已安装的正式版（[附录][h-skill]）。

两台电脑的 Orca 版本不必完全相同，但服务器行提示协议版本不兼容时，两边都要更新（[文档][d-remote]）。1.4.321 的[发布说明](https://github.com/stablyai/orca/releases/tag/v1.4.321)注明，Windows ARM64 版暂时停在 1.4.317。

## 风险和禁止事项

1. **不要把生成链接当成只读操作。** 它可能让 Orca 监听所有接口，见[开始前先看监听范围](#开始前先看监听范围)。`whale pair` 同样如此，因为它调用的就是 `orca pair`。它不改动的只是鲸桥自己的后台服务。
2. **不要泄露链接和地址。** 不放进聊天、工单、日志、命令历史和配置，不用脚本解码或改写。公开地址下，链接里同时有地址和 Orca 的令牌。
3. **不要使用 `--allow-public`，不要把 Orca 端口直接转发到公网**（[文档][d-remote]）。鲸桥不需要 Orca 接受公网来源，连接是从本机到达 Orca 的。
4. **不要同时运行两种服务端。** 桌面应用在共享时，不再启动 `orca serve`（[文档][d-remote]）。
5. **不要运行 `orca serve reset-identity`。** 它会更换服务器身份，并删除全部已配对设备（[帮助][h-reset]）。
6. **不要把旧授权当成已经失效。** 生成新链接不会撤销已经配对的客户端（[文档][d-remote]）。更换鲸桥的地址只是让旧地址连不上，Orca 里的授权记录还在。要不要撤销，核对后用 `orca pair revoke` 处理。
7. **不要把 `whale pair` 放进无人值守的脚本。** 鲸桥只在你运行 `whale pair` 时调用 Orca 的命令，其余命令不运行 Orca 的任何命令。`scripts/setup.py orca-check` 只读取 Orca 的帮助和随附说明。
8. **远程服务器仍是测试版功能。** 官方标为 Beta，要求放在自己控制的专用网络里（[文档][d-remote]）。升级 Orca 前后都要重新核对。

## 仍未核实

带路径的 `wss://` 地址交给 `orca pair --address` 以后，路径会不会留在链接里，已经从源码里弄清：会留下（[源码][s-url]）。下面这些还没有核实。

- `orca pair --json` 的真实回答是否和源码所写一致。
- 连接的设备添加公开地址的链接时，界面的实际表现。
- 经公开地址添加、断线重连、长时间空闲和大量输出是否都正常。
- 手机经公开地址能否配对和连接。
- Orca 收到门户的 503、502 这类回答时怎样表现、怎样重试。
- Linux 上的 `orca-ide` 和 Windows 上的 `orca`，经 `whale pair` 调用时的表现，包括二维码在 Windows 的控制台里能不能扫。
- 回环入口：勾选隧道选项后，经鲸桥添加、断线重连和长时间空闲是否都正常；能否不重新配对、直接换掉原来的入口。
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
[s-custom-saved]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/pairing/mobile-pairing-custom-address.ts
[s-share-cache]: https://github.com/stablyai/orca/blob/v1.4.319/src/renderer/src/components/settings/runtime-environments/pairing/runtime-pairing-link-state.ts#L57-L78
[s-nics]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/server/pairing/network/pairing-network-interfaces.ts
[s-tunnel]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/managed-server/lifecycle/orcad-managed-tunnel-manager.ts#L86-L96
[s-offer]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/pairing/mobile-relay-pairing-offer.ts
[s-offer-req]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/server/pairing/pairing-offer-requests.ts#L139-L151
[s-widen]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/server/runtime-rpc-network-exposure.ts#L17-L57
[s-bindhost]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/server/runtime-rpc-lifecycle.ts#L163-L176
[s-launch]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/startup/runtime-startup/main-process-runtime-launch.ts#L65-L86
[s-pair-out]: https://github.com/stablyai/orca/blob/v1.4.319/src/cli/server/pair.ts#L35-L60
[s-offer-json]: https://github.com/stablyai/orca/blob/v1.4.319/src/shared/remote-runtime/pairing/pairing-create-offer-contract.ts
[s-web-link]: https://github.com/stablyai/orca/blob/v1.4.319/src/main/runtime/rpc/server/runtime-rpc-pairing-types.ts#L169-L184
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
