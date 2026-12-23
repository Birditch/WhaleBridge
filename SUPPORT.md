# 获取帮助

## 先查文档

| 问题 | 文档 |
|---|---|
| 安装、隔离演练、各角色部署 | [SETUP.md](SETUP.md) |
| 设备离线、目标不可达、频繁断线等现象 | [运维手册的“运行维护”](docs/operations.md#运行维护) |
| 命令、配置项、状态字段、证书轮换 | [配置参考](docs/configuration.md) |
| 性能数据与测量方法 | [性能对照](docs/performance.md) |

## 定位是哪一段出了问题

在对应机器上运行，`-config` 指向该机器自己的 `bridge.yaml`。

| 机器 | 命令 | 说明 |
|---|---|---|
| 任意 | `whale version` | 版本、系统、架构和 Go 工具链 |
| 任意 | `whale check -config …` | 校验配置与证书，显示角色和到期日，不发起连接 |
| 日本中继 | `whale health -config …` | 管理端是否应答 |
| 日本中继 | `whale diagnose -config …` | 各隧道的 `Online`、`Target`、`Ready`、`LastOK` 等状态 |
| 日本设备 | `whale probe -config …` | 固定目标的 TCP 是否可达 |
| 国内电脑 | `whale doctor -config …` | 经中继到固定目标的完整拨号，不发送业务数据 |

Docker 中继在部署目录运行：

```sh
docker compose exec -T relay /whale diagnose -config /etc/whalebridge/bridge.yaml
```

`doctor` 通过说明隧道可用。此时 Orca 仍无法连接，通常与配对或地址有关，见运维手册。

## 提问

| 情况 | 入口 |
|---|---|
| 安装失败或连接不上 | [安装与连接求助](https://github.com/Birditch/WhaleBridge/issues/new?template=install_help.yml) |
| 行为与文档不符 | [缺陷报告](https://github.com/Birditch/WhaleBridge/issues/new?template=bug_report.yml) |
| 新功能或改进 | [功能建议](https://github.com/Birditch/WhaleBridge/issues/new?template=feature_request.yml) |
| 安全漏洞 | [私密报告](https://github.com/Birditch/WhaleBridge/security/advisories/new)，见 [SECURITY.md](SECURITY.md) |

提问前请脱敏。不要粘贴 `identity.key`、CA 私钥、`admin.token`、配对链接、完整证书、完整的 `bridge.yaml`、真实公网 IP 或域名。`diagnose` 输出含身份 ID、隧道名和别名，如有敏感命名请替换。

## 支持范围

项目由个人维护，尽力回复，没有时限承诺。只处理[受支持版本](SECURITY.md#受支持的版本)的问题。以下内容不在范围内：

- Orca 自身的功能、账号和配对问题
- 代为部署、远程登录或索取你的凭证。任何以项目名义索要私钥、口令或配对链接的人都不可信
- 线路质量、运营商限制和云主机选购
