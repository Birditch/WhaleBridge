## WhaleBridge 鲸桥 0.6.0

把自己电脑上的服务安全地接出去：SSH、网页应用、HTTP 接口、WebSocket 应用、NAS 管理页、远程桌面，或者任何 TCP、UDP 服务。不需要公网 IP，不用在路由器上开端口。默认只有你自己账号里的其他设备能连。

### 这个版本变了什么

- **官方门户搬到 [whalebridge.dev](https://whalebridge.dev)。** 新装的程序默认连它，安装命令和 Linux 软件源的地址也换了。已经登录的电脑不用做任何事：它们记着登录时的地址，更新到这一版之后自己跟过去，不重启、不掉线。原来的 `bridge.birditch.net` 继续可用。
- **自己搭的门户也可以换域名。** `hub.yaml` 新增 `aliases`，写门户以前用过的地址。在老地址上，以前登录的电脑照常被认可并得知新地址，人打开的页面转到新域名，接口、下载和安装脚本原地回答。GitHub OAuth App 的回调地址早改晚改都行，这期间照样登录得上。步骤见[运维手册](docs/operations.md#更换门户的域名)。
- **每个账号的额度可以单独调。** 管理员在管理后台的「用户管理」里给一个账号单独设设备数、每台设备的服务数、API 密钥数、同时的连接数、每月流量和速率。
- **套餐和流量包。** 运营者在 `hub.yaml` 的 `billing` 里定卖什么、什么价钱。套餐按月算，持有期间换一组额度；流量包在本月额度用完之后接着用。接了易支付平台，账号在控制台的「套餐与用量」页里自己买；不接，由管理员发放。**收款只在测试里验证过，没有接过真实的支付平台。**
- **命令行有了颜色。** 状态好不好、检查过没过、哪一句是报错、哪一段可以照着输入，一眼看得出来。写到文件、管道和 `--json` 里的仍然没有颜色；不想要时用 `--color=never` 或者设 `NO_COLOR`。
- **macOS：用电池并且合上盖子的笔记本不会再被拖着不睡。** 以前有人连着时，后台服务会请系统保持唤醒，合着盖子放进包里也一样。现在用电池并且合上盖子时什么都不申请，电量不到 20% 时也一样。
- **`whale pair` 不再显示一条打不开的链接**，只给能用的 `orca://` 链接，并说明在哪里粘贴。
- **门户和中继对外说的少了。** 没登录的人看不到版本、设备数、在线数和流量；`/admin` 页面要管理员登录之后才给。

电脑上的程序没有不兼容的变化。自己运行门户和中继的，升级前留意这几件事：

- **门户先升级，再往 `hub.yaml` 里写 `aliases` 和 `billing`。** 0.5 的门户不认识这两个键，见到就不肯启动。
- **镜像的默认命令不再带 `-container`**，改由 `compose.yaml` 写明。只换镜像、沿用旧 `compose.yaml` 的，要把新 `compose.yaml` 里 `command` 那一行一起带上。用 `deploy/compose.hub.yaml` 部署门户的不受影响。
- **`/api/v1/public/summary` 不再给出版本、设备数、在线数和流量。** 拿它做监控的换成 `/healthz`。
- **`hub.yaml` 的 `url` 查得更严**：主机要是合法的域名或 IP，像 `https://portal` 这种只有一段的主机名现在不能启动。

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
sudo apt-get install ./whalebridge_0.6.0_amd64.deb        # Debian、Ubuntu
sudo dnf install ./whalebridge-0.6.0-1.x86_64.rpm         # Fedora、RHEL 系
sudo whale --system login
```

也可以从下面的资产里下载对应的程序，核对之后放进 `PATH`，命名为 `whale`。

Windows（实验性）：

```powershell
irm https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.ps1 | iex
```

它为当前用户安装，不带后台服务。要后台服务，用管理员身份装 MSI，再在管理员终端里运行 `whale --system login`。程序、后台服务、安装脚本和 MSI 都在 GitHub 的 Windows Server 机器上真实地跑过，没有在个人的 Windows 电脑上用过，也没有代码签名。

Scoop：`scoop bucket add birditch https://github.com/Birditch/scoop-bucket`，再 `scoop install birditch/whalebridge`。全部安装方式见 [README](README.md#安装)。

### 资产

每个版本固定是这 22 个文件：

| 文件 | 内容 |
|---|---|
| `whalebridge-darwin-arm64`、`whalebridge-darwin-amd64` | macOS 程序 |
| `whalebridge-linux-arm64`、`whalebridge-linux-amd64` | Linux 程序 |
| `whalebridge-windows-arm64.exe`、`whalebridge-windows-amd64.exe` | Windows 程序 |
| `whalebridge_0.6.0_amd64.deb`、`whalebridge_0.6.0_arm64.deb` | Debian、Ubuntu 安装包。包本身没有签名 |
| `whalebridge-0.6.0-1.x86_64.rpm`、`whalebridge-0.6.0-1.aarch64.rpm` | Fedora、RHEL 系安装包。包本身没有签名 |
| `whalebridge-0.6.0-x64.msi`、`whalebridge-0.6.0-arm64.msi` | Windows 安装包，实验性，没有代码签名 |
| `whalebridge-docker-linux-arm64.tar.gz`、`whalebridge-docker-linux-amd64.tar.gz` | 中继与门户的镜像归档，用 `docker load` 导入。没有推送到任何镜像仓库 |
| `whalebridge-v0.6.0.tar.gz` | 完整包：六个程序、源码、文档和部署模板 |
| `SETUP.md` | 完整包的说明：怎样核对、试运行，以及用它部署一套不带门户的中继 |
| `whalebridge-0.6.0.cdx.json` | CycloneDX 格式的依赖清单：Go 模块，和构建门户网页用到的 npm 包 |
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

- **不是端到端加密。** 中继转发字节，技术上能读到应用自己没有加密的内容。需要中继也看不到时，用 SSH、HTTPS 这类自己加密的协议。直连时数据不经过中继，但两台电脑凭门户签发的证书互相确认身份，所以它同样不是防备门户运营者的办法。
- **直连只在容器搭的实验环境里验证过**：两种家用路由器的行为、同一个局域网、一边有公网地址、中途断开和中继重启，结果在 [docs/results/direct/](docs/results/direct/README.md)。没有在真实的家用路由器、运营商网络、手机热点和跨境线路上测过。两边都在“对称型 NAT”后面时打不通，只能经中继。
- **直连上的数据不计流量、不计额度、不受限速。** 暂停服务、吊销设备、停用账号、额度用完仍然会立刻断开它。不想要这样的运营者在中继上写 `direct: off`。
- **UDP 服务经中继时是装在 TCP 连接里送的。** 线路丢包时后面的数据报会跟着等。对延迟敏感的用法（游戏、语音）要直连才是 UDP 本来的样子。
- **没有多中继。** TCP 和 UDP 服务只能私有访问。
- **收款没有接过真实的支付平台。** 套餐、流量包和订单只用测试里扮演的易支付平台验证过。上线前请用一笔最小金额的真实订单走一遍，见[运维手册](docs/operations.md#套餐流量包与收款)。还没付款的订单不能重新支付，要另下一单。
- **换域名在官方门户上做过一次，还有两样没有看到。** 官方门户随这个版本从 `bridge.birditch.net` 搬到了 `whalebridge.dev`：老地址上的页面转到新域名，接口、下载和安装脚本原地回答，已经登录的电脑在老地址上照常被认可，这些都核对过。电脑更新到这一版之后自己跟到新地址、搬家期间用真实的 GitHub 账号登录，只在测试里走过。0.5 和更早的电脑不会自己跟到新地址，要先更新。
- **合盖休眠的修复没有在真实的 MacBook 上合盖验证过**，只用测试里模拟的电源和盖子状态走过各种组合。
- **颜色和 `whale pair` 的二维码没有在真实的 Windows 终端里看过。**
- **真实应用只验证了一小部分。** 自动化测试用的是模拟的服务。OpenSSH（含 scp、sftp、rsync、端口转发）、nginx 和 PostgreSQL 经私有访问在一个容器里走通过，见 [docs/results/v0.4.0/apps/](docs/results/v0.4.0/apps/README.md)；真实的 UDP 应用（游戏服务器、WireGuard、DNS）、NAS、远程桌面、VNC，以及 `login`、`link`、`public` 方式下的真实应用都没有验证，也没有完整走通真实的 Orca 配对。
- **Windows。** 自动化测试全部通过，包括 UDP 服务和直连的测试；后台服务、安装脚本和 MSI 都真实地跑过，但只在 GitHub 的 Windows Server 机器上。没有在个人的 Windows 电脑上用过，没有试过休眠唤醒，也没有试过 Windows 防火墙开着时的直连；arm64 只交叉编译过。
- **macOS。** 防火墙开着时第一次直连可能要点一次“允许”，没有在开着防火墙的 Mac 上试过。登录项与 Linux systemd 用户服务在真机上的行为（开机自启、休眠唤醒后的恢复）没有在真机上验证。
- **用真实 GitHub 账号从登录到批准的完整过程**，以及门户的网页在 Chrome 以外的浏览器里的表现。
- **后台服务从上一个正式版本自动更新到这一版**，包括预检和自动换回，没有在一台登录了的真机上验证过。
- **24 小时以上的长时间运行。**

性能数据和测量方法见 [docs/performance.md](docs/performance.md)。其中大部分是 0.3.0 的记录，都在模拟的网络上，没有在真实的公网上测过。不要把私钥、口令、`link` 地址或配对链接贴进 Issue。

<details>
<summary>维护者</summary>

本文件的全文会被 `scripts/package.py notes` 用作 GitHub Release 的正文，后面再接上 `CHANGELOG.md` 里对应版本的小节。所以它写给下载的人看，每个版本都要改，不留上一个版本的内容。

发布当天再核对一遍上面与外部状态有关的几句：各个渠道有没有上线，资产的个数与名字，哪些仍然没有验证。0.4.0 发布之后（2026-12-25），正式门户换成了它，Homebrew、APT、YUM、Scoop 和安装脚本都在 GitHub 的机器上实际装过一遍，见 [docs/productization.md](docs/productization.md#九合并之后)。0.5.0 发布当天（2026-12-26）正式门户换成了它；在容器里从 GitHub 全新安装、从 0.4.0 用 `whale update` 更新、从 APT 源安装各走过一遍，程序都自报 0.5.0。Homebrew 和 Scoop 的清单已经是 0.5.0，这一版没有在它们上面实际装过。0.6.0 发布当天（2026-12-26）正式门户先用候选版本 `v0.6.0-rc.2` 升级，并按[运维手册](docs/operations.md#更换门户的域名)搬到 `whalebridge.dev`，核对之后才打正式标签；发布流程里 Linux 软件源的地址（`LINUX_REPO_BASE_URL`）同一天换成了新域名。

怎样切一个版本、签名密钥怎样保管、各个渠道需要什么、出了问题怎样退回，都在 [docs/releasing.md](docs/releasing.md)。推送、打标签、创建 Release、部署官方门户、向任何渠道提交，每一次都要所有者当次明确授权。

</details>
