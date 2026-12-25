# WhaleBridge 鲸桥 · 完整包说明

日常安装和使用请看[使用指南](docs/guide.md)。命令见[命令行参考](docs/cli.md)，故障见[故障排查](docs/troubleshooting.md)。

本文只讲每个 Release 附带的完整包 `whalebridge-v<版本>.tar.gz`：怎样核对、怎样在隔离环境里试运行，以及怎样用它部署一套不带门户的中继。包里有六个平台的程序、源码、编排文件和脚本，需要 Python 3.11 或更高版本。

> 0.4.0 还没有发布，下面的下载命令要等发布之后才能用。只检出了源码时，从[核对本机环境](#核对本机环境)开始，脚本会改用本机的 Go 编译。

## 下载与校验

以稳定版本 v0.4.0 为例。指定其他版本时，使用对应的完整标签和那个版本自带的说明。示例需要已经登录的 `gh`，也可以从 Release 页面下载同样的两个文件。

```sh
set -eu
umask 077
tag=v0.4.0
pkg="whalebridge-$tag.tar.gz"
mkdir "whalebridge-install-$tag"
cd "whalebridge-install-$tag"
gh release download "$tag" -R Birditch/WhaleBridge -p "$pkg" -p SHA256SUMS
awk -v file="./$pkg" '$2==file {print $1 "  " $2}' SHA256SUMS > bundle.sha256
test "$(wc -l < bundle.sha256)" -eq 1
if command -v sha256sum >/dev/null; then sha256sum -c bundle.sha256; else shasum -a 256 -c bundle.sha256; fi
tar -xzf "$pkg"
```

校验失败或文件缺失时立即停止，重新下载并核对来源。`SHA256SUMS` 和完整包来自同一个地方，它说明下载完整，不能单独证明文件是谁做的。

## 核对本机环境

```sh
python3 scripts/setup.py preflight
```

它核对包里对应本机的程序，并运行一次。

## 隔离演练

```sh
python3 scripts/setup.py demo --seconds 3
```

它在本机的临时回环端口上启动中继、设备端、接入端和一个回显服务，不需要 Docker 或任何账号。看到回显成功、退出码为 0 即通过，临时的证书、配置和进程由脚本销毁。它证明程序能在这台机器上打通一条隧道，不涉及门户和登录。

装有 Orca 的电脑可以另外运行 `python3 scripts/setup.py orca-check`。它只读取 Orca 命令行的帮助，确认需要的参数存在，不启动 Orca，不创建配对。

## 不带门户的部署

不想依赖门户和 GitHub 登录时，可以自己签发证书，运行只有中继的部署。没有账号、控制台、公开地址和自动更新，每条隧道写在配置文件里。

```sh
python3 scripts/setup.py init --dir kit --server 中继地址:端口 --target 固定目标 --local 127.0.0.1:17681
```

它生成四个目录，各拿各的：

| 目录 | 交给谁 |
|---|---|
| `kit/relay` | 中继服务器 |
| `kit/device` | 提供服务的电脑 |
| `kit/access` | 发起访问的电脑 |
| `kit/offline` | 谁也不给。加密后离线保存，不要传到在线的机器上 |

各台机器拿到自己的目录后，用 `python3 scripts/setup.py verify`、`install` 和 `run` 检查、安装并启动。三条命令都要带 `--role` 和 `--config`，`install` 还要带 `--bin`。

中继的部署、各平台的服务文件、备份与回滚见[运维手册](docs/operations.md)，配置键见[配置参考](docs/configuration.md)，手工命令见[命令行参考](docs/cli.md#手工配置的命令)，从旧版本过来见[迁移说明](docs/migration.md)。
