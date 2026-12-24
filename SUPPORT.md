# 获取帮助

## 先查文档

| 问题 | 文档 |
|---|---|
| 安装、登录、接出服务、开机自启、更新、卸载 | [使用指南](docs/guide.md) |
| Release 里的完整包：核对、试运行、部署不带门户的中继 | [SETUP.md](SETUP.md) |
| `whale status` 的各种状态、连接的设备看到的报错、后台服务没有运行 | [故障排查](docs/troubleshooting.md) |
| Orca 一侧的配对、监听范围和断线重连 | [与 Orca 的对接细节](docs/orca-integration.md) |
| 自建门户与中继的部署、升级和回滚 | [运维手册](docs/operations.md) |
| 配置项、状态字段、高级命令、证书 | [配置参考](docs/configuration.md) |
| 性能数据与测量方法 | [性能对照](docs/performance.md) |

## 定位是哪一段出了问题

在被连接的电脑（装着 Orca 的那台）上运行：

```sh
whale version
whale status
```

`whale status` 的“状态”一行说明卡在哪里：

| 状态 | 哪一段 |
|---|---|
| 这台电脑还没有登记 | 还没有运行过 `whale up`，或者登记已被清理 |
| 这台电脑的登记已经失效 | 它在面板里被移除、被吊销，或被另一台电脑接管。重新运行 `whale up` |
| 账号已被停用，这台电脑暂时不能使用 | 你的账号。联系门户的管理员，登记不用动 |
| 门户没有认可这台电脑的请求、这台电脑的时钟和服务器相差太多 | 这台电脑的系统时间，或者程序版本太旧 |
| 连不上门户 | 这台电脑到门户的网络 |
| 已在面板里暂停 | 在面板里恢复 |
| 没有连接：后台服务没有在运行，或已经用 whale down 停掉 | 这台电脑上的后台服务 |
| 没有连接：这台电脑的证书已经过期 | 后台服务正在续期，通常自己恢复 |
| 没有连上服务器，正在重试 | 这台电脑到鲸桥服务器的网络 |
| 已连上服务器，但 Orca 没有在这台电脑上运行 | 这台电脑上的 Orca |
| 已连上服务器，Orca 可以被访问 | 鲸桥这一段正常，问题在连接的设备或 Orca 的配对 |

每种状态的原因和处理，以及连接的设备看到的 HTTP 状态码，见[故障排查](docs/troubleshooting.md)。

### 高级用法和自建中继

`whale status` 不适用于私有模式（`whale join`）和自己部署的中继，在对应机器上运行下面的命令，`-config` 指向该机器自己的 `bridge.yaml`。

| 机器 | 命令 | 说明 |
|---|---|---|
| 任意 | `whale check -config …` | 校验配置与证书，显示角色和到期日，不发起连接 |
| 中继 | `whale health -config …` | 管理端是否应答 |
| 中继 | `whale diagnose -config …` | 各隧道的 `Online`、`Target`、`Ready`、`LastOK` 等状态 |
| 设备端（被访问的电脑） | `whale probe -config …` | 固定目标的 TCP 是否可达 |
| 接入端（发起访问的电脑） | `whale doctor -config …` | 经中继到固定目标的完整拨号，不发送业务数据 |

Docker 中继在部署目录运行：

```sh
docker compose exec -T relay /whale diagnose -config /etc/whalebridge/bridge.yaml
```

## 提问

| 情况 | 入口 |
|---|---|
| 安装失败或连接不上 | [安装与连接求助](https://github.com/Birditch/WhaleBridge/issues/new?template=install_help.yml) |
| 行为与文档不符 | [缺陷报告](https://github.com/Birditch/WhaleBridge/issues/new?template=bug_report.yml) |
| 新功能或改进 | [功能建议](https://github.com/Birditch/WhaleBridge/issues/new?template=feature_request.yml) |
| 安全漏洞 | [私密报告](https://github.com/Birditch/WhaleBridge/security/advisories/new)，见 [SECURITY.md](SECURITY.md) |

提问前请脱敏。Issue 是公开的，下面这些不要粘贴：

- 这台电脑的地址。`wss://…/t/…` 整段都是密钥，`whale status` 的“地址”一行和 `whale status --json` 里的 `address` 都要删掉。
- API 密钥（`wbk_` 开头）、Orca 的访问链接和二维码。
- `identity.key`、CA 私钥、`admin.token`、完整证书、完整的 `bridge.yaml`。
- 自建部署的真实公网 IP 或域名。

怎样收集诊断信息又不泄漏地址，见[故障排查的最后一节](docs/troubleshooting.md#收集诊断信息)。`diagnose` 的输出含身份 ID、隧道名和别名，有敏感命名时请替换。

## 支持范围

项目由个人维护，尽力回复，没有时限承诺。只处理[受支持版本](SECURITY.md#受支持的版本)的问题。以下内容不在范围内：

- Orca 自身的功能、账号和配对问题
- 代为部署、远程登录或索取你的凭证。任何以项目名义索要私钥、口令、地址或配对链接的人都不可信
- 线路质量、运营商限制和云主机选购
