# WhaleBridge 鲸桥

用一个 Go 程序把受信任的国内电脑连到日本 Mac mini 上已经运行的 Orca。设备主动出站，家用路由器不需要做端口转发。文件、终端、账号和智能体会话留在日本。鲸桥只转发字节，不解析、签发或保存 Orca 配对信息。

**[下载正式版](https://github.com/Birditch/WhaleBridge/releases/latest) · [把 SETUP.md 直接交给 AI 安装](SETUP.md)**

鲸桥 0.2 增加接入预热、弹性连接池、TLS 会话恢复和端到端 doctor。 通过了模拟 TCP、WebSocket、弱网、证书和容器测试。真实 Orca 配对、实际跨境线路、长周期稳定性还需在迁移窗口验证。先看[性能对照](docs/performance.md)、[历史验收记录](docs/acceptance.md)与[运维和回退](docs/operations.md)。

## 在当前 Mac 验证，无需 Orca

完整 Release 包自带 `dist/whalebridge-darwin-arm64`，二进制未纳入 Git。源码检出后用 Go 1.26+ 构建，本次实测工具链为 Go 1.27.5。演示脚本需 Python 3.11+。

```sh
cd WhaleBridge
# 源码检出后运行，生成 macOS、Linux、Windows 的 arm64 和 amd64 文件
./scripts/build.sh
(cd dist && shasum -a 256 -c SHA256SUMS)
python3 scripts/demo.py
```

演示只在动态回环端口启动临时的三端和回显服务。它先核对回显，再显示管理页面地址和口令文件位置。用户名 `admin`，请在本机安全查看临时口令。Ctrl+C 结束后，进程退出，临时 SQLite、证书和配置都会销毁。也可运行 `python3 scripts/demo.py --seconds 30` 自动做一次空闲复测。演示期间若手工暂停通道，请预期此连接会断开。

## 为什么默认使用本机接入

```mermaid
flowchart LR
  subgraph CN[国内电脑]
    O[Orca 桌面端] -->|本机 ws| A[鲸桥 access]
  end
  subgraph R[受控中继]
    S[鲸桥 relay]
    M[回环管理页] --- DB[(SQLite)]
    M --- S
  end
  subgraph JP[日本 Mac mini]
    D[鲸桥 device] -->|固定目标 TCP| J[已有 Orca]
  end
  A -->|主动连接 · TLS 1.3 双向认证| S
  D -->|主动出站 · 监测与空闲连接池| S
```

箭头表示谁发起连接，业务数据可双向流动。中继只接收带授权证书的连接，没有访客明文公网端口。接入端只允许绑定回环 IP。同机其他进程也能访问这个端口，所以接入端应放在自己控制的单用户设备上，Orca 自身的配对与身份认证始终保留。中继终止两段 TLS，需信任中继主机及其管理员。

| 模式 | 国内电脑上的动作 | 适用条件 |
|---|---|---|
| 默认私有接入 | 运行 access，在 Orca 粘贴指向本机的完整配对链接 | 动态公网 IP、家庭网络、没有受控专网 |
| 可选 WSS 直连 | 只操作 Orca，在专网网关运行独立 access 与 Nginx | 专网有设备准入、固定来源白名单、受信任的域名证书，已通过真实配对测试 |

## 首次部署

以下是**未来经授权部署**的步骤。文中的域名为保留示例，使用前换成自己控制的地址。先用专用模拟服务演练。不要把整个签发目录复制到中继。不要在现有 Mac 上启动第二个 Orca。

### 1. 可信签发机

选择对应二进制，以下用 Apple 芯片 Mac 举例。`-target` 表示日本设备唯一获准拨号的服务。以下示例用模拟服务，真实迁移时才改成已核实的 Orca 回环地址。

```sh
umask 077
WB=./dist/whalebridge-darwin-arm64
"$WB" init -dir kit -server relay.example.invalid:24443 \
  -listen 0.0.0.0:24443 -admin 127.0.0.1:19441 \
  -target 127.0.0.1:18080 -local 127.0.0.1:17681
for role in relay device access; do "$WB" check -config "kit/$role/bridge.yaml"; done
```

`init` 要求新目录，只创建文件，不启动任何服务。通过加密渠道分别交付下表中的目录。管理口令和私钥不能放进镜像、Git、聊天、工单或命令参数。

| 位置 | 仅交付 | 用途 |
|---|---|---|
| 离线保管 | `kit/offline` | 根证书和签发私钥，单独加密备份 |
| 中继服务器 | `kit/relay` | 服务端身份、设备公有指纹、管理口令 |
| 日本 Mac mini | `kit/device` | japan 身份与固定目标 |
| 国内电脑 | `kit/access` | home 身份与回环监听 |

### 2. 中继服务器

复制 `Dockerfile`、`.dockerignore`、`compose.yaml`、`deploy/volume/.keep` 和相应的 `dist/whalebridge-linux-*` 到部署目录，保留相对路径。也可直接从源码运行 `./scripts/build.sh`。Dockerfile 只打包对应架构的静态文件。目录 `kit/relay` 由上一步单独交付。以下示例用于普通 Linux Docker 引擎，rootless 或用户映射场景按实际 UID 调整。

```sh
sudo chown -R 65532:65532 kit/relay
sudo chmod 700 kit/relay
# 首次创建专用 .env 文件。不要覆盖已有环境文件
# WB_BIND 默认为 127.0.0.1。跨机使用时填服务器上选定的、设备可达的网卡 IP
docker compose config -q
docker compose build
docker compose up -d
docker compose ps
docker compose exec -T relay /whalebridge health -config /etc/whalebridge/bridge.yaml
docker compose exec -T relay /whalebridge diagnose -config /etc/whalebridge/bridge.yaml
```

要从日本和国内接入，在专用 `.env` 中设置 `WB_BIND` 为服务器实际拥有的接口 IP，`WB_PORT=24443`。NAT 后的云主机应选择与映射匹配的本地 IP。只对获准设备使用的网络开放 mTLS 端口。宿主管理端始终映射到 `127.0.0.1:19441`。镜像内 `-container` 仅供隔离的 Docker bridge 网络，不可配合 host 网络。不要在该网络加入不可信容器。

管理页可从中继本机打开，或用 `ssh -N -L 127.0.0.1:19441:127.0.0.1:19441 user@relay.example.invalid` 后在自己的浏览器打开 `http://127.0.0.1:19441/`。用户名 `admin`，口令保存在 `kit/relay/admin.token`。管理 HTTP 仅用于本地或加密转发。禁止把它通过反代公开。`health` 只说明管理进程可应答，`diagnose` 中的 `Online`、`Target`、`Ready` 和 `LastOK` 才能分别说明链路各段。

### 3. 日本 Mac mini

把对应的 `dist/whalebridge-darwin-arm64` 或 `dist/whalebridge-darwin-amd64` 安装为 `~/.local/bin/whalebridge`，配置目录放在 `~/.config/whalebridge/device`。确保仅当前用户可读。

```sh
WB="$HOME/.local/bin/whalebridge"
CFG="$HOME/.config/whalebridge/device/bridge.yaml"
"$WB" check -config "$CFG"
"$WB" probe -config "$CFG"
"$WB" run -config "$CFG"
```

`probe` 只建立并关闭 TCP 连接，无业务载荷。真实迁移时只在已获授权的日本设备上把 `routes[0].target` 设为 `127.0.0.1:6768`。不更改原 Orca 的监听配置。

### 4. 国内电脑

同样安装匹配的二进制，仅放置自己的 `access` 目录。示例使用 macOS。

```sh
WB="$HOME/.local/bin/whalebridge"
CFG="$HOME/.config/whalebridge/access/bridge.yaml"
"$WB" check -config "$CFG"
"$WB" doctor -config "$CFG"
"$WB" run -config "$CFG"
```

核对管理页通道状态后再执行[配对与迁移清单](docs/operations.md#配对与迁移清单)。在 Orca 的 **Settings → Remote Orca Servers → Add Server** 粘贴由日本现有 Orca 正式生成、拨号地址为 `ws://127.0.0.1:17681` 的完整桌面配对链接。只填写裸地址无法代替配对。客户端是否支持变更已保存服务器的地址，需要在该版本实际确认。

## 后续操作

- [配置、协议、状态与授权](docs/configuration.md)列出全部参数、证书轮换、热更新与多隧道配置。
- [运维手册](docs/operations.md)包含 launchd、systemd、Windows、Docker 设备端、受限 WSS、迁移、备份和回滚。
- [验收记录与原始数据](docs/acceptance.md)包括复现命令、同机旧版对照和未验证范围。

## 自动发布

合并到 main 或提交 PR 时，GitHub Actions 运行检查、竞态测试和隔离演练。维护者在核对目标提交、更新 RELEASE.md 并确认测试通过后推送新的稳定版标签，示例为 `git tag v0.2.1 && git push origin v0.2.1`。不要重用已发布标签。工作流从标签提取版本号，交叉构建六个程序，构建 Linux 两种架构 Docker 镜像，并上传离线包、SETUP.md 和 SHA256SUMS。使用 GitHub 自带令牌，只有标签发布任务具备写权限。发布内容不包含部署目录、凭证或旧版程序。
