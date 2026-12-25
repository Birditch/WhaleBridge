# 验收记录：0.3.0

> **补记（2026-12-24，0.4.0 开发期间）。** 本文是 0.3.0 的记录，原文与数字没有改动，**不是 0.4.0 的验收记录**。0.4.0 做过的记在别处：自动化检查、两种内核上的测试和发布演练见[产品化说明](productization.md#八最后一次检查)，性能的复测见[性能对照](performance.md#040-的复测)，真实应用见[兼容测试的记录](results/v0.4.0/apps/README.md)。本文其余各项没有为 0.4.0 重做，其中有官方门户上的核对和真实 Mac 上的十步验收。
> 0.4.0 沿用同一套线协议，但账号模型、门户和命令行都改了，这里的数字和结论不能直接当作 0.4.0 的。
> 文中的命令、名称和限制以 0.3.0 为准：“公开地址”现在叫 `link` 地址，“私有模式”现在叫手工模式，`limits.bridges` 换成了 `limits.devices` 与 `limits.services`。
> 当时写的“流量没有配额”“Windows 没有后台服务和安装脚本”在 0.4.0 里已经变化，现状见 [roadmap.md](roadmap.md)。十步验收针对 0.3.0 的界面，不适用于 0.4.0。0.4 的那一份是 [acceptance-0.4.md](acceptance-0.4.md)：它是清单，还没有人照着做过。
> 0.4.0 把 Go 代码从仓库根目录分进了 `cmd/` 与 `internal/` 下的包。文中 `go test … .`、`go build … .` 这样的命令是对 0.3.0 的源码说的，在现在的布局里分别是 `./...` 和 `./cmd/whale`，文件名前面也多了所在的包，见 [development.md](development.md#代码在哪里)。
> **补记（2026-12-25）。** 文中“没有推送”“分支上的提交都在本机”说的是 12-24 的状态。`whalebridge-0.4` 分支连同 0.3.0 的全部提交在 2026-12-25 推送到了 GitHub，同一天合并进 `main`，工作流也在 GitHub 上跑过了，见[产品化说明](productization.md#九合并之后)。0.3.0 自己没有打过标签，没有单独发布过；文中“工作流没有在 GitHub 上跑过这一版”同样是 12-24 的状态。

2026-12-24。验收对象是分支 `whalebridge-0.3` 上的 0.3.0 候选版本，程序修订号 `76af393bfb1f`。这个提交之后只改了测试和文档，程序的源码没有变。0.1.0 和 0.2.0 的验收记录在这个文件的历史版本里。

## 结论

- **自动化检查全部通过。** `scripts/check.sh` 的 14 个阶段、PostgreSQL 下的门户测试、Linux 和 macOS 真实内核上的测试、发布流程的演练，见[自动化检查](#自动化检查)。
- **故障之后的恢复明显好于 0.2.0，平时的延迟和吞吐持平。** 两个版本在隔离实验台里逐轮交替运行，数字和方法见[性能对照](performance.md)。28 个故障场景里没有出现重复投递，也没有出现“以为成功、实际没有送达”。
- **官方门户已经部署并从公网核对过。** 见[官方门户上的核对](#官方门户上的核对)。
- **有几件事没有验证，不能据此作出承诺**：真实的跨境线路、真实的 Orca 配对、真机上的后台服务、用真实 GitHub 账号走完登录、24 小时以上的长稳、Windows 和 Homebrew。见[没有验证的](#没有验证的)。其中需要一台真实 Mac 的部分，整理成了[十步验收](#真实-mac-上的十步验收)，请所有者本人做一遍。

## 环境和范围

| | |
|---|---|
| 开发机 | Apple M6，12 核，macOS（Darwin 27.2.0 arm64）。Go 1.27.5，Python 3.15.3，Docker 29.5.2（Colima 虚拟机，Linux 6.8.0，8 核） |
| 实验台 | 开发机上的 Docker 容器，自带网络命名空间，`tc netem` 模拟延迟、丢包和带宽。只用临时生成的证书和模拟的目标服务 |
| 官方门户 | `bridge.birditch.net`。AWS 东京的一台 Linux 主机，与其他站点共用。中继和门户在一个容器里，宿主机上的 nginx 终结 TLS，数据库是宿主机上的 PostgreSQL |
| 线上实测的出发点 | 开发机。它的出口经过代理，到东京的往返约 11 毫秒，**不代表国内直连线路** |

本轮遵守的限制：

- 没有登录或改动旧的日本中继，没有切换旧线路。
- 没有在开发机上安装系统启动项，没有运行 `brew install`。后台服务的安装和卸载只用替身程序测过。
- 没有读取真实的配对链接、客户端私钥和账号数据，没有启动第二个 Orca，没有做真实的 Orca 配对。
- 没有打开仓库里被忽略的旧版私人备份，没有把旧版程序复制进新产品。
- 实验台和测试只用动态端口或自己的网络命名空间，没有占用 6768、21006、22006、24443、19441、17681 这些端口。
- 没有推送、打远程标签或发布。分支上的提交都在本机。

## 任务书九个阶段的对照

| 阶段 | 做了什么 | 证据 | 没有做到的 |
|---|---|---|---|
| 1 架构审查 | 逐文件读完 0.2.0，先在实验台里建立基线，再分级列出问题。0.2.0 的 13 项、本轮新代码里发现的 34 项，每项写明根因、处置和验证；另有一张表记下后来被推翻的判读 | [优化报告](optimization-report.md)；基线数据 `results/v0.3.0/baseline-0.2.0/` | — |
| 2 性能优化 | 数据面重写：持续读取的空闲池、两阶段占用、验证纪元、拨号闸门、接入端预热与并行第二条路径、失联的流主动断开、监测连接的密集探测。做过传输方式的对比实验，结论是保留每条流一条连接 | [架构文档](architecture.md)；[性能对照](performance.md)；[传输实验](../bench/transport/README.md) | 平时的延迟和吞吐没有改善，本来就接近线路往返。被连接的电脑一侧比访问一侧慢时，新建一条连接要多等一个往返 |
| 3 长期稳定性 | 28 个故障场景各 5 轮；2 小时长稳 1 次，此前的构建上 30 分钟 3 次；提供 24 小时、72 小时的脚本 | [性能对照](performance.md#长时间运行)；`bench/soak.py` | **最长只跑了 2 小时。** 24 小时和 72 小时没有跑 |
| 4 管理系统产品化 | 门户：首页汇总、面板（电脑、API 密钥、端到端检查）、管理员页，全中文，桌面和手机宽度，深色模式。中继的管理端仍然只监听回环，没有匿名接口 | `TestHub*`、`TestApprovalNamesThePlace`、`TestListsShutOutEnrolledComputers` 等门户测试；[官方门户上的核对](#官方门户上的核对) | 手机只在模拟的窗口宽度下看过，没有真机 |
| 5 Orca 集成 | 每台电脑一个公开地址，`whale pair` 把它交给 Orca 自己的 `orca pair --address`。协议、配对和端到端加密都是 Orca 原样的 | [Orca 集成](orca-integration.md)；`TestPair*` | **没有做真实的 Orca 配对**，依据是 Orca 的公开文档和源码 |
| 6 安装和部署 | 安装脚本、`whale up` 一条命令登记并装后台服务、自动更新（签名、预检、换回）、`whale uninstall`、门户的部署脚本 `scripts/deploy-hub.sh` | [SETUP.md](../SETUP.md)；[运维手册](operations.md)；`TestInstallScript`、`TestKeeper`、`TestUpdate*` | Homebrew 的 tap 没有建，公式没有实际安装过。真机上的 launchd 没有验证 |
| 7 质量和安全 | 一个 Go 可执行文件，5 个直接依赖。TLS 1.3 双向证书，每台电脑单独授权，转发目标固定，没有任意目标的代理。静态检查和漏洞扫描清零 | [SECURITY.md](../SECURITY.md)；`scripts/check.sh` 的 `lint`、`vuln` 阶段 | 公开地址与门户同名，根治要单独的域名 |
| 8 性能测试 | 延迟矩阵、故障恢复、长稳、混合版本互通、官方门户上的四种摆法、本机回环上与 0.2.0 和旧版 revtcp 的对照 | [性能对照](performance.md)；原始数据 `results/v0.3.0/` | 真实跨境线路没有测。**旧版 revtcp 这一轮没有重跑**，用的是 0.2.0 发布时同一台机器、同一个脚本的记录，靠 0.2.0 两次都测来衔接 |
| 9 Actions 和发布 | `ci.yml` 跑与本机相同的 `check.sh`；`release.yml` 只在版本标签上构建、签名、发布 14 个文件。发布流程在本机演练过 | [RELEASE.md](../RELEASE.md)；`scripts/release.sh` | **没有推送，没有发布。** 工作流没有在 GitHub 上跑过这一版 |

## 自动化检查

在提交 `8bdb086` 的干净工作区上运行。它与被测程序的提交 `76af393` 相比，只多了一个测试里时限的调整、文档和测量记录，程序的源码相同；同样的检查此前在 `76af393` 上也全部通过。

| 检查 | 命令 | 结果 |
|---|---|---|
| 全部 14 个阶段 | `./scripts/check.sh` | 全部通过，共 232 秒 |
| 单元和端到端测试 | `go test -count=1 .` | 通过，135 个测试函数，104 秒 |
| 竞态检测 | `go test -race -count=1 .` | 通过，106 秒 |
| Linux 真实内核 | 容器里以 `WB_KERNEL_TEST=1` 运行 `-test.run Kernel` | 6 项通过。静默的监测连接 6.7 秒由内核结束 |
| macOS 真实内核 | `WB_SILENT_PEER=… go test -run TestDarwin .` | 3 项通过。断 3 秒保住连接，彻底静默后 6.9 秒结束 |
| 门户在 PostgreSQL 上 | `WHALEBRIDGE_TEST_POSTGRES=… go test -run TestHub .`，数据库是 `scripts/compose.test-postgres.yaml` 起的一次性容器 | 14 项通过，11 秒 |
| 实验台工具 | `python3 -m unittest discover -s bench/tests` | 29 项通过 |
| 打包规则 | `python3 scripts/test_package.py`、`python3 scripts/package.py audit` | 16 项测试通过；638 个已跟踪的文件符合发布规则，版本引用统一为 0.3.0 |
| 发布演练 | `./scripts/release.sh v0.3.0` | 通过。生成并核对了 13 个发布文件：六个平台的程序、两个架构的镜像包、源码连同程序的打包、`SETUP.md`、Homebrew 公式、`RELEASE.json` 和 `SHA256SUMS`。程序报告 `WhaleBridge 0.3.0 (8bdb086ad536)`。更新清单没有签名，签名由发布任务用受保护的密钥完成；没有推送，没有发布，演练的产物已经删除 |

实验台里的结果另见[性能对照](performance.md)：28 个故障场景各 5 轮、延迟矩阵 16 格各 5 轮，两个版本逐轮交替；六种混合版本的组合；2 小时长稳。

## 官方门户上的核对

线上运行的是与被测程序同一个提交的构建（镜像 `whalebridge:0.3.0-76af393bfb1f`），由 `scripts/deploy-hub.sh` 部署。下面各项是 2026-12-24 从开发机经公网核对的。

| 核对的事 | 结果 |
|---|---|
| 容器 | 状态 `healthy`，`/healthz` 返回 200 |
| HTTPS | HTTP 跳转到 HTTPS（301）。TLS 1.3，Let's Encrypt 签发的证书，2027-03-23 到期，由宿主机的 nginx 终结。域名直接解析到服务器，不经过 CDN |
| 页面和接口 | 首页、面板、粘贴链接页、给 AI 的安装说明、安装脚本、公开汇总都返回 200。没有登录时接口返回 401，`/auth/github` 跳转到 GitHub（302）。公开地址只接受 WebSocket，普通请求得到 426。不存在的路径返回 404 |
| 安全响应头 | `Strict-Transport-Security`、`Content-Security-Policy`（`default-src 'none'`、`frame-ancestors 'none'`）、`X-Frame-Options: DENY`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer`、`Cross-Origin-Opener-Policy`、`Permissions-Policy` 都在，页面一律 `no-store` |
| 下载 | 六个平台的程序、`SHA256SUMS`、`RELEASE.json` 和它的签名都能下载。六个程序的 SHA-256 与清单一致，三个清单文件与本机构建的逐字节相同 |
| 更新检查 | 用这一版的程序运行 `whale update --check`：清单验签通过，答复“已是最新版本 0.3.0。” |
| 安装脚本 | 在开发机（临时目录，不装后台服务）和服务器上各跑通一次 |
| 页面 | 首页、面板和管理员页在桌面和手机宽度、浅色和深色下看过，没有横向溢出，控制台没有报错。面板是用一个合成的会话看的 |
| 端到端 | 合成的测试账号下登记两台测试用的“电脑”，经公开地址和私有模式共 60895 个请求，失败 2 个，都出在测量用的线路上、没有到达门户。经过和对照见[性能对照](performance.md#官方门户上的实测) |
| 故障 | 杀掉并拉起中继 4 次，两台电脑上的程序各 4 次，都自己恢复。电脑上的程序被杀的 8 轮里没有请求失败；中继被杀的 4 轮里，公开地址上 1504 个请求有 4 个得到 502 |
| 连续重启中继 | 15 次，两台电脑每次都在同一秒或下一秒重新在线，中继没有记下别的警告 |

官方门户的 `bridge.yaml` 里并发上限是 `limit: 8192`、排队上限是 `queue: 1024`。线上只核对到跳转至 GitHub 为止，没有用真实的 GitHub 账号登录。

测完之后，测试账号连同它名下的两台电脑、密钥和审计记录都已从数据库里删除，服务器上的测试程序和目录也已清掉。门户现在没有任何用户，公开汇总是零。

## 真实 Mac 上的十步验收

下面十步要用到真实的 GitHub 登录、真实的 launchd 和真实的 Orca，本轮都没有授权操作，需要所有者本人在一台真实的 Mac 上做。全部做完大约 20 分钟。遇到不符的地方，请把 `whale status --json` 的输出和日志（`~/Library/Logs/WhaleBridge/whale.log`）附在 Issue 里，粘贴前删掉“地址”一行。

准备：一台装着 Orca、能上网的 Mac，下面叫“这台 Mac”；另一台装着 Orca 的电脑，或者一部装了 Orca 的手机，下面叫“另一台设备”。两者最好不在同一个网络里，例如手机走蜂窝网络。

| 步骤 | 做什么 | 应该看到 | 不符时 |
|---:|---|---|---|
| 1 | 这台 Mac 上执行 `curl -fsSL https://bridge.birditch.net/install.sh \| sh -s -- up` | 脚本下载并核对程序，装到 `~/.local/bin/whale`。随后浏览器打开批准页，终端里显示同一条链接和一个验证码 | 浏览器没有打开：手动打开终端里的链接 |
| 2 | 浏览器里用 GitHub 登录，核对页面上的验证码与终端里的一致，点批准 | 页面标题是“要让这台电脑使用你的账号吗？”，“批准后”一行写着：新增一台电脑“这台 Mac 的名字”，分配一个新地址。批准后终端显示“已登记：这台 Mac 的名字” | 登录后不能批准：页面下方会写原因。账号被停用或不在名单里时见[故障排查](troubleshooting.md) |
| 3 | 打开“系统设置 → 通用 → 登录项与扩展” | “允许在后台”的列表里有 whale。程序没有签名，显示的是可执行文件的名字 | 没有：执行 `launchctl print gui/$(id -u)/net.birditch.whalebridge`，看它是否已经加载 |
| 4 | 新开一个终端，执行 `whale status` | 版本 0.3.0；这台 Mac 的名字和账号；状态“已连上服务器，Orca 可以被访问”；一个 `wss://bridge.birditch.net/t/…` 地址；后台服务“运行中（进程 …），登录后自动启动” | 状态写着“Orca 没有在这台电脑上运行”：打开 Orca。Orca 的端口不是默认的 6768 时，用 `whale up --target` 指定 |
| 5 | 执行 `whale pair`，给手机用 `whale pair --mobile` | Orca 打印一条访问链接，或显示二维码。链接里通告的是第 4 步的地址 | 找不到 Orca 的命令行：按提示在 Orca 里手动操作，见 [Orca 集成](orca-integration.md) |
| 6 | 另一台设备上，在 Orca 的 Settings → Remote Orca Servers 里添加这条链接，或者扫码 | 连接成功，能打开这台 Mac 上的终端，输入有回显 | 连不上：先看这台 Mac 上的 `whale status`。再在另一台设备的浏览器里打开那个地址（把 `wss` 换成 `https`），应当得到 426；得到 404 说明地址不对 |
| 7 | 保持第 6 步的终端开着，把这台 Mac 的 Wi-Fi 关掉 10 秒再打开 | 另一台设备上的会话断开，Orca 自己重连后恢复。`whale status` 几秒内回到“已连上服务器” | 超过 30 秒没有恢复：附上日志 |
| 8 | 重启这台 Mac，登录后什么都不做，等 30 秒，在另一台设备上重新连接 | 不需要任何操作就能连上。Orca 要先设成登录时自动打开 | 连不上：`whale status` 的“后台服务”一行会写明原因 |
| 9 | 执行 `whale down`，再执行 `whale status`；然后执行 `whale up` | `down` 显示“已停止后台服务，并取消登录时自动启动。登记还在，whale up 随时恢复。”状态变成“没有连接：后台服务已经用 whale down 停掉”，登录项里的 whale 消失。`up` 之后不用再登录，几秒内回到已连上，地址不变 | `down` 报告没有停掉：按它打印的命令手动执行，并附上输出 |
| 10 | 执行 `whale uninstall`，按提示确认 | 逐行列出：已从账号里注销这台电脑、已停止后台服务并删除它的文件、已删除登记和密钥、已删除日志、已从 shell 配置里去掉安装时加的 PATH 设置、已删除程序。之后 `ls ~/Library/LaunchAgents/net.birditch.whalebridge.plist ~/Library/Application\ Support/WhaleBridge ~/Library/Logs/WhaleBridge ~/.local/bin/whale` 全部不存在，门户面板里这台电脑也消失 | 有没能完成的行：它会逐条写明并以非 0 结束，按提示处理并反馈 |

做完第 10 步，这台 Mac 上不应留下鲸桥的任何文件。想继续用，重新执行第 1 步。

与验收有关的三件事：

- **无人值守的 Mac 要开自动登录。** 后台服务是用户级的登录项，有用户登录之后才运行，重启后停在登录窗口的 Mac 连不上。在“系统设置 → 用户与群组”里设置自动登录。开了 FileVault 的 Mac 不能自动登录，断电重启后要有人输入一次密码。
- **合上盖子的笔记本会睡眠。** 接着电源时后台服务会阻止闲置睡眠，合盖睡眠不归它管。
- **Orca 第一次给别的设备配对时，可能扩大自己的监听范围。** 这是 Orca 自己的行为，见 [Orca 集成](orca-integration.md)。

## 没有验证的

- **真实的跨境线路。** 实验台模拟不了运营商的限速、绕路和晚高峰。线上实测的出发点经过代理，往返只有约 11 毫秒，线路自己还有零星的丢包。
- **真实的 Orca。** 没有做配对，没有用 Orca 的客户端连接，负载是按 Orca 的行为写的模拟程序。
- **真机上的后台服务。** launchd 和 systemd 的安装、开机自启、休眠唤醒只用替身测过。
- **用真实的 GitHub 账号登录。** 门户的登录回调、批准页和登记用测试替身覆盖。线上只核对到跳转至 GitHub 为止，面板是用一个合成的会话看的。
- **24 小时以上的长时间运行。** 实验台上最长 2 小时，没有注入故障。
- **对正式发布版本的自动更新。** 0.3.0 是第一个带这项功能的版本，要等下一个版本才能验证。预检、换回和跳过版本用测试覆盖。
- **Windows。** 只做了交叉编译和 `go vet`。
- **Homebrew。** 公式由发布流程生成，没有 tap，没有实际安装过。
- **GitHub Actions。** 工作流没有在 GitHub 上跑过这一版。本机的 `check.sh` 与它跑的是同一套。
- **在旧的日本中继上升级。** 只有方案，见[迁移说明](migration.md)，没有执行。

## 复现

```sh
./scripts/check.sh                       # 全部 14 个阶段，约 4 分钟
go test -count=1 .
go test -race -count=1 -timeout 30m .

# Linux 真实内核上的测试，需要 Docker
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c -o bench/bin/strand.test .
docker run --rm --cap-add NET_ADMIN -e WB_KERNEL_TEST=1 -v "$PWD/bench/bin:/w:ro" \
  --entrypoint /w/strand.test wbbench-lab:7bb176bef387 -test.run Kernel -test.v

# 实验台，两个版本逐轮交替，见 bench/README.md
OLD=dist/github-v0.2.0/whalebridge-linux-arm64
NEW=bench/bin/whalebridge-linux-arm64
for n in 1 2 3 4 5; do
  python3 bench/recover.py --label release-0.2.0 --bin $OLD --rounds $n --resume
  python3 bench/recover.py --label release-0.3.0 --bin $NEW --rounds $n --resume
done
for n in 1 2 3 4 5; do
  python3 bench/run.py --label release-0.2.0 --bin $OLD --quick --rounds $n --resume
  python3 bench/run.py --label release-0.3.0 --bin $NEW --quick --rounds $n --resume
done
python3 bench/compare.py release-0.2.0 release-0.3.0 --write
python3 bench/soak.py --label release-0.3.0 --bin $NEW --duration 2h

# 发布演练，不推送
./scripts/release.sh v0.3.0
```

macOS 内核测试的准备方法写在 `netopt_darwin_test.go` 的开头。24 小时长稳把 `--duration` 换成 `24h`。
