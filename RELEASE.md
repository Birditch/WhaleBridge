## WhaleBridge 鲸桥 0.4.0

把自己电脑上的服务安全地接出去：SSH、网页应用、HTTP 接口、WebSocket 应用、NAS 管理页、远程桌面，或者任何 TCP 服务。不需要公网 IP，不用在路由器上开端口。默认只有你自己账号里的其他设备能连。

### 这个版本变了什么

- **不再只为一个应用接线。** 一个账号有多台设备，一台设备可以接出多个服务，每个服务有自己的协议（TCP、HTTP、WebSocket）和访问方式。
- **四种访问方式。** `private`：同账号的其他设备；`login`：只有你自己，在任何浏览器里用你的 GitHub 账号登录后打开；`link`：拿到地址的人；`public`：所有人，要在设备上明确确认。没有一种是默认公开的。`login` 和 `public` 需要门户配置了网页域名。
- **服务模板。** `ssh`、`web`、`api`、`ws`、`nas`、`rdp`、`vnc`、`tcp`、`orca`，用 `whale service add <模板>` 接出。模板只是一组默认值，中继、线协议和门户不认识任何应用。
- **`whale connect`。** 在另一台登录了同一账号的设备上，把一个私有服务接到本机的回环端口，或用 `--stdio` 给 `ssh` 的 `ProxyCommand` 使用。
- **目标只能是本机。** 接出局域网里别的设备要逐个服务写 `--allow-lan`，而且只限私有网段。设备在真正拨号时再核对一次。
- **诊断。** `whale doctor` 逐层检查并给出建议，`whale ping` 端到端探测一个服务，`whale netcheck` 不登录也能检查网络，`whale relay status` 测量到中继的连接。
- **安装包。** Debian、Ubuntu 的 deb 和 Fedora、RHEL 系的 rpm，带以无特权账户运行的系统服务。Windows 的 MSI 和安装脚本是实验性的。
- **门户。** 控制台里按设备和服务管理，新增运营者用的管理页；可以限制速率、每月流量和每台设备的服务数。

**有不兼容的变化**，最要紧的三条：

- 不带模板的 `whale up` 现在只登录，不再接出 Orca。要接出它，用 `whale up orca`。
- 服务的目标是公网、链路本地或广播地址的，升级后失效。
- 门户要先于客户端升级。门户升级后，0.3 的程序不能再新登录，已经登记的照常工作。

完整的清单在下面的变更记录里。从 0.3 的开发版或 0.2.0 升级，请先读 [docs/migration.md](docs/migration.md)。

### 安装

macOS、Linux：

```sh
curl -fsSL https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.sh | sh
whale login
```

脚本把程序装到 `~/.local/bin/whale`，不需要管理员权限。它核对 SHA-256，并用 `ssh-keygen` 核对发布签名；本机没有合适的 `ssh-keygen` 时会明确说明只核对了 SHA-256。要用自己搭的门户，从那个门户的 `/install.sh` 安装。

也可以用 Homebrew：`brew install birditch/tap/whalebridge`。

Linux 服务器，装成整台机器的服务，用下面的安装包，或者[添加 APT、YUM 软件源](docs/guide.md#aptyum-软件源)：

```sh
sudo apt-get install ./whalebridge_0.4.0_amd64.deb        # Debian、Ubuntu
sudo dnf install ./whalebridge-0.4.0-1.x86_64.rpm         # Fedora、RHEL 系
sudo whale --system login
```

也可以从下面的资产里下载对应的程序，核对之后放进 `PATH`，命名为 `whale`。

Windows（实验性）：

```powershell
irm https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.ps1 | iex
```

它为当前用户安装，不带后台服务。要后台服务，用管理员身份装 MSI，再在管理员终端里运行 `whale login`。程序、后台服务、安装脚本和 MSI 都在 GitHub 的 Windows Server 机器上真实地跑过，没有在个人的 Windows 电脑上用过，也没有代码签名。

Scoop：`scoop bucket add birditch https://github.com/Birditch/scoop-bucket`，再 `scoop install birditch/whalebridge`。全部安装方式见 [README](README.md#安装)。

### 资产

每个版本固定是这 22 个文件：

| 文件 | 内容 |
|---|---|
| `whalebridge-darwin-arm64`、`whalebridge-darwin-amd64` | macOS 程序 |
| `whalebridge-linux-arm64`、`whalebridge-linux-amd64` | Linux 程序 |
| `whalebridge-windows-arm64.exe`、`whalebridge-windows-amd64.exe` | Windows 程序 |
| `whalebridge_0.4.0_amd64.deb`、`whalebridge_0.4.0_arm64.deb` | Debian、Ubuntu 安装包。包本身没有签名 |
| `whalebridge-0.4.0-1.x86_64.rpm`、`whalebridge-0.4.0-1.aarch64.rpm` | Fedora、RHEL 系安装包。包本身没有签名 |
| `whalebridge-0.4.0-x64.msi`、`whalebridge-0.4.0-arm64.msi` | Windows 安装包，实验性，没有代码签名 |
| `whalebridge-docker-linux-arm64.tar.gz`、`whalebridge-docker-linux-amd64.tar.gz` | 中继与门户的镜像归档，用 `docker load` 导入。没有推送到任何镜像仓库 |
| `whalebridge-v0.4.0.tar.gz` | 完整包：六个程序、源码、文档和部署模板 |
| `SETUP.md` | 完整包的说明：怎样核对、试运行，以及用它部署一套不带门户的中继 |
| `whalebridge-0.4.0.cdx.json` | CycloneDX 格式的依赖清单：Go 模块，和构建门户网页用到的 npm 包 |
| `whalebridge.rb` | Homebrew 公式。正式版发布到 `Birditch/homebrew-tap` |
| `RELEASE.json`、`RELEASE.json.sig` | 自动更新用的清单和它的签名，给已安装的程序和自建的门户用 |
| `SHA256SUMS`、`SHA256SUMS.sig` | 以上各文件的校验和，和它的签名 |

下载后在同一个目录里核对：

```sh
sha256sum -c --ignore-missing SHA256SUMS       # macOS 上是 shasum -a 256 -c --ignore-missing SHA256SUMS
ssh-keygen -Y verify -f allowed_signers -I whalebridge-release \
  -n whalebridge-release -s SHA256SUMS.sig < SHA256SUMS
```

`allowed_signers` 是仓库里的 [packaging/allowed_signers](packaging/allowed_signers)，里面是发布公钥。校验和与程序放在同一个地方，只能说明下载完整；签名才说明是谁发布的，而公钥要取自你信任的来源，不是与下载放在一起的那份。

- macOS 的程序没有 Apple 开发者签名和公证，Windows 的程序和 MSI 没有 Authenticode 签名。请核对校验和与签名，不要为了运行它而关闭系统的安全机制。
- 已安装的程序只接受带发布签名、版本更高、校验和一致并且试运行通过的更新。由 deb、rpm、MSI 或 Homebrew 安装的程序不自我更新，由包管理器更新。
- 发布流程会尝试为这些文件生成构建来源证明，这一步允许失败，不保证每个版本都有。

### 文档

| 想做什么 | 看哪里 |
|---|---|
| 安装和使用 | [README.md](README.md)、[docs/guide.md](docs/guide.md) |
| 每条命令 | [docs/cli.md](docs/cli.md) |
| 遇到问题 | [docs/troubleshooting.md](docs/troubleshooting.md) |
| 从旧版本升级 | [docs/migration.md](docs/migration.md) |
| 它怎样工作、信任谁 | [docs/architecture.md](docs/architecture.md)、[docs/security.md](docs/security.md) |
| 自己运行门户和中继 | [docs/self-hosting.md](docs/self-hosting.md)、[docs/operations.md](docs/operations.md) |
| 还没有做的 | [docs/roadmap.md](docs/roadmap.md) |
| 报告漏洞 | [SECURITY.md](SECURITY.md) |

### 已知限制与尚未验证

这一版经过了自动化测试和本地模拟。下面各项请留意：

- **不是端到端加密。** 中继转发字节，技术上能读到应用自己没有加密的内容。需要中继也看不到时，用 SSH、HTTPS 这类自己加密的协议。
- **没有 UDP、点对点直连和多中继。** TCP 服务只能私有访问。
- **真实应用只验证了一小部分。** 自动化测试用的是模拟的服务。OpenSSH（含 scp、sftp、rsync、端口转发）、nginx 和 PostgreSQL 经私有访问在一个容器里走通过，见 [docs/results/v0.4.0/apps/](docs/results/v0.4.0/apps/README.md)；NAS、远程桌面、VNC，以及 `login`、`link`、`public` 方式下的真实应用都没有验证，也没有完整走通真实的 Orca 配对。
- **Windows。** 自动化测试全部通过，后台服务、安装脚本和 MSI 都真实地跑过，但只在 GitHub 的 Windows Server 机器上。没有在个人的 Windows 电脑上用过，没有试过休眠唤醒；arm64 只交叉编译过。
- **macOS 登录项与 Linux systemd 用户服务在真机上的行为**：开机自启、休眠唤醒后的恢复，没有在真机上验证。
- **用真实 GitHub 账号从登录到批准的完整过程**，以及门户的网页在 Chrome 以外的浏览器里的表现。
- **对正式发布版本的自动更新**，包括预检和自动换回。要等下一个版本才走得到。
- **从 0.3 转换数据库时，电脑和接入端的转换没有在真实数据上验证过。** 测试用的是构造的 0.3 数据库，在 SQLite 和 PostgreSQL 18 上各跑过。官方门户已经转换，账号和记录原样保留，但那里还没有电脑。升级自己的门户之前，先在数据库的副本上演练。
- **24 小时以上的长时间运行。**

性能数据和测量方法见 [docs/performance.md](docs/performance.md)。其中大部分是 0.3.0 的记录；这一版另外测了引擎和 0.3 末尾的逐轮对照、门户模式和手工模式的并排对照，都在模拟的网络上，没有在真实的公网上测过。不要把私钥、口令、`link` 地址或配对链接贴进 Issue。

<details>
<summary>维护者</summary>

本文件的全文会被 `scripts/package.py notes` 用作 GitHub Release 的正文，后面再接上 `CHANGELOG.md` 里对应版本的小节。所以它写给下载的人看，每个版本都要改，不留上一个版本的内容。

发布当天再核对一遍上面与外部状态有关的几句：各个渠道有没有上线，资产的个数与名字，哪些仍然没有验证。0.4.0 发布之后（2026-12-25），正式门户换成了它，Homebrew、APT、YUM、Scoop 和安装脚本都在 GitHub 的机器上实际装过一遍，见 [docs/productization.md](docs/productization.md#九合并之后)。

怎样切一个版本、签名密钥怎样保管、各个渠道需要什么、出了问题怎样退回，都在 [docs/releasing.md](docs/releasing.md)。推送、打标签、创建 Release、部署官方门户、向任何渠道提交，每一次都要所有者当次明确授权。

</details>
