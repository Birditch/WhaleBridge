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

在被连接的电脑（提供服务的那台）上运行：

```sh
whale version
whale status
whale doctor
```

`whale status` 与 `whale doctor` 会说明卡在哪一段：

| 状态 | 哪一段 |
|---|---|
| 这台电脑还没有登录 | 还没有运行过 `whale login`，或者登记已被清理 |
| 这台设备已经从账号里移除；这台电脑的密钥已经被吊销 | 它在控制台里被移除、被退出登录，或被另一台电脑接替。重新运行 `whale login` |
| 账号已被停用，这台设备暂时不能使用 | 你的账号。联系门户的管理员，登记不用动 |
| 门户没有认可这台电脑的请求；这台电脑的时钟和服务器相差太多 | 这台电脑的系统时间，或者程序版本太旧 |
| 连不上门户 | 这台电脑到门户的网络 |
| 没有连接：后台服务没有在运行，或者已经停掉 | 这台电脑上的后台服务，运行 `whale start` 恢复 |
| 没有连接：这台电脑的证书已经过期 | 后台服务正在续期，通常自己恢复 |
| 没有连上中继，正在重试 | 这台电脑到鲸桥中继的网络 |
| 已连上中继，某个服务写着“已暂停” | 用 `whale service enable <服务>` 恢复，或在控制台里恢复 |
| 已连上中继，某个服务写着“目标没有在运行” | 这台电脑上要接出的那个程序没有启动，或者不在填的端口上 |
| 已连上中继，服务没有别的说明 | 鲸桥这一段正常，问题在访问的那台设备、访问方式或应用自身 |

每种状态的原因和处理，以及访问端看到的 HTTP 状态码，见[故障排查](docs/troubleshooting.md)。

### 高级用法和自建中继

`whale status` 不适用于手工模式（`whale run -config …`）和自己部署的中继，在对应机器上运行下面的命令，`-config` 指向该机器自己的 `bridge.yaml`。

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
