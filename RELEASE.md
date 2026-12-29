## WhaleBridge 鲸桥 0.8.3

把自己电脑上的服务安全地接出去：SSH、网页应用、HTTP 接口、WebSocket 应用、NAS 管理页、远程桌面，或者任何 TCP、UDP 服务。不需要公网 IP，不用在路由器上开端口。默认只有你自己账号里的其他设备能连。

### 这个版本变了什么

这一版修一件事：中继换了地址，电脑自己找过去。接口、配置和数据库均无变更。

- **连不上中继时，十几秒就去问门户它在哪里。** 以前要等到下一次对账，最长 15 分钟；电脑上开着会给每个域名都编一个地址的代理时，老域名看上去还能连，更看不出原因。
- **`whale login` 真的会换到新中继，`whale connect` 跟着中继走**，本机端口不变。
- **`whale netcheck`、`whale relay status`、`whale doctor` 说清楚是中继换了地址**，不再报“这个端口上的可能不是鲸桥中继”。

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
sudo apt-get install ./whalebridge_0.8.3_amd64.deb        # Debian、Ubuntu
sudo dnf install ./whalebridge-0.8.3-1.x86_64.rpm         # Fedora、RHEL 系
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
| `whalebridge_0.8.3_amd64.deb`、`whalebridge_0.8.3_arm64.deb` | Debian、Ubuntu 安装包。包本身没有签名 |
| `whalebridge-0.8.3-1.x86_64.rpm`、`whalebridge-0.8.3-1.aarch64.rpm` | Fedora、RHEL 系安装包。包本身没有签名 |
| `whalebridge-0.8.3-x64.msi`、`whalebridge-0.8.3-arm64.msi` | Windows 安装包，实验性，没有代码签名 |
| `whalebridge-docker-linux-arm64.tar.gz`、`whalebridge-docker-linux-amd64.tar.gz` | 中继与门户的镜像归档，用 `docker load` 导入。没有推送到任何镜像仓库 |
| `whalebridge-v0.8.3.tar.gz` | 完整包：六个程序、源码、文档和部署模板 |
| `SETUP.md` | 完整包的说明：怎样核对、试运行，以及用它部署一套不带门户的中继 |
| `whalebridge-0.8.3.cdx.json` | CycloneDX 格式的依赖清单：Go 模块，和构建门户网页用到的 npm 包 |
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
- 已安装的程序只接受带发布签名、版本更高、校验和一致并且试运行通过的更新。由 deb、rpm、MSI 或 Homebrew 安装的程序，后台服务不替它更新：Homebrew 装的，运行 `whale update` 会让 Homebrew 来更新；其余的由各自的包管理器更新。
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
- **收款没有接过真实的支付平台。** 套餐、年付设备扩容、流量包与订单续付/取消流程只用测试和预览里带 RSA 签名的模拟易支付平台验证过。上线前请用一笔最小金额的真实订单走一遍，见[运维手册](docs/operations.md#套餐流量包与收款)。
- **经 Homebrew 更新没有在真实的 Mac 上跑过。** 在 Homebrew 自己的 Linux 容器里走通过：只检查、以 root 运行被拒、Homebrew 那里还没有新版本、真的从旧版本装到 0.7.0；那一次用的是本机搭的 tap。0.7.1 发布之后，在同样的容器里从真实的 tap 装过一遍，`brew test` 通过；让 `whale update` 经真实的 tap 把 0.7.1 更新到更新的版本，要等下一个版本发布才走得到。macOS 上 Homebrew 的目录不同（`/opt/homebrew`），代码按程序所在的位置找 `brew`，两种目录测试里都有，真机没有人跑过；更新之后后台服务自己换用新程序这一步，在 Homebrew 的安装上也只有自动化测试走过。
- **重新排过的控制台和管理后台只在 Chrome 里看过**，手机是用 Chrome 模拟的宽度，对着的是本机起的门户和合成的账号。列表没有分页，账号或设备有几百个时会很长。
- **0.7.0 加的流量、设备和账号页面只在 Chrome 里看过**，对着的是本机起的门户和合成的账号。导出一个账号的文件中途断开时浏览器不留下残缺的文件，这一点只用本机的一个小服务器试过，没有在真实的门户和 nginx 后面试过；超过 500 行的导出没有从浏览器里看过。
- **电脑的情况在 Windows 上只在 GitHub 的 Windows Server 机器上取过**：取到的是 Windows Server 2025、4 个处理器、16 GiB 内存、在虚拟机里、语言 en-US、时区 UTC，和那种机器的规格相符。不在 UTC 的时区、夏令时的切换，以及个人的 Windows 电脑上取到什么，都没有看过。
- **数据库不应答时的表现只实测了两样**：一轮记账最多等 7 秒，停止门户用了 17 秒。登录和控制台“几秒后回答 503”是照代码里的时限写的。
- **从带着 0.7.0 新表的数据库退回 0.6**，只在 SQLite 上对 0.6.0 试过，PostgreSQL 上没有试。
- **官方门户的网页服务地址是 0.7.0 发布当天才开通的。** 官方门户 2026-12-27 起给网页服务配了域名：`whale service add web <端口>` 接出的服务有一个 `https://<名字>-<随机>.t.whalebridge.dev` 的地址，只有你自己用 GitHub 账号登录之后才打得开。域名、证书和门户的回答从外面核对过，**没有拿真实的网页服务在浏览器里走完登录**。这个域名在门户自己的域名下面，也没有登记进 Public Suffix List，所以不同人的服务在浏览器看来是同一个站点：`login` 方式由门户拦住别的服务借浏览器发来的请求；`public` 方式的服务要靠它自己的登录，见[安全模型](docs/security.md#56-网页域名之间同站问题)。证书 2027-03-26 到期，目前要手工续。
- **“装着 Docker 的电脑反复下线上线”是在容器里复现和验证的**：给一块网卡增删地址六次，0.6.0 和 0.7.0 的候选版本各断开重连 30 次，修好之后 0 次。没有在碰到问题的那台真实电脑上验证过，它要更新到 0.7.0 或之后的版本。接管全部流量的 VPN 连上、断开时该重新登记的那一半，只在测试里用假的出口地址走过。
- **接出之前检查常用端口**：认 SSH 对着容器里真正的 OpenSSH 10.0 试过；提问只在 macOS 的终端里看过，没有在 Windows 的终端里看过。VNC、远程桌面只用测试里扮演的程序走过。
- **换域名在官方门户上做过一次。** 官方门户随 0.6.0 从 `bridge.birditch.net` 搬到了 `whalebridge.dev`，0.6.1 修了搬家后 `whale pair` 被拒的问题。电脑更新到 0.6.0 之后自己跟到新地址，在官方门户的日志里看到过一次。搬家期间用真实的 GitHub 账号经老地址转回来登录，只在测试里走过。0.5 和更早的电脑不会自己跟到新地址，要先更新。
- **换中继的地址在官方门户上做过一次。** 2026-12-29 从 `bridge.birditch.net:30643` 换到 `relay.whalebridge.dev:30643`，那时在线的电脑是 0.6.0 到 0.8.2：一台手工重启了后台服务，其余都在下一次对账时自己换了过去，最慢的断了 13 分多钟。这一版十几秒就换的办法只在测试里走过，没有再拿官方门户换一次地址来试。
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

发布当天再核对一遍上面与外部状态有关的几句：各个渠道有没有上线，资产的个数与名字，哪些仍然没有验证。0.4.0 发布之后（2026-12-25），正式门户换成了它，Homebrew、APT、YUM、Scoop 和安装脚本都在 GitHub 的机器上实际装过一遍，见 [docs/productization.md](docs/productization.md#九合并之后)。0.5.0 发布当天（2026-12-26）正式门户换成了它；在容器里从 GitHub 全新安装、从 0.4.0 用 `whale update` 更新、从 APT 源安装各走过一遍，程序都自报 0.5.0。Homebrew 和 Scoop 的清单已经是 0.5.0，这一版没有在它们上面实际装过。0.6.0 发布当天（2026-12-26）正式门户先用候选版本 `v0.6.0-rc.2` 升级，并按[运维手册](docs/operations.md#更换门户的域名)搬到 `whalebridge.dev`，核对之后才打正式标签；发布流程里 Linux 软件源的地址（`LINUX_REPO_BASE_URL`）同一天换成了新域名。0.6.1 发布当天（2026-12-27）正式门户先用候选版本 `v0.6.1-rc.1` 升级，三台在线的设备两秒内连回，新老两个地址核对无误之后才打正式标签；正式版发布后门户换成了它，在容器里全新安装、从 0.5.0 和 0.6.0 用 `whale update` 更新、从 GitHub 上的安装脚本和新域名的 APT 源安装各走过一遍，程序都自报 0.6.1。Homebrew 和 Scoop 的清单是 0.6.1，没有在它们上面实际装过。0.7.0 发布当天（2026-12-27）正式门户先用候选版本 `v0.7.0-rc.1` 升级：数据库备份结束之后才部署，启动时六张表和一列自动建好，四台在线的设备两秒内连回，日志里没有警告，新老两个地址核对无误之后才打正式标签。这一版第一次推送时 Windows 的检查没有通过：六个测试失败，另一个慢到让整套测试超过了时限，都是测试自己按别的系统写的，程序没有改；改完全部通过才打的候选标签。`v0.7.0-rc.1` 在官方门户上跑的头十几分钟里，一台当天从门户的安装脚本装上它的 Linux 电脑在三分钟里把自己的五条登记各断开重连了二十多轮：后台服务把本机任何一块网卡的地址变化都当成换了网络，这个毛病从 0.3 就有，是新加的设备事件让它显了出来。修好之后连同“接出 SSH 之前先看 22 端口”一起打了 `v0.7.0-rc.2`，它的发布流水线两次都被测试挡住，没有发布出来：一次是测试等门户回答时被门户自己对带签名请求的限流卡住，一次是测试赶在一条流的连接关上之前去试它。两处都是测试的时序问题，在慢的机器上才偶尔出现，各自复现、改好之后打了 `v0.7.0-rc.3`。它的流水线也没有过，同样没有发布出来：带竞态检测的那一遍里，一个测试向门户登记服务的请求等了 30 秒没有等到回答。同一份代码在别处怎么跑都不再出现，直到下一次推送在同一台自托管的流水线机器上按超时失败，堆栈里看到测试停在 SQLite 等磁盘落盘上：那台机器的磁盘当天很忙。测试每改一次状态、每提交一次数据库都等落盘，整个包跑一遍要等四万六千次；测试写下的东西用不着这个，改成不等之后只剩七百多次。在容器里给每次落盘加 5 毫秒延迟，改之前和流水线上一样超时，改之后照常通过。正式的程序没有变，仍然每次都等。测试不等磁盘之后跑得快了，又显出门户的一个小毛病：重新启动之后记下的设备事件，可能排到重启前最后几条的前面（事件来得比一毫秒一条还快时，时间记得比时钟略微超前，重启后不记得这个超前量）。门户现在启动时接着最新一条事件的时间往下记。发布出来的候选版本是 `v0.7.0-rc.4`；程序和 `rc.2` 相比就多了这一处改动，另外给那个限流的数值起了一个名字，落盘的三处多了一个只在测试进程里成立的判断。`rc.4` 发布之后（19:29 UTC）官方门户换成了它：先备份数据库，签名和校验和在服务器上核对过，拿线上配置的副本预检通过；四台在线的设备在门户启动后两秒内连回，日志里没有警告，重启前后的设备事件顺序是对的，新老两个地址和网页域名核对无误，之后才打正式标签。正式标签的发布流水线第一次也没有过：引擎的一个直连测试要求重启后 275 毫秒内约成直连，那台机器当时用了 292 毫秒。标签指的提交里程序没有问题，所以没有动标签，重跑了失败的那一项，通过后发布；这个测试和同组的另外两个随后在 `main` 上改成不靠这么短的时间。正式版发布后（20:33 UTC）官方门户换成了它，三台在线的设备两秒内连回，日志里没有警告。在容器里从门户的安装脚本、GitHub 上的安装脚本和 APT 源全新安装各走过一遍，从 0.5.0、0.6.0、0.6.1、`v0.7.0-rc.1` 和 `v0.7.0-rc.4` 用 `whale update` 更新各走过一遍，程序都自报 0.7.0。Homebrew 和 Scoop 的清单是 0.7.0，没有在它们上面实际装过。同一天官方门户给网页服务配了域名 `t.whalebridge.dev`。 0.7.1 发布当天（2026-12-28）两台自托管的流水线机器都不在线，由推送触发的 `test`、`web`、`cross-build` 三项一直排队；仓库变量 `LINUX_RUNNER` 临时从 `dev` 改成了 `ubuntu-latest`，这一版从推送到发布，这三项都在 GitHub 的机器上跑。正式门户先用候选版本 `v0.7.1-rc.1` 升级（08:36 UTC），三台在线的设备两秒内连回，日志里没有警告。在线上的页面里看到英文下浏览器标签上的标题是中文：页面装好之后换成英文的标题，1 毫秒之内又被框架写回导出时的那个，首页和批准页 0.6.0 起就是这样。修好之后打了 `v0.7.1-rc.2`，门户 09:08 UTC 换成它，在线上逐页核对之后才打正式标签。正式标签的发布流水线第一次没有过：带竞态检测的那一遍里，引擎的直连测试 `TestEarlierChangeOfNetworkDoesNotSkipThePause` 说“刚建好就断的直连应当隔两秒再约，只隔了 52 毫秒”。这一次不是测试的时序问题，是程序里一处 0.5.0 起就有的小毛病：接入端自己放弃一条不通的直连时，对端随即经中继把约见收掉，两件事只差 50 到 200 微秒，接入端先看到哪一件是随机的；先看到后一件时，这次失败不按“刚建好就断”处理，不停顿就再约，也不给那个地址记一次。在本机只让接入端晚一步看，把这个顺序强制出来：旧的处理三次都失败，只隔 33 毫秒；改过的三次都通过。标签指的提交在这一点上和 0.7.0 一样，所以没有动标签，重跑了失败的那一项，通过后发布（09:30 UTC）；修复和对着这一处的新测试在 `main` 上，进下一个版本，见变更记录。正式版发布后门户换成了它（09:32 UTC），在线的两台设备一秒内连回，日志里没有警告；第三台在这之前（09:14 UTC）自己掉线了，和升级无关。在容器里从门户的安装脚本、GitHub 上的安装脚本、APT 源和 YUM 源全新安装各走过一遍，从 0.6.1、0.7.0、`v0.7.1-rc.1` 和 `v0.7.1-rc.2` 用 `whale update` 更新各走过一遍，程序都自报 0.7.1。Homebrew 这一次实际装过：在 Homebrew 自己的 Linux 容器里从 `birditch/tap` 装上 0.7.1，`brew test` 通过，`whale update` 说已是最新；macOS 上没有装过。Scoop 的清单是 0.7.1，没有实际装过。

怎样切一个版本、签名密钥怎样保管、各个渠道需要什么、出了问题怎样退回，都在 [docs/releasing.md](docs/releasing.md)。推送、打标签、创建 Release、部署官方门户、向任何渠道提交，每一次都要所有者当次明确授权。

</details>
