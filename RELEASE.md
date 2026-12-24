## WhaleBridge 鲸桥 0.3.0

从别的设备使用自己电脑上的 Orca，不需要公网地址，不需要改路由器。

### 这个版本变了什么

- **新的默认用法。** 被连接的电脑运行一条命令并用 GitHub 登录；连接的设备**不装任何程序**，直接使用一个 `wss://` 公开地址。
- **命令改名为 `whale`。** `whale up` 登录并常驻，`whale pair` 调用 Orca 自己的配对，`whale status`、`whale down`、`whale update`、`whale uninstall` 管理它。
- **后台服务。** macOS 上是登录项，Linux 上是 systemd 用户服务，开机后自动连回。
- **自动更新。** 只接受带发布签名、版本更高、校验和一致并且试运行通过的程序。换上之前先在这台电脑上预检，换上以后连不上服务器就自动换回。可以关闭。
- **证书自动续期。** 被连接的电脑在证书到期前 30 天起自己续期。关机太久、证书已经过期的，联网后也会自己续上。
- **断线后更快恢复。** 断网恢复后更快连回，失联的旧连接主动断开。
- **门户。** 网页面板里可以看到自己的电脑，暂停、更换地址、吊销登记、移除，以及创建 API 密钥做无人值守安装。
- **私有模式保留。** 两端都装程序、用自己的证书和自管中继的做法仍然可用，属于高级用法。

从旧线路或 0.2.0 升级，请先读 [docs/migration.md](docs/migration.md)。

### 安装

被连接的电脑（macOS、Linux）：

```sh
curl -fsSL https://bridge.birditch.net/install.sh | sh -s -- up
```

也可以从下面的资产里下载对应的程序，核对校验和后放进 `PATH`，命名为 `whale`。Windows 没有安装脚本和后台服务，只能前台运行。

### 资产

每个版本固定是这 14 个文件：

| 文件 | 内容 |
|---|---|
| `whalebridge-darwin-arm64`、`whalebridge-darwin-amd64` | macOS 程序 |
| `whalebridge-linux-arm64`、`whalebridge-linux-amd64` | Linux 程序 |
| `whalebridge-windows-arm64.exe`、`whalebridge-windows-amd64.exe` | Windows 程序 |
| `whalebridge-docker-linux-arm64.tar.gz`、`whalebridge-docker-linux-amd64.tar.gz` | 中继的镜像归档，用 `docker load` 导入 |
| `whalebridge-v0.3.0.tar.gz` | 完整包：六个程序、源码、文档和部署模板 |
| `SETUP.md` | 安装说明，可以直接交给 AI 助手照着做 |
| `RELEASE.json`、`RELEASE.json.sig` | 自动更新用的清单和它的签名。清单列出版本号和六个程序的大小、SHA-256。给已安装的程序和自建门户用，一般不需要手工下载 |
| `whalebridge.rb` | Homebrew 公式。**tap 仓库还不存在**，见下面的「尚未验证」 |
| `SHA256SUMS` | 除它自己和 `RELEASE.json.sig` 以外各文件的校验和 |

下载后在同一个目录里核对：

```sh
sha256sum -c SHA256SUMS       # Linux
shasum -a 256 -c SHA256SUMS   # macOS
```

只下载了其中几个文件时，没下载的那些会被报成失败。加上 `--ignore-missing` 就只核对已有的文件；系统较老、没有这个选项时，对照 `SHA256SUMS` 里对应的那一行。

- macOS 的程序没有 Apple 开发者签名和公证。请核对校验和，不要为了运行它而关闭系统的安全机制。
- 已安装的程序向它登记的门户要更新清单；门户的下载目录里没有时，请求会被转到发布页。清单必须带有程序内置公钥的有效签名，版本也必须更高，才会被采用。已登记的电脑还要先通过一次预检。
- 发布流程会尝试为这些文件生成构建来源证明，这一步允许失败，所以不保证每个版本都有。

### 文档

| 想做什么 | 看哪里 |
|---|---|
| 安装和使用 | [README.md](README.md)、[SETUP.md](SETUP.md) |
| 遇到问题 | [docs/troubleshooting.md](docs/troubleshooting.md) |
| 了解它怎样工作 | [docs/architecture.md](docs/architecture.md) |
| 每个配置键和命令 | [docs/configuration.md](docs/configuration.md) |
| 自己运行门户或中继 | [docs/operations.md](docs/operations.md) |
| 从旧版本迁移 | [docs/migration.md](docs/migration.md) |
| 安全模型与漏洞报告 | [SECURITY.md](SECURITY.md) |

### 尚未验证

这个版本经过了自动化测试和本地模拟。下面各项**没有**在真实环境里验证过，使用时请留意，欢迎反馈：

- 真实的 Orca 配对，以及经公开地址的实际 Orca 连接。
- 用真实 GitHub 账号从 `whale up` 到批准页的完整体验。
- macOS 登录项与 Linux systemd 用户服务在真机上的行为：开机自启、休眠唤醒后的恢复。
- Windows。
- 对正式发布版本的自动更新，包括预检和自动换回。0.3.0 是第一个带这些功能的版本。
- Homebrew：资产里的 `whalebridge.rb` 是按发布文件生成的公式，但 tap 仓库还不存在，公式也没有经过 `brew install` 的实际验证。请先不要把它当作可用的安装方式。
- 0.2.0 与 0.3.0 混合运行。只在模拟环境里测过几种组合，没有在真实的部署上升级过，见 [docs/migration.md](docs/migration.md#兼容性已知的和未知的)。
- 24 小时以上的长时间运行。模拟环境里最长连续跑了 2 小时，没有失败的请求；更长的没有跑过。

性能数据和测量方法见 [docs/performance.md](docs/performance.md)。不要把私钥、口令、公开地址或配对链接贴进 Issue。

<details>
<summary>维护者：发布流程</summary>

本文件的全文会被 `scripts/package.py notes` 用作 GitHub Release 的正文，后面再接上 `CHANGELOG.md` 里对应版本的小节。所以上半部分写给下载的人看，每个版本都要改；流程折叠在这里。

#### 谁来做

下面这些动作都会对外生效，**每一次都需要所有者当次明确授权**。状态截至 2026-12-23，发布时请更新：

| 动作 | 0.3.0 的状态 |
|---|---|
| 把提交推送到 `main` | 未执行 |
| 打标签并推送标签 | 未执行 |
| 创建 GitHub Release（由标签触发的发布流程完成，其中包括签署更新清单） | 未执行 |
| 在仓库设置里建好受保护的 `release` 环境，并把机密 `RELEASE_SIGNING_KEY` 放进去 | 需所有者执行，步骤见 [docs/operations.md](docs/operations.md#生成与保管)。本文没有核对它是否已经配置 |
| 把新版本部署到官方门户 | 需所有者执行 |
| 创建 Homebrew tap 并放入公式 | 未执行，tap 仓库不存在 |

其余步骤（改版本号、跑检查、本地打包演练）不对外生效，贡献者可以自己做。

#### 一、版本号

1. 改 `internal/version/version.go` 里的 `var Current = "X.Y.Z"`。它是唯一的来源。
2. 改所有引用它的地方。`python3 scripts/package.py audit` 会核对这些文件，不一致就失败：

   | 文件 | 引用 |
   |---|---|
   | `compose.yaml`、`deploy/compose.device.yaml`、`deploy/compose.hub.yaml` | 默认镜像标签 `whalebridge:X.Y.Z` |
   | `scripts/compose_smoke.py`、`scripts/check-deploy.sh` | 同上 |
   | `SETUP.md` | 稳定版本与镜像示例 |
   | `SECURITY.md` | 「当前为 vX.Y.Z」 |

3. 在 `CHANGELOG.md` 里写这个版本的小节，改本文件的上半部分。

#### 二、检查

```sh
./scripts/check.sh tools   # 安装固定版本的检查工具，只需一次
./scripts/check.sh         # 全部阶段
```

阶段依次是 `fmt`、`mod`、`vet`、`lint`、`vuln`、`scripts`、`deploy`、`package`、`bench`、`test`、`race`、`build`、`integration`、`docker`。可以只跑其中几个，例如 `./scripts/check.sh fmt vet test`。每个阶段都会跑完，全部通过才返回成功。CI 跑的是同一个脚本。

注意：`deploy` 阶段只检查编排文件（包括 `deploy/compose.hub.yaml`）和 launchd 清单的语法，**不覆盖** `deploy/nginx-hub.conf`、`deploy/nginx-wss.conf` 和 systemd 单元。改了这些文件要自己验证。

#### 每个版本都必须保留的更新接口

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

同样的道理，新版本必须读得懂旧版本写下的登记目录（`bridge.yaml`、`join.json`、`update.json` 等）；换回时旧版本还要接着用这个目录，所以新版本也不能把它改成旧版本读不懂的样子。

#### 三、打包

```sh
./scripts/release.sh vX.Y.Z
```

它依次做：

1. 审计，确认有 Docker buildx。
2. 新建 `.release/`。已存在就拒绝，不覆盖旧产物。
3. 用 `scripts/build.sh` 构建六个程序，确认本机程序报告的版本正确。
4. `scripts/package.py bundle` 生成完整包；复制 `SETUP.md` 和六个程序。
5. `scripts/sign-release.go -unsigned` 写出更新清单 `RELEASE.json`。**这一步不签名。**
6. `scripts/package.py formula` 生成 Homebrew 公式 `whalebridge.rb`。
7. 导出两个镜像归档，生成 `SHA256SUMS`。
8. `scripts/package.py verify` 核对整个目录。

- 这个脚本**从不发布**，只在本地生成 `.release/`：一共 13 个文件，清单没有签名。失败时会删掉本次创建的 `.release/`，可以直接重跑。
- `verify` 核对文件清单、校验和与镜像，并确认 `RELEASE.json` 与六个程序和版本号对得上、`whalebridge.rb` 与发布文件一致。目录里有 `RELEASE.json.sig` 时，它只看那是不是一段签名的文本，**不验证签名**；输出里会写明「清单已签名」还是「清单尚未签名」。
- `--allow-dirty` 允许在有未提交改动时演练，产物不能用于发布。
- `scripts/build.sh` 关闭 CGO，使用 `-trimpath` 和 `-buildvcs=false`。修订取自 `git rev-parse --short=12 HEAD`，工作区不干净时加 `-dirty`；从没有仓库的导出目录构建时用 `REVISION` 指明。

#### 四、发布到 GitHub

**需所有者执行。**

事先要有（只需一次）：`release` 环境里的机密 `RELEASE_SIGNING_KEY`，内容是发布签名私钥文件的 PEM 全文，见[六、发布签名私钥](#六发布签名私钥)。环境设了“必须批准”的话，发布作业会停在签名之前等所有者批准。

1. 把发布提交推送到 `main`，等 CI 通过。
2. 打标签 `vX.Y.Z` 并推送。标签必须与源码里的版本一致，标签指向的提交必须在 `origin/main` 的历史上，否则发布流程在第一步就停下。
3. `.github/workflows/release.yml` 接着跑三个作业：

   | 作业 | 做什么 |
   |---|---|
   | `tag` | 审计；核对标签等于源码版本、提交在 `origin/main` 的历史上 |
   | `checks` | 重跑 CI 的全部检查。其中打包一步用 `scripts/release.sh` 生成上面那 13 个文件 |
   | `publish` | 核对校验和与文件清单 → 签署 `RELEASE.json`，得到第 14 个文件 `RELEASE.json.sig` → 尝试生成构建来源证明（允许失败）→ 确认标签仍指向通过检查的提交 → `gh release create`，正文来自 `scripts/package.py notes`，并标为最新版本 |

签署清单这一步的规矩：

- 没有配置 `RELEASE_SIGNING_KEY`：不发布。没有签名的清单会被每一个已安装的程序拒绝。
- 机密里的私钥不是这一版程序内置公钥对应的那一把：不发布。内置公钥就是 `internal/agent/update.go` 的 `ReleaseKeys`，由 `scripts/package.py signers` 读出。
- 签名是对 `RELEASE.json` 的字节做 Ed25519 签名，再转成 base64，与 `sign-release.go -key` 的做法相同。签完会用公钥验证一遍。
- `publish` 是唯一能写仓库的作业。它不检出仓库，不运行仓库里的脚本，只处理 `checks` 交过来的产物。私钥只在这一步里写进一个临时文件，用完删除。

#### 五、门户的下载目录

**需所有者执行。** 已安装的程序是向门户要更新的，所以新版本要放进门户的下载目录，才算到了用户手里。`deploy-hub.sh <目录>` 做这件事：核对校验和与清单的版本，构建镜像，换上新的下载目录，等容器健康；不健康就自动换回上一个版本。它要求目录里有 `RELEASE.json` 和 `RELEASE.json.sig`。

这个目录有两种来源：

| 来源 | 做法 | 特点 |
|---|---|---|
| GitHub Release 的资产 | 把那一版的资产下载到一个目录，原样交给 `deploy-hub.sh` | 门户分发的与 Release 上的是同一份文件、同一份签名。脚本只取六个程序、`SHA256SUMS`、`RELEASE.json` 和 `RELEASE.json.sig`，缺一个就停下；目录里别的资产不会进下载目录 |
| 自己构建并签名 | 从一份干净导出的源码构建（`git archive` 导出，带上 `REVISION`），运行 `go run scripts/sign-release.go -key <发布签名私钥> -dir dist -version X.Y.Z`，把 `dist/` 交给 `deploy-hub.sh` | 不依赖 GitHub，可以在 Release 之前部署。门户上的程序与 Release 上的是否逐字节相同，没有验证过 |

完整的命令、目录布局和回滚见 [docs/operations.md](docs/operations.md#六构建与签名)。

- 第一种来源是按脚本的逻辑推出来的。0.3.0 还没有 Release，没有实际走过。
- 已安装的程序不会因为门户回滚而降级。电脑自己的换回只管一种情况：新版本换上以后一直连不上中继。已经连上过的版本不会退回去，所以发布之后发现问题，要尽快发一个版本号更高的修复版。

#### 六、发布签名私钥

| 事项 | 做法 |
|---|---|
| 生成 | `go run scripts/sign-release.go -new release.key`，把打印出来的公钥加进 `internal/agent/update.go` 的 `ReleaseKeys` |
| 存放 | 原件由所有者离线保管：加密、至少两份、分开存放。另有一份作为机密 `RELEASE_SIGNING_KEY` 放在 GitHub，供发布作业签名：推荐只放在受保护的 `release` 环境里。不进源码、镜像和门户服务器 |
| 谁接触得到 | 所有者；GitHub。机密放在仓库一级时，还有对仓库有写权限的人：GitHub 的文档写明有写权限就读得到仓库一级的机密。放在加了“必须由所有者批准”“只允许 `v*` 标签”两条规则的 `release` 环境里，就只有被批准的那一次发布拿得到它 |
| 它保护什么 | 门户或下载路径被攻破时，已安装的电脑不会接受被篡改的程序。它不保护首次安装 |
| 轮换 | `ReleaseKeys` 可以同时列两把公钥。先发一个同时认新旧两把、仍用旧私钥签的版本；等用户升级后改用新私钥签，同时把 GitHub 上的机密换成新私钥；再晚一些去掉旧公钥 |
| 泄露 | 没有吊销机制。尽快完成轮换，换掉 GitHub 上的机密，通知用户升级 |

细节见 [docs/operations.md](docs/operations.md#发布签名密钥)。轮换流程是按代码的校验逻辑推出来的，尚未实际演练。

#### 七、Homebrew

**公式已经随发布生成，tap 仓库还没有。**

- `whalebridge.rb` 由 `scripts/package.py formula` 按那一版的发布文件生成，是发布资产之一，不要手工修改。它按系统和架构指向 Release 上的程序并写明 SHA-256，把程序安装为 `whale`。只有 macOS 和 Linux。
- 程序能识别自己是否由 Homebrew 安装。那种情况下不自我更新，只提示 `brew upgrade whalebridge`。
- 公式**没有**经过 `brew install` 的实际验证。

还要做的事：

1. 所有者创建 tap 仓库。
2. 每次发布后，把那一版的 `whalebridge.rb` 放进 tap。
3. 在一台干净的电脑上实际安装、升级、卸载各一遍。

在这之前，文档里不应把 Homebrew 写成可用的安装方式。

#### 八、发布后核对

- [ ] Release 页面恰好 14 个资产，`SHA256SUMS` 校验通过。
- [ ] 发布作业里签署清单的一步通过，资产里有 `RELEASE.json.sig`。
- [ ] 正文是本文件的上半部分加上变更记录，没有残留上一个版本的内容。
- [ ] 门户的 `/dl/RELEASE.json` 是新版本，`/dl/RELEASE.json.sig` 存在。
- [ ] 一台测试电脑上 `whale update --check` 能看到新版本，更新后 `whale version` 正确。
- [ ] 那台电脑的日志里出现“新版本 X.Y.Z 已经连上服务器，更新完成”，程序目录里的 `.whale-previous` 已经删除。
- [ ] 从上一个版本自动更新能通过预检：上一个版本装在一台已登记的电脑上，日志里没有“没有通过预检”。
- [ ] 一台全新的电脑上安装脚本能装上新版本。

#### 没有做或没有验证的

| 事项 | 状态 |
|---|---|
| 0.3.0 的推送、标签、GitHub Release | 未执行，需所有者授权 |
| 发布作业里签署更新清单 | 已写进工作流，签名那一步的命令在 Linux 容器里用一次性密钥跑通过（正常、缺密钥、密钥不符三种情况）；整个工作流没有在 GitHub 上实际运行过。`release` 环境和机密是否已配置，没有核对 |
| Apple 开发者签名与公证 | 未实现 |
| Windows 的安装脚本与后台服务 | 未实现 |
| Homebrew | 公式随发布生成。tap 未创建，公式未经 `brew install` 验证 |
| 构建来源证明的验证命令 | 未实测，所以本文不给出 |
| 发布签名密钥的轮换 | 未演练 |
| 从一个正式版本自动更新到下一个，包括预检和换回 | 未验证。0.3.0 是第一个带自动更新的版本，要等下一个版本 |
| 用 GitHub Release 的资产部署门户 | 按脚本逻辑推出，未实际走过 |
| 门户与 GitHub Release 的程序逐字节一致 | 未验证 |

</details>
