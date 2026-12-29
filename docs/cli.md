# 命令行参考

本文列出 `whale` 0.5 的全部命令。选项、输出和退出码取自程序本身；示例里的设备名、地址和编号都是虚构的。

- 第一次使用请看[使用指南](guide.md)，出了问题看[故障排查](troubleshooting.md)。
- 从 0.3 过来、发现命令不见了，看[从 0.3 升级到 0.4](migration.md#从-03-升级到-04)。

## 通用规则

- 用法是 `whale [--system|--user] [--color=…] <命令> [参数]`。不带命令运行 `whale` 会列出全部命令。
- `whale <命令> -h`、`--help` 和 `whale help <命令>` 显示同一份说明。
- 选项写一个或两个短横线都可以（`-json` 与 `--json` 相同），可以放在参数前面或后面。`--` 之后的内容不再当作选项。
- 结果写到标准输出，报错写到标准错误。
- **服务的写法**：自己这台设备上的服务直接写名字（`ssh`）；别的设备上的写 `设备名/服务名`（`mini/ssh`）；也可以写服务的 ID（`s-…`）。只写名字、而有不止一台别的设备提供同名服务时会报错，并列出可选的写法。
- **设备的写法**：名字，或 ID（`d-…`）。名字里有空格等特殊字符时，用 ID 更省事。

### 这份安装属于谁：`--system` 与 `--user`

这两个选项只能写在命令**前面**，例如 `sudo whale --system status`。它们决定命令操作哪一份登录状态和哪一个后台服务。

| 平台 | 当前用户的（`--user`） | 整台机器的（`--system`） | 不写时 |
|---|---|---|---|
| macOS | 登录项（LaunchAgent） | 没有，写了会以 2 退出 | 用户的 |
| Linux | systemd 用户服务 | systemd 系统服务，由 deb 或 rpm 包提供 | 以 root 运行、并且装有系统单元时是机器的，否则是用户的 |
| Windows（实验性） | 没有自动的后台服务，自己运行 `whale daemon` | Windows 服务 | 在管理员终端里是机器的，否则是用户的 |

环境变量 `WHALE_SCOPE=system` 或 `user` 作用相同，写在命令里的优先。

### 颜色

在终端里看时，输出有颜色：正常是绿的，在等什么、被停掉或要留意的是黄的，坏了是红的，可以照着输入的命令和可以打开的地址是青的，名字和标题加粗，标签变淡。颜色只是让人看得快一些，文字和标记（如 `✓`、`✗`）有没有颜色都一样。用的是终端自带的基本颜色，深色和浅色背景都能看。

写到文件、管道或日志里时没有颜色。标准输出和标准错误各自判断：`whale status > 文件` 里没有颜色，同时出现在屏幕上的报错仍然有。

要自己决定时，把 `--color` 写在命令**前面**，和 `--system` 一样，例如 `whale --color=never status`：

| 取值 | 作用 |
|---|---|
| `auto` | 默认：写给终端的有颜色，其余没有 |
| `always` | 写到哪里都有，例如 `whale --color=always status \| less -R` |
| `never` | 都没有 |

环境变量也能决定。几样都写了时，排在前面的算数：

1. 命令里的 `--color`。
2. `WHALE_COLOR`，取值和 `--color` 相同。填错了会提醒一句，按 `auto` 处理。
3. `FORCE_COLOR` 或 `CLICOLOR_FORCE`：相当于 `always`。空的、`0` 和 `false` 不算。
4. `NO_COLOR`：不为空就没有颜色。`TERM=dumb` 也一样。

给程序读的内容不受这些影响，永远没有颜色：`--json` 的输出、`whale service address` 打印的地址、日志，以及后台服务说的话。`whale version` 写到管道里时，只有写明 `--color=always` 才有颜色，环境变量不算：安装和更新时，别的程序要读这一行。

Windows 的控制台太旧、显示不了颜色时，不会有颜色，也不会冒出乱码。

### 退出码

| 退出码 | 含义 |
|---|---|
| 0 | 成功 |
| 1 | 失败，原因不属于下面几类。`whale doctor` 有检查没通过、`whale uninstall` 有事项没完成也是 1 |
| 2 | 用法不对：选项、参数或取值有误，或者在脚本里缺少需要的 `--yes` |
| 3 | 这台电脑没有登录，或者已经退出登录 |
| 4 | 没有权限：门户拒绝，或者需要管理员权限 |
| 5 | 连不上门户或中继，或者对方暂时不可用、请求过于频繁 |
| 6 | 找不到指定的服务或设备 |
| 7 | 冲突或达到上限：重名、超过数量限制、名字指代不明，或 `whale up` 写的目标和已有的服务不一样 |
| 78 | 只出现在系统级的后台服务上：机器还没有登录，没有可运行的内容。systemd 单元据此不再反复拉起它 |

`whale status` 只要能执行就返回 0，是否在线要看它的输出。

### `--json`

带 `--json` 的命令在标准输出写一个 JSON 对象。没有值的字段多数会省略，脚本不要假定它们一定出现。`link` 服务的 `address` 等同于密码，不要写进日志。

### 需要什么权限

除了 `login`、`up`、`setup`、`status`、`doctor`、`netcheck`、`facts`、`logs`、`stop`、`update`、`uninstall`、`version` 和 `service templates`，其余日常命令都要求这台电脑已经登录，否则以 3 退出。下文的“权限”只写额外的要求。操作系统级的安装时，每条命令都需要管理员权限（Linux 上加 `sudo`）。

## 登录与退出

### whale login

```text
whale login [选项]
```

把这台电脑登录到门户，安装并启动后台服务。已经登录时再运行没有副作用：它检查后台服务，需要时续期证书，然后显示状态。

登录时会把这台电脑的基本情况（系统、版本、时区等）告诉门户，好在出问题时查原因，发送之前有一行提示。发送的就是 [`whale facts`](#whale-facts) 显示的那些。

同一时间只有一条命令在登录这台电脑。另一条 `whale login` 或 `whale up` 还没有结束时，后来的一条说明它在等，等前一条结束后按那时的状态接着做：已经登录了就不再登记一次。

| 选项 | 作用 |
|---|---|
| `--name 名字` | 这台设备在账号里叫什么，默认取电脑名。1–48 个字符，不能有 `/` |
| `--hub 地址` | 门户地址，默认 `https://whalebridge.dev`。必须是 `https://`，只有回环地址可以用 `http://` |
| `--replace` | 接替账号里同名的那台设备：它原来的密钥立刻失效，服务和地址不变 |
| `--no-service` | 只登录，不安装后台服务，之后自己运行 `whale daemon` |
| `--allow-sleep` | macOS：接着电源时也允许闲置睡眠。改回来用 `--allow-sleep=false`，登录后随时可以改。用电池并且合上盖子时，无论这个选项怎样，程序都不拦着电脑睡眠 |
| `--json` | 输出结果 JSON，字段同 [`whale status --json`](#whale-status)；进度提示写到标准错误 |

不用 API 密钥时，终端显示一个地址和验证码：

```text
请在浏览器里打开下面的地址（用哪台设备都行），用 GitHub 登录并确认这台电脑：

  https://bridge.example.com/link?code=ABCD-EFGH

验证码  ABCD-EFGH
等待确认…（Ctrl-C 取消）
```

设置了 `WHALE_KEY` 时不打开浏览器，用这把 API 密钥登录。密钥需要 `enroll` 权限，用完不保存。

### whale up

```text
whale up [模板] [端口|主机:端口] [选项]
```

不带模板时和 `whale login` 完全一样，选项也相同。带模板时，登录之后再把那个服务接出去，例如 `whale up web 3000`。

已经有用这个模板接出的服务时，不重复添加：

- 没有写目标，或者写的目标和已有的服务一样：什么都不改，照常显示状态，以 0 退出。
- 写的目标和已有的服务不一样：**不改动已有的服务**，说明它现在通向哪里、该用哪条命令，并以 7 退出。例如已经用 `web` 模板接出了 3000 端口，再运行 `whale up web 8080` 既不会改端口，也不会添加第二个。要改用 `whale service update web --target 8080`，要再接出一个用 `whale service add web 8080 --name <另一个名字>`。

带了模板、没写端口、这个模板的服务又还没有接出时，和 `whale service add` 一样先看模板的常用端口上是不是这种服务，见[那里的说明](#whale-service-add)。问端口时输入 `q` 取消的，登录已经完成并保留着，只是没有接出服务，以 1 退出。

目标写错时（端口不在 1 到 65535 之间、写了域名、公网地址）在登录之前就以 2 退出，什么都不做。`whale up` 只接本机上的服务；需要 `--allow-lan`、`--mode` 等选项时，用 `whale service add`。

### whale setup

```text
whale setup
```

在终端里一问一答：登录，选一个模板，填端口。不能在脚本里用，没有终端时以 2 退出。

### whale logout

```text
whale logout [--force]
```

吊销这台电脑的密钥，停止后台服务，删除本机的私钥和证书。设备在账号里的位置、它的服务和地址都保留，再次 `whale login` 就恢复。

连不上门户时什么都不改。加 `--force` 仍然删除本机的密钥，但门户上的登记还有效，下次登录要加 `--replace`。

## 服务

### whale service add

```text
whale service add <模板> [端口|主机:端口] [选项]
```

把一个服务接出去。只能在提供它的电脑上运行，控制台和 API 密钥都做不了。

后台服务在运行时，命令等它把新服务接上再返回，最多 8 秒：返回之后服务就可以用，不必再等。目标连不上、或者等不到时，输出里会说明；没有后台服务在运行时不等待，并提示 `whale start`。

| 选项 | 作用 |
|---|---|
| `--name 名字` | 服务名，默认用模板名。1–32 个字符，小写字母开头，只用小写字母、数字和连字符，不以连字符结尾 |
| `--mode 方式` | `private`、`login`、`link` 或 `public`，默认由[模板](#whale-service-templates)决定 |
| `--allow-lan` | 允许目标是局域网里的另一台机器 |
| `--pool 数量` | 在中继上预先保持的连接数，1–64，默认由模板决定 |
| `--yes` | 确认公开访问。只和 `--mode public` 有关 |
| `--json` | 输出 JSON |

协议和访问方式能怎样搭配：

| 协议 | `private` | `login` | `link` | `public` |
|---|---|---|---|---|
| tcp | 可以 | — | — | — |
| udp（0.5.0 起） | 可以 | — | — | — |
| http | 可以 | 需要门户配置域名 | — | 需要门户配置域名 |
| ws | 可以 | — | 可以 | — |

门户没有配置网页服务域名（`tunnel.domain`）时：模板默认是 `login` 的服务改为 `private` 接出，并说明原因；明确写了 `--mode login` 或 `public` 的，拒绝并以 2 退出。

目标只能写 IP 地址或 `localhost`，不能写别的域名。默认只接受本机回环地址；`--allow-lan` 另外放开私有网段（10/8、172.16/12、192.168/16、IPv6 ULA）和 `100.64.0.0/10`。公网、链路本地、组播和广播地址永远不接受。

```console
$ whale service add ssh
已接出服务 ssh（tcp，私有（同账号设备用 whale connect））→ 127.0.0.1:22
在另一台登录了同一账号的设备上：
  ssh -o ProxyCommand='whale connect mini/ssh --stdio' 用户名@mini
```

不写端口时用的是模板的常用端口：`ssh` 22、`rdp` 3389、`vnc` 5900、`orca` 6768。0.7.0 起，接出之前先连一下这个端口，`whale up <模板>` 和 `whale setup` 也一样：

- **那里就是这种服务**：直接接出，什么都不问。`ssh` 和 `vnc` 一连上就会先说自己是什么（`SSH-`、`RFB ` 开头的一行），所以认得出来；`rdp` 和 `orca` 要等对方先开口，连得上就算在。
- **那里没有程序，或者是别的程序**：说明看到了什么，SSH 没有打开时还会说在这个系统上怎么打开，然后问它在哪个端口。输入的端口照样检查一遍；直接回车就按问题里写的那个端口接出；输入 `q` 取消，什么都不接出。
- **没有人可问**（脚本、管道，或者加了 `--json`）：不问，仍按常用端口接出，以 0 退出，和以前一样。看到了什么写在输出末尾的“注意”里，`--json` 时写在 `note` 里。

写明了端口的（`whale service add ssh 2222`）照写的接出，不检查：那个程序可以晚些再启动。之后改端口用 `whale service update ssh --target 2222`。检查只连这一个端口，不扫描别的。

```console
$ whale service add ssh
这台电脑的 22 端口上现在没有程序在等连接：ssh 服务没有打开，或者不在这个端口上。
打开它：系统设置 → 通用 → 共享 → 远程登录。
它在别的端口上吗？输入端口后回车；直接回车就按 22 接出；输入 q 取消： 2222
已接出服务 ssh（tcp，私有（同账号设备用 whale connect））→ 127.0.0.1:2222
在另一台登录了同一账号的设备上：
  ssh -o ProxyCommand='whale connect mini/ssh --stdio' 用户名@mini
```

```console
$ whale service add tcp 5432 --name db --json
{"address":"","allowLan":false,"id":"s-bn3vgh4k5ezb","mode":"private","name":"db","note":"","proto":"tcp","state":"ready","target":"127.0.0.1:5432","template":"tcp"}
```

`state` 是命令返回时这个服务的状态，取值见 [whale status](#whale-status) 的表：通常是 `ready`（可以访问）、`target_down`（目标连不上）或 `not_served`（后台服务还没有把它接上）。没有后台服务在运行时为空。

### whale service list

```text
whale service list [--all] [--json]
```

列出这台设备提供的服务。`--all` 按设备列出整个账号的。

```console
$ whale service list --all
mini（这一台）  在线  whale 0.7.1 darwin/arm64
    ssh            tcp   私有，可以访问
    db             tcp   私有，目标没有在运行
studio  在线  whale 0.7.1 linux/amd64
    web            http  登录后访问，可以访问
```

别的设备的 `link`、`login`、`public` 地址不在这里显示，在控制台里看。

JSON：不带 `--all` 是 `{"device":{"id":…,"name":…},"services":[…]}`，带 `--all` 是 `{"devices":[…]}`。

### whale service info

```text
whale service info <服务> [--json]
```

一个服务的状态、目标和地址。别的设备提供的服务看不到目标和地址，会给出连接它的命令。

```console
$ whale service info ssh --json
{"id":"s-dy7ajdgy2n42","name":"ssh","proto":"tcp","mode":"private","state":"ready","paused":false,"target":"127.0.0.1:22","template":"ssh","local":"reachable","up":0,"down":0,"streams":0}
```

`state` 的取值见 [`whale status`](#whale-status)。

### whale service update

```text
whale service update <服务> [选项]
```

| 选项 | 作用 |
|---|---|
| `--name 名字` | 改名。对外的地址不变，`whale connect` 要用新名字 |
| `--mode 方式` | 改访问方式。改成 `public` 需要确认或 `--yes` |
| `--allow 名单` | 只允许这些设备用 `whale connect` 访问，逗号分隔，最多 64 台；`all` 表示账号里的全部设备 |
| `--target 目标` | 改端口，或 `主机:端口` |
| `--allow-lan` | 允许目标在局域网里。`--allow-lan=false` 收回 |
| `--pool 数量` | 改预先保持的连接数，1–64 |
| `--yes` | 确认公开访问 |
| `--json` | 输出 JSON |

只能修改自己这台设备的服务，否则以 4 退出。改目标、局域网开关或连接数后，后台服务几秒内换用新的设置，这个服务上进行中的连接断开一次，别的服务不受影响。

允许名单在 `service update`、`service info` 和 `service list` 的输出里按设备的名字显示；`--json` 里是设备编号（`d-…`），设备改名后编号不变。提供服务的这台设备总是可以访问，不在自己的名单里；名单里只写它自己，就是别的设备都不能访问。

### whale service disable、enable

```text
whale service disable <服务>
whale service enable <服务>
```

`disable` 暂停：进行中的连接立即断开，地址和设置保留。`enable` 恢复，后台服务一分钟内重新接上。只能用于自己这台设备的服务；别的设备的在控制台里操作。

### whale service remove

```text
whale service remove <服务> [--yes]
```

移除服务，它的地址永久作废。会先询问；没有终端时必须加 `--yes`。

### whale service address

```text
whale service address <服务> [--renew] [--yes] [--json]
```

只打印地址，方便脚本取用。`private` 的服务没有地址，改为显示连接它的命令。`--renew` 换一个新地址，旧的立刻作废，用旧地址连着的连接全部断开；会先询问，没有终端时必须加 `--yes`。

JSON：`{"address":…,"id":…,"mode":…,"name":…}`。

### whale service templates

```text
whale service templates [--json]
```

模板只是一组默认值：协议、端口和访问方式。

| 模板 | 用途 | 协议 | 默认访问方式 | 默认端口 | 预备连接 |
|---|---|---|---|---|---|
| `ssh` | SSH 登录 | tcp | `private` | 22 | 2 |
| `web` | 网页应用、开发服务器 | http | `login` | 必须写 | 4 |
| `api` | 给程序调用的 HTTP 接口 | http | `private` | 必须写 | 4 |
| `ws` | WebSocket 服务 | ws | `private` | 必须写 | 4 |
| `nas` | NAS、路由器等设备的管理页面 | http | `login` | 必须写 | 4 |
| `rdp` | Windows 远程桌面 | tcp | `private` | 3389 | 2 |
| `vnc` | VNC、macOS 屏幕共享 | tcp | `private` | 5900 | 2 |
| `tcp` | 其他任何 TCP 服务 | tcp | `private` | 必须写 | 4 |
| `udp` | 任何 UDP 服务：游戏服务器、DNS、WireGuard、自己写的程序 | udp | `private` | 必须写 | 2 |
| `orca` | Orca 的远程访问 | ws | `link` | 6768 | 8 |

`udp` 模板 0.5.0 起才有。0.4.0 及更早的版本没有，`whale service add udp` 以 2 退出，请先 `whale update`。UDP 服务只有 `private` 一种方式，用法见[使用指南](guide.md#udp-服务)。

## 访问

### whale connect

```text
whale connect <服务> [--listen 地址 [--pool 数量] | --stdio] [--direct auto|off|only]
```

接上账号里另一台设备的服务。命令一直运行，按 Ctrl-C 结束。

| 选项 | 作用 |
|---|---|
| `--listen 127.0.0.1:端口` | 本机监听地址，只能是回环地址。不写时由系统挑一个空闲端口。UDP 服务监听的是 UDP 端口 |
| `--pool 数量` | 预先连到中继、随时可用的连接数，1–16，默认 4。不能和 `--stdio` 一起用，对 UDP 服务没有用 |
| `--stdio` | 不监听端口，把一条连接接到标准输入输出，给 `ssh` 的 `ProxyCommand` 用。UDP 服务用不了 |
| `--direct 方式` | 0.5.0 起。这一次命令和对方电脑之间的数据走哪条路：`auto` 打得通就[直连](guide.md#直连)，打不通经中继（默认）；`off` 只经中继；`only` 只走直连，直连建立之前连到本机端口的连接直接被关闭 |

```console
$ whale connect mini/db --listen 127.0.0.1:15432
已接上 mini/db（tcp）。连接本机的 127.0.0.1:15432 就是连接它。Ctrl-C 结束。
端到端探测通过，3 ms。
```

探测不通时端口照样开着，对方恢复后就能用。

0.5.0 起，命令还会说数据走的是哪条路，每次变化说一句：

```console
$ whale connect mini/game --listen 127.0.0.1:27015
已接上 mini/game（udp）。发到本机 127.0.0.1:27015 的 UDP 数据报就是发给它的。Ctrl-C 结束。
已直连（跨公网），往返 12 ms。之后的连接不经过中继。
```

| 这一句 | 意思 |
|---|---|
| `已直连（同一个网络内）`、`已直连（跨公网）` | 之后新建的连接直接到对方电脑，不经过中继 |
| `直连断开，之后的连接经中继；能直连时会自动换回来。` | 两台电脑之间的通路断了，或者中继收回了许可（服务被暂停、设备被吊销、中继重启） |
| `没能直连：两端之间打不通。数据经中继转发，不影响使用。` | 试过了，两边的网络不让它们直接通。过一会儿会再试，间隔越来越长，最长 15 分钟 |
| `没有直连：<原因>。数据经中继转发。` | 这一边、对方或中继关掉了直连，或者中继的版本还不会安排 |

`--stdio` 不往标准输出写这些话，免得混进数据里。它每次只开一条连接，等直连最多 0.8 秒；上一次等了却没等到，之后半小时里就不再等，直到直连成功过一回。

`--pool` 管的是**新建**连接要等多久，已经建立的连接不受它影响。连到本机端口的每条新连接，要么用掉一条预先连好的，要么现连一条（和中继做一次 TCP 加 TLS 握手）；用掉的那条随即补上。同时新建的连接不超过 `--pool` 时都不用等。到中继一个来回 20 毫秒的时候，现连一条多等三十几毫秒，数字在[性能对照](performance.md#whale-connect-预先保持几条连接)。两点要知道：

- 另一头也有同样的数：对方设备为这个服务预先保持几条，由它那边 `whale service add --pool` 决定（`tcp`、`api`、`ws` 模板默认 4 条，`ssh`、`rdp`、`vnc` 默认 2 条）。超过那个数的并发新连接要等对方设备现连，这一头留得再多也省不掉。
- 每一条预备连接都是中继替你空开着的一条连接，占它给所有人合用的名额。用不着那么多并发时不要调大；只开一条连接的用法（例如一个 SSH 会话）用 `--pool 1` 就够。

权限：这台设备要在服务的允许名单里，默认名单是账号里的全部设备。中继对每条连接都核对一次。

### whale ping

```text
whale ping <服务> [-c 次数] [--json]
```

端到端探测：真的经过中继和对方设备去连一次目标端口，但不传输业务数据。`-c` 是 1 到 100，默认 3。

- 别的设备的服务：从这台电脑发起，和 `whale connect` 走同一条路。
- 自己提供的服务：由中继发起，耗时不含访问者到中继的路程。

```console
$ whale ping mini/ssh
mini/ssh：通，21.0 ms
mini/ssh：通，20.4 ms
mini/ssh：通，20.9 ms
（探测从这台电脑发起：这里 → 中继 → 对方设备 → 目标端口，包含 TCP 和 TLS 建立）
```

```console
$ whale ping ssh --json -c 1
{"device":"mini","failed":0,"path":"from_relay","sent":1,"service":"ssh","tries":[{"ok":true,"ms":0.149}]}
```

`path` 是 `from_this_device` 或 `from_relay`。它只证明目标端口接受了连接，不代表那个程序工作正常。

### whale pair

```text
whale pair [--mobile] [-- 传给 orca 的选项]
```

Orca 模板的辅助命令，见 [Orca 模板](orca-integration.md)。它会运行这台电脑上真实的 `orca pair`，在 Orca 里留下一条配对记录。

## 设备

### whale device list

```text
whale device list [--json]
```

列出账号里的设备、在线情况和服务数量。JSON 是 `{"devices":[…]}`。

### whale device info

```text
whale device info [设备] [--json]
```

一台设备的详细情况，默认是这一台。

```console
$ whale device info
mini（这一台）  在线  whale 0.7.1 darwin/arm64
  ID    d-k4q3p8zexfd5
  登记  2026-12-24
  证书  2027-12-24 到期，到期前自动续期
  延迟  到中继往返 18 ms
  服务  ssh（tcp，私有）可以访问
```

### whale device rename

```text
whale device rename <新名字>
```

给**这台**设备改名。别的设备在控制台里改。改名后，脚本里写着旧名字的 `whale connect 旧名字/…` 会失效。

### whale device revoke

```text
whale device revoke [设备] [--yes]
```

吊销一台设备的密钥，它立刻断开，设备和服务留在账号里等待重新登录。不写设备时等同于 `whale logout`。

权限：吊销别的设备需要账号本人的凭据，把带 `manage` 权限的 API 密钥放进 `WHALE_KEY`，或者在控制台里操作；否则以 4 退出。设备之间不能互相吊销。

## 后台服务与日志

### whale start、stop、restart

```text
whale start
whale stop
whale restart
```

- `start` 启动后台服务，没有安装就先安装，并让它自动启动。用户级的随登录启动，系统级的随开机启动。
- `stop` 停止并取消自动启动，登录保留。`whale down` 是它的别名。它停不了你自己运行的 `whale daemon`，这时会说明设备还在线，并以 1 退出。
- `restart` 重新启动，进行中的连接会断开一次。

### whale logs

```text
whale logs [-n 行数] [-f]
```

显示后台服务日志的最后若干行，默认 80。`-f` 持续显示新内容。macOS 上读日志文件，Linux 上读 systemd 日志。后台服务从来没有启动过时以 1 退出。

### whale daemon

```text
whale daemon [--wait]
```

在前台运行后台服务的主体，日志写到终端。用 `--no-service` 登录之后，或者交给你自己的服务管理器时使用。它在换用新版本时会自己退出，需要由服务管理器重新拉起。一份登录同一时间只有一个在工作，多启动的会等前一个结束。Linux 上系统级的不允许以 root 直接运行。

这台电脑没有登录时，`whale daemon` 没有可以运行的，会结束（用户自己的后台服务还会把 `whale login` 装的那一份登记取消掉）。有的服务管理器不管有没有登录都会启动它，结束了就重新启动，于是每隔几秒重来一遍。这种情况用 `--wait`：

- 没有登录时不结束，只在日志里说一次，然后等着；`whale login --no-service` 之后自己接上，不需要重新启动。
- 不取消任何登记：它是别的服务管理器启动的，那份登记不归它管。
- 开始工作之后和不带 `--wait` 的一样：换用新版本，或者这台电脑退出登录、重新登录时结束，由服务管理器重新拉起。

Homebrew 的 `brew services start whalebridge` 用的就是 `whale daemon --wait`。`whale login` 自己装的后台服务不需要它。

## 状态与诊断

### whale status

```text
whale status [--json]
```

这台设备和它的服务现在怎么样。在线情况来自门户，也就是中继实际看到的。

```console
$ whale status
鲸桥 0.7.1
  这台设备  mini（账号 alice）
  状态      已连上中继 relay.example.com:24443
  后台服务  运行中（进程 4242），登录后自动启动
  日志      /Users/alice/Library/Logs/WhaleBridge/whale.log
  服务      ssh（tcp，私有（同账号设备用 whale connect））
            状态  可以访问
            目标  127.0.0.1:22
  睡眠      接着电源时不闲置睡眠；用电池时只在开着盖子、有人连接的时候保持唤醒。用电池并且合上盖子，或者电量不到 20% 时，这个程序不拦着电脑睡眠。接着电源时也允许睡眠：whale login --allow-sleep
  证书      2027-12-24 到期，到期前自动续期
```

JSON 的主要字段：

| 字段 | 含义 |
|---|---|
| `version` | 本机程序的版本 |
| `enrolled`、`signedOut` | 是否登录过；是否已经退出登录 |
| `id`、`name`、`account`、`hub`、`relay` | 设备 ID、名字、账号、门户、中继 |
| `online` | 中继上有没有这台设备的连接 |
| `services[]` | 每个服务一项，见下表 |
| `agent` | 后台服务：`installed`、`running`、`pid`、`scope`（`user` 或 `system`）；被系统设置关掉时有 `disabled`，手动运行时有 `byHand` |
| `certificate`、`certificateExpired` | 证书到期日；是否已经过期 |
| `offered`、`skipped`、`autoUpdate`、`managed` | 门户提供的新版本、被跳过的版本、是否自动更新、由哪个包管理器管理 |
| `awake` | macOS：`mains` 或 `never`（允许闲置睡眠） |
| `tunnel` | 门户给网页服务用的域名，没有配置时不出现 |
| `usage` | 本月流量：`period`、`bytes`、`quota`（这个账号自己的每月额度，0 是不限）；账号有流量包时有 `spare`（流量包里还剩的字节数）；有套餐时有 `plan`（套餐的名字）和 `planUntil`（到期时间，长期有效的没有这一项） |
| `problem`、`reason` | 问不到门户时的原因和它的代码 |

`reason` 的取值：`unreachable`、`device_removed`、`device_revoked`、`account_disabled`、`unverified`、`clock`、`rate_limited`、`busy`、`unavailable`、`upgrade_required`、`state`、`error`。

服务的字段：`id`、`name`、`proto`、`mode`、`state`、`paused`、`address`、`allow`（允许的设备 ID）、`target`、`allowLan`、`template`、`local`（本机能否连上目标：`reachable` 或 `unreachable`）、`up`、`down`、`streams`、`trouble`。

0.5.0 起，服务多一个字段 `direct`：有几台电脑正和它[直连](guide.md#直连)。不为 0 时文字输出在这个服务下面多一行：

```text
            直连  有 1 台电脑正和它直连，它们之间的数据不经过中继，也不计入上面的流量和额度
```

`up`、`down`、`streams` 和 `usage` 只算经中继的部分。`whale.yaml` 里写了 `direct: off` 时，顶层有 `"direct":"off"`，文字输出多一行“直连 已关闭”。

| `state` | 含义 |
|---|---|
| `ready` | 可以访问 |
| `paused` | 已暂停 |
| `quota` | 账号本月的流量额度用完 |
| `device_offline` | 设备没有连上中继 |
| `not_served` | 设备在线，但没有接上这个服务 |
| `new` | 刚登记，还没有接上过 |
| `target_down` | 目标程序连不上 |
| `no_slots` | 暂时没有空闲的连接 |

没有登录时：

```json
{"version":"0.7.1","enrolled":false,"online":false,"services":[],"agent":{"installed":false,"running":false,"scope":"user"},"autoUpdate":false}
```

### whale facts

```text
whale facts [--json]
```

这台电脑会告诉门户哪些关于它自己的情况。登录时发送，以后有变化时由后台服务再发；看得到的人是你自己和门户的管理员。这条命令只是显示，不发送任何东西，没有登录也能用。

```console
$ whale facts
这台电脑会告诉门户的全部情况：
  系统        macOS 27.2.1
  系统类型    darwin
  内核        27.2.0
  处理器      arm64，12 个
  内存        32 GiB
  虚拟环境    没有发现虚拟机或容器
  时区        Asia/Shanghai
  时差        UTC+08:00
  语言        zh_CN.UTF-8
  鲸桥版本    0.7.1
  安装方式    Homebrew
  服务归谁    你自己的后台服务
  服务由谁管  launchd
  直连        允许
  自动更新    开着
```

（后面还有几行说明，省略。）看不出来的项目写“看不出来”。`--json` 输出的和发给门户的一字不差：

| 字段 | 含义 |
|---|---|
| `system`、`release`、`kernel` | `darwin`、`linux` 或 `windows`；人叫得出的系统名和版本；内核版本 |
| `arch`、`cpus`、`memoryGiB` | 处理器的架构和个数；内存取整到 GiB |
| `version`、`package` | 鲸桥的版本；怎么装的：`homebrew`、`scoop`、`deb`、`rpm`、`msi`、`script`（安装脚本），或 `file`（别的方式） |
| `scope`、`manager` | 后台服务是 `user` 还是 `system` 的；由谁管：`launchd`、`systemd`、`windows` 或 `none` |
| `virtual` | `container`、`wsl`、`vm` 或 `none` |
| `zone`、`offset`、`locale` | 时区、和 UTC 差多少、界面语言 |
| `direct`、`update` | 直连、自动更新：`on` 或 `off` |

空字符串或 0 表示看不出来。有意不发送的见[安全模型](security.md#这台电脑的情况)。

### whale doctor

```text
whale doctor [--json]
whale doctor -config <文件>
```

逐层检查：程序、登录、状态文件、证书、后台服务、门户、中继、设备在线，以及每个服务的目标和端到端通路。没通过的项目带有建议。全部通过返回 0，否则返回 1。

```console
$ whale doctor
✓ 程序：WhaleBridge 0.7.1 darwin arm64 go1.27.5
✓ 登录：已登录为 mini，门户 https://bridge.example.com
✓ 中继：relay.example.com:24443 可达，接受这台电脑的证书（TCP 18 ms，TLS 41 ms）
✓ 服务 ssh：端到端探测通过（中继 → 这台设备 → 127.0.0.1:22，19 ms），私有
✗ 服务 db：目标 127.0.0.1:5432 连不上：那个程序没有在运行，或者不在这个端口上
    → 启动它，或 whale service update db --target 改到对的端口

有 1 项没有通过。
```

（中间几项省略。）JSON：`{"ok":false,"checks":[{"check":"服务 db","ok":false,"detail":"…","fix":"…"}]}`。

`-config` 是给[手工配置](#手工配置的命令)的接入端用的。

### whale netcheck

```text
whale netcheck [--json]
```

检查到门户和中继的网络。不需要登录；登录后还会用本机的证书和中继握手一次。没有通过时以 5 退出。

```console
$ whale netcheck
门户 https://bridge.example.com
  解析    203.0.113.10
  HTTPS   通，62 ms（含连接建立）
  时钟    和门户一致
中继 relay.example.com:24443
  解析    203.0.113.10
  TCP     18.2 ms（约等于一次往返）
  TLS 1.3 40.9 ms（含 TCP），协议 wb2
  证书    中继接受这台电脑的证书
本机网络
  IPv4 有可用地址，IPv6 没有可用地址
```

设置了 HTTP 代理时会提示：访问门户走代理，到中继的隧道不走代理。JSON 有 `hub`、`relay`、`ipv4`、`ipv6`、`proxy` 五个字段。

0.5.0 起多一项“直连”，JSON 里是 `direct`：

```console
直连（两台电脑之间的数据不经过中继）
  UDP     中继有回应，它看到这台电脑的地址是 198.51.100.7:51820
          这台电脑在路由器后面。和另一台电脑能不能直连还要看对方的网络；连不成时数据经中继，不影响使用
```

| `direct` 的字段 | 含义 |
|---|---|
| `ok` | 中继在 UDP 上有回应。没有回应不算检查失败：这个网络不放行 UDP，或者中继没有开放 UDP 端口，这时只有同一个局域网里的电脑能直连 |
| `seen` | 中继看到这台电脑的数据报来自哪些地址 |
| `public` | 那是这台电脑自己的地址，中间没有地址转换 |
| `same` | 中继就在这台电脑上 |
| `off` | `whale.yaml` 里写了 `direct: off`，没有检查 |

这一项只说得出这一头的情况。两台电脑最后能不能直连，还要看另一头的网络。

中继换了地址、本机记的那个又不通时，`whale netcheck`、`whale relay status` 和 `whale doctor` 向门户问到新地址，改为检查新的，并多说一行；JSON 里 `relay.formerly` 是本机还记着的老地址。它们只看不改：后台服务会在十几秒后自己换过去，`whale login` 马上换。0.8.2 之后的版本才有。

```console
中继 relay.example.net:24443
  换地址  门户已经把这台电脑换到这里，本机记的还是 relay.example.com:24443。后台服务会自己换过去，也可以运行 whale login 马上换
```

### whale relay list、status

```text
whale relay list [--json]
whale relay status [--json]
```

`list` 列出门户交给这台设备的中继，现在每个门户只有一台。`status` 测量到它的 TCP 和 TLS 建立时间，以及中继是否接受这台电脑的证书。

```console
$ whale relay status --json
{"address":"relay.example.com:24443","connectMs":18.1,"secureMs":40.5,"protocol":"wb2","accepted":true,"ok":true}
```

## 维护

### whale update

```text
whale update [--check] [--auto on|off]
```

从门户下载新版本，核对签名和 SHA-256，预检后替换。`--check` 只检查。`--auto` 开关自动更新，需要先登录。由包管理器安装的程序，后台服务不会自己更新。Homebrew 装的，`whale update` 自己运行 `brew update` 和 `brew upgrade <公式>`（用的是装这份程序的那个 Homebrew），再看装上去的程序是哪个版本：变新了以 0 结束；Homebrew 那里还没有新版本、Homebrew 出错、以 root 运行（Homebrew 不肯）或者找不到它的 `brew` 命令，都说明原因并以 1 结束。这一条从 0.7.1 起才有，0.7.0 和更早的只提示命令。deb、rpm、MSI 等其他包管理器装的，只提示对应的更新命令。`--check` 对哪一种都只检查。Windows 上不是由系统服务运行时不自动更新：运行 `whale update`，再重新运行 `whale daemon`。

### whale uninstall

```text
whale uninstall [--yes]
```

从账号里移除这台设备（服务和地址永久作废），停止后台服务，删除状态、日志、安装脚本加的 PATH 设置和程序本身，安装脚本建的目录空了也一起删除。会先询问，没有终端时必须加 `--yes`。没做成的事以“没有完成：”列出，并以 1 退出。

### whale version

```text
whale version [--json]
```

`-v` 和 `--version` 作用相同。

```json
{"arch":"arm64","go":"go1.27.5","os":"darwin","revision":"","version":"0.7.1"}
```

## 环境变量

| 变量 | 作用 |
|---|---|
| `WHALE_KEY` | API 密钥（`wbk_…`）。`login`、`up` 用它登录（需要 `enroll`）；`device revoke` 用它吊销别的设备（需要 `manage`） |
| `WHALE_HUB` | 门户地址，用于第一次登录，以及没有登录时的 `update` 和 `netcheck`。`--hub` 优先；登录之后以登录的门户为准 |
| `WHALE_HOME` | 状态目录的位置。会写进用户级的后台服务 |
| `WHALE_SCOPE` | `system` 或 `user`，见[上文](#这份安装属于谁--system-与---user) |
| `WHALE_COLOR` | `auto`（默认）、`always` 或 `never`，见[上文](#颜色)。`NO_COLOR`、`FORCE_COLOR`、`CLICOLOR_FORCE` 也认 |
| `WHALE_NO_BROWSER` | 非空时不自动打开浏览器 |
| `WHALE_LOG_LEVEL` | `debug`、`info`（默认）、`warn`、`error` |
| `WHALE_LOG_FORMAT` | `text`（默认）或 `json`。JSON 每行一个对象，有 `time`、`level`、`msg`，连接事件另有 `code`、`route`、`peer` |
| `WHALE_ORCA` | Orca 命令行的完整路径，只有 `whale pair` 用 |

两个日志变量只对直接运行的进程有效，`whale` 安装用户级后台服务时不会把它们写进去。安装脚本另有自己的变量，见[安装](guide.md#安装)。

## 手工配置的命令

下面的命令不使用登录，直接读写配置文件。它们用于自建中继，以及不带门户、自己签发证书的部署。日常使用不需要。配置键见[配置参考](configuration.md)，步骤见[运维手册](operations.md)。

| 命令 | 作用 |
|---|---|
| `whale init` | 生成一套新的配置和证书。加 `-hub` 生成带门户的中继 |
| `whale issue` | 用离线 CA 签发一个新身份，打印要登记到中继的 `pins` |
| `whale run` | 按配置文件运行一个角色（中继、设备端或接入端） |
| `whale check` | 校验配置和证书，不启动。成功时打印角色、隧道数和证书到期日 |
| `whale health` | 向运行中的中继问一次健康状态，供容器的健康检查使用 |
| `whale diagnose` | 输出运行中的中继的诊断信息 |
| `whale probe` | 设备端：检查固定目标能否连上 |
| `whale doctor -config` | 接入端：检查经中继到目标的完整通路 |

`run`、`check`、`health`、`diagnose`、`probe` 的选项相同：`-config 文件`（默认 `bridge.yaml`）；`-container` 仅限在专用 Docker 网络里运行的中继。

`init` 的选项：

| 选项 | 默认 | 作用 |
|---|---|---|
| `-dir` | `kit` | 新目录 |
| `-server` | `127.0.0.1:24443` | 中继的域名或 IP 加端口 |
| `-listen` | `127.0.0.1:24443` | 中继监听地址 |
| `-admin` | `127.0.0.1:19441` | 管理端的回环地址 |
| `-alt` | 无 | 中继证书额外包含的域名或 IP，逗号分隔 |
| `-route` | `orca` | 隧道 ID |
| `-target` | 无 | 被连接的电脑上固定的目标 `host:port` |
| `-local` | `127.0.0.1:17681` | 接入端监听地址 |
| `-hub` | 无 | 带门户时，门户的访问地址 |
| `-web` | `127.0.0.1:19480` | 带门户时，门户监听的回环地址 |

`issue` 的选项：`-ca`（离线 CA 目录）、`-role`（`device`、`access` 或 `relay`）、`-id`（新身份 ID），以及含义同上的 `-dir`、`-server`、`-alt`、`-route`、`-target`、`-local`。
