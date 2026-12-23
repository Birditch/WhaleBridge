# 安装、运行与迁移

## Orca 兼容性核对

核对日期为 2026-12-23。本机已安装 Orca 1.4.319。只查看程序版本和 `orca serve --help`、`orca pair --help`、`orca environment add --help`，未运行配对、列出配对、读取配置或启停真实实例。[Orca 官方 Remote Orca Servers 文档](https://orca.dev/docs/remote-servers)说明了客户端添加服务器和回环反向代理的流程。

| 问题 | 已核实的范围 | 仍需真机确认 |
|---|---|---|
| 自定义地址 | `serve --pairing-address` 控制通告地址，`--bind` 单独控制监听。`pair --address` 可为已有实例选择拨号地址 | 当前桌面版是否允许在界面直接修改已保存的地址，已有实例能否按所需端口生成链接 |
| WSS 和反代 | 本机 `serve` 帮助含完整 `wss://` 示例，支持反向代理场景 | 当前桌面配对入口对具体域名、路径、端口和证书链的兼容性 |
| 添加服务器 | 桌面端接收完整的 Orca 访问链接。CLI 的 `environment add` 也需要配对码，已有服务器可能原地更新 | 同一日本服务器再次加入时是否改写原条目。不要把另一个名称当作旧配置的可靠备份 |
| 额外认证 | 没有确认桌面端支持自定义 HTTP 请求头或客户端证书 | 默认由本机 access 完成 mTLS，不给 Orca 增加认证字段 |

## 配对与迁移清单

**以下操作都留到另行授权的迁移窗口。** 现有线路继续使用原来的访问端口 21006、设备端口 22006，原转发程序为 orca-relay-1。鲸桥使用独立端口和凭证，不复用旧证书。不要让两套程序抢占同一端口。

1. **维护人员** 通过原有受保护的管理方式确认旧线路可用，有恢复原入口和现有配对的方法。不把原配对链接、用户目录、生产配置或私钥复制到本项目。记录变更窗口、版本和回退触发条件。
2. **中继** 按[快速开始](../README.md)创建全新环境，核对入口 ACL、证书 SAN、监控和备份。先接模拟回显，确认管理端只有回环映射。Docker 默认网段耗尽时，选一个与已有网络和路由均不重叠的专用私网小网段，配置 `WB_SUBNET`，所有 Compose 命令附加 `-f compose.yaml -f deploy/compose.subnet.yaml`，不要清理其他项目的网络。
3. **日本 Mac mini** 只使用已有 Orca。确认它的有效监听仍符合原有访问边界，再将 device 的固定目标从模拟服务改为 `127.0.0.1:6768`。执行 `check` 和 `probe`，启动 device，核对 Online、Target 和 Ready。不要做家庭路由器端口转发。
4. **国内电脑** 启动本机 access，使用独占且空闲的 `127.0.0.1:17681`。如果现有配对链接已经通告了其他端口，又无法单独指定新端口，可在**国内电脑**选与通告相同的空闲回环端口。先排除它被国内本机 Orca 或其他程序占用。冲突时停在模拟验收，不抢占端口。
5. **日本 Mac mini** 在现有 Orca 上通过正式功能生成面向另一台桌面电脑的访问链接。若版本允许并已确认监听固定，可尝试 `orca pair --address ws://127.0.0.1:17681`，再核对实际通告地址。该命令仅作迁移示意，未在真实实例上运行。若当前版本只允许主机名或 IP，改用 `--address 127.0.0.1` 并在国内监听它实际通告的端口。首次网络配对可能把未固定监听的 Orca 扩大到所有接口，旧的未使用链接也可能被复用。出现任一风险先停止，不自动执行 `--rotate`、`--allow-public`、新增实例或手改配对内容。
6. **国内电脑** 通过安全渠道取得新桌面配对链接，进入 **Settings → Remote Orca Servers → Add Server**。先确认同一服务器条目更新不会破坏回退路径，再粘贴完整链接。不要粘贴到工单、浏览器地址栏、命令历史或鲸桥页面。不要使用移动配对或额外桌面控制授权。
7. **双端验收** 先读一个已知项目，确认终端工作目录、账户和原会话仍在日本。用无副作用的操作检验输入、滚动、大文件及长时间待机。通过仅暂停测试隧道和恢复的方式演练断开，不改真实网络。先确认中继新连接可用，再确认 Orca 建立新的 WebSocket，最后逐项确认原任务状态。不要重发状态未知的任务。
8. **回退** 发现配对冲突、访问范围变化、频繁断开或任务状态不一致时，先停止使用新入口。切回保留的旧服务器条目，必要时通过原有受控流程恢复旧通告地址，核实旧链路能用。仅停用本次新增的鲸桥客户端、设备端和中继。保留数据和旧线路，撤销新授权前确认身份没有被原线路共用。未经授权不删除配对、不替换登录项、不改域名。

## 可选 WSS 直连

[deploy/nginx-wss.conf](../deploy/nginx-wss.conf) 适用于有独立设备认证的私有网络。WSS 网关需有可信 CA 签发、与客户端域名匹配的完整证书链。先确认域名解析到专网地址，网关仅监听该接口，防火墙和 Nginx 仅允许获准客户端的专网地址。来源必须真实可验证，不依赖客户端提供的转发头。动态公网、共享出口、缺少专网隔离的环境请使用默认 access。

在网关上为这条隧道单独签发一个 access 身份，只给它对应路由权限，绑定 `127.0.0.1:17681`。让 Nginx 在同一网络命名空间内访问此端口，替换示例监听 IP、来源、域名与证书路径，核对 [WebSocket Upgrade 转发](https://nginx.org/en/docs/http/websocket.html)和[来源限制](https://nginx.org/en/docs/http/ngx_http_access_module.html)。示例关闭该虚拟主机访问日志，避免记录配对数据。先用测试域名和模拟目标验证授权来源能升级、未授权来源被拒绝，再由日本已有实例通过受支持的方式生成包含 `wss://已授权专网域名` 的桌面链接。国内 Orca 仍要原生配对。不要直接暴露日本目标或中继管理端。未验证的直连场景不要切换主线路。

## 各平台安装

### macOS

选择 `darwin-arm64` 或 `darwin-amd64`。校验可信来源下的 `dist/SHA256SUMS`，本次构建没有 Apple Developer ID 公证。按组织策略签名，或在受信任的 Mac 本地从源码构建。不要关闭系统安全机制。

```sh
mkdir -p "$HOME/.local/bin" "$HOME/.config/whalebridge"
install -m 0755 dist/whalebridge-darwin-arm64 "$HOME/.local/bin/whalebridge"
# 将本机专属目录放到 ~/.config/whalebridge/device 或 access
```

可选[登录启动项](../deploy/com.whalebridge.device.plist)。把两处 `REPLACE_ME` 改为本机用户目录对应的绝对路径。国内端另存为 `com.whalebridge.access.plist` 并同步改 Label 和配置路径。下列命令仅供未来安装，首次安装前确认同名项不存在，先退出同一角色的前台进程。

```sh
plutil -lint deploy/com.whalebridge.device.plist
mkdir -p "$HOME/Library/LaunchAgents"
item="$HOME/Library/LaunchAgents/com.whalebridge.device.plist"
install -m 0600 deploy/com.whalebridge.device.plist "$item"
launchctl bootstrap "gui/$(id -u)" "$item"
launchctl print "gui/$(id -u)/com.whalebridge.device"
# 停止并退出本次新增的启动项
launchctl bootout "gui/$(id -u)" "$item"
```

只有登录后才运行。需要卸载时将该 plist 移出 LaunchAgents 保存，二进制和配置可分别归档。不要操作原有 Orca 和旧中继的启动项。

### Linux

安装对应 Linux 文件到 `/usr/local/bin/whalebridge`。为服务建立独立无登录用户和组 `whalebridge`，配置放 `/etc/whalebridge/device`，目录 0700、文件 0600，所有者为该用户。将 [systemd 模板](../deploy/whalebridge@.service) 安装到 `/etc/systemd/system/`。原生 relay 还需预建其可写的 `data` 子目录。仅在计划安装的机器上执行。

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now whalebridge@device
sudo systemctl status whalebridge@device
sudo journalctl -u whalebridge@device -n 40
# 卸载前停止该实例
sudo systemctl disable --now whalebridge@device
```

### Windows

按 CPU 选择 `windows-amd64.exe` 或 `windows-arm64.exe`，将其放在专属目录并命名为 `whalebridge.exe`。只授予本机运行账号、必要管理员和 SYSTEM 对配置目录的访问权限。Windows 上不要依赖 POSIX 创建模式保护私钥。PowerShell 前台示例如下。

```powershell
$Config = Join-Path $env:LOCALAPPDATA 'WhaleBridge\device\bridge.yaml'
.\whalebridge.exe check -config $Config
.\whalebridge.exe probe -config $Config
.\whalebridge.exe run -config $Config
```

国内侧改为 `access` 并跳过 probe。可用任务计划程序在用户登录时执行完整 exe 路径，参数用 `run -config "绝对路径"`，禁止并行启动多个实例。Ctrl+C 正常退出。移除时只停用本次新增任务并保留数据目录。

### Docker 设备端

同一镜像可以用 [compose.device.yaml](../deploy/compose.device.yaml) 启动。`127.0.0.1` 在容器里指向容器自身。目标在同一私有编排网络时用服务名和容器端口。宿主服务可用 `host.docker.internal` 仅在其监听范围和主机网络确实支持时才可达。Linux 的 host-gateway 映射不会自动使仅监听宿主回环的进程可达。Mac 上推荐原生设备端，不为容器扩大 Orca 监听范围。

```sh
export WB_DEVICE_DIR="$PWD/kit/device"
docker compose -p whalebridge-device -f deploy/compose.device.yaml run --rm --no-deps device probe -config /etc/whalebridge/bridge.yaml
docker compose -p whalebridge-device -f deploy/compose.device.yaml up -d
docker compose -p whalebridge-device -f deploy/compose.device.yaml ps
docker compose -p whalebridge-device -f deploy/compose.device.yaml down
```

镜像须与宿主架构匹配，挂载文件需对 UID 65532 可读。设备容器不发布任何端口。其健康检查只验证固定目标可达性。

## 运行维护

| 现象 | 检查和处理 |
|---|---|
| 容器 unhealthy 或不能启动 | 检查 `docker compose ps`、`docker compose logs --tail 40 relay`、目录只读权限、证书有效期及数据卷可写性。不要输出密钥或整个配置 |
| 设备离线 | 检查日本到中继的出站可达性、server 与证书 SAN、系统时间、根证书、CN 指纹、隧道名及暂停状态。心跳周期和退避会延迟状态变化 |
| 在线但目标不可达 | 在目标所在网络命名空间执行 probe。确认目标确实监听所填地址，尤其注意 Docker 回环区别 |
| 有目标但没有空闲通道 | 查看 Active、Spare、Waiting、每隧道 Cap、连接上限和管理暂停。网络恢复后观察多个心跳周期 |
| Ready 但 Orca 仍失败 | 检查国内 access 是否运行、监听地址是否与通告完全一致、访问身份和证书是否授权、原生配对是否有效。Ready 不覆盖客户端到中继路径 |
| 频繁断线或大流量影响交互 | 核对心跳 RTT、空闲回收、NAT、反代超时和主机资源。先降低单流 rate 留出带宽，再评估 pool，避免无限加并发 |
| 热更新报错 | 在副本运行 check。恢复上一份完整文件，确认 ReloadFailed 清除。监听地址变化必须重启 |
| 管理页面 401 或 409 | 核对口令文件与 SSH 转发目标。浏览器旧 Basic 凭据需重新登录。409 表示其他编辑先保存，重新读取后再改 |
| 目标可达但任务不明 | 先在日本端确认终端和智能体实际状态。连接重建不代表任务执行失败 |

**备份与恢复。** 记录当前镜像 ID、二进制校验和、配置版本、证书到期日与暂停规则。原生运行时停止本次中继，备份整个 relay 目录及 data。Docker 保持项目名和目录不变，先 `docker compose stop relay`，再将 `/data/.` 完整复制到全新的受保护目录。下列命令假设使用常规 Linux Docker，已在该机器完成备份授权。

```sh
umask 077
mkdir -m 700 "$HOME/wb-backup-v1"
docker compose stop relay
docker compose cp relay:/data/. "$HOME/wb-backup-v1/"
docker compose start relay
```

配置与私钥另行加密备份，离线 CA 独立保存。恢复时使用相同版本在**全新隔离项目和空卷**中 `docker compose create relay`，停止状态用 `docker compose cp "$HOME/wb-backup-v1/." relay:/data/`，确认文件所有者为容器 UID 65532 后再启动。若复制保留了错误属主，先在隔离卷修正，禁止用放宽全局权限解决。复查暂停列表、授权、证书是否仍有效，防止恢复已经撤销的身份。恢复演练不指向生产设备。管理库不含业务会话或项目。

**升级、回滚、重置与卸载。** 提前保留旧版二进制、镜像标签和配套数据库快照。先在隔离环境测试新版和模拟回显。生产变更时排空，替换为已验证的文件，或按明确版本设置 `WB_IMAGE` 后运行 `docker compose up -d --no-build`。发现异常则恢复旧版和匹配的数据库副本，再验证 check、health、diagnose、回显和配对。数据库首次启动自动创建 v1，较新的未知版本会拒绝启动。需要全新演示数据时新建项目和卷，使用新目录执行 init，不复用原授权。卸载用 `docker compose down` 保留卷，原生按上述方式停止并移出新增启动项。默认不删除数据、证书或离线 CA，不执行全局清理。
