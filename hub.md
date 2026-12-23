# 鲸桥 WhaleBridge 安装说明（交给 AI 助手执行）

本文写给替用户操作电脑的 AI 助手，也适合自己照着做。

目标：把**这台装着 Orca 的电脑**接到 {{HUB}}，得到它的地址。用户的其他设备凭这个地址，在自己的 Orca 里连回这台电脑。**连接的那一方不需要安装任何东西。**

- 门户：{{HUB}}
- 门户版本：{{VERSION}}
- 源代码：{{REPO}}

这台电脑需要能访问 {{HUB}}（HTTPS）和 {{RELAY}}（TCP，只出站）。

## 开始前

向用户要一把 **API 密钥**：在 {{HUB}}/app 的“API 密钥”页创建，以 `wbk_` 开头。

没有密钥也可以：第 2 步不设 `WHALE_KEY`，`whale up` 会打开浏览器，让用户用 GitHub 登录并确认一个验证码。这一步只能由用户本人完成，你只需要把终端里显示的地址和验证码告诉用户。

## 必须遵守

- API 密钥只放进环境变量 `WHALE_KEY`。不要写进文件、命令行参数或日志，也不要在回复里复述它。
- 这台电脑的地址和 Orca 的访问链接都等同于密码。不要贴进聊天、工单或日志，不要解码或改写。
- 不使用 `sudo`，不改防火墙，不改系统设置。
- 不要读取或改动 Orca 的配置、钥匙串。
- 第 3 步会让 Orca 生成访问链接，这会改变 Orca 的状态。只有用户明确要求时才做。

## 第 1 步：安装 `whale` 命令

macOS 和 Linux：

```sh
curl -fsSL {{HUB}}/install.sh | sh
```

脚本把程序装到 `~/.local/bin/whale`，下载后核对 SHA-256，不需要管理员权限。`~/.local/bin` 不在 `PATH` 里时，它会在 shell 配置文件里加一小段带标记的设置，卸载时会去掉。当前终端还没有生效，所以下面的命令都写完整路径。

确认安装成功：

```sh
~/.local/bin/whale version
```

## 第 2 步：登记并启动

```sh
WHALE_KEY='用户提供的密钥' ~/.local/bin/whale up
```

这一条命令做三件事：

1. 登记这台电脑。私钥在本机生成，不会离开这台电脑；本机不保存任何账号凭据。
2. 安装并启动后台服务（macOS 是登录项，Linux 是 systemd 用户服务），以后登录就自动运行。
3. 连上服务器，打印这台电脑的地址和状态。

默认接出去的是本机的 Orca，地址 `127.0.0.1:6768`。Orca 用了别的端口时加 `--target 127.0.0.1:端口`。鲸桥只转发到这一个固定地址，不提供任意地址的转发。

同一条命令重复运行是安全的：已经登记过就只检查后台服务并显示状态。

核对结果（`--json` 便于程序读取，其中的 `address` 是机密）：

```sh
~/.local/bin/whale status
```

状态显示“已连上服务器，Orca 可以被访问”就完成了。显示“Orca 没有在这台电脑上运行”时，请用户打开 Orca，不需要再做别的。

## 第 3 步：让 Orca 生成访问链接

只有用户要求时才做。

```sh
~/.local/bin/whale pair            # 给另一台电脑
~/.local/bin/whale pair --mobile   # 给手机，显示二维码
```

`whale pair` 把这台电脑的地址交给 Orca 自己的 `orca pair --address` 命令，由 Orca 打印访问链接或二维码。鲸桥不读取也不保存这条链接。请用户在另一台设备的 Orca 里粘贴链接（**Settings → Remote Orca Servers → Add server**），或者用手机扫码。

没有找到 Orca 的命令行时，`whale pair` 会显示地址和界面里的操作步骤，请用户照着做。

注意：Orca 第一次给其他设备配对时，可能把自己的监听范围从“仅本机”扩大到所有网络接口，这是 Orca 自身的行为。动手前请让用户先看 {{REPO}}/blob/main/docs/orca-integration.md 。

## 以后

| 想做的事 | 命令 |
|---|---|
| 看状态和地址 | `whale status` |
| 暂时停用（保留登记） | `whale down`，恢复用 `whale up` |
| 更新 | 自动进行；手动是 `whale update` |
| 彻底卸载 | `whale uninstall --yes` |

卸载会从用户的账号里注销这台电脑（地址随之失效），并删除后台服务、登记、日志和程序本身。

## 出错时

| 现象 | 处理 |
|---|---|
| `门户拒绝了登记` | 按提示处理。常见原因：密钥过期；账号里的电脑数量到了上限；用 `--name` 指定的名字已被另一台电脑占用（确认是同一台电脑重装时加 `--replace`）。 |
| `连不上门户` | 检查网络，确认能打开 {{HUB}}/healthz 。 |
| 状态显示“没有连上服务器” | 这台电脑连不上 {{RELAY}} 。检查出站网络。后台服务的日志：macOS 在 `~/Library/Logs/WhaleBridge/whale.log`，Linux 用 `journalctl --user -u whalebridge.service` 查看。 |
| 状态显示“Orca 没有在这台电脑上运行” | 打开 Orca。用 `lsof -nP -iTCP:6768 -sTCP:LISTEN` 查看它是否在监听；端口不同就用 `whale up --target` 指定。 |
| macOS 提示后台服务没有启动 | 请用户在“系统设置 → 通用 → 登录项与扩展”里确认 whale 是打开的，再运行一次 `whale up`。 |

完成后向用户报告：这台电脑登记的名字、后台服务是否在运行、Orca 是否可以被访问。不要报告密钥，也不要把地址写进报告。
