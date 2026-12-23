# WhaleBridge 鲸桥

鲸桥把你自己电脑上的 [Orca](https://github.com/stablyai/orca) 安全地开放给你的其他设备。只在装着 Orca 的那台电脑上安装一次；连接的电脑或手机什么都不用装，也不需要账号。

命令叫 `whale`。官方门户是 <https://bridge.birditch.net>，也可以[自己搭一个](#自建门户)。

**[安装与使用手册](SETUP.md) · [故障排查](docs/troubleshooting.md) · [与 Orca 的对接细节](docs/orca-integration.md)**

> **状态**：0.3.0 是第一个采用这套流程的版本，正在准备发布。GitHub Releases 上现有的 v0.2.0 是旧流程（连接的一方也要装程序），不适用本文。有几项还没有在真机上验证，见[尚未在真机上验证的部分](#尚未在真机上验证的部分)。

## 它解决什么问题

Orca 可以把一台电脑当作远程服务器，让别的电脑和手机连上来，继续用它的终端、项目和智能体。前提是连接的设备拨得通那台电脑：同一个局域网、Tailscale 之类的专网，或者你自己搭的隧道。家里和办公室的电脑通常没有公网地址，Orca 官方也不建议把它的端口直接转发到公网。

鲸桥补上这一段：

- 被连接的电脑主动连到鲸桥的服务器。不需要公网 IP，不用开端口，不用改路由器。
- 服务器给这台电脑一个公开地址。连接的设备凭这个地址连进来，由服务器转发过去。
- 谁能开这样一条通道，要先过一道鉴权：用 GitHub 登录，并且每台电脑都由你本人批准。
- Orca 自己的配对和端到端加密照常生效。鲸桥只转发字节，不解析、不保存 Orca 的内容。

## 30 秒上手

### 被连接的电脑

在装着 Orca 的那台电脑上（macOS 或 Linux）打开终端，执行这一条命令：

```sh
curl -fsSL https://bridge.birditch.net/install.sh | sh -s -- up
```

它依次做三件事：

1. 把 `whale` 装到 `~/.local/bin`，不需要管理员权限。
2. 打开浏览器，让你用 GitHub 登录，核对验证码后批准这台电脑。
3. 把自己装成后台服务，以后登录系统就自动运行并保持连接。

接着让 Orca 生成访问链接。刚装完请新开一个终端，或者照 `whale up` 结尾打印的完整命令执行：

```sh
whale pair            # 给另一台电脑，得到一条链接
whale pair --mobile   # 给手机，得到二维码
```

### 连接的设备

不安装任何东西。

- 电脑：在它的 Orca 里打开 **Settings → Remote Orca Servers → Add server**，粘贴链接。
- 手机：用 Orca 的手机应用扫二维码。

三点提醒：

- 链接和二维码等同于密码，只交给你自己的设备。
- Orca 第一次给其他设备配对时，可能把自己的监听范围从“仅本机”扩大到所有网络接口。这是 Orca 自身的行为，动手前请看[与 Orca 的对接细节](docs/orca-integration.md)。
- 真实的 Orca 配对（尤其是手机）还没有在真机上验证。

## 工作原理

```mermaid
flowchart LR
  subgraph B[连接的设备]
    C[Orca 桌面端或手机]
  end
  subgraph S[鲸桥服务器]
    P[门户] --- R[中继]
  end
  subgraph A[被连接的电脑]
    W[whale 后台服务] -->|本机| O[Orca]
  end
  C -->|凭地址直连 · WSS| P
  W -->|主动出站 · TLS 1.3 双向认证| R
```

箭头表示谁发起连接，数据双向流动。

1. `whale up` 在本机生成密钥，向门户登记，换回一张证书和这台电脑的公开地址，形如 `wss://bridge.birditch.net/t/<26 位密钥>`。
2. 后台服务用这张证书主动连到中继，并保持一组空闲通道。
3. `whale pair` 把公开地址交给 Orca 自己的 `orca pair --address` 命令。Orca 生成的访问链接里，通告的就是这个地址。
4. 连接的设备拨这个地址。门户核对地址里的密钥，去掉密钥后把连接经中继转给那台电脑，后台服务再转给本机的 Orca。

更完整的说明见[架构文档](docs/architecture.md)。

## 命令一览

| 命令 | 作用 |
|---|---|
| `whale up` | 登录并登记这台电脑，安装并启动后台服务。第一次会打开浏览器；重复运行是安全的 |
| `whale pair` | 让 Orca 生成访问链接；加 `--mobile` 生成手机二维码。不改动后台服务 |
| `whale status` | 查看状态、地址、后台服务和证书；加 `--json` 输出给程序读 |
| `whale down` | 停止后台服务，取消自动启动。登记和地址都保留，`whale up` 随时恢复 |
| `whale update` | 更新到最新版本。平时自动更新，不用运行它。新版本先预检，换上后连不上服务器会自动换回。`--check` 只检查；`--auto on` 和 `--auto off` 开关自动更新 |
| `whale uninstall` | 从账号里注销这台电脑，并删除后台服务、登记、日志和程序本身 |
| `whale version` | 显示版本 |

每条命令的选项、输出和注意事项见[安装与使用手册](SETUP.md)。

## 安装方式

三种方式装的是同一个程序。装好后都是运行 `whale up`。

### 一条命令（推荐）

```sh
curl -fsSL https://bridge.birditch.net/install.sh | sh            # 只安装
curl -fsSL https://bridge.birditch.net/install.sh | sh -s -- up   # 安装后接着登录并启动
```

脚本支持 macOS 和 Linux。它下载对应系统的程序，核对 SHA-256，装到 `~/.local/bin/whale`。`up` 后面可以接着写 `whale up` 的选项。这个目录不在 `PATH` 里时，脚本会在你的 shell 配置文件里加一小段带标记的设置，`whale uninstall` 会原样去掉。

### 从 GitHub Release 下载

0.3.0 发布后，在 [Releases](https://github.com/Birditch/WhaleBridge/releases) 页面下载对应系统的程序和 `SHA256SUMS`。下面以 Apple 芯片的 Mac 为例，其他系统换文件名：`whalebridge-darwin-amd64`、`whalebridge-linux-amd64`、`whalebridge-linux-arm64`。

```sh
f=whalebridge-darwin-arm64
base=https://github.com/Birditch/WhaleBridge/releases/latest/download
curl -fLO "$base/$f"
curl -fLO "$base/SHA256SUMS"
awk -v file="./$f" '$2==file {print $1 "  " $2}' SHA256SUMS > whale.sha256
test "$(wc -l < whale.sha256)" -eq 1
shasum -a 256 -c whale.sha256        # 没有 shasum 的 Linux 用 sha256sum -c whale.sha256
mkdir -p ~/.local/bin
install -m 755 "$f" ~/.local/bin/whale
~/.local/bin/whale version
```

Windows 下载 `whalebridge-windows-amd64.exe` 或 `whalebridge-windows-arm64.exe`，见手册的 [Windows 一节](SETUP.md#windows)。

### 从源码构建

需要 Go，最低版本见 `go.mod`。

```sh
git clone https://github.com/Birditch/WhaleBridge.git
cd WhaleBridge
go build -o whale .
./whale version
mkdir -p ~/.local/bin && mv whale ~/.local/bin/whale
```

自己编译的程序同样会自动更新成门户提供的正式版本，前提是那个版本比它新。不想这样，登记后运行 `whale update --auto off`。

### Homebrew（尚未提供）

现在还不能用 Homebrew 安装。公式文件 `whalebridge.rb` 随每个 Release 生成，但存放公式的 tap 仓库还没有建立，公式也没有经过 `brew install` 的实际验证。tap 建好之后，预定的命令是 `brew install birditch/tap/whalebridge`，以[发布说明](RELEASE.md)为准。

## 安全模型

- **登记要本人批准。** 只有登录了 GitHub 的账号能添加电脑。每台电脑都要你在浏览器里核对验证码后批准，或者使用你自己创建的 API 密钥。门户只用 GitHub 确认你是谁，不申请任何权限。
- **地址就是密钥。** 地址里有一段 130 位的随机密钥，只展示给电脑的主人。持有地址的人可以向那台电脑上的 Orca 发起连接，所以不要把它发到公开场合。怀疑泄露就在面板里更换，旧地址立即失效。
- **再往里还有 Orca 自己的一层。** 连接进来以后，Orca 仍然核对配对令牌，并做端到端加密。服务器转发的是加密后的数据，它能看到连接时间、来源和流量大小。
- **只转发到一个固定目标。** 后台服务只把连接转给本机的 Orca。目标写在本机的配置里，连接的一方无法指定，鲸桥不做任意地址的代理。
- **电脑到服务器双向认证。** 这一段用 TLS 1.3，双方互相验证证书，电脑只向外连接。私钥在本机生成，不离开这台电脑；本机不保存 GitHub 凭据，也不保存 API 密钥。
- **公开地址不是网页。** 它只接受 WebSocket 握手，不能在浏览器里打开，也不传递门户的 Cookie。
- **更新要有签名。** `whale update` 和自动更新只接受带有效签名、版本更高的清单，并核对程序的 SHA-256。替换之前先让新程序在本机预检一次；换上以后启动 3 次都连不上服务器，就换回原来的程序。安装脚本核对的是与程序同一来源的 `SHA256SUMS`，能发现下载损坏，不能代替对来源的信任。
- **你需要信任服务器的运营者。** 服务器知道每台电脑的地址，最后一道防线是 Orca 自己的配对和加密。信不过官方门户，可以[自己搭一个](#自建门户)。

漏洞报告方式和更完整的边界说明见 [SECURITY.md](SECURITY.md)。

## 平台支持

| 被连接的电脑 | 支持程度 |
|---|---|
| macOS（Apple 芯片与 Intel） | 主要对象。后台服务是用户级的登录项，不需要管理员权限 |
| Linux（amd64、arm64） | 支持。后台服务是 systemd 用户服务；没有 systemd 用户会话时自己保持 `whale daemon` 运行 |
| Windows（amd64、arm64） | 兼容支持。没有安装脚本，也没有自动的后台服务：下载程序，`whale up` 登记后自己让 `whale daemon` 一直运行 |

连接的设备只需要能运行 Orca，鲸桥对它没有要求。

## 尚未在真机上验证的部分

仓库里的自动化测试用模拟的 GitHub、模拟的服务、回环端口和替换掉的系统命令，覆盖了登记、批准、公开地址转发、后台服务的安装逻辑、更新和卸载。下面这些还没有在真实环境里走通过，文档里的相应描述来自代码：

- 真实 GitHub 登录回跳之后的完整流程。
- 真实 macOS launchd 和 Linux systemd 上的后台服务：登录后自启、在系统设置里的显示、睡眠与唤醒。
- 真实的 `orca pair` 配对：`whale pair` 生成的链接在另一台 Orca 里添加、断线重连，以及手机扫码。
- Windows 上的全部流程。
- Homebrew 的安装、升级和卸载。
- 对正式发布版本的自动更新，以及更新失败后的自动换回。0.3.0 是第一个带自动更新的版本。

性能和弱网恢复的数据不在本文重复，见 [docs/performance.md](docs/performance.md)。

## 自建门户

门户和中继是同一个程序，源码就在本仓库。自建时你需要一个域名、一张受信任的 HTTPS 证书、一个终止 HTTPS 的反向代理，以及你自己的 GitHub OAuth App。`whale init -hub https://bridge.example.com …` 生成初始配置，部署步骤见[运维手册](docs/operations.md)，配置项见[配置参考](docs/configuration.md)。

用自己的门户时，安装命令换成你的域名，脚本会自动让 `whale` 登记到这个门户：

```sh
curl -fsSL https://bridge.example.com/install.sh | sh -s -- up
```

## 高级用法：私有模式

默认流程里，连接的一方什么都不装，凭公开地址直连，不出示证书。公开地址只接受 WebSocket 握手，这对 Orca 足够。

私有模式是另一种接法：两台电脑都安装 `whale`，各自用 API 密钥执行 `whale join` 登记，两端都出示门户签发的证书，连接的一方在本机得到一个端口，转发的是原始 TCP。它适合希望连接的一方也用证书证明身份的场合。这样登记的隧道在面板里同样有一个公开地址，不打算用就不要外传；完全不要公开地址，需要不带门户的部署。

用法见手册的[高级用法](SETUP.md#高级用法)。从 0.2 的旧部署迁移见[迁移说明](docs/migration.md)。

## 文档

| 文档 | 内容 |
|---|---|
| [SETUP.md](SETUP.md) | 完整的安装与使用手册：登记、配对、自启、更新、卸载、环境变量、Windows、高级用法 |
| [docs/troubleshooting.md](docs/troubleshooting.md) | 故障排查：每一种状态和报错的原因与处理 |
| [docs/orca-integration.md](docs/orca-integration.md) | 与 Orca 对接的事实：配对、监听范围、断线重连，逐条标明出处 |
| [docs/architecture.md](docs/architecture.md) | 架构与数据通路 |
| [docs/configuration.md](docs/configuration.md) | 配置项、状态字段与高级命令 |
| [docs/operations.md](docs/operations.md) | 自建门户与中继的部署、升级、备份和回滚 |
| [docs/migration.md](docs/migration.md) | 从 0.2 迁移到 0.3 |
| [docs/performance.md](docs/performance.md) | 性能与弱网恢复的测量 |
| [docs/acceptance.md](docs/acceptance.md) | 验收记录与未验证范围 |
| [CHANGELOG.md](CHANGELOG.md) | 各版本的变化 |
| [RELEASE.md](RELEASE.md) | 发布说明：这一版的变化、发布文件与校验、尚未验证的事项 |
| [SECURITY.md](SECURITY.md) | 安全策略与漏洞报告 |
| [SUPPORT.md](SUPPORT.md) · [CONTRIBUTING.md](CONTRIBUTING.md) | 获取帮助与参与贡献 |

## 许可证

[Apache License 2.0](LICENSE)。随程序分发的第三方组件见 [NOTICE](NOTICE)。
