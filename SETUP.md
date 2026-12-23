# WhaleBridge 鲸桥 · 交给 AI 的安装手册

把这份文件和目标机器角色交给能运行终端的 AI。只提供这份文件时，从 [GitHub Releases](https://github.com/Birditch/WhaleBridge/releases) 取得完整包。默认做隔离演练，已有明确部署授权时继续相应角色的安装。不要把配对链接、私钥或管理员密码发给 AI。

## 可直接复制给 AI

> 请按 WhaleBridge 根目录 SETUP.md 在当前机器执行安装和验收。先判断平台、可用权限和当前角色，使用正式 Release，校验下载文件。已明确授权的部分直接执行。如果我没有指定部署主机或角色，就先跑隔离演练。不要更改现有 Orca、旧中继、域名、真实配对或已有启动项。使用 Orca CLI 的帮助验证本机支持的参数，绝不打印凭据。分别报告已完成步骤、仍在运行的进程、健康状态、未验证的真实链路和回退命令。中文回复。

## 0. 执行决策

- **演练** 只需当前机器，使用临时证书、模拟回显和动态回环端口。无需 Orca 或 Docker。禁止在演练里连接真实目标或创建配对。
- **正式部署** 从用户已提供的上下文确定中继、签发机、日本设备和国内电脑。只在获准管理的主机上执行对应小节。缺少信息时一次询问缺失的角色、已有授权主机别名、中继地址、目标和需要的启动方式。不要索取密钥内容。不能访问其他主机时，完成本机步骤后向用户交付相应角色清单。
- 若已有鲸桥、同名目录、占用端口或旧版线路，先核对程序版本、配置路径和既有访问边界。不要覆盖私钥、重复初始化、重置数据库、停止其他服务或添加第二个 Orca。重复执行已有安装时只校验并补缺。需要迁移时按 [运维手册](docs/operations.md) 保留回退路径。
- 始终保护 `offline`、`*.key` 和 `admin.token`。不要读出或粘贴其内容。由程序在本机校验。禁用 shell 跟踪，禁止将配置、原始诊断、配对输出提交到 Git 或工单。Windows 需用 NTFS ACL 限定运行账户。

## 1. 取得可信程序

需要 Python 3.11+。使用已经校验过的解压目录时直接进入步骤 2。以下 macOS/Linux 示例需要已认证的 `gh`，公共仓库也可通过 Release 页面下载相同两个文件。全程使用新建空目录。以稳定版本 v0.3.0 为例，用户指定其他版本时使用对应的完整标签和该版本自带手册。

```sh
set -eu
umask 077
tag=v0.3.0
pkg="whalebridge-$tag.tar.gz"
mkdir "whalebridge-install-$tag"
cd "whalebridge-install-$tag"
gh release download "$tag" -R Birditch/WhaleBridge -p "$pkg" -p SHA256SUMS
awk -v file="./$pkg" '$2==file {print $1, $2}' SHA256SUMS > bundle.sha256
test "$(wc -l < bundle.sha256)" -eq 1
if command -v sha256sum >/dev/null; then sha256sum -c bundle.sha256; else shasum -a 256 -c bundle.sha256; fi
tar -xzf "$pkg"
python3 scripts/setup.py preflight
```

若只检出源码，`preflight` 会在没有发布校验清单时用本机 Go 编译。所有架构构建用 `./scripts/build.sh`。有发布清单但文件缺失或校验失败时立即停止，重新下载并核对来源。Windows 用 `Get-FileHash -Algorithm SHA256` 对照同名文件，再解压并用 `py -3` 替代 `python3`。不要关闭系统签名或防护策略。

## 2. 首先演练并核对 Orca CLI

```sh
python3 scripts/setup.py demo --seconds 3
```

必须看到同一 TCP 空闲后回显成功且退出码为 0。临时资源由脚本销毁。交接时不用转述临时口令路径。在装有 Orca 的日本或国内电脑继续执行下列只读检查。

```sh
python3 scripts/setup.py orca-check
```

脚本优先使用 `ORCA_CLI_COMMAND`，其次为开发环境的 `orca-dev`、Linux 的 `orca-ide` 或其他平台的 `orca`。仅调用 `skills get orca-cli`、`serve --help`、`pair --help` 和 `environment add --help`。不会启动实例或读取已保存身份。任一关键参数未核实，就停止配对步骤并核对版本。单纯演练到这里结束。

## 3. 可信签发机，仅首次

让 `WB_SERVER` 表示受控中继证书对应的域名或 IP 加端口，`WB_TARGET` 表示日本机器已批准的固定目标。首次先用模拟服务演练。只有获准接入真实 Orca 后才允许使用 `127.0.0.1:6768`。以下命令在签发机创建新目录，禁止在中继重复执行。

```sh
: "${WB_SERVER:?请指定已授权的中继地址}"
: "${WB_TARGET:?请指定已授权的固定服务}"
python3 scripts/setup.py init --dir kit --server "$WB_SERVER" \
  --target "$WB_TARGET" --local 127.0.0.1:17681
```

初始化后只通过已批准的加密通道分发角色目录。中继只收 `kit/relay`，日本只收 `kit/device`，国内只收 `kit/access`。`kit/offline` 加密离线保存，不要传到在线主机。不要把整个工作目录打包分发。已有套件直接使用，不重新签发。多设备请使用独立的 `issue` 身份，见 [配置参考](docs/configuration.md)。

## 4. 中继服务器

在完整包根目录放置 `kit/relay`。核对 Docker 目标主机确实是所授权的主机。默认宿主机只监听回环，跨机部署必须显式设置 `WB_BIND` 为已获准的本机接口地址。只允许指定 mTLS 入口通过防火墙，管理端口保持 127.0.0.1。不得使用 Docker host 网络。

```sh
: "${WB_BIND:?指定中继服务器获准使用的接口 IP}"
export WB_BIND
export WB_PORT=24443
docker compose config -q
# 仅在标准 Linux Docker 上调整这个新建角色目录的权限
sudo chown -R 65532:65532 kit/relay
sudo chmod 700 kit/relay
docker compose build
docker compose up -d --wait
docker compose exec -T relay /whalebridge health -config /etc/whalebridge/bridge.yaml
docker compose exec -T relay /whalebridge diagnose -config /etc/whalebridge/bridge.yaml
```

普通 Docker 在本机从包内静态程序构建，不需要 Go。若使用 Release 的离线镜像，先校验对应架构归档，执行 `docker load -i whalebridge-docker-linux-arm64.tar.gz` 或 amd64 文件。将 `WB_IMAGE` 设为导入的标签，例如 `whalebridge:0.3.0-arm64`，跳过 build，使用 `docker compose up -d --no-build --wait`。持久化非敏感部署参数时只新建专属 .env，不覆盖现有文件。管理端通过 SSH 本地转发访问。未接设备时 Online=false 是正常现象。

## 5. 日本 Mac mini

先运行步骤 2 的 Orca 检查。确认原实例的绑定地址和端口已由用户认可，不运行 `orca serve`。将本机专属目录安全放在 `~/.config/whalebridge/device`。目录权限 0700，文件 0600。先检查，再安装并前台启动。

```sh
cfg="$HOME/.config/whalebridge/device/bridge.yaml"
python3 scripts/setup.py verify --role device --config "$cfg"
python3 scripts/setup.py install --role device --config "$cfg" --bin "$HOME/.local/bin/whalebridge"
"$HOME/.local/bin/whalebridge" run -config "$cfg"
```

verify 使用 probe 拨号，成功不代表 Orca 已配对。在独立终端或受控任务中保持前台进程。获准持续运行时再按 [launchd 示例](deploy/com.whalebridge.device.plist) 替换绝对路径并安装，避免同一角色重复运行。

## 6. 国内电脑

仅放置 `~/.config/whalebridge/access`。先运行步骤 2，再运行端到端探测。它会经过中继并让日本设备拨通固定目标，不发送业务字节。

```sh
cfg="$HOME/.config/whalebridge/access/bridge.yaml"
python3 scripts/setup.py verify --role access --config "$cfg"
python3 scripts/setup.py install --role access --config "$cfg" --bin "$HOME/.local/bin/whalebridge"
"$HOME/.local/bin/whalebridge" run -config "$cfg"
```

确认管理页 Online 为真、Target 可达、Ready 为真、Warm 大于 0。access 仅监听回环。配对之前必须确认该地址与 Orca 正式通告地址匹配。`doctor` 不替代 WebSocket 和 Orca 身份验证。

## 7. 真实配对和最终验收

只有用户明确授权创建新配对、已确认日本原实例固定在回环且不会改变旧配对时，才进入这一步。否则交付已经验证的链路。首次网络配对可能扩大监听范围，重复添加相同服务器可能更新原条目。

由用户在日本的私有终端执行经本机帮助确认的 `orca pair --address ws://127.0.0.1:17681`。若当前版本只支持主机名，按运维手册核对通告端口再继续。配对输出不得进入 AI 会话或日志。不要编造、解码、修改链接，不用 `--rotate`、`--allow-public`、`--grant-desktop-control` 或 `--mobile`。国内端通过 Orca 的 **Settings → Remote Orca Servers → Add Server** 粘贴原始桌面配对链接。不要将链接放入命令参数或脚本。

在授权范围内只读打开一个项目，核对日本主机、账户、终端和原会话。确认 LastOK 更新。新 TCP 建立、WebSocket 重建与任务继续执行要分开验证。禁止自动重放任务。异常时回到旧入口，只停止本次新建的服务，中继用 `docker compose down`，保留卷、配对和证书。最终报告版本、角色、验证结果、未完成项、仍运行的服务、停止与回滚步骤。
