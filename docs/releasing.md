# 发布

本文面向维护者：怎样切一个版本，签名密钥怎样保管，各个分发渠道需要什么、现在到了哪一步，出了问题怎样退回去。运维一个门户看 [operations.md](operations.md)，检查与测试看 [development.md](development.md)。

**现状（2026-12-24）：**

- **0.4.0 没有发布。** 没有标签，没有 GitHub Release，没有向任何渠道提交过。仓库里最新的标签和 Release 是 v0.2.0；0.3.0 也没有发布过。
- 本文按仓库里的脚本与工作流写成。工作流的签名与各渠道的作业**从来没有实际运行过**，需要的 GitHub 环境、机密、外部仓库和账号都要所有者去建，见[需要运营者提供](#需要运营者提供)。
- 推送、打标签、创建 Release、部署官方门户、向任何渠道提交，每一次都要所有者当次明确授权。

## 版本与标签

| 标签 | 是什么 | 去向 |
|---|---|---|
| `vX.Y.Z` | 正式版本 | GitHub Release，标为最新；配置好的各个渠道 |
| `vX.Y.Z-rc.N` | `X.Y.Z` 的候选版本 | GitHub 的 pre-release，不标为最新；**不进任何渠道** |

- 版本号的唯一来源是 `internal/version/version.go` 里的 `var Current`。候选版本的源码里写的仍是 `X.Y.Z`，`-rc.N` 只在标签上，由 `scripts/release.sh` 传给构建。
- 候选版本只适合手工安装试用。更新**送出去**的只有正式版本：门户的下载目录里放候选版本不会被当作可更新的版本，清单里写着候选版本号的也不认。
- 装了候选版本 `X.Y.Z-rc.N` 的程序把自己排在 `X.Y.Z` 之前：门户提供 `X.Y.Z` 或更新的正式版时，它和别的版本一样更新过去（`whale update`，或后台服务自动更新），新版本连不上服务器时换回的也是这个候选版本。它不会从一个候选版本更新到另一个候选版本，那要手工重装。
- 门户按 `X.Y.Z` 对待 `X.Y.Z-rc.N`：最低版本的门槛看的是它对应的正式版，设备列表里显示的是带 `-rc.N` 的原样。
- 标签指向的提交必须已经在 `origin/main` 的历史上，并且与源码里的版本一致，否则发布流程第一步就停下。
- 已经发布的标签不要移动或重用。发布流程不会覆盖已有的 Release。

## 一个 Release 里有什么

`scripts/release.sh` 在 `.release/` 里生成 20 个文件，发布流程再加两份签名，一共 22 个。清单由 `scripts/package.py verify` 核对，多一个或少一个都不通过。

| 文件 | 数量 | 内容 |
|---|---|---|
| `whalebridge-<系统>-<架构>[.exe]` | 6 | 程序：darwin、linux、windows，各 amd64、arm64 |
| `whalebridge_<版本>_<amd64\|arm64>.deb` | 2 | Debian、Ubuntu 安装包，**包本身没有签名** |
| `whalebridge-<版本>-1.<x86_64\|aarch64>.rpm` | 2 | Fedora、RHEL 系安装包，**包本身没有签名** |
| `whalebridge-<版本>-<x64\|arm64>.msi` | 2 | Windows 安装包，**没有代码签名** |
| `whalebridge-docker-linux-<架构>.tar.gz` | 2 | 镜像归档，用 `docker load` 导入。没有推送到任何镜像仓库 |
| `whalebridge-v<版本>.tar.gz` | 1 | 完整包：六个程序、源码、文档和部署模板 |
| `whalebridge-<版本>.cdx.json` | 1 | CycloneDX 格式的依赖清单：程序用到的 Go 模块，和构建网页用到的 npm 包（取自 `web/package-lock.json`，不含开发工具）。页面里的 React 是 Next.js 自己包里带的那一份，清单里它算在 `next` 名下，准确的版本写在 `NOTICE` 里 |
| `whalebridge.rb` | 1 | Homebrew 公式 |
| `SETUP.md` | 1 | 安装说明 |
| `RELEASE.json` | 1 | 自动更新用的清单：版本号，六个程序的大小与 SHA-256 |
| `SHA256SUMS` | 1 | 以上各文件的校验和 |
| `RELEASE.json.sig` | 1 | 清单的 Ed25519 签名，给已安装的程序核对。发布流程添加 |
| `SHA256SUMS.sig` | 1 | `SHA256SUMS` 的签名，OpenSSH 格式，给人和安装脚本核对。发布流程添加 |

发布流程还会尝试生成 GitHub 的构建来源证明。这一步允许失败，不保证每个版本都有。

macOS 的程序没有 Apple Developer ID 签名和公证，Windows 的程序和 MSI 没有 Authenticode 签名。

任何人都可以核对下载：

```sh
sha256sum -c --ignore-missing SHA256SUMS
ssh-keygen -Y verify -f packaging/allowed_signers -I whalebridge-release \
  -n whalebridge-release -s SHA256SUMS.sig < SHA256SUMS
```

`packaging/allowed_signers` 里是发布公钥，应当取自你信任的来源，而不是与下载放在一起的那份。

## 发布签名密钥

一把 Ed25519 密钥，签两样东西：`RELEASE.json` 和 `SHA256SUMS`。

| 一半 | 在哪里 |
|---|---|
| 公钥 | `internal/agent/update.go` 的 `ReleaseKeys`（编译进每个程序）；`packaging/allowed_signers`、`install.sh`、`install.ps1` 里各有一份，`package.py audit <标签>` 核对它们与程序内置的一致 |
| 私钥 | 只由所有者保管，离线。**不在仓库、镜像和门户服务器上** |

已安装的程序自动更新时，只采用同时满足下面各条的版本：清单带有内置公钥之一的有效签名；版本更高；大小与 SHA-256 一致；试运行 `version` 成功；在这台设备上的预检通过。因此发布页、门户服务器或线路被攻破，都不足以让设备运行被篡改的程序。能做到这一点的只有这把私钥。

它不保护从门户首次安装：那时只有 HTTPS 和同源的 `SHA256SUMS`。从 GitHub 安装 0.4.0 及以后的版本，安装脚本会核对 `SHA256SUMS.sig`，但脚本里的公钥与脚本来自同一个地方，见 [security.md](security.md#59-供应链安装与更新)。

### 生成与保管

```sh
go run scripts/sign-release.go -new release.key
```

- 生成 PKCS#8 格式的私钥文件（权限 0600，已存在则拒绝覆盖），并打印公钥。
- 原件离线保管：加密的移动介质、硬件密钥或密码管理器。至少两份，分开存放。
- 不要在共享的机器上生成，不要把私钥文件放进仓库目录。

发布流程需要用它签名，办法是把 PEM 全文放进 GitHub 机密 `RELEASE_SIGNING_KEY`。要清楚几件事：

- **放在哪一级，决定了谁接触得到它。** 对仓库有写权限的人读得到仓库一级的机密。它放在名为 `release` 的环境里，环境带着保护规则。
- **GitHub 本身始终接触得到。** 这是把签名放进发布流程的代价，换来的是发布不依赖某一台电脑。
- **它不是备份。** 机密不能从设置页面读回。

现在的设置（仓库设置 → Environments → `release`，2026-12-25 配置并核对过）：

1. 先建好环境再放机密。工作流引用一个不存在的环境时，GitHub 会自动建一个没有任何规则的同名环境。
2. Deployment branches and tags 选 Selected branches and tags，只有一条类型为 Tag、模式为 `v*` 的规则：别的分支和标签上的运行拿不到这个机密。
3. 取消 Allow administrators to bypass configured protection rules。
4. `RELEASE_SIGNING_KEY` 是这个环境的机密，仓库一级没有同名机密。
5. **不设 Required reviewers。** 这是所有者的决定：发布不再等人点一次批准。推送 `v*` 标签就是发布的决定，检查通过后流水线自己签名、建 Release。

不设人工批准意味着：能向仓库推送 `v*` 标签的人读不到私钥，却能让流水线用它签出一个版本。那一步批准原来挡住的是误推的标签，和只能推送、不能批准部署的凭据（部署密钥、只有内容写权限的令牌）。现在对仓库有写权限的只有所有者一人。**增加有写权限的人之前**，先把 Required reviewers 加回来，或者用 Rulesets 把创建 `v*` 标签限制在管理员。

### 轮换

`ReleaseKeys` 可以同时列两把公钥。轮换分三次发布完成：

| 发布 | `ReleaseKeys` | 用哪把私钥签 | 目的 |
|---|---|---|---|
| N | 旧 + 新 | 旧 | 现有程序认旧钥，升级后开始同时认新钥 |
| N+1 及以后 | 旧 + 新 | 新 | 已升级到 N 的程序都能验证 |
| 再晚一些 | 只有新 | 新 | 去掉旧钥 |

- 跳过了版本 N 的设备不认新钥签的清单，会停在旧版本，要重新安装。N 发布后要等足够久再换。
- 换用新钥的那一次发布之前，把机密 `RELEASE_SIGNING_KEY` 换成新私钥，并把 `packaging/allowed_signers`、`install.sh`、`install.ps1` 里的公钥换成新的。
- **没有吊销机制。** 旧私钥泄露后，在还没升级的设备上它始终有效。攻击者还需要控制下载来源才能利用，但这不能当作保障：应尽快完成轮换并通知用户升级。
- 这套流程按代码的校验逻辑推出，没有演练过。

<a id="分发渠道"></a>

## 分发渠道

每个渠道是 `release.yml` 里独立的一个作业。没有配置齐的渠道自动跳过，并在运行记录里写明缺什么；安装包照样附在 GitHub Release 里。

| 渠道 | 仓库里有什么 | 外部还缺什么 | 状态 |
|---|---|---|---|
| GitHub Release | `release.yml` 的 `publish` | 不缺：`release` 环境与签名机密已经配置 | 候选版本 `v0.4.0-rc.1` 在 2026-12-25 发布为 pre-release；0.4.0 正式版未发布 |
| 门户下载目录 | `scripts/deploy-hub.sh` | 官方门户尚未升级到 0.4 | 未部署 0.4 |
| Homebrew | 公式由 `package.py formula` 生成 | 已配置 tap 和部署密钥 | 待首次正式发布 |
| APT、YUM/DNF 仓库 | `scripts/packages.sh`、`scripts/repo.sh` | 已配置 HTTPS、GPG 和 SSH | 已发布公钥，待首次正式发布 |
| WinGet | `packaging/winget/`，`scripts/channels.py winget` | 首次提交与微软审核 | 未提交 |
| Scoop | `packaging/scoop/`，`scripts/channels.py scoop` | 已配置 bucket 和部署密钥 | 待首次正式发布 |
| 镜像仓库 | 没有。只有 Release 里的归档 | — | 没有计划写进工作流 |

安装包本身在哪些系统上验证过：CI 在 Debian 12、Ubuntu 24.04、Fedora、Rocky 9、AlmaLinux 9 容器里安装、卸载 deb 和 rpm，在 GitHub 的 Windows 机器上安装、卸载 MSI（后者允许失败，标签上不运行）。这些作业在 2026-12-25 第一次在 GitHub 上运行，都通过了；MSI 那一项核对的是程序装得上、`PATH` 加上了、卸载后程序和服务都不在，**没有登录，后台服务没有运行过**。本地验证过什么、没有验证什么，记录在 [packaging/README.md](../packaging/README.md#what-was-verified-2026-12-24)，其中包括系统级服务从安装到卸载的一次完整流程。

### 机密与变量

除发布签名密钥外，渠道凭据都放在 GitHub 的 `channels` 环境里，仅允许 `v*` 标签使用。候选版跳过全部渠道。

正式版使用三把独立的可写部署密钥，每把只授权给表中对应的仓库。Homebrew 和 Scoop 更新各自的 `main`。WinGet 以微软仓库的当前默认分支为基础，把四份清单放在 `Birditch/winget-pkgs` 的 `Birditch.WhaleBridge-X.Y.Z` 分支。打开发布运行摘要里的链接，确认差异只有该版本的四个 YAML 文件，再提交给微软。合并前无法通过 WinGet 安装。

如果同时配置了旧的 `*_TOKEN` 和部署密钥，工作流优先使用令牌。配置 `WINGET_TOKEN` 会自动提交 PR。当前三个渠道都只配置了部署密钥。

软件源地址为 `https://bridge.birditch.net/packages/whalebridge`。[仓库公钥](https://bridge.birditch.net/packages/whalebridge/whalebridge.asc)指纹为 `3693 89D3 D580 0B02 A34D 4267 0244 8534 EA84 5C7C`。上传账号通过 `rrsync -wo -no-del -munge` 限定在软件源目录，目标路径用 `.`。门户同域下的这个目录只提供静态下载，强制附件、禁用类型嗅探和符号链接。

| 名称 | 类型 | 渠道 | 内容与最小权限 |
|---|---|---|---|
| `RELEASE_SIGNING_KEY` | 机密，`release` 环境 | GitHub Release | 发布私钥的 PEM 全文 |
| `HOMEBREW_TAP_DEPLOY_KEY` | 机密 | Homebrew | tap 仓库的 SSH 部署私钥 |
| `SCOOP_BUCKET_DEPLOY_KEY` | 机密 | Scoop | bucket 仓库的 SSH 部署私钥 |
| `WINGET_DEPLOY_KEY` | 机密 | WinGet | 派生仓库的 SSH 部署私钥 |
| `WINGET_FORK` | 变量，可选 | WinGet | 默认 `Birditch/winget-pkgs` |
| `HOMEBREW_TAP_TOKEN` | 机密 | Homebrew | 细粒度令牌，只选 tap 仓库，权限 Contents: write |
| `HOMEBREW_TAP` | 变量，可选 | Homebrew | tap 仓库，默认 `Birditch/homebrew-tap` |
| `LINUX_REPO_GPG_KEY` | 机密 | APT、YUM/DNF | 仓库签名用的 GPG 私钥，ASCII 格式，恰好一把。**不要与发布密钥共用** |
| `LINUX_REPO_GPG_PASSPHRASE` | 机密，可选 | 同上 | 它的口令 |
| `LINUX_REPO_SSH_KEY` | 机密 | 同上 | 上传用的 SSH 私钥。对应的账号只应能写仓库目录 |
| `LINUX_REPO_BASE_URL` | 变量 | 同上 | 用户访问的网址，末尾不带斜杠，例如 `https://bridge.birditch.net/packages/whalebridge` |
| `LINUX_REPO_TARGET` | 变量 | 同上 | rsync 目标，形如 `用户@主机:/目录` |
| `LINUX_REPO_KNOWN_HOSTS` | 变量 | 同上 | 那台主机的 `known_hosts` 行。严格核对，不会自动接受 |
| `WINGET_TOKEN` | 机密 | WinGet | 能派生 `microsoft/winget-pkgs`、写自己的派生仓库、并向上游提 PR 的令牌。需要的确切权限待确认；建议用专门的账号 |
| `SCOOP_BUCKET_TOKEN` | 机密 | Scoop | 细粒度令牌，只选 bucket 仓库，权限 Contents: write |
| `SCOOP_BUCKET` | 变量，可选 | Scoop | bucket 仓库，默认 `Birditch/scoop-bucket` |
| `LINUX_RUNNER` | 变量，可选，仓库一级 | 不是渠道 | 自托管机器的标签。设了它，由推送触发的 `test`、`web`、`cross-build` 就在这些机器上运行，见[开发说明](development.md#检查)。拿得到机密的作业不受它影响 |

工作流自己的 `github.token` 只有 `publish` 作业有写权限：`contents`（建 Release）、`id-token` 与 `attestations`（来源证明）。`publish` 不检出仓库，不运行仓库里的代码。

### 要在外部办的事

| 事项 | 用于 |
|---|---|
| 新建公开仓库 `Birditch/homebrew-tap`，里面有 `Formula/` | `brew install birditch/tap/whalebridge` |
| 新建公开仓库 `Birditch/scoop-bucket`，里面有 `bucket/` | Scoop |
| 一台静态文件主机和域名，支持 HTTPS 与经 SSH 的 rsync | APT、YUM/DNF 仓库 |
| 生成仓库专用的 GPG 密钥，公布它的指纹 | 同上 |
| 向 `microsoft/winget-pkgs` 首次提交并通过审核 | WinGet。标识是 `Birditch.WhaleBridge` |
| Apple Developer ID 与公证 | macOS 程序不再被系统拦下。工作流里没有这一步 |
| Windows 代码签名证书 | SmartScreen 与企业环境。工作流里没有这一步 |

### 软件包仓库的布局

`scripts/repo.sh <软件包目录> <输出目录>` 把 deb 与 rpm 变成一个静态目录，只生成，不上传：

| 路径 | 内容 |
|---|---|
| `whalebridge.asc` | 仓库公钥 |
| `whalebridge.list`、`whalebridge.repo` | 用户机器上的来源配置 |
| `apt/` | `dists/stable/`（签过名的 `InRelease`、`Release.gpg`）和 `pool/` |
| `rpm/x86_64/`、`rpm/aarch64/` | 逐个签名的 rpm 和签过名的 `repodata/` |

- 它只包含交给它的那一版，不保留历史索引；上传时旧的包文件留在服务器上。
- rpm 在这里重新签了名，所以与 Release 里的同名文件 SHA-256 不同。
- 候选版本会被拒绝。

## 在自己的电脑上构建与签名

给[自建的门户](operations.md#六准备程序文件)准备程序文件，或者演练。从一份干净导出的源码构建，未提交的改动和未跟踪的文件就进不了产物：

```sh
rev=$(git rev-parse --short=12 HEAD)
src=$(mktemp -d)
git archive HEAD | tar -xf - -C "$src"
cd "$src"
WHALE_WEB=build REVISION=$rev ./scripts/build.sh
go run scripts/sign-release.go -key <发布签名私钥> -dir dist -version 0.4.0
```

- 需要 Go 和 Node.js（版本见 [development.md](development.md#环境)），并且要联网：构建网页时 `npm ci` 按 `web/package-lock.json` 下载依赖。
- `WHALE_WEB=build` 要求网页一定构建出来。不写它，在没有 Node.js 的电脑上也能编译成功，只是程序里没有网页；这样的程序 `deploy-hub.sh` 不接受。
- 导出的目录里没有 Git 仓库，所以**必须**给 `REVISION`，否则部署脚本读不出正确的修订。
- `dist/` 里得到六个程序、`SHA256SUMS`、`SHA256SUMS.sig`、`RELEASE.json`、`RELEASE.json.sig`，可以直接交给 `deploy-hub.sh`。
- `-version` 必须等于程序的版本，部署脚本会核对。
- 用自己的密钥时，先把公钥写进 `internal/agent/update.go` 的 `ReleaseKeys` 再构建，否则设备不认这份签名。

完整演练一遍发布资产（需要 Docker 与 buildx、Node.js，并联网下载固定版本的工具和网页的依赖）：

```sh
./scripts/release.sh v0.4.0 --allow-dirty
```

结果在 `.release/`，没有签名。目录已存在时脚本拒绝运行。`--allow-dirty` 只用于演练。

## 每个版本都必须保留的更新接口

已经装在用户电脑上的旧版本，靠下面两条命令判断新版本能不能换上。**以后每个版本都必须保留它们，输出的格式也不能变。** 改掉的话，旧版本会把新版本当成坏的，不采用，并且以后不再自动尝试那个版本。

| 命令 | 旧版本怎样看 |
|---|---|
| `whale version` | 20 秒内退出码为 0，输出以 `WhaleBridge X.Y.Z ` 开头，版本号与清单一致 |
| `whale daemon --check` | 1 分钟内结束，标准输出的最后一行是 `whale-check: …` |

`whale daemon --check` 由旧版本带着 `WHALE_HOME` 运行，在用户的登记上做只读检查，不得改动任何文件，也不得影响正在工作的后台服务。最后一行只有这几种：

| 最后一行 | 退出码 | 含义 |
|---|---|---|
| `whale-check: ok` | 0 | 可以换上。没有登记的电脑也回答这一行 |
| `whale-check: state` | 非 0 | 读不了本机的登记或配置 |
| `whale-check: relay` | 非 0 | 连不上中继，或者中继不接受证书 |
| `whale-check: hub <原因>` | 非 0 | 门户没有认可签名的请求。原因是 `whale status --json` 里 `reason` 的那些代码 |

退出码与最后一行对不上，或者没有这一行，都按“没有给出检查结果”处理，那个版本会被直接跳过。

同样的道理，新版本必须读得懂旧版本写下的状态目录（`whale.yaml`、`update.json`，以及 0.3 留下的 `bridge.yaml` 与 `join.json`）；换回时旧版本还要接着用这个目录，所以新版本也不能把它改成旧版本读不懂的样子。

## 切一个版本

### 一、准备

1. 改 `internal/version/version.go` 的 `Current`。
2. 改引用它的文件：`compose.yaml`、`deploy/compose.device.yaml`、`deploy/compose.hub.yaml`、`scripts/compose_smoke.py`、`scripts/check-deploy.sh`、`SETUP.md`、`SECURITY.md`，以及 `web/package.json` 和 `web/package-lock.json` 里网页自己的版本号（在 `web/` 里运行 `npm version X.Y.Z --no-git-tag-version` 会两处一起改）。漏了哪个，`python3 scripts/package.py audit` 会指出来。网页是按这个版本号命名的，发布时靠它确认每个程序都带着这一版的网页。
3. 在 `CHANGELOG.md` 写 `## [X.Y.Z]` 小节（把“未发布”换成发布日期），更新 `RELEASE.md`。发布 0.4.0 时，去掉各处“还没有发布”的说明。它们分散在二十多个文件里，用 `git grep -n -E '没有发布|尚未发布|not been released|not yet released' -- '*.md'` 找全再逐个看：`SECURITY.md` 版本表里那一行的括注，`README.md`、`README.en.md`、`SETUP.md` 开头的提示，`docs/` 与 `docs/en/` 下多数文档的开头，以及 `docs/productization.md`（那篇是写给审查这个分支的人的，发布之后要么改写成过去的事，要么移走）。搜出来的不全是要改的：说 0.3.0 没有发布过的那几处是事实，留着。Release 的正文就是 `RELEASE.md` 全文加上变更记录里这个版本的小节。候选版本按 `X.Y.Z-rc.N` 找小节，找不到就只用 `RELEASE.md`。
4. 确认旧版本还能升上来，见[每个版本都必须保留的更新接口](#每个版本都必须保留的更新接口)。
5. 数据库的表结构变了的，写清楚迁移和回滚。
6. `./scripts/check.sh` 全部通过，再用 `./scripts/release.sh vX.Y.Z` 演练一遍。

### 二、发布（需要所有者授权）

1. 合并到 `main` 并推送，等 CI 通过。
2. 建议先打 `vX.Y.Z-rc.1`，走一遍完整流程，从 pre-release 手工安装试用。
3. 打标签并推送：

   ```sh
   git tag -a vX.Y.Z -m "WhaleBridge vX.Y.Z"
   git push origin vX.Y.Z
   ```

4. `release.yml` 依次运行：

   | 作业 | 做什么 |
   |---|---|
   | `tag` | 审计；标签等于源码版本；提交在 `origin/main` 上 |
   | `checks` | 重跑 CI，用 `release.sh` 生成资产，在两种架构上安装演示，在五个发行版里装卸 deb、rpm |
   | `publish` | 核对校验和与清单 → 确认私钥与程序内置的公钥相符 → 签名并各自验证 → 来源证明 → 确认标签没有移动 → 建 Release |
   | `channels` | 看哪些渠道配置齐了 |
   | `manifests` | 按已配置的部署密钥分别推送并核对远端提交，WinGet 的 PR 链接在运行摘要里 |
   | `homebrew`、`linux`、`winget`、`scoop` | Linux 上传后回读校验。其他三个作业只在配置令牌时运行 |

   没有配置签名机密，或私钥对不上，就不发布。推送标签之后没有再确认的一步：`release` 环境不设人工批准，前面的作业通过了就发布。

   这条流水线在 2026-12-25 用 `v0.4.0-rc.1` 完整走过一次：22 个资产，`SHA256SUMS.sig`、`RELEASE.json.sig` 和来源证明都从发布出来的文件上验证过，四个渠道因为没有配置而跳过。

### 三、部署官方门户（需要所有者授权）

设备向自己登录的门户要更新，所以新版本要放进门户的下载目录才算到了用户手里：把 Release 的资产下载到一个目录，先备份数据库，再运行 `deploy-hub.sh <目录>`，见 [operations.md](operations.md#升级与回滚)。

先门户，后设备：Release 一旦标为最新，下载目录为空的门户就会把更新请求转到它。

### 四、发布之后核对

- [ ] Release 页面恰好 22 个资产。从 Release 下载，按[上面的命令](#一个-release-里有什么)核对校验和与签名。
- [ ] 正文是 `RELEASE.md` 加上变更记录里这个版本的小节，没有残留上一个版本的内容。
- [ ] 用 `install.sh` 在一台干净的机器上安装。
- [ ] 门户的 `/dl/RELEASE.json` 是新版本，`/dl/RELEASE.json.sig` 存在；首页、控制台和 `/link` 打得开。
- [ ] 在一台测试设备上 `whale update --check` 看到新版本，更新后 `whale version` 与 `whale status` 正常。
- [ ] 那台设备的日志里有“新版本 X.Y.Z 已经连上服务器，更新完成”，程序目录里的 `.whale-previous` 已经删除，没有“没有通过预检”。
- [ ] 各个已配置的渠道装得上。WinGet 要等微软合并 PR 才有。

## 出了问题怎样退回去

**已经更新的设备不会自动降级**，程序只接受更高的版本。唯一的例外是新版本装上以后一直连不上中继：设备会自己换回旧版本，并跳过那个版本。所以真正的修复办法是**尽快发布一个更高的版本**；下面的做法只是止住扩散。

| 渠道 | 怎样止住 |
|---|---|
| 门户 | `deploy-hub.sh --rollback` 换回上一个镜像和上一套下载文件，还没更新的设备就停在旧版本。表结构变过的要先处理数据库，见[回滚](operations.md#回滚) |
| GitHub Release | 把它改成 pre-release，或把上一个版本重新标为最新。不要删掉标签再用同一个版本号重发 |
| Homebrew、Scoop | 在 tap、bucket 仓库里还原那一次提交。已经装上的用户不会自动降级 |
| APT、YUM/DNF | 用上一版的 deb、rpm 重新运行 `repo.sh` 并上传，新安装的就回到旧版。已经装上的不会自动降级 |
| WinGet | 向 `microsoft/winget-pkgs` 提 PR 移除那个版本 |

这些步骤都没有演练过。

想让一个版本慢慢铺开，目前没有按比例发布的机制。能控制的只有门户：先不放进下载目录，用几台测试设备手工安装；确认之后再放。

## 仍要手工做的

- 改版本号、写变更记录、打标签。
- 部署门户。工作流不会碰任何门户。
- 签名密钥、仓库 GPG 密钥的生成、保管与轮换。
- WinGet 的审核跟进。
- macOS 公证与 Windows 代码签名：没有证书，也没有写进流程。
- 在真实的 Windows 机器上验证。

## 需要运营者提供

| 事项 | 状态 |
|---|---|
| 0.4.0 正式版是否发布、何时发布 | 待运营者确定。候选版本 `v0.4.0-rc.1` 已在 2026-12-25 发布 |
| `release` 环境、保护规则和 `RELEASE_SIGNING_KEY` | 已配置（2026-12-25），见[生成与保管](#生成与保管) |
| 发布私钥的离线备份在哪里、有几份 | 待运营者确定。不要把答案写进仓库 |
| Homebrew tap 与 Scoop bucket | 已创建并配置部署密钥 |
| 软件包仓库的主机、域名、SSH 账号 | 已配置，使用门户下的静态目录 |
| 仓库 GPG 密钥及其公开的指纹 | 已配置，见上文 |
| WinGet 由哪个账号提交 | 从 Birditch 的派生仓库手工提交 |
| 是否购买 Apple Developer ID 与 Windows 代码签名证书 | 待运营者确定 |
| 是否把镜像推送到公共镜像仓库 | 待运营者确定 |
