## WhaleBridge 鲸桥 0.3.0

从别的设备使用自己电脑上的 Orca，不需要公网地址，不需要改路由器。

### 这个版本变了什么

- **新的默认用法。** 被连接的电脑运行一条命令并用 GitHub 登录；连接的设备**不装任何程序**，直接使用一个 `wss://` 公开地址。
- **命令改名为 `whale`。** `whale up` 登录并常驻，`whale pair` 调用 Orca 自己的配对，`whale status`、`whale down`、`whale update`、`whale uninstall` 管理它。
- **后台服务。** macOS 上是登录项，Linux 上是 systemd 用户服务，开机后自动连回。
- **自动更新。** 只接受带发布签名、版本更高、校验和一致并且试运行通过的程序。可以关闭。
- **证书自动续期。** 被连接的电脑在证书到期前 30 天起自己续期。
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

每个版本固定是这 11 个文件：

| 文件 | 内容 |
|---|---|
| `whalebridge-darwin-arm64`、`whalebridge-darwin-amd64` | macOS 程序 |
| `whalebridge-linux-arm64`、`whalebridge-linux-amd64` | Linux 程序 |
| `whalebridge-windows-arm64.exe`、`whalebridge-windows-amd64.exe` | Windows 程序 |
| `whalebridge-docker-linux-arm64.tar.gz`、`whalebridge-docker-linux-amd64.tar.gz` | 中继的镜像归档，用 `docker load` 导入 |
| `whalebridge-v0.3.0.tar.gz` | 完整包：六个程序、源码、文档和部署模板 |
| `SETUP.md` | 安装说明，可以直接交给 AI 助手照着做 |
| `SHA256SUMS` | 以上各文件的校验和 |

下载后在同一个目录里核对：

```sh
sha256sum -c SHA256SUMS       # Linux
shasum -a 256 -c SHA256SUMS   # macOS
```

- macOS 的程序没有 Apple 开发者签名和公证。请核对校验和，不要为了运行它而关闭系统的安全机制。
- 这里**没有**自动更新用的签名清单。已安装的程序从它登记的门户获取更新，清单由门户提供。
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
- Homebrew：公式和 tap 仓库还不存在。
- 0.2.0 与 0.3.0 混合运行，见 [docs/migration.md](docs/migration.md#兼容性已知的和未知的)。
- 长时间运行的稳定性。

性能数据和测量方法见 [docs/performance.md](docs/performance.md)。不要把私钥、口令、公开地址或配对链接贴进 Issue。

<details>
<summary>维护者：发布流程</summary>

本文件的全文会被 `scripts/package.py notes` 用作 GitHub Release 的正文，后面再接上 `CHANGELOG.md` 里对应版本的小节。所以上半部分写给下载的人看，每个版本都要改；流程折叠在这里。

#### 谁来做

下面这些动作都会对外生效，**每一次都需要所有者当次明确授权**：

| 动作 | 0.3.0 的状态 |
|---|---|
| 把提交推送到 `main` | 未执行 |
| 打标签并推送标签 | 未执行 |
| 创建 GitHub Release（由标签触发的 CI 完成） | 未执行 |
| 用发布签名私钥签署清单 | 需所有者执行，私钥只在所有者手里 |
| 把新版本部署到官方门户 | 需所有者执行 |
| 创建并更新 Homebrew tap | 尚未实现 |

其余步骤（改版本号、跑检查、本地打包演练）不对外生效，贡献者可以自己做。

#### 一、版本号

1. 改 `main.go` 里的 `var version = "X.Y.Z"`。它是唯一的来源。
2. 改所有引用它的地方。`python3 scripts/package.py audit` 会核对这些文件，不一致就失败：

   | 文件 | 引用 |
   |---|---|
   | `compose.yaml`、`deploy/compose.device.yaml` | 默认镜像标签 `whalebridge:X.Y.Z` |
   | `scripts/compose_smoke.py`、`scripts/check-deploy.sh` | 同上 |
   | `SETUP.md` | 稳定版本与镜像示例 |
   | `SECURITY.md` | 「当前为 vX.Y.Z」 |

3. **审计不核对 `deploy/compose.hub.yaml` 的默认镜像标签，要手工改。**
4. 在 `CHANGELOG.md` 里写这个版本的小节，改本文件的上半部分。

#### 二、检查

```sh
./scripts/check.sh tools   # 安装固定版本的检查工具，只需一次
./scripts/check.sh         # 全部阶段
```

阶段依次是 `fmt`、`mod`、`vet`、`lint`、`vuln`、`scripts`、`deploy`、`package`、`bench`、`test`、`race`、`build`、`integration`、`docker`。可以只跑其中几个，例如 `./scripts/check.sh fmt vet test`。每个阶段都会跑完，全部通过才返回成功。CI 跑的是同一个脚本。

注意：`deploy` 阶段检查的是私有模式的模板，**不覆盖** `deploy/compose.hub.yaml` 和 `deploy/nginx-hub.conf`。改了这两个文件要自己验证。

#### 三、打包

```sh
./scripts/release.sh vX.Y.Z
```

它依次做：审计 → 确认有 Docker buildx → 新建 `.release/`（已存在就拒绝，不覆盖旧产物）→ 用 `scripts/build.sh` 构建六个程序 → 确认本机程序报告的版本正确 → `scripts/package.py bundle` 生成完整包 → 复制 `SETUP.md` 和六个程序 → 导出两个镜像归档 → 生成 `SHA256SUMS` → `scripts/package.py verify` 核对资产清单。

- 这个脚本**从不发布**，只在本地生成 `.release/`。失败时会删掉本次创建的 `.release/`，可以直接重跑。
- `--allow-dirty` 允许在有未提交改动时演练，产物不能用于发布。
- `scripts/build.sh` 关闭 CGO，使用 `-trimpath` 和 `-buildvcs=false`。修订取自 `git rev-parse --short=12 HEAD`，工作区不干净时加 `-dirty`；从没有仓库的导出目录构建时用 `REVISION` 指明。

#### 四、发布到 GitHub

**需所有者执行。**

1. 把发布提交推送到 `main`，等 CI 通过。
2. 打标签 `vX.Y.Z` 并推送。标签必须与源码里的版本一致，标签指向的提交必须在 `origin/main` 的历史上，否则发布流程在第一步就停下。
3. `.github/workflows/release.yml` 接着做：重跑全部检查 → 核对校验和与资产清单（恰好 11 个）→ 尝试生成构建来源证明（允许失败）→ `gh release create`，正文来自 `scripts/package.py notes`，并标为最新版本。

CI 里**没有**发布签名私钥，也不应该有。所以 GitHub Release 的资产里没有 `RELEASE.json`。

#### 五、签名清单与门户

**需所有者执行。** 自动更新靠的是门户下载目录里的签名清单，这一步在所有者自己的电脑上完成。

1. 从一份干净导出的源码构建（`git archive` 导出，带上 `REVISION`）。
2. 用离线保管的发布签名私钥生成清单：

   ```sh
   go run scripts/sign-release.go -key <发布签名私钥> -dir dist -version X.Y.Z
   ```

   得到 `dist/RELEASE.json` 和 `dist/RELEASE.json.sig`。

3. 把 `dist/` 上传到门户服务器，运行 `deploy-hub.sh <目录>`。它核对校验和与清单的版本，构建镜像，换上新的下载目录，等容器健康；不健康就自动换回上一个版本。

完整的命令、目录布局和回滚见 [docs/operations.md](docs/operations.md#六构建与签名)。

- 门户分发的程序和 GitHub Release 里的程序应当来自同一个提交。两处的文件是否逐字节相同，没有验证过。
- 已安装的程序只升不降。发布之后发现问题，回滚门户不会让已经升级的电脑退回去，要尽快发一个版本号更高的修复版。

#### 六、发布签名私钥

| 事项 | 做法 |
|---|---|
| 生成 | `go run scripts/sign-release.go -new release.key`，把打印出来的公钥加进 `update.go` 的 `releaseKeys` |
| 保管 | 离线、加密、至少两份、分开存放。不进仓库、镜像、CI 和门户服务器 |
| 它保护什么 | 门户或下载路径被攻破时，已安装的电脑不会接受被篡改的程序。它不保护首次安装 |
| 轮换 | `releaseKeys` 可以同时列两把公钥。先发一个同时认新旧两把、仍用旧私钥签的版本；等用户升级后改用新私钥签；再晚一些去掉旧公钥 |
| 泄露 | 没有吊销机制。尽快完成轮换并通知用户升级 |

细节见 [docs/operations.md](docs/operations.md#发布签名密钥)。轮换流程是按代码的校验逻辑推出来的，尚未实际演练。

#### 七、Homebrew

**尚未实现。** 程序能识别自己是否由 Homebrew 安装，那种情况下不自我更新，只提示 `brew upgrade whalebridge`。但公式和 tap 仓库都还不存在。要做的事：

1. 所有者创建 tap 仓库。
2. 写公式：下载对应平台的发布程序，核对 `SHA256SUMS` 里的校验和，安装为 `whale`。
3. 每次发布后更新公式里的版本和校验和。

在这之前，文档里不应把 Homebrew 写成可用的安装方式。

#### 八、发布后核对

- [ ] Release 页面恰好 11 个资产，`SHA256SUMS` 校验通过。
- [ ] 正文是本文件的上半部分加上变更记录，没有残留上一个版本的内容。
- [ ] 门户的 `/dl/RELEASE.json` 是新版本，`/dl/RELEASE.json.sig` 存在。
- [ ] 一台测试电脑上 `whale update --check` 能看到新版本，更新后 `whale version` 正确。
- [ ] 一台全新的电脑上安装脚本能装上新版本。

#### 没有做或没有验证的

| 事项 | 状态 |
|---|---|
| 0.3.0 的推送、标签、GitHub Release | 未执行，需所有者授权 |
| CI 里签署更新清单 | 有意不做 |
| Apple 开发者签名与公证 | 未实现 |
| Windows 的安装脚本与后台服务 | 未实现 |
| Homebrew 公式与 tap | 未实现 |
| 构建来源证明的验证命令 | 未实测，所以本文不给出 |
| 发布签名密钥的轮换 | 未演练 |
| 门户与 GitHub Release 的程序逐字节一致 | 未验证 |

</details>
