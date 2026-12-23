# 鲸桥 WhaleBridge 安装说明（交给 AI 助手执行）

本文写给替用户操作电脑的 AI 助手，也适合自己照着做。目标：把**这台电脑**接到用户在 {{HUB}} 上的一条隧道。

- 门户：{{HUB}}
- 中继：{{RELAY}}
- 门户版本：{{VERSION}}
- 源代码：{{REPO}}

## 开始前，向用户确认三件事

1. **API 密钥**。在 {{HUB}}/app 的“密钥”页创建，以 `wbk_` 开头，需要“登记”权限。
2. **隧道名称**。两台电脑要用同一个名称。还没有这条隧道时，登记会自动创建。
3. **这台电脑的角色**：
   - `device`：被访问的电脑（例如放在日本的 Mac mini）。还需要知道要接出去的服务地址，Orca 默认是 `127.0.0.1:6768`。
   - `access`：发起访问的电脑（例如手边的笔记本）。登记后，本机的 `127.0.0.1:17681` 就是对面那台电脑上的服务。

有一项不清楚就先问用户，不要猜。

## 必须遵守

- API 密钥只放进环境变量 `WHALE_KEY`。不要写进文件、命令行参数或日志，也不要在回复里复述它。
- 不使用 `sudo`，不改防火墙，不改系统设置。全部操作都在用户目录里完成。
- `device` 的目标地址只填用户指定的那一个。鲸桥不提供任意地址的转发。
- 配置目录已经存在时不要覆盖或删除，先告诉用户。
- 不要读取或改动 Orca 的配置、钥匙串和配对链接。

## 第 1 步：安装 `whale` 命令

macOS 和 Linux：

```sh
curl -fsSL {{HUB}}/install.sh | sh
```

脚本把程序装到 `~/.local/bin/whale`，下载后会核对 SHA-256。如果提示这个目录不在 `PATH` 里，下面的命令请写完整路径 `~/.local/bin/whale`。

Windows 在 PowerShell 中下载 `{{HUB}}/dl/whalebridge-windows-amd64.exe`，保存为 `whale.exe`。

确认安装成功：

```sh
whale version
```

## 第 2 步：登记这台电脑

密钥通过环境变量传入：

```sh
export WHALE_KEY='用户提供的密钥'
```

被访问的电脑（device）：

```sh
whale join -hub {{HUB}} -bridge '隧道名称' -role device -target 127.0.0.1:6768
```

发起访问的电脑（access）：

```sh
whale join -hub {{HUB}} -bridge '隧道名称' -role access -local 127.0.0.1:17681
```

登记时，私钥在本机生成，不会离开这台电脑；门户只签发证书。`device` 的目标地址只保存在本机。

命令成功后会打印配置目录，默认是 `~/.config/whalebridge/device` 或 `~/.config/whalebridge/access`。同一条命令重复执行是安全的，已经登记过会直接说明。

登记完成后清掉环境变量：

```sh
unset WHALE_KEY
```

## 第 3 步：启动并核对

```sh
whale run -config ~/.config/whalebridge/device/bridge.yaml
```

`access` 把路径里的 `device` 换成 `access`。看到“已启动”后保持它运行。

两台电脑都启动后，在 {{HUB}}/app 里这条隧道应显示“可用”。也可以在 `access` 这台电脑上检查本机入口：

```sh
nc -z 127.0.0.1 17681 && echo 入口已打开
```

## 第 4 步：在 Orca 里使用

只有用户要求时才做这一步，并请用户自己在 Orca 界面里操作。

1. 在被访问的电脑上，打开 Orca 的 **Settings → Remote Orca Servers**，为“自定义地址” `127.0.0.1:17681` 创建访问链接。
2. 在发起访问的电脑上，打开 **Settings → Remote Orca Servers → Add server**，粘贴链接，勾选“我通过 SSH 隧道访问此地址”，再点添加。

访问链接相当于密码，只在用户的两台电脑之间传递。

注意：Orca 第一次生成这类访问链接时，可能把自己的监听范围从“仅本机”扩大到所有网络接口，这是 Orca 自身的行为。动手前请让用户先看 {{REPO}}/blob/main/docs/orca-integration.md 里的说明。

## 出错时

| 现象 | 处理 |
|---|---|
| `门户拒绝了登记` | 按提示处理。常见原因：密钥过期或没有“登记”权限；隧道上已经有一台 `device`（确认要替换时加 `-replace`）。 |
| `目录 … 已经存在，不会覆盖` | 告诉用户。确认是旧配置后由用户决定移走，或用 `-dir` 换一个目录。 |
| `连不上门户` | 检查网络，确认能打开 {{HUB}}/healthz 。 |
| 门户里隧道显示“目标不可达” | `device` 上的服务没有运行，或地址不对。Orca 用 `lsof -nP -iTCP:6768 -sTCP:LISTEN` 查看。 |
| 门户里隧道显示“设备离线” | `device` 那台电脑的 `whale run` 没有在运行，或者那台电脑连不上中继 {{RELAY}} 。 |

完成后向用户报告：角色、隧道名称、配置目录，以及程序是否正在运行。不要报告密钥。
