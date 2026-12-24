# WhaleBridge 鲸桥 · 安装与使用手册

本手册讲两件事：怎样把**被连接的电脑**（装着 Orca 的那台）接到鲸桥，以及**连接的设备**（另一台电脑或手机）怎样连过来。连接的设备不需要安装任何东西。

- 第一次使用：依次做[安装](#安装)、[登记并启动](#登记并启动)、[配对](#配对)。
- 出了问题：看[故障排查](docs/troubleshooting.md)。
- 想让 AI 助手代劳：看[交给 AI 助手安装](#交给-ai-助手安装)。
- 两端都装程序的私有模式、自建门户、完整包：看[高级用法](#高级用法)。

> 0.3.0 正在准备发布。真实 GitHub 登录回跳、真实 launchd 与 systemd 上的后台服务、真实的 Orca 配对、Windows 和 Homebrew 都还没有在真机上验证。相关描述来自代码，文中相应位置会再次注明。

## 开始之前

| 需要 | 说明 |
|---|---|
| 被连接的电脑 | macOS 或 Linux，装有 Orca。Windows 见[后面的一节](#windows) |
| 网络 | 能访问门户的 HTTPS，并能向中继的一个 TCP 端口发起连接。只有出站连接，不需要公网 IP，不用开端口。官方门户的中继地址写在 <https://bridge.birditch.net/setup.md> 的开头 |
| 账号 | 一个 GitHub 账号，用来登录门户 |
| 连接的设备 | 装有 Orca 的电脑，或者装有 Orca 手机应用的手机。不需要鲸桥，不需要账号 |

## 安装

三种方式装的是同一个程序，命令叫 `whale`。

### 安装脚本

```sh
curl -fsSL https://bridge.birditch.net/install.sh | sh            # 只安装
curl -fsSL https://bridge.birditch.net/install.sh | sh -s -- up   # 安装后接着登录并启动
```

`up` 后面还可以跟 `whale up` 的[选项](#选项)，例如 `sh -s -- up --name 书房的电脑`。

脚本支持 macOS 和 Linux，需要 `curl`，以及 `shasum` 或 `sha256sum`。下载中途断开时，它什么都不做。完整下载后，它做这几件事：

1. 判断系统和处理器，选择对应的程序。在 Rosetta 里运行的终端也会选 Apple 芯片的版本。
2. 从门户下载程序和 `SHA256SUMS`，核对 SHA-256，并试运行一次。
3. 把程序放到 `~/.local/bin/whale`。不需要管理员权限。
4. `~/.local/bin` 不在 `PATH` 里时，在 shell 配置文件的末尾加三行：

   ```sh
   # >>> whale (WhaleBridge) >>>
   export PATH="$HOME/.local/bin:$PATH"
   # <<< whale (WhaleBridge) <<<
   ```

   zsh 写进 `.zshrc`（设置了 `ZDOTDIR` 时在那个目录里）。bash 在 macOS 上写进 `~/.bash_profile`、`~/.bash_login`、`~/.profile` 里第一个已有的文件，都没有才新建 `~/.bash_profile`；在 Linux 上写进 `~/.bashrc`。其他 shell 不改文件，脚本会告诉你该加哪一行。`whale uninstall` 会把这三行原样去掉。

新开的终端才认得 `whale`。当前终端里先用完整路径 `~/.local/bin/whale`。

两个可选的环境变量。注意要设给 `sh`，不是 `curl`：

```sh
curl -fsSL https://bridge.birditch.net/install.sh | WHALE_BIN="$HOME/bin" sh   # 装到别的目录
curl -fsSL https://bridge.birditch.net/install.sh | WHALE_NO_PATH=1 sh          # 不改 shell 配置文件
```

装到别的目录时，脚本不改 shell 配置文件，请自己把那个目录加进 `PATH`。重新执行安装脚本，会用门户当前提供的版本覆盖原来的程序。

### 从 GitHub Release 下载

0.3.0 发布后，在 [Releases](https://github.com/Birditch/WhaleBridge/releases) 页面下载对应系统的程序和 `SHA256SUMS`。文件名是 `whalebridge-<系统>-<架构>`：`whalebridge-darwin-arm64`（Apple 芯片）、`whalebridge-darwin-amd64`（Intel Mac）、`whalebridge-linux-amd64`、`whalebridge-linux-arm64`。

```sh
f=whalebridge-darwin-arm64
base=https://github.com/Birditch/WhaleBridge/releases/latest/download
curl -fLO "$base/$f"
curl -fLO "$base/SHA256SUMS"
awk -v file="./$f" '$2==file {print $1 "  " $2}' SHA256SUMS > whale.sha256
test "$(wc -l < whale.sha256)" -eq 1
shasum -a 256 -c whale.sha256        # 没有 shasum 的 Linux 用 sha256sum -c whale.sha256
mkdir -p ~/.local/bin
install -m 755 "$f" ~/.local/bin/whale
~/.local/bin/whale version
```

`whale version` 输出一行，形如 `WhaleBridge 0.3.0 (<修订号>) <系统> <架构> <Go 版本>`。

发布的程序没有经过 Apple 公证。用浏览器下载的文件会带上系统的隔离标记，第一次运行可能被 macOS 拦下；用上面的 `curl` 下载一般不会。被拦下时，重新用 `curl` 下载，或者在“系统设置 → 隐私与安全性”里放行。这一点没有在真机上验证。

### 从源码构建

需要 Go，最低版本见 `go.mod`。

```sh
git clone https://github.com/Birditch/WhaleBridge.git
cd WhaleBridge
go build -o whale .
./whale version
mkdir -p ~/.local/bin && mv whale ~/.local/bin/whale
```

自己编译的程序同样会自动更新成门户提供的正式版本，前提是那个版本比它新。不想这样，登记后运行 `whale update --auto off`。

### Homebrew（尚未提供）

现在还不能用 Homebrew 安装。公式文件 `whalebridge.rb` 随每个 Release 生成，但存放公式的 tap 仓库还没有建立，公式也没有经过 `brew install` 的实际验证。tap 建好之后，预定的命令是 `brew install birditch/tap/whalebridge`，以[发布说明](RELEASE.md)为准。

程序已经为它做了准备：由 Homebrew 安装时，`whale` 不自己更新，改为提示 `brew upgrade whalebridge`。卸载要分两步，先 `whale uninstall`，再 `brew uninstall whalebridge`，见[卸载](#卸载)。

## 登记并启动

```sh
whale up
```

这一条命令做三件事：

1. 登记这台电脑。密钥在本机生成，不离开这台电脑；本机不保存任何账号凭据。
2. 安装并启动后台服务，以后登录系统就自动运行。
3. 连上服务器，显示这台电脑的状态和地址。

它可以反复运行：已经登记过，就只检查后台服务并显示状态。

### 在浏览器里批准

第一次运行时，终端里的输出大致如下。这是按程序里的文案整理的，不是真实环境的截取：

```text
已为你打开浏览器，请用 GitHub 登录并确认这台电脑。没有弹出的话，手动打开：

  https://bridge.birditch.net/link?code=ABCD-EFGH

验证码  ABCD-EFGH

等待确认…（Ctrl-C 取消）
已确认，账号 <你的 GitHub 用户名>。
已登记：<电脑名>

鲸桥 0.3.0
  这台电脑  <电脑名>（账号 <你的 GitHub 用户名>）
  状态      已连上服务器，Orca 可以被访问
  地址      wss://bridge.birditch.net/t/<26 位密钥>
  后台服务  运行中（进程 <进程号>），登录后自动启动
  日志      <日志文件的位置>
  睡眠      接着电源时不闲置睡眠，有人连接时用电池也保持唤醒。要允许睡眠：whale up --allow-sleep
  证书      <日期> 到期，到期前自动续期

下一步：让 Orca 生成访问链接
  whale pair            给另一台电脑
  whale pair --mobile   给手机（二维码）
```

“睡眠”一行只在 macOS 上有。

浏览器里的批准页标题是“要让这台电脑使用你的账号吗？”。还没有登录时，它先让你“使用 GitHub 登录”。页面上有这些内容：

| 项目 | 看什么 |
|---|---|
| 验证码 | 必须和终端里显示的一致 |
| 电脑名、系统、whale 版本 | 是不是你正在操作的这台电脑 |
| 来源 IP | 发起登录的那台电脑的地址。它和你浏览器的地址不同时，下面会多一行提示：你是远程登录到那台电脑上运行的 `whale up`，就属于正常情况；否则请拒绝 |
| 你的账号 | 当前登录的 GitHub 账号 |
| 批准后 | 这台电脑会落到哪里，见下文 |
| 有效期至 | 验证码 10 分钟内有效 |

“批准后”一行有三种写法：

- **新增一台电脑“名字”，分配一个新地址。** 普通情况，直接点“批准”。
- **填进你账号里现有的“名字”，沿用它的地址。** 账号里有一个同名、现在没有电脑的位置，比如这台电脑的登记被吊销过。
- **接管你账号里的“名字”，沿用它的地址。** 你加了 `--replace`。原来那台电脑的登记立即失效。

后两种会把那个地址交给这台电脑：以前用这个地址配对过的手机和电脑，之后会连到它上面。所以必须先勾选“这是我自己的电脑，让它沿用这个地址”，“批准”才能点。

页面还有一句提醒：只有在你自己刚刚运行了 `whale up` 时才批准；如果是别人把这个链接发给你的，请拒绝。

结果有三种：

- 点“批准”，页面显示“已批准，可以回到终端了”，终端继续往下走。
- 点“拒绝”，终端报“你在浏览器里拒绝了这次登录”。
- 10 分钟内没有处理，终端报“等待超时，这次登录已经过期。请重新运行 whale up”。

现在不能批准时（重名、电脑数量到了上限等），原因直接显示在页面上，按钮换成“重新检查”。每种提示怎么处理，见[故障排查](docs/troubleshooting.md#浏览器批准页的提示)。

真实的 GitHub 登录回跳还没有在真实环境里完整走通过。

### 没有屏幕，或者通过 SSH 登录

`whale up` 判断出没有可用的浏览器时，提示会换成：

```text
请在浏览器里打开下面的地址（用哪台设备都行），用 GitHub 登录并确认这台电脑：
```

在手机或另一台电脑上打开那个地址即可。这时批准页上的“来源 IP”和你的浏览器不同，属于正常情况。

判断的依据：macOS 上是通过 SSH 登录的；Linux 上没有图形会话；或者设置了环境变量 `WHALE_NO_BROWSER`。

### 无人值守：用 API 密钥

不方便开浏览器时，用 API 密钥登记。

1. 在任意设备上登录 <https://bridge.birditch.net/app>，打开“API 密钥”页，点“创建密钥”。有效期可选 1 小时、24 小时、7 天、30 天或不过期，越短越安全。明文只在创建时显示一次，请当场保存。
2. 在被连接的电脑上：

   ```sh
   WHALE_KEY='wbk_…' whale up
   ```

密钥只放进环境变量，不要写进文件。不想让它留在命令历史里，可以先 `read -rs WHALE_KEY && export WHALE_KEY`，再运行 `whale up`。

几点区别：

- 不打开浏览器，没有批准页。
- 账号里同名、现在没有电脑的位置会被直接沿用，地址不变。
- 默认的名字被另一台电脑占用时，自动改用“名字-2”这样的名字。用 `--name` 指定的名字被占用时会报错，见下面的 `--replace`。
- 密钥到期或被删除，不影响已经登记的电脑。

### 选项

| 选项 | 作用 |
|---|---|
| `--name 名字` | 这台电脑在你的列表里叫什么，默认取电脑名。1 到 48 个字符，不能有换行、不可见或改变文字方向的字符 |
| `--replace` | 接管账号里同名的那台电脑：它原来的登记失效，地址不变。用于重装系统或换了硬盘之后 |
| `--hub 地址` | 门户地址，默认 `https://bridge.birditch.net`。见[使用自建门户](#使用自建门户) |
| `--no-service` | 只登记，不安装后台服务；之后自行运行 `whale daemon`。见[自己管理进程](#自己管理进程) |
| `--allow-sleep` | macOS：接着电源时也允许这台电脑闲置睡眠，睡着后连不上。已经登记的电脑随时可以改，改回来用 `--allow-sleep=false`。见[睡眠](#睡眠) |
| `--json` | 以 JSON 输出结果。见[在脚本里读取状态](#在脚本里读取状态) |

Orca 用了别的端口时还有一个 `--target`，见[高级用法](#orca-不在默认端口)。

`--name` 和 `--replace` 只在登记时有用。对已经登记的电脑使用它们，`whale up` 会说明这次没有用到；改名请到面板里改。

## 配对

登记只是让这台电脑有了地址。要让另一台设备连上来，还需要 Orca 生成一条访问链接。

```sh
whale pair            # 给另一台电脑，得到一条链接
whale pair --mobile   # 给手机，得到二维码
```

`whale pair` 依次做这些事：

1. 向门户查询这台电脑的地址和状态。还没有登记，或者登记已经失效，会先走一遍 `whale up` 的登录。
2. 确认 Orca 开着。没开时报“Orca 没有在这台电脑上运行（… 连不上）。请先打开 Orca，再运行 whale pair”。
3. 找到 Orca 自己的命令行，把这台电脑的地址交给它：`orca pair --address <地址>`，加了 `--mobile` 就带上 `--mobile`。
4. 链接或二维码由 Orca 打印在终端里。鲸桥不读取，也不保存。

Orca 的命令行在 macOS 上叫 `orca`，在 Linux 上叫 `orca-ide`。Linux 上的 `orca` 是屏幕阅读器，`whale` 不会去运行它。命令不在 `PATH` 里时，用环境变量 `WHALE_ORCA` 指定它的完整路径。

要给 Orca 的 `pair` 命令传别的选项，写在 `--` 后面，例如 `whale pair -- --rotate`。有哪些选项，看 `orca pair --help`。

对已经登记的电脑，`whale pair` 只查询，不改动后台服务：用 `whale down` 停掉的不会被启动，用 `--no-service` 登记的不会被装上服务。这台电脑当时没有连上服务器时，链接照常生成，终端里会多一行“注意：…”，说明要等什么之后链接才打得开。

### 找不到 Orca 的命令行时

`whale pair` 会把这台电脑的地址和界面里的步骤显示出来，照着做：

1. 在这台电脑的 Orca 里打开 **Settings → Remote Orca Servers → This computer → Share**。
2. “Who will open the link” 选 **Custom address**，填入终端里显示的地址，再点 **Create link**。
3. 把生成的链接交给另一台设备。

这时地址会完整地显示在终端里，注意别被人看到或截进图里。

### 连接的设备怎么做

- 电脑：在它的 Orca 里打开 **Settings → Remote Orca Servers → Add server**，粘贴链接。
- 手机：用 Orca 的手机应用扫二维码。

连接的设备不需要安装鲸桥，也不需要账号。

### 配对前要知道的

- **链接等同于密码。** 它里面有这台电脑的地址和 Orca 的访问令牌。只交给你自己的设备，不要贴进聊天、工单或截图。
- **生成链接会改变 Orca 的状态。** Orca 第一次给其他设备配对时，可能把自己的监听范围从“仅本机”扩大到所有网络接口，局域网里的其他机器从此能连到它的端口。这是 Orca 自身的行为，与鲸桥无关。怎样查看和避免，见[与 Orca 的对接细节](docs/orca-integration.md)。
- **更换地址后要重新配对。** 在面板里更换地址，旧链接和二维码全部失效，每台设备都要重新 `whale pair` 一次。
- **还没有在真机上验证。** `whale pair` 调用 Orca 的方式来自 Orca 的帮助和源码，没有做过真实配对。手机经公开地址能否连上，同样没有验证。

## 查看状态

```sh
whale status
```

输出大致如下：

```text
鲸桥 0.3.0
  这台电脑  <电脑名>（账号 <你的 GitHub 用户名>）
  状态      已连上服务器，Orca 可以被访问
  地址      wss://bridge.birditch.net/t/<26 位密钥>
  后台服务  运行中（进程 <进程号>），登录后自动启动
  日志      <日志文件的位置>
  流量      收 <大小>，发 <大小>，共 <次数> 次连接
  睡眠      接着电源时不闲置睡眠，有人连接时用电池也保持唤醒。要允许睡眠：whale up --allow-sleep
  证书      <日期> 到期，到期前自动续期
```

| 行 | 含义 |
|---|---|
| 这台电脑 | 面板里的名字和所属账号 |
| 状态 | 现在能不能被连上。每一种文案的原因和处理见[故障排查](docs/troubleshooting.md#whale-status-的状态) |
| 地址 | 这台电脑的公开地址。**它等同于密码**，截图和求助时请遮掉 |
| 后台服务 | 是否安装，是否在运行，登录后会不会自动启动。你自己运行的 `whale daemon` 也认得出来 |
| 日志 | 日志在哪里，或者用哪条命令看。装着后台服务时才显示 |
| 流量 | 有过连接之后才显示 |
| 睡眠 | 只在 macOS 上显示：这台电脑会不会闲置睡眠，以及怎样改 |
| 证书 | 到期日。后台服务在到期前自己续期，过期以后也会继续向门户续期。见[故障排查](docs/troubleshooting.md#证书已经过期) |
| 更新 | 门户上有更新的版本时才显示：会自动安装、需要你动手，还是没有通过检查而跳过了 |

还没有登记时，版本下面只有“状态”一行：“这台电脑还没有登记。运行 whale up 开始”。

## 开机自启

`whale up` 安装的后台服务属于当前用户，不需要管理员权限，也不往用户目录之外写任何东西。真实系统上的后台服务还没有在真机上验证。

### macOS

- 服务文件是 `~/Library/LaunchAgents/net.birditch.whalebridge.plist`，由系统的 launchd 管理：登录后启动，退出后自动重新拉起。
- 在“系统设置 → 通用 → 登录项与扩展”里能看到 whale 这一项，也可以在那里把它关掉。较早的 macOS 把这一页叫“登录项”。关掉以后再运行 `whale up`，它会被重新启用。
- 日志在 `~/Library/Logs/WhaleBridge/whale.log`。超过 4 MiB 时，末尾约 512 KiB 留在 `whale.log.1`，原文件清空重写。

**它只在你登录之后运行。** macOS 的这类服务随用户登录启动，Orca 本身也是登录后才运行的桌面应用。一台无人值守的 Mac 重启以后，要有人登录，鲸桥和 Orca 才会起来。放在家里远程使用的 Mac 需要开启自动登录：“系统设置 → 用户与群组 → 自动以此身份登录”。开着文件保险箱（FileVault）时，系统不提供自动登录。

### Linux

- 服务文件是 `~/.config/systemd/user/whalebridge.service`，退出后自动重启。设置了 `XDG_CONFIG_HOME` 时，优先放在 `$XDG_CONFIG_HOME/systemd/user/`；systemd 不读那里，就仍然用前一个位置。
- 默认只在你登录期间运行。要让它在你退出登录后继续运行、开机后没人登录也运行，执行一次：

  ```sh
  sudo loginctl enable-linger "$USER"
  ```

  `whale up` 发现没有开启时会提示这一条。
- 日志用 `journalctl --user -u whalebridge.service` 查看。
- 没有 systemd 用户会话的系统（部分容器和精简发行版），`whale up` 会说明“这个系统上还不能自动安装后台服务”，并给出一条需要你自己保持运行的命令，见[自己管理进程](#自己管理进程)。
- 鲸桥只管自己。Orca 也要在这台电脑上运行着，别的设备才连得上。

### 睡眠

电脑睡着以后连不上。

- macOS：接着电源时，后台服务阻止电脑闲置睡眠。用电池时照常睡眠，只在有人连接期间保持唤醒。合上盖子或者手动选择“睡眠”，电脑仍然会睡。
- 不想让它阻止睡眠，运行 `whale up --allow-sleep`。要改回来，运行 `whale up --allow-sleep=false`。登记前后都可以用，马上生效；正在使用的连接会重连一次。现在是哪一种，看 `whale status` 的“睡眠”一行。
- 唤醒以后，后台服务自己连回服务器。
- Linux 和 Windows：鲸桥不干预电源策略，请自己设置。

### 暂停与恢复

```sh
whale down   # 停止后台服务，取消自动启动
whale up     # 恢复
```

`whale down` 之后，登记和地址都保留，已有的 Orca 链接在 `whale up` 之后继续可用。停掉的状态会一直保持，重启电脑或者运行 `whale pair` 都不会让它自己起来。只想暂时不让别人连，也可以在面板里点“暂停”，见[在面板里管理](#在面板里管理)。

### 自己管理进程

`whale up --no-service` 只登记，不安装后台服务。这台电脑在线与否，取决于下面这条命令是否在运行：

```sh
whale daemon
```

它在前台运行，日志打在终端里。把它交给你自己的服务管理器时，注意这几点：

- 它在运行时，`whale status` 的“后台服务”一行显示“手动运行中：…”；没有在运行时显示“没有安装（按你的要求）”，“状态”一行提醒你运行 `whale daemon`。
- `whale down` 不会停止你手动运行的 `whale daemon`。它会说明这台电脑还在线，并以非 0 退出码结束。
- 一份登记同一时间只有一个后台进程在工作。再启动一个，它在日志里写“这台电脑的后台服务已经在另一个进程里运行，等它结束后接手”，然后等着，不会互相干扰。
- 不带 `--no-service` 的 `whale up` 会把后台服务装上，它会等你手动运行的那个结束后接手。不需要后台服务时，用 `whale down` 去掉它。`whale pair` 不会装它。
- `whale daemon` 在换用新版本、换用新的登记时，方式是自己退出，等别人把它重新启动。你的服务管理器要负责重启它。只想避免更新带来的退出，用 `whale update --auto off` 关掉自动更新。

## 更新

默认自动更新，不需要你做什么。

- 后台服务启动几分钟后检查一次，之后大约每 6 到 7 小时检查一次。
- 版本信息来自门户的 `/dl/RELEASE.json`。它必须带有效的 Ed25519 签名，签名的公钥内置在程序里。没有签名、签名不对或者版本不比现在新，一律不采用。
- 新程序下载到原程序所在的目录，核对大小和 SHA-256，再试运行一次 `version`。
- 替换之前先做一次预检：让新程序读一遍本机的登记和配置，连一次服务器，再向门户发一个请求。预检不改动任何东西。没有通过，就继续用现在的版本。
- 替换之后，旧程序先留在同一个目录里，名字是 `.whale-previous`。新版本连上服务器，才算更新成功，旧程序随后删除。
- 新版本启动 3 次都连不上服务器，就自动换回旧程序，并且不再自动安装那个版本。门户连不上、账号被停用、电脑被暂停这些和程序无关的情况，不算新版本的失败。
- 换用新版本需要重启后台服务。它会等到没有人连接（连续 60 秒没有活动的连接）再重启，最多等 24 小时。

手动操作：

| 命令 | 作用 |
|---|---|
| `whale update` | 立即下载、校验、预检并替换。后台服务随后在没有人连接时换用新版本。自动更新跳过的版本，也可以这样再试一次 |
| `whale update --check` | 只检查，不安装 |
| `whale update --auto off` | 关闭自动更新，以后只在你运行 `whale update` 时更新 |
| `whale update --auto on` | 重新打开自动更新 |

`--auto` 的设置保存在这台电脑的登记里，所以要先登记。没有登记的电脑也能运行 `whale update`，这时没有预检，也不留旧程序。

更新有没有完成，看日志：换上以后会有“这是更新到 … 之后的第 1 次启动”，连上服务器后会有“新版本 … 已经连上服务器，更新完成”。没有通过预检、换回旧版本时的提示，见[故障排查](docs/troubleshooting.md#更新)。

两种情况下不会自动更新：

- 程序所在的目录当前用户不可写。`whale update` 会报“程序所在的目录不可写，无法自动更新”。
- 程序由 Homebrew 管理。`whale update` 和 `whale status` 会提示改用 `brew upgrade whalebridge`。

对正式发布版本的自动更新、预检和换回还没有机会验证，0.3.0 是第一个带这些功能的版本。

## 在面板里管理

登录 <https://bridge.birditch.net/app>，在“我的电脑”里点开一台电脑。

| 操作 | 效果 | 这台电脑上要做什么 |
|---|---|---|
| 改名 | 只改面板里的显示 | 不用做什么。地址和已有的链接不变 |
| 暂停 / 恢复 | 暂停期间不接受任何连接，正在使用的连接立即断开。地址保留 | 不用做什么 |
| 更换地址 | 旧地址立即失效，正在使用的连接断开。无法换回旧地址 | 重新运行 `whale pair`，每台设备都要重新配对 |
| 吊销登记 | 这台电脑立即断开，它手里的证书不能再用。名字和地址都保留 | 重新运行 `whale up`，在批准页勾选沿用原来的地址 |
| 移除这台电脑 | 立即断开全部连接，地址和现有的链接永久失效，无法撤销 | 以后要用，重新运行 `whale up` 并重新配对 |
| 端到端检查 | 让服务器经这台电脑试连一次 Orca，报告是否通过 | 不用做什么 |

吊销登记或者移除之后，这台电脑上的后台服务会向门户反复确认：连续三次都得到“登记已被移除”的回答，前后至少相隔 10 分钟，才删除本机的登记并停止自己。从断开算起，大约十几分钟。`whale` 命令本身保留。日志里会有一行“门户确认这台电脑已经从账号里移除：删除本机的登记并停止后台服务。需要时重新运行 whale up”。不想等，可以直接运行 `whale up` 重新登记。

地址在面板里默认是遮住的。它就是密钥，不要发到公开场合；怀疑泄露就更换。

每个账号能添加的电脑数量、API 密钥数量和每台电脑的同时连接数都有上限，以面板里显示的为准。

## 卸载

```sh
whale uninstall
```

它会先问一句，确认后依次：

1. 从你的账号里注销这台电脑。地址随之失效，已有的 Orca 链接全部不能再用。
2. 停止后台服务，删除服务文件。
3. 删除登记和密钥。
4. 删除日志。
5. 去掉安装脚本加在 shell 配置文件里的那三行。
6. 删除程序本身，连同更新时留下的旧程序和指向程序的符号链接。

每做完一步打印一行。在脚本里使用时加 `--yes`，否则它拒绝执行。

没能做到的事以“没有完成：”开头，这时命令的退出码不是 0：

- **没能通知门户。** 本机的东西照样清理，但这台电脑还留在你的账号里。请到面板里手动移除。
- **后台服务没有停下来。** 按它给出的命令手动停止。
- **目录里还有不属于本程序的文件。** 那些文件和目录会留下，由你决定要不要删。
- **程序没能删除。** 请手动删除它给出的那个文件。

程序由 Homebrew 管理时，它不删除程序，最后一行是“下一步：程序本身由 Homebrew 管理，请再运行：brew uninstall whalebridge”。

卸载不动 Orca。Orca 里已经配对的设备记录属于 Orca，需要时在 Orca 里撤销。

### 只删掉了程序文件

没有先运行 `whale uninstall`，就把程序文件删掉或者移走了。后台服务还在运行的话，会在大约 3 分钟后发现，怎么处理要看是哪一种情况：

- **直接删掉或移走了 `whale` 这个文件。** 后台服务停止自己，并取消自动启动。登记、密钥和地址都保留，这台电脑也还在你的账号里。装回来，或者在新位置，运行 `whale up` 就恢复，已有的 Orca 链接继续可用。
- **用 Homebrew 卸载了程序。** 这算作卸载：它从账号里注销这台电脑，并清理服务文件、登记、日志和 PATH 设置。升级过程中程序短暂消失不算。
- **程序所在的整个目录都不见了**，比如它在一块没有挂载的磁盘上。这时不下结论，什么都不改动。

要把程序换个位置，稳妥的做法是先 `whale down`，移动文件，再用新位置的程序运行 `whale up`。

程序已经删掉、又想清理干净，最省事的办法是重新安装，再运行 `whale uninstall`。不想重装，就到面板里移除这台电脑，再按[文件位置](#文件位置)手动删除剩下的文件。

## 文件位置

| 内容 | macOS | Linux |
|---|---|---|
| 程序 | `~/.local/bin/whale`（安装脚本的默认位置）。更新后短时间内，旁边还有一个 `.whale-previous` | 同左 |
| 登记与密钥 | `~/Library/Application Support/WhaleBridge/` | `$XDG_DATA_HOME/whalebridge`，没有设置时是 `~/.local/share/whalebridge` |
| 日志 | `~/Library/Logs/WhaleBridge/whale.log` | systemd 日志，用 `journalctl --user -u whalebridge.service` 查看 |
| 后台服务 | `~/Library/LaunchAgents/net.birditch.whalebridge.plist` | `~/.config/systemd/user/whalebridge.service`，或 `$XDG_CONFIG_HOME/systemd/user/` 下的同名文件 |
| PATH 设置 | shell 配置文件里带标记的三行 | 同左 |

登记目录里是 `bridge.yaml`、`identity.key`、`identity.crt`、`ca.crt`、`issuer.crt` 和 `join.json`，只有你自己可读。运行中还会有 `daemon.lock`（保证只有一个后台进程在工作），更新过会有 `update.json`，用过 `--no-service` 或 `whale down` 会有 `no-service`。`identity.key` 是这台电脑的私钥。一份登记对应一台电脑，不要把这个目录复制到别的电脑上用。

`whale uninstall` 只删除它自己写的这些文件。目录里有别的东西时，目录会留下。

## 环境变量

| 变量 | 作用 | 谁读它 |
|---|---|---|
| `WHALE_KEY` | API 密钥，以 `wbk_` 开头。设置后 `whale up` 不打开浏览器，直接登记 | `whale up`、`whale join` |
| `WHALE_HUB` | 门户地址，默认 `https://bridge.birditch.net`。命令行的 `--hub` 优先 | 首次登记的 `whale up`、未登记时的 `whale update` |
| `WHALE_HOME` | 登记目录的位置。指向默认位置以外的目录时，macOS 上的日志在 `<WHALE_HOME>/logs/whale.log`。`whale up` 会把它写进后台服务 | 所有命令 |
| `WHALE_ORCA` | Orca 命令行的完整路径 | `whale pair` |
| `WHALE_NO_BROWSER` | 设为任意非空值时不自动打开浏览器，只显示地址 | `whale up` |
| `WHALE_BIN` | 安装目录，默认 `~/.local/bin` | 安装脚本 |
| `WHALE_NO_PATH` | 设为任意非空值时不改 shell 配置文件 | 安装脚本 |

## Windows

Windows 属于兼容支持，全部流程都没有在真机上验证。和 macOS、Linux 的区别：

- **没有安装脚本。** 从门户下载 `https://bridge.birditch.net/dl/whalebridge-windows-amd64.exe`（ARM 设备用 `whalebridge-windows-arm64.exe`），或者从 Release 页面下载。用 `Get-FileHash -Algorithm SHA256` 对照 `SHA256SUMS` 里同名的一行，改名为 `whale.exe`，放进 `PATH` 里的某个目录。
- **没有自动的后台服务。** `whale up` 照常登记，然后提示“这个系统上还不能自动安装后台服务”，并给出一条需要你自己保持运行的命令：`whale daemon`。可以用任务计划程序让它在登录时启动。注意事项同[自己管理进程](#自己管理进程)。
- **“后台服务”一行**在 `whale daemon` 运行时显示“手动运行中：…”，没有运行时显示没有安装。`whale down` 不会停止它，只会说明这台电脑还在线。
- **登记目录**是 `%LocalAppData%\WhaleBridge`。`whale daemon` 的日志打在它自己的窗口里，需要保存时请自己重定向。
- **更新。** 正在运行的程序不能直接覆盖，所以更新时把旧程序改名为 `whale.exe.old`，连上服务器以后再清理。换回旧版本时，没有成功的那个改名为 `whale.exe.failed`。
- **卸载。** `whale uninstall` 照常注销和清理，但正在运行的程序文件可能删不掉，这时它会提示你手动删除。
- **Orca 的命令行**叫 `orca`，需要在 `PATH` 里，或者用 `WHALE_ORCA` 指定。

## 交给 AI 助手安装

门户提供一份写给 AI 助手的安装说明：<https://bridge.birditch.net/setup.md>。内容和本手册一致，更短，并且写明了助手必须遵守的规则。

1. 登录面板，在“API 密钥”页创建一把密钥，有效期选短的。
2. 面板会给出一段“给 AI 的话”，里面有安装说明的地址和这把密钥。在要添加的那台电脑上，把它交给能运行终端的 AI 助手。
3. 助手安装 `whale`，用密钥登记，并报告结果。

需要你知道的规则：

- 密钥只应该出现在环境变量 `WHALE_KEY` 里。助手不应该把它写进文件，也不应该在回复里复述它。
- 这台电脑的地址和 Orca 的访问链接都等同于密码，助手不应该把它们贴进对话或日志。
- 助手不需要 `sudo`，不需要改防火墙和系统设置，不应该读取 Orca 的配置。
- `whale pair` 会让 Orca 生成访问链接，这会改变 Orca 的状态。只有你明确要求时才让助手做。更稳妥的做法是你自己在终端里运行它。

用完以后，在面板里删除这把密钥。已经登记的电脑不受影响。

## 高级用法

下面的内容大多数人用不到。

### Orca 不在默认端口

鲸桥默认把连接转给本机 6768 端口上的 Orca。Orca 用了别的端口时，用 `--target` 指定：

```sh
whale up --target 127.0.0.1:7000
```

已经登记的电脑也可以这样改，后台服务会自己用上新的目标，不用重启。查看 Orca 实际监听在哪里：

```sh
lsof -nP -iTCP:6768 -sTCP:LISTEN
```

鲸桥只转发到这一个固定的目标。目标写在本机的配置里，连接的一方无法指定。

### 使用自建门户

安装和登记都指向你自己的门户：

```sh
curl -fsSL https://bridge.example.com/install.sh | sh -s -- up
```

从自建门户下载的安装脚本会自动给 `whale up` 带上 `--hub`。程序已经装好时，直接：

```sh
whale up --hub https://bridge.example.com
```

也可以用环境变量 `WHALE_HUB`。一台电脑同一时间只登记在一个门户。要换门户，先 `whale uninstall`，再重新安装和登记。

怎样搭建门户，见[运维手册](docs/operations.md)和[配置参考](docs/configuration.md)。

### 在脚本里读取状态

```sh
whale status --json
whale up --json
```

`whale up --json` 把进度提示写到标准错误，把结果写到标准输出。两条命令只要执行成功就返回 0，是否在线要看字段。门户问不到时，`whale status --json` 也返回 0，原因在 `problem` 和 `reason` 里。

| 字段 | 含义 |
|---|---|
| `version` | 本机程序的版本 |
| `enrolled` | 是否已经登记 |
| `name`、`account`、`hub` | 电脑名、所属账号、门户地址 |
| `address` | 公开地址。**机密**，不要写进日志 |
| `state` | 门户看到的状态：`ready`、`device_offline`、`target_down`、`no_slots`、`paused` |
| `online` | 是否连上了服务器 |
| `orca` | 本机的 Orca 是否连得上：`reachable`、`unreachable` 或 `unknown` |
| `target` | 连接被转到哪里 |
| `service` | 后台服务：`installed`、`running`，以及运行时的 `pid`。在系统设置里被关掉时有 `disabled`，有手动运行的 `whale daemon` 时有 `byHand` |
| `certificate` | 证书到期日 |
| `certificateExpired` | 证书已经过期时为 `true` |
| `offered` | 门户提供的版本 |
| `skipped` | 没有通过检查、不再自动安装的版本 |
| `autoUpdate` | 是否自动更新 |
| `managed` | 程序由包管理器管理时为 `homebrew` |
| `problem` | 取不到门户状态时的原因，一句话 |
| `reason` | 同一原因的代码：`unreachable`、`machine_removed`、`account_disabled`、`unverified`、`clock`、`rate_limited`、`busy`、`unavailable` 或 `error` |
| `awake` | macOS：`mains`（接着电源时不闲置睡眠）或 `never`（允许闲置睡眠） |

`version`、`enrolled`、`online`、`service` 和 `autoUpdate` 总是出现，其余字段没有值时省略。

### 私有模式

默认流程里，连接的一方凭公开地址直连，不出示证书；公开地址只接受 WebSocket 握手。私有模式是另一种接法：两台电脑都安装 `whale`，都持有门户签发的证书，连接的一方在本机得到一个回环端口，转发的是原始 TCP。它适合希望连接的一方也用证书证明身份的场合，代价是两端都要安装和登记。

两台电脑各需要一把 API 密钥（可以是同一把），放在环境变量 `WHALE_KEY` 里。

被访问的电脑，角色是 `device`：

```sh
WHALE_KEY='wbk_…' whale join -hub https://bridge.example.com -bridge 名称 -role device -target 127.0.0.1:6768
whale run -config ~/.config/whalebridge/device/bridge.yaml
```

发起访问的电脑，角色是 `access`：

```sh
WHALE_KEY='wbk_…' whale join -hub https://bridge.example.com -bridge 名称 -role access -local 127.0.0.1:17681
whale run -config ~/.config/whalebridge/access/bridge.yaml
```

启动以后，发起访问的电脑上的 `127.0.0.1:17681` 就是对面那台电脑上的服务。

| 选项 | 作用 |
|---|---|
| `-hub` | 门户地址 |
| `-bridge` | 隧道名称，两端填同一个。没有会自动创建 |
| `-role` | `device`（被访问的电脑）或 `access`（发起访问的电脑） |
| `-target` | `device`：本机要接出去的固定服务，`host:port` |
| `-local` | `access`：本机监听地址，只能是回环地址，默认 `127.0.0.1:17681` |
| `-dir` | 配置目录，默认 `~/.config/whalebridge/<角色>` |
| `-label` | 这台电脑在面板里显示的名字，默认取主机名 |
| `-replace` | 替换隧道上已有的设备端，或同名的接入端；旧的立即失效 |

要点：

- `whale join` 只登记并写出配置目录，不安装后台服务。`whale run` 要一直运行，怎样交给 launchd 或 systemd 见[运维手册](docs/operations.md)。
- 目标地址只保存在被访问的电脑上，不经过门户。
- 目录已经存在时 `whale join` 不会覆盖它。同一台电脑重复执行相同的登记，只提示已经登记过。
- 排查用 `whale check -config …`（校验配置和证书）、`whale probe -config …`（被访问的电脑：目标是否可达）、`whale doctor -config …`（发起访问的电脑：经中继到目标的完整拨号）。
- 这条隧道同样会出现在面板里，并且同样有一个公开地址。不打算用它，就不要把它交给任何人。完全不要公开地址，需要不带门户的部署，见下面最后一小节。

### 完整包与隔离演练

每个 Release 附带一个完整包 `whalebridge-v<版本>.tar.gz`，里面有六个平台的程序、源码、编排文件和脚本。它用于离线安装、自建部署和隔离演练，需要 Python 3.11 或更高版本。

以稳定版本 v0.4.0 为例。用户指定其他版本时，使用对应的完整标签和该版本自带的手册。下面的示例需要已经登录的 `gh`，也可以从 Release 页面下载同样的两个文件。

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
python3 scripts/setup.py preflight
```

`preflight` 核对包里对应本机的程序并运行一次。校验失败或文件缺失时立即停止，重新下载并核对来源。只检出了源码时，它改用本机的 Go 编译。

隔离演练不需要 Orca、Docker 或任何账号，只在本机的临时回环端口上启动一套私有模式的三个角色和一个回显服务：

```sh
python3 scripts/setup.py demo --seconds 3
```

看到回显成功、退出码为 0 即通过。临时的证书、配置和进程由脚本销毁。它验证的是程序能在这台机器上运行并打通一条隧道，不涉及门户、登录和 Orca。

在装有 Orca 的电脑上，可以再做一次只读检查：

```sh
python3 scripts/setup.py orca-check
```

它只读取 Orca 命令行的帮助，确认 `pair --address` 等参数存在，不启动 Orca，不创建配对。

### 不带门户的私有部署

不想依赖任何门户时，可以自己签发证书，运行一个只有中继的部署。这是 0.2 的用法，仍然可用，没有公开地址，也没有登录。

```sh
python3 scripts/setup.py init --dir kit --server 中继地址:端口 --target 固定目标 --local 127.0.0.1:17681
```

它生成四个目录，分发时各拿各的：

| 目录 | 交给谁 |
|---|---|
| `kit/relay` | 中继服务器 |
| `kit/device` | 被访问的电脑 |
| `kit/access` | 发起访问的电脑 |
| `kit/offline` | 谁也不给。加密后离线保存，不要传到在线的机器上 |

各台机器拿到自己的目录后，用 `python3 scripts/setup.py verify`、`install` 和 `run` 检查、安装并启动，三条命令都要带 `--role` 和 `--config`，`install` 还要带 `--bin`。中继的部署、各平台的服务文件、备份与回滚见[运维手册](docs/operations.md)，全部配置项见[配置参考](docs/configuration.md)，从 0.2 迁移见[迁移说明](docs/migration.md)。
