# WhaleBridge 鲸桥

[English](README.en.md)（英文文档在 [docs/en/](docs/en/)）

鲸桥是一个通用、轻量、跨平台的安全隧道。你在一台电脑上装一个叫 `whale` 的小程序，它主动向外连到中继，把你点名的服务接出去：SSH、网页应用、HTTP 接口、WebSocket 应用、NAS 管理页、远程桌面，或者任何 TCP、UDP 服务。不需要公网 IP，不用在路由器上开端口。你自己的两台电脑之间打得通时，数据直接走，不绕中继。

谁能连由你决定。默认只有你自己账号里的其他设备。也可以放宽：网页让你自己在任何浏览器里登录后打开，WebSocket 应用让拿到地址的人连。要让所有人都能访问，必须由你明确打开。

> **当前版本 0.7.0。** 装好就能用官方门户 [whalebridge.dev](https://whalebridge.dev)，用 GitHub 账号登录；也可以[自己搭一个](docs/self-hosting.md)。哪些还没有在真实环境里验证过，写在[发布说明](RELEASE.md#已知限制与尚未验证)里。0.2.0 的用法完全不同，从旧版本过来请先看[迁移说明](docs/migration.md)。

## 60 秒示例：从别处 SSH 到家里的电脑

**家里的电脑**（这里叫 mini），[装好 `whale`](#安装) 之后：

```console
$ whale login
已为你打开浏览器，请用 GitHub 登录并确认这台电脑。没有弹出的话，手动打开：

  https://bridge.example.com/link?code=ABCD-EFGH

验证码  ABCD-EFGH
等待确认…（Ctrl-C 取消）
已确认，账号 alice。

$ whale service add ssh
已接出服务 ssh（tcp，私有（同账号设备用 whale connect））→ 127.0.0.1:22
在另一台登录了同一账号的设备上：
  ssh -o ProxyCommand='whale connect mini/ssh --stdio' 用户名@mini
```

**另一台电脑**，同样装好 `whale` 并登录同一个账号：

```console
$ whale login
$ ssh -o ProxyCommand='whale connect mini/ssh --stdio' alice@mini
```

不是 SSH 的服务，在本机开一个端口：

```console
$ whale connect mini/db --listen 127.0.0.1:15432
已接上 mini/db（tcp）。连接本机的 127.0.0.1:15432 就是连接它。Ctrl-C 结束。
端到端探测通过，21 ms。
```

更多用法：

```sh
whale service add web 3000                 # 网页应用
whale service add tcp 5432 --name db       # 任意 TCP
whale service add udp 27015 --name game    # 任意 UDP
whale service add nas 192.168.1.20:5000 --allow-lan
whale service templates                    # 全部模板
whale status                               # 现在怎么样
whale doctor                               # 哪里不通
```

（示例里的地址和设备名是虚构的。登录时终端还会显示状态和下一步，这里省略。）

## 工作原理

```mermaid
flowchart LR
  subgraph A[提供服务的设备]
    S[SSH · 网页 · 数据库 …] --- W[whale 后台服务]
  end
  subgraph R[鲸桥服务器]
    H[门户：账号与授权] --- M[中继：转发]
  end
  V1[同账号的设备<br/>whale connect] -->|TLS 1.3 双向证书| M
  V2[浏览器或应用] -->|HTTPS / WSS| M
  W -->|只出站 · TLS 1.3 双向证书| M
  V1 <-.->|打得通时直连 · QUIC| W
```

账号下有设备，设备下有服务。每个服务有固定的本机目标、协议和访问方式。目标只保存在设备上，访问者和服务器都不能让设备去连别的地方。

**直连。** `whale connect` 的两头是你自己的两台电脑。中继先核对双方的身份，再把各自的地址告诉对方，两边同时向对方发包，在各自的路由器上打出一条通路。打通了，这个服务的数据就不再经过中继：延迟只剩两台电脑之间的距离，也不占中继的流量。打不通，或者中继把这条通路收回（服务被暂停、设备被吊销），就照旧经中继，不用你做任何事。什么情况下打得通，见[使用指南](docs/guide.md#直连)。

## 访问方式

| 方式 | 谁能连 | 适用协议 | 中继能看到什么 |
|---|---|---|---|
| `private` | 你账号里的其他设备，可以再限定到某几台 | tcp、http、ws、udp | 转发的字节。应用自己加密的（SSH、HTTPS）看不懂，明文的看得到。直连时什么都不经过它 |
| `login` | 只有你自己：在任何浏览器里打开地址，用你的 GitHub 账号登录 | http | 网页请求和应答的明文，HTTPS 在这里终止 |
| `link` | 拿到地址的人，地址等同于密码 | ws | WebSocket 的内容，应用自己加密的除外 |
| `public` | 任何人，需要明确确认 | http | 同 `login` |

`login` 和 `public` 要求门户的运营者配置了网页域名，否则会被拒绝。官方门户 2026-12-27 起提供，地址形如 `https://<名字>-<随机串>.t.whalebridge.dev`；自建的门户要自己配置。UDP 服务只有 `private` 一种方式。

## 安全模型

- **默认拒绝。** 只接出你点名的服务，目标默认只能是本机；公开访问默认关闭，要在设备上明确确认。
- **每一段都是 TLS 1.3，设备与中继互相验证证书。** 设备只向外连接，私钥在本机生成，不离开设备。
- **不是端到端加密。** 中继转发字节，技术上能读到它们。需要中继也看不到时，用 SSH、HTTPS 这类自己加密的协议。直连时数据不经过中继，但两台电脑是凭门户签发的证书互相确认的，所以它同样不是防备门户运营者的办法。
- **放宽只能在设备上做。** 控制台和 API 密钥只能查看、改名、暂停、收紧、换地址和删除。
- **你需要信任中继的运营者。** 不想信任别人，就[自己搭一个](docs/self-hosting.md)。

完整的威胁模型和隐私说明见[安全模型](docs/security.md)，漏洞报告方式见 [SECURITY.md](SECURITY.md)。

## 安装

| 方式 | 命令 | 状态 |
|---|---|---|
| 安装脚本，macOS、Linux | `curl -fsSL https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.sh \| sh` | 可用，核对发布签名 |
| 从门户安装，macOS、Linux | `curl -fsSL https://whalebridge.dev/install.sh \| sh` | 可用。自建的门户换成它的地址 |
| Homebrew | `brew install birditch/tap/whalebridge` | 可用 |
| Debian、Ubuntu 安装包 | 从 [Releases](https://github.com/Birditch/WhaleBridge/releases) 下载，`sudo apt-get install ./whalebridge_0.7.0_amd64.deb` | 可用 |
| Fedora、RHEL 系安装包 | 从 Releases 下载，`sudo dnf install ./whalebridge-0.7.0-1.x86_64.rpm` | 可用 |
| APT、YUM 软件源 | [添加软件源并安装](docs/guide.md#aptyum-软件源) | 可用 |
| Windows 安装脚本（PowerShell） | `irm https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.ps1 \| iex` | 实验性 |
| Windows MSI | 从 Releases 下载 `whalebridge-0.7.0-x64.msi`、`-arm64.msi` | 实验性：未签名；只在 GitHub 的 Windows 机器上装过 |
| Scoop | [添加 bucket 并安装](docs/guide.md#homebrewscoop) | 实验性 |
| 从源码构建 | `go build -o whale ./cmd/whale` | 可用 |

从源码构建需要 Go，版本见 `go.mod`：

```sh
go build -o whale ./cmd/whale && ./whale version
```

这样得到的程序命令行齐全，日常使用足够。门户的网页是另外构建的（Next.js，需要 Node.js）：只有要自己运行门户时才用得上，那时改用 `./scripts/build.sh`，见[开发文档](docs/development.md#构建)。

各种方式的细节见[使用指南](docs/guide.md#安装)。

## 平台支持

| 平台 | 程序 | 后台服务 | 验证情况 |
|---|---|---|---|
| macOS arm64 | 能编译 | 登录项（用户级） | 自动化测试在这个平台上运行过；测试里的 launchd 是替身 |
| macOS amd64 | 能编译 | 同上 | 只交叉编译 |
| Linux amd64 | 能编译 | systemd 用户服务；deb、rpm 另有系统服务 | CI 在这个平台上运行全部测试，并作为门槛；系统服务的权限切换在 Debian 12 容器里实测过 |
| Linux arm64 | 能编译 | 同上 | CI 在这个平台上演练安装包；全部测试只在开发用的电脑上的容器里跑过，不在 CI 里 |
| Windows amd64 | 能编译 | 系统服务，**实验性** | CI 在 Windows Server 上跑全部测试，并真实地登记、运行、卸载一次服务；没有在个人的 Windows 电脑上用过 |
| Windows arm64 | 能编译 | 同上 | 只交叉编译 |

访问 `login`、`link` 和 `public` 的一方不需要安装任何东西。

## 功能状态

| 功能 | 状态 |
|---|---|
| 一个账号多台设备、一台设备多个服务 | 已完成 |
| TCP、HTTP、WebSocket 服务，`private`、`link` 访问 | 已完成 |
| `login`、`public` 网页访问 | 已完成，需要门户配置域名 |
| 按设备限定访问、暂停、换地址、吊销 | 已完成 |
| 断线自动重连、网络切换后恢复 | 已完成 |
| 端到端探测、逐层诊断、JSON 输出和日志 | 已完成 |
| 签名校验的自动更新，失败自动换回 | 已完成，还没有对真实的正式版本运行过 |
| 每月流量额度、限速、操作记录 | 已完成 |
| 自建门户与中继 | 已完成 |
| 从 0.3 的数据库和本机状态迁移 | 已完成，用构造的数据验证 |
| Windows 后台服务和 MSI | 实验性 |
| Orca 的真实配对 | 实验性，未验证 |
| UDP 服务，`private` 访问 | 已完成（0.5.0） |
| 两台电脑之间直连（NAT 穿透），打不通时经中继 | 实验性（0.5.0）：只在容器搭的实验环境里验证过，没有在真实的家用网络上测过 |
| 一个门户多个中继 | 计划中 |
| 到中继的连接改用 QUIC | 计划中（直连已经用 QUIC） |
| 虚拟网卡 | 计划中 |
| 图形界面客户端 | 计划中 |

“已完成”指有代码、有自动化测试。测试用的是模拟的服务；真实的应用只验证过 OpenSSH、nginx 和 PostgreSQL 的私有访问（[记录](docs/results/v0.4.0/apps/README.md)），其余没有逐个验证。取舍的依据见[路线图](docs/roadmap.md)。

## 文档

| 文档 | 内容 |
|---|---|
| [使用指南](docs/guide.md) | 安装、登录、接出和访问服务、后台服务、更新、卸载。简写版在官网的[使用方法](https://whalebridge.dev/guide)页，命令可以一键复制（0.7.0 之后的门户才有这一页） |
| [命令行参考](docs/cli.md) | 每条命令的选项、输出、退出码和环境变量 |
| [故障排查](docs/troubleshooting.md) | 按现象查原因 |
| [从旧版本迁移](docs/migration.md) | 从 0.3 或 0.2 升级，怎样退回 |
| [Orca 模板](docs/orca-integration.md) | 用鲸桥连接 Orca 时要知道的事 |
| [安全模型](docs/security.md) | 信任关系、威胁与对策、隐私 |
| [架构](docs/architecture.md) | 组成和数据通路 |
| [配置参考](docs/configuration.md) | 配置文件的每一个键 |
| [自建](docs/self-hosting.md) · [运维](docs/operations.md) | 部署、备份、升级自己的门户 |
| [性能](docs/performance.md) | 延迟、吞吐和弱网恢复的测量 |
| [路线图](docs/roadmap.md) | 已完成与未实现的方向 |
| [开发](docs/development.md) · [发布](docs/releasing.md) | 构建、测试、打包和各分发渠道 |
| [0.4 改造说明](docs/productization.md) | 写给审查者：这一轮改了什么、没做什么、哪些决定等所有者确认 |
| [0.4 的真机验收清单](docs/acceptance-0.4.md) | 在两台 Mac 上从安装到卸载逐步核对。是清单，还没有人照着做过 |
| [变更记录](CHANGELOG.md) | 各版本的变化 |
| [离线安装包](SETUP.md) | 完整包的校验、演练和不带门户的部署 |

获取帮助见 [SUPPORT.md](SUPPORT.md)，参与贡献见 [CONTRIBUTING.md](CONTRIBUTING.md)。

许可证见 [LICENSE](LICENSE)，第三方组件见 [NOTICE](NOTICE)。
