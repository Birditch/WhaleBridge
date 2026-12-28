# 使用指南

本文从安装写到卸载，对应 `whale` 0.7。每条命令的全部选项见[命令行参考](cli.md)，出了问题见[故障排查](troubleshooting.md)。

> 0.2.0 的用法完全不同，不适用本文。从旧版本过来，先看[迁移说明](migration.md)。

几个词：

- **设备**：登录了 `whale` 的电脑。
- **服务**：设备上的一个程序入口，例如 22 端口的 SSH。你点名接出哪个，别人才能连哪个。
- **门户**：管理账号、设备和服务的网站，也提供控制台。官方门户的地址是 `https://whalebridge.dev`，也可以[自建](self-hosting.md)。
- **中继**：转发流量的服务器。现在它和门户在同一台机器上。

目录：[安装](#安装) · [登录](#登录) · [接出服务](#接出服务) · [选择访问方式](#选择访问方式) · [访问服务](#访问服务) · [管理设备和服务](#管理设备和服务) · [后台服务](#后台服务) · [检查状态](#检查状态) · [更新](#更新) · [退出登录与卸载](#退出登录与卸载) · [文件位置](#文件位置) · [隐私](#隐私)

## 安装

| 方式 | 平台 | 状态 |
|---|---|---|
| [从门户安装](#从门户安装) | macOS、Linux | 可用 |
| [从 GitHub 安装脚本或 Release 下载](#从-github-安装) | macOS、Linux | 可用 |
| [Homebrew](#homebrewscoop) | macOS、Linux | 可用 |
| [deb、rpm 安装包](#debrpm-安装包) | Linux | 可用 |
| [APT、YUM 软件源](#aptyum-软件源) | Linux | 可用 |
| [PowerShell 安装脚本](#windows) | Windows | 实验性 |
| [MSI 安装包](#windows) | Windows | 实验性：没有代码签名；只在 GitHub 的 Windows 机器上装过 |
| [Scoop](#homebrewscoop) | Windows | 实验性 |
| [从源码构建](#从源码构建) | 全部 | 可用 |

每个渠道验证到了哪一步见[发布手册](releasing.md#分发渠道)。

### 从源码构建

需要 Go，最低版本见 `go.mod`。检出源码后：

```sh
go build -o whale ./cmd/whale
./whale version          # 应当显示 WhaleBridge 0.7.0
mkdir -p ~/.local/bin && mv whale ~/.local/bin/whale
```

自己把 `~/.local/bin` 加进 `PATH`。

这样构建的程序不带门户的网页，登录、接出服务、访问别的设备都不受影响。网页只有运行门户的那台机器用得上，构建它另外需要 Node.js，见 [development.md](development.md#构建)。

### 从门户安装

```sh
curl -fsSL https://whalebridge.dev/install.sh | sh                 # 只安装
curl -fsSL https://whalebridge.dev/install.sh | sh -s -- login     # 安装后接着登录
```

自建的门户换成它的地址。脚本下载对应系统的程序，核对 SHA-256，装到 `~/.local/bin/whale`，不需要管理员权限。这个目录不在 `PATH` 里时，它在你的 shell 配置文件里加一小段带标记的设置，新开的终端里生效，卸载时会去掉。

`login`（或 `up`）后面可以接着写它的选项。从自建门户安装时，脚本会自动让 `whale` 登录到那个门户。

SHA-256 文件和程序来自同一个门户，它只能说明下载完整，不能说明程序是谁做的。

### 从 GitHub 安装

```sh
curl -fsSL https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.sh | sh
```

加 `-s -- --version v0.7.0` 指定版本。从 0.4.0 起，脚本还会用 `ssh-keygen` 核对发布签名；签名不对就不安装，本机没有合适的 `ssh-keygen` 时会明确说明只核对了 SHA-256。

安装脚本读取的环境变量：

| 变量 | 作用 |
|---|---|
| `WHALE_BIN` | 安装目录，默认 `~/.local/bin`。写在 `sh` 前面：`curl … \| WHALE_BIN=目录 sh` |
| `WHALE_NO_PATH` | 非空时不改 shell 配置文件 |
| `WHALE_VERSION`、`WHALE_RELEASES` | 只对从 GitHub 安装有效：指定版本；从发布页的镜像下载 |

### deb、rpm 安装包

从 [Releases](https://github.com/Birditch/WhaleBridge/releases) 下载对应架构的包。适合服务器：后台服务属于整台机器，开机就运行，以没有特权的 `whalebridge` 账户运行。

```sh
sudo apt-get install ./whalebridge_0.7.0_amd64.deb        # Debian、Ubuntu
sudo dnf install ./whalebridge-0.7.0-1.x86_64.rpm         # Fedora、RHEL 系
sudo whale --system login
```

安装本身不启用服务，登录时才启用。装好之后，带 `sudo` 的 `whale` 命令说的就是这台机器的服务，`--system` 可以省略；不带 `sudo` 说的是你自己的那一份，两份互不相干。这种安装由包管理器更新，`whale` 不会自己替换程序：装上新包之后，后台服务在空闲时自己换用新版本。

### APT、YUM 软件源

和上面是同样的安装包，以后随系统一起更新。

```sh
# Debian、Ubuntu
sudo install -d -m 0755 /etc/apt/keyrings
sudo curl -fsSL -o /etc/apt/keyrings/whalebridge.asc https://whalebridge.dev/packages/whalebridge/whalebridge.asc
sudo curl -fsSL -o /etc/apt/sources.list.d/whalebridge.list https://whalebridge.dev/packages/whalebridge/whalebridge.list
sudo apt-get update && sudo apt-get install whalebridge

# Fedora、RHEL 系
sudo curl -fsSL -o /etc/pki/rpm-gpg/RPM-GPG-KEY-whalebridge https://whalebridge.dev/packages/whalebridge/whalebridge.asc
sudo curl -fsSL -o /etc/yum.repos.d/whalebridge.repo https://whalebridge.dev/packages/whalebridge/whalebridge.repo
sudo dnf install whalebridge
```

软件源的公钥指纹是 `3693 89D3 D580 0B02 A34D 4267 0244 8534 EA84 5C7C`，用 `gpg --show-keys` 看下载到的那一份，`dnf` 第一次安装时也会显示它。装好之后同样是 `sudo whale --system login`。

### Homebrew、Scoop

```sh
brew install birditch/tap/whalebridge                                      # macOS、Linux
```

```powershell
scoop bucket add birditch https://github.com/Birditch/scoop-bucket         # Windows
scoop install birditch/whalebridge
```

### Windows

**实验性。** 下面这些在 GitHub 的 Windows Server 机器上真实地跑过，每次改动都会再跑一遍；没有在个人的 Windows 电脑上用过。arm64 版本只交叉编译过。

- 用安装脚本装到用户目录：`irm https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.ps1 | iex`。
- 也可以直接下载 `whalebridge-windows-amd64.exe`（或 `arm64`），用 `Get-FileHash -Algorithm SHA256` 对照 `SHA256SUMS`，改名为 `whale.exe`。
- **普通终端**：`whale login` 能登录，但没有自动的后台服务，要自己让 `whale daemon` 一直运行。这时也不会自动更新，因为换上新版本以后没有谁把它重新启动：运行 `whale update`，再重新运行 `whale daemon`。
- **管理员终端**：`whale login` 会登记一个 Windows 服务（实验性）。程序必须放在服务账户读得到的地方，也就是用 MSI 装进 Program Files；安装脚本放进用户目录的程序不行。不想装服务，用 `whale --user login`，再运行 `whale --user daemon`。

## 登录

```sh
whale login
```

终端打开浏览器，或者显示一个地址，用哪台设备打开都行。在页面上用 GitHub 登录，**核对验证码和终端里的一致**，再批准。验证码 10 分钟内有效。只批准你自己刚刚发起的登录，别人发来的链接和验证码一律拒绝。

批准以后，`whale` 安装并启动后台服务，显示状态和下一步。

常用选项：

```sh
whale login --name 书房的电脑                      # 指定设备名，默认取电脑名
whale login --hub https://bridge.example.com      # 使用自建门户
```

设备名会出现在命令里（`whale connect 设备名/服务名`），用不带空格的短名字最方便。

### 没有浏览器的机器

不需要特别的选项。通过 SSH 登录 Mac，或者在没有图形界面的 Linux 上，`whale login` 只显示地址和验证码，在手机或另一台电脑上打开即可。也可以设置 `WHALE_NO_BROWSER=1`。

### 无人值守

1. 在控制台的“API 密钥”页创建一把密钥，权限只选“登录设备”（`enroll`），有效期选短的。
2. 在那台机器上：

   ```sh
   WHALE_KEY='wbk_…' whale login --name build-box
   ```

3. 登录成功后就可以吊销这把密钥，设备不受影响。

密钥不会保存在设备上。请从你的密钥管理工具注入它，不要写进脚本文件或命令行参数。容器里通常再加 `--no-service`，并把 `whale daemon` 作为主进程。

### 重装或换电脑

门户上已经有同名设备时：

- 就是这一台（重装、恢复）：`whale login --replace`。原来的密钥立即失效，设备、服务和地址都保留。
- 是另一台：用 `--name` 换个名字。

换到新电脑上，服务的目标不会跟过来，因为门户不知道目标在哪里。逐个补上：`whale service update <服务> --target 端口`。

## 接出服务

```sh
whale service add <模板> [端口|主机:端口] [选项]
```

模板只是一组默认值。先把程序在本机跑起来，再接出它：

```sh
whale service add ssh                       # 本机 22 端口的 SSH；22 上不是 SSH 时会问端口
whale service add ssh 2222                  # SSH 在别的端口上
whale service add web 3000                  # 网页应用、开发服务器
whale service add api 8080                  # 给程序调用的 HTTP 接口
whale service add ws 9000 --name events     # WebSocket 服务
whale service add nas 192.168.1.20:5000 --allow-lan   # 局域网里 NAS 的管理页
whale service add rdp                       # Windows 远程桌面，3389
whale service add vnc                       # VNC、macOS 屏幕共享，5900
whale service add tcp 5432 --name db        # 其他任何 TCP，例如数据库
whale service add udp 27015 --name game     # 任何 UDP：游戏服务器、DNS、WireGuard
whale service add orca                      # Orca，见 Orca 模板
```

说明：

- 鲸桥只连接目标，不负责启动或配置它。SSH 要先在系统里打开，macOS 是“系统设置 → 通用 → 共享 → 远程登录”。
- 名字默认用模板名，同一台设备上不能重名，再加一个就用 `--name`。
- 目标默认只能是这台电脑自己。接局域网里的另一台机器要加 `--allow-lan`，并写 IP 地址。公网地址永远不行。
- 数据库、Redis 一类的服务用 `tcp`，并且保留它们自己的密码。
- gRPC 可以用 `tcp` 接出，没有单独测试过。
- 只走 UDP 的程序用 `udp`，它只有 `private` 一种方式，见 [UDP 服务](#udp-服务)。这个模板 0.5.0 起才有。
- 自动化测试用的是模拟的 TCP、HTTP 和 WebSocket 服务。真实的应用里，OpenSSH、nginx 和 PostgreSQL 的私有访问验证过（[记录](results/v0.4.0/apps/README.md)），其余的没有逐个验证。

[Orca 模板](orca-integration.md)有单独的说明。

## 选择访问方式

| 方式 | 谁能用 | 适用协议 | 有没有地址 |
|---|---|---|---|
| `private` | 你账号里的其他设备，用 `whale connect` | tcp、udp、http、ws | 没有 |
| `login` | 只有**你自己**：在任何浏览器里打开地址，用你的 GitHub 账号登录 | http | `https://…` |
| `link` | 拿到地址的任何人 | ws | `wss://…`，等同于密码 |
| `public` | 任何人 | http | `https://…` |

怎么选：

| 情况 | 用 |
|---|---|
| 自己的电脑之间互连 | `private` |
| 终端、数据库、远程桌面 | `private`。它们是 tcp，也只有这一种 |
| 游戏服务器、DNS、WireGuard 这类 UDP 服务 | `private`，也只有这一种 |
| 网页只给自己看，在别的电脑或手机上打开，那边不装东西 | `login` |
| 某个支持 WebSocket 的应用只能填地址 | `link` |
| 网站本来就要给所有人看 | `public` |

**`login` 和 `public` 需要门户的运营者配置了网页域名。** 没有配置时，`web`、`nas` 模板会自动改为 `private`，并说明原因；明确写 `--mode login` 或 `public` 会被拒绝。官方门户 2026-12-27 起提供网页域名，地址形如 `https://<名字>-<随机串>.t.whalebridge.dev`。自建的门户看 `whale status --json` 里有没有 `tunnel` 就知道有没有。

关于 `public`：

- 它没有任何门槛，服务自己必须有可靠的登录或鉴权。
- **不要公开管理界面、网页终端、数据库管理页和开发服务器。** 它们往往默认信任访问者，被人打开就等于交出这台电脑。
- 命令会先警告并要求确认，脚本里要加 `--yes`。
- 收回：`whale service update <服务> --mode private`。

放宽访问（新增服务、改成更开放的方式、加入更多设备）只能在提供服务的设备上做。控制台和 API 密钥只能查看、改名、暂停、收紧和删除，所以它们泄露时不会让你的服务暴露得更多。

### 只允许某几台设备

`private` 默认对账号里的全部设备开放。收窄：

```sh
whale service update db --allow laptop,office-mac
whale service update db --allow all                # 恢复
```

## 访问服务

访问的设备也要安装 `whale` 并登录同一个账号，除非服务是 `login`、`link` 或 `public`。

### 开一个本机端口

```sh
whale connect mini/db --listen 127.0.0.1:15432
```

命令运行期间，连这台电脑的 `127.0.0.1:15432` 就是连 mini 上的数据库。不写 `--listen` 时由系统挑端口。只能监听回环地址；同一台电脑上的其他用户也能连这个端口，多人共用的机器请用 `--stdio`。

私有的网页也这样用，端口开好以后在浏览器里打开 `http://127.0.0.1:端口`。

两台电脑之间打得通时，这些连接不经过中继，见[直连](#直连)。

### UDP 服务

> 这一节和下一节说的功能 0.5.0 起才有。0.4.0 及更早的版本没有，请先 `whale update`。

**谁能用**：你账号里的其他设备，和 TCP 的私有服务一样。

提供服务的电脑上：

```sh
whale service add udp 27015 --name game
```

要用它的电脑上：

```sh
whale connect mini/game --listen 127.0.0.1:27015
```

命令运行期间，发到这台电脑 `127.0.0.1:27015` 的 UDP 数据报就是发给 mini 上那个服务的，回应从同一个端口回给发送的程序。几个程序可以同时用这个端口，各收各的回应。

- 只有 `private` 一种方式，没有地址。`--stdio` 和 `--pool` 用不上。
- 一条数据报最长 65507 字节。
- 一个服务给每台来访问它的电脑留 16 个发送方的名额，另有 1024 个名额大家合用。都用完以后，这台电脑上新来的发送方顶掉它自己最久没有往来的那个；别的电脑把合用的占满，也占不到它自己的 16 个。
- 一段时间没有往来的发送方会被忘掉：刚开始是 30 秒，双方有过几次往来之后是 2 分钟。之后再发就算一个新的发送方，DNS 查询、游戏这类用法感觉不到。
- 经中继时，数据报是装在一条 TCP 连接里送的。线路丢包时后面的数据报会跟着等，不像 UDP 本来那样丢了就丢了。对延迟敏感的用法（游戏、语音）要直连才是 UDP 本来的样子。

### 直连

**谁能用**：`whale connect` 的两头，也就是同一个账号里的两台电脑。TCP 和 UDP 的私有服务都算。不用设置什么，默认就开着。

两台电脑之间打得通时，`whale connect` 的数据直接在它们之间走，不经过中继：延迟更低，也不占中继的带宽。打不通时照旧经中继，用法没有任何不同。命令会说走的是哪条路：

```text
已直连（跨公网），往返 12 ms。之后的连接不经过中继。
```

| 两台电脑的网络 | 结果 |
|---|---|
| 在同一个局域网里 | 直连，走局域网。中继的 UDP 端口开没开放都行 |
| 各在一个普通的家用路由器后面 | 直连 |
| 一台有公网地址，防火墙放行 UDP | 直连，另一台在哪种路由器后面都行 |
| 一台在“对称型 NAT”后面（常见于手机网络和一些公司、校园网络），另一台也在路由器后面 | 打不通，经中继 |
| 有一边的网络不放行 UDP | 打不通，经中继 |
| 中继没有开放 UDP 端口，两台电脑又不在同一个局域网 | 打不通，经中继 |

这张表来自[实验环境](results/direct/README.md)，是用容器和 Linux 内核自己的地址转换搭出来的网络。**没有在真实的家用路由器和运营商网络上逐种验证过。** 官方门户的中继在 2026-12-26 升级到 0.5：它会安排直连，UDP 端口是开放的。从一台真实网络里的电脑问过它，它答得出那台电脑在公网上的地址；两台真实的电脑经它直连还没有人试过。

要知道的几件事：

- 能不能直连取决于两边的网络。`whale netcheck` 的“直连”一项会说中继的 UDP 有没有回应、它看到这台电脑的地址是什么。
- 命令刚启动的一两秒里程序在试着直连，第一个连接最多等它 1.2 秒，免得刚经中继连上又要换路。
- 一条 TCP 连接从哪条路开始就一直走哪条路。UDP 的数据报随时换到更好的那条路上，程序感觉不到。
- 直连断了（换了网络、路由器忘了这条通路）之后，新的连接自动经中继，过一会儿再试直连。正在直连上的 TCP 连接会断开，要应用自己重连；UDP 在两秒左右接着经中继走。
- 有的地址探测得通、连上之后却什么也送不到。最常见的是接出去的服务本身就是 VPN：对方在 VPN 里的那个地址也会应答，直连建在它上面就成了自己套自己。程序在同一个地址上碰到两次，之后 30 分钟不再往那个地址直连，换别的地址，或者就经中继；换了网络会重新试。
- 直连上的数据**不计入流量和额度，也不受限速**。`whale status` 里的流量只算经中继的部分。
- 直连传了多少由你的电脑自己报给门户，在流量明细里单独列出。电脑先更新、门户后升级时，门户第一次收到的是攒下来的总数，全记在那一个小时里，看上去像一个尖峰，只有这一次。
- 暂停服务、吊销设备、从允许名单里拿掉、额度用完时，直连和经中继的连接一样立刻断开。
- 建立直连时，两台电脑会把自己的内网地址和公网地址告诉对方。对方只可能是你账号里、被允许访问这个服务的设备。
- 数据仍然加密，两台电脑凭各自的设备证书互相确认身份，见[安全模型](security.md#513-直连)。

不想直连：

```sh
whale connect mini/db --direct off      # 这一次只经中继
whale connect mini/db --direct only     # 这一次只走直连，打不通就不连
```

在 `whale.yaml` 里写一行 `direct: off`，这台电脑就始终只经中继，不管它是提供服务的一方还是来访问的一方。改完用 `whale restart` 生效。

### SSH

```sh
ssh -o ProxyCommand='whale connect mini/ssh --stdio' alice@mini
```

经常用就写进 `~/.ssh/config`：

```text
Host mini
    User alice
    ProxyCommand whale connect mini/ssh --stdio
```

之后直接 `ssh mini`，`scp`、`rsync` 和编辑器的远程功能也跟着能用。`ssh` 找不到 `whale` 时，把 `whale` 写成完整路径。SSH 自己的加密和主机密钥核对照常生效，中继看不到内容。

### 凭地址连接（WebSocket）

```sh
whale service add ws 9000 --name events --mode link
whale service address events
```

把 `wss://…` 地址填进支持 WebSocket 的应用，对方不需要安装鲸桥。

- 地址等同于密码，不要发到公开的地方。
- 它只接受 WebSocket 握手，用浏览器打开会得到 426，这是正常的。
- 泄露了就换：`whale service address events --renew`，旧地址立即失效。

### 用浏览器访问（网页）

```sh
whale service add web 3000                       # login
whale service update web --mode public           # 或者公开
```

地址形如 `https://web-随机串.网页域名`。`login` 的地址会先让访问者登录门户，只有服务主人的账号能进，通过一次管 12 小时。脚本和命令行工具打不开 `login` 的地址，会得到 401，请改用 `whale connect`。WebSocket 升级会一并转发。

应用收到的请求带有 `X-Forwarded-For`、`X-Forwarded-Proto` 和 `X-Forwarded-Host`。以 `/_whale/` 开头的路径由门户保留。有些开发服务器会检查 `Host`，需要在它的设置里放行这个域名。

## 管理设备和服务

| 想做的事 | 命令 |
|---|---|
| 看这台设备的服务 | `whale service list` |
| 看账号里全部设备和服务 | `whale service list --all` |
| 改名、改端口 | `whale service update web --name site --target 8080` |
| 暂停、恢复 | `whale service disable web`、`whale service enable web` |
| 移除 | `whale service remove web` |
| 看设备 | `whale device list`、`whale device info mini` |
| 给这台设备改名 | `whale device rename 新名字` |

别的设备的服务，在控制台（`<门户>/app`）里暂停、改名、收紧或删除。

**电脑丢了**：立即在控制台里吊销它的密钥，它马上断开，手里的密钥不能再用。也可以用带 `manage` 权限的 API 密钥运行 `whale device revoke 设备名`。确定不会找回来，再在控制台里移除设备，它的服务和地址随之作废。

## 后台服务

`whale login` 会装好它，平时不用管。

| | 用户的 | 整台机器的 |
|---|---|---|
| 平台 | macOS、Linux | Linux（deb、rpm 安装）、Windows（实验性） |
| 什么时候运行 | 你登录系统之后 | 开机之后，不需要有人登录 |
| 需要管理员权限 | 不需要 | 需要，命令写成 `sudo whale …` |
| 适合 | 自己的电脑 | 服务器 |

```sh
whale stop       # 停止，并取消自动启动。登录保留
whale start      # 启动，并恢复自动启动
whale restart
whale logs -f    # 持续查看日志
```

**macOS。** 它是一个登录项，在“系统设置 → 通用 → 登录项与扩展”里能看到，也能在那里关掉。关掉以后 `whale status` 会指出来，重新打开或者运行 `whale start` 即可。Mac 重启后停在登录界面时它没有运行。

**Linux。** 用户服务默认在你退出登录后停止。要让它一直运行：

```sh
sudo loginctl enable-linger "$USER"
```

没有 systemd 用户会话的环境（例如多数容器）装不了后台服务，请自己保持 `whale daemon` 运行。

**睡眠。** 睡着的电脑连不上，唤醒后自己恢复。macOS 接着电源时，后台服务阻止闲置睡眠；用电池时只在开着盖子、有人连接的时候保持唤醒。**用电池并且合上盖子时，不管有没有人连着，它什么都不拦，电脑照常睡眠**：合着盖子的笔记本多半在包里，不能让它一直运转。电量不到 20% 时也一样。接着电源时也不想让它拦：`whale login --allow-sleep`，改回来加 `=false`。Linux 和 Windows 上它不干预睡眠，合盖之后怎样由系统自己的设置决定。

## 检查状态

**“连上中继”不等于“服务能用”。** 一条连接要经过访问者、中继、设备、目标程序四处，各条命令看的范围不同：

| 命令 | 说明了什么 | 没有说明什么 |
|---|---|---|
| `whale status` | 设备连没连上中继，每个服务的目标通不通 | 访问者到中继的那一段 |
| `whale ping 设备/服务` | 在**访问的那台设备**上运行，从这里经中继一直到目标端口都通 | 目标程序工作是否正常 |
| `whale doctor` | 逐层检查这台设备，从中继回头探测每个服务，指出坏在哪一层 | 访问者到中继的那一段 |
| `whale netcheck` | 到门户和中继的 DNS、TCP、TLS、时钟。登录之前就能用 | 服务和目标 |

服务连不上时，先在访问的设备上 `whale ping`。不通，再到提供服务的设备上 `whale doctor`，照着没通过的那一行处理。

`whale status` 里服务的“状态”一行是“可以访问”才算就绪。“目标没有在运行”说明鲸桥正常，是那个程序没有启动或者端口不对。

## 额度、套餐与流量包

门户的运营者给每个账号定了能用多少：几台设备、每台设备几个服务、每个月能经过中继的流量。这些数字每个门户不一样，运营者也可以给某个账号单独调。

| 想知道 | 在哪里看 |
|---|---|
| 这个月用了多少、还剩多少 | `whale status` 的“额度”一行，或控制台的「套餐与用量」页。流量按 UTC 的月份算，收发合在一起 |
| 现在是什么套餐、到哪天 | `whale status` 的“套餐”一行，同一页 |
| 这个门户卖什么 | 「套餐与用量」页。没有列出东西，就是这个门户不卖 |

- **本月流量用完之后**，连接被断开，直连的也一样；新的连不上，到下个月（UTC）恢复。设备和服务的登记都留着。算进流量的只有经过中继的数据，直连上的不算，见[直连](#直连)。
- **流量包**在本月的额度用完之后接着用。这个月没用完的，下个月还在，到期为止。
- **套餐**按月算，持有期间换成一组更大的额度。到期不会自动扣款；到期后回到每个账号都有的额度，已经登录的设备都留着。
- **怎么买**：门户接了支付平台时，在「套餐与用量」页里选好、付款，确认后马上生效。没有接的门户，由运营者发给账号。

## 更新

安装脚本装的、手动放置的和自己编译的程序默认自动更新（Windows 的普通终端里除外，见 [Windows](#windows)）：后台服务大约每 6 到 7 小时问一次门户，核对发布签名和 SHA-256，先让新程序在本机预检，再在没有人连接时换上。换上后启动 3 次都连不上中继，就自动换回旧版本，并跳过那个版本。

```sh
whale update               # 立即更新
whale update --check       # 只看有没有
whale update --auto off    # 关闭自动更新，on 打开
```

包管理器安装的程序由包管理器更新，后台服务不会自己替换它们：

- **Homebrew 装的**：照样运行 `whale update`。它发现有新版本，就自己运行 `brew update` 和 `brew upgrade whalebridge`，Homebrew 说的话原样显示，装好以后后台服务在空闲时自己换用。新版本发布之后要过一会儿才到 Homebrew，这时它会说“Homebrew 那里还没有 …”，稍后再运行一次。这个做法在未发布的下一个版本里才有；0.7.0 和更早的 `whale update` 只显示一句“更新请用：brew upgrade whalebridge”，请先运行 `brew update`，再照它说的做。
- **deb、rpm、MSI、Scoop 装的**：`whale update` 告诉你该用哪条命令，照做。

自动更新和自动换回有自动化测试，还没有对真实的正式版本运行过。

## 退出登录与卸载

| | `whale stop` | `whale logout` | `whale uninstall` |
|---|---|---|---|
| 后台服务 | 停止 | 停止 | 删除 |
| 本机密钥 | 保留 | 删除，门户同时吊销 | 删除 |
| 账号里的设备、服务和地址 | 保留 | 保留 | **永久删除** |
| 本机的服务设置 | 保留 | 保留 | 删除 |
| 程序 | 保留 | 保留 | 删除（包管理器安装的由包管理器删） |
| 恢复 | `whale start` | `whale login` | 重新安装、登录、添加服务，地址会变 |

安装脚本建的目录（`~/.local/bin`，Windows 上是 `%LocalAppData%\Programs\WhaleBridge`）空了也一起删除，里面还有别的东西就留着。

不要用直接删除程序文件代替卸载，那样设备还留在账号里。已经删掉的话，重新安装后运行 `whale uninstall`，或者在控制台里移除设备。

用包管理器安装的，先运行 `whale uninstall`（deb、rpm 的系统级服务是 `sudo whale uninstall`），再用包管理器卸载。只用包管理器卸载的话，后台服务会停下，但设备还留在账号里，状态目录 `/var/lib/whalebridge` 也留着。deb 的 `apt-get purge` 会把这个目录和 `whalebridge` 账户一起删掉；rpm 没有这一步，账户会留下，目录还在的话也要自己删（`sudo rm -rf /var/lib/whalebridge`、`sudo userdel whalebridge`）。

## 文件位置

| | macOS | Linux，用户的 | Linux，机器的 | Windows（实验性） |
|---|---|---|---|---|
| 程序 | `~/.local/bin/whale` | `~/.local/bin/whale` | `/usr/bin/whale` | 安装脚本装进 `%LocalAppData%\Programs\WhaleBridge`；MSI 装进 Program Files |
| 状态目录 | `~/Library/Application Support/WhaleBridge` | `$XDG_DATA_HOME/whalebridge`，默认 `~/.local/share/whalebridge` | `/var/lib/whalebridge` | `%LocalAppData%\WhaleBridge`；系统级 `%ProgramData%\WhaleBridge` |
| 日志 | `~/Library/Logs/WhaleBridge/whale.log` | `journalctl --user -u whalebridge.service` | `sudo journalctl -u whalebridge.service` | 用 `whale logs` 查看 |
| 后台服务 | `~/Library/LaunchAgents/net.birditch.whalebridge.plist` | `~/.config/systemd/user/whalebridge.service` | `/usr/lib/systemd/system/whalebridge.service` | 服务 `WhaleBridge` |

状态目录里：`whale.yaml` 是登录和服务的设置，`identity.key` 是这台设备的私钥，`identity.crt`、`ca.crt`、`issuer.crt` 是证书。能读到这个目录的人就能冒充这台设备，不要复制、同步或备份到不可信的地方。环境变量 `WHALE_HOME` 可以换位置；macOS 上换了位置以后，日志在 `<WHALE_HOME>/logs/whale.log`。

平时用命令修改设置，不需要手工编辑 `whale.yaml`。它的格式见[配置参考](configuration.md)。

## 隐私

鲸桥不分析、不保存经过隧道的内容，也不向第三方发送任何东西。门户保存运行所需的登记：你的 GitHub 数字 ID、用户名和头像地址，设备与服务的名字、版本和最近在线时间，每个服务每小时、每天传了多少，以及带来源 IP 的操作记录（180 天）。服务指向哪个端口只存在设备上，门户不知道。

为了出问题时查得到原因，门户另外记着：每台电脑的基本情况（系统、版本、处理器和内存、时区、语言，鲸桥是怎么装的），它什么时候上线、下线和为什么（90 天），以及你第一次和最近一次登录网页的时间、来源 IP 和浏览器。这些你自己和门户的运营者看得到，别的账号看不到；操作记录只有运营者看得到。运行 `whale facts` 可以看到这台电脑到底说了什么，不登录也能看。有意不收集的和完整的清单见[安全模型](security.md#8-隐私收集什么不收集什么)。

但**鲸桥不提供端到端加密**。每一段都用 TLS 1.3 加密，中继在中间解开再转发，所以中继的运营者在技术上能读到经过的内容。SSH、HTTPS 这类自己加密的协议不受影响。明文的 HTTP、VNC、未开启 TLS 的数据库，请让应用自己加密，或者[自建中继](self-hosting.md)。完整说明见[安全模型](security.md)。
