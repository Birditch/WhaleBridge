# 高级配置

本文列出鲸桥 0.7.1 读取的每一个配置键、文件和环境变量。默认值与范围取自 `internal/tunnel/config.go`、`internal/hub/config.go`、`internal/agent/state.go`，以源码为准。

日常使用不需要读它：`whale login` 和 `whale service …` 会写好一切，见 [guide.md](guide.md) 与 [cli.md](cli.md)。
结构见 [architecture.md](architecture.md)，运行公共中继见 [operations.md](operations.md)，自建见 [self-hosting.md](self-hosting.md)。

| 场景 | 进程 | 读取 |
|---|---|---|
| 设备（`whale login` 之后） | `whale daemon` | 状态目录里的 `whale.yaml` 与证书 |
| 带门户的服务器 | `whale run`，角色 `relay` | 配置目录里的 `bridge.yaml`、`hub.yaml` 与旁路文件 |
| 手工模式的中继、设备端、接入端 | `whale run` | 各自目录里的 `bridge.yaml` 与证书 |

## 设备：whale.yaml

### 状态目录

| 系统 | 用户级服务 | 系统级服务 |
|---|---|---|
| macOS | `~/Library/Application Support/WhaleBridge` | 没有系统级服务 |
| Linux | `$XDG_DATA_HOME/whalebridge`，没有设时 `~/.local/share/whalebridge` | `/var/lib/whalebridge` |
| Windows | `%LocalAppData%\WhaleBridge` | `%ProgramData%\WhaleBridge` |

环境变量 `WHALE_HOME` 优先于以上全部。

| 文件 | 内容 |
|---|---|
| `whale.yaml` | 这台设备的登记与它提供的服务 |
| `identity.key`、`identity.crt` | 设备私钥（权限 0600，没有口令）与证书。`whale logout` 会删除这两个 |
| `ca.crt`、`issuer.crt` | 校验中继用的 CA；门户的登记 CA 证书 |
| `update.json` | 自动更新的记录：试用中的版本、跳过的版本 |
| `no-service` | 后台服务是有意不运行的：`manual`（用了 `--no-service`）或 `stopped`（`whale stop`） |
| `daemon.lock`、`state.lock`、`login.lock` | 同一时间只有一个后台服务在工作；改状态文件时的锁；同一时间只有一条命令在登录这台电脑 |
| `bridge.yaml`、`join.json` | 0.3 留下的。后台服务第一次运行时据此写出 `whale.yaml`，旧文件留给回滚 |

**能读到这个目录的人就是这台设备。** 不要把它复制到另一台电脑：两台会互相顶替。

### 键

文件由程序维护，平时用命令改。需要手工改时，后台服务 3 秒内会发现。

```yaml
schema: 2
hub: https://bridge.example.com
relay: bridge.example.com:30643
device:
  id: d-xxxxxxxxxxxx
  name: office-mac
account: octocat
pool: 8
at: 2026-12-24T08:00:00Z
update: "off"
allow_sleep: true
services:
  - id: s-xxxxxxxxxxxx
    name: db
    proto: tcp
    target: 127.0.0.1:5432
    template: tcp
    pool: 4
  - id: s-yyyyyyyyyyyy
    name: nas
    proto: http
    target: 192.168.1.10:5000
    template: nas
    allow_lan: true
```

| 键 | 谁说了算 | 含义 |
|---|---|---|
| `schema` | 程序 | 文件格式，现为 `2`。遇到更高的数字，程序拒绝读取并提示升级，不改动文件 |
| `hub` | 登录时确定 | 门户地址。换门户要先 `whale uninstall` 再登录 |
| `relay` | 门户 | 中继地址，对账时更新 |
| `device.id`、`device.name` | 门户 | 编号与名称，对账时更新名称 |
| `account` | 门户 | 账号的 GitHub 登录名，只用于显示 |
| `pool` | 门户 | 中继为每个服务留的空闲通道数，是下面 `services[].pool` 的上限 |
| `at` | 程序 | 登记时间 |
| `update` | 本机 | `off` 关闭自动更新（`whale update --auto off`）。没有这个键就是打开。Windows 上不是由系统服务运行时，不论怎样设都不自动更新 |
| `allow_sleep` | 本机 | macOS：接着电源时也允许闲置睡眠。不写时，用电池并且合上盖子、或电量不到 20% 的电脑照样可以睡 |
| `direct` | 本机 | 0.5.0 起。写 `off`：这台电脑和别的电脑之间的数据都经中继，不[直连](guide.md#直连)，不管它是提供服务的一方还是来访问的一方。没有这个键就是能直连就直连。改完 `whale restart` |
| `services[].id` | 门户 | 服务编号，也是路由名 |
| `services[].name`、`proto` | 门户 | 对账时更新。`proto` 是 `tcp`、`http`、`ws`，以及 0.5.0 起的 `udp` |
| `services[].target` | **只在本机** | 接到哪里，`主机:端口`。从不发给门户 |
| `services[].template` | 本机 | 来自哪个模板，决定默认的连接数和提示 |
| `services[].pool` | 本机 | 在中继上预先保持的连接数，0 到 64；0 或不写时用模板的值 |
| `services[].allow_lan` | 本机 | 目标可以在私有网段里 |

- **不认识的键原样保留**，写回时不丢，日志和 `whale doctor` 会提到它们。这样新版本写的设置在回退后不会丢。
- 只改一个服务的目标、连接数或 `allow_lan`，只重启那个服务的引擎，它上面的连接断开一次，别的服务不受影响。
- 手工往 `services` 里加一项没有用：编号必须是门户登记过的，对账时不认识的会被删掉。

### 后台服务对账什么

后台服务平时每 15 分钟问一次门户（有服务被暂停或没接上时 1 分钟；连不上中继满 10 到 20 秒就问，头 5 分钟里每分钟一次，之后每 5 分钟；本机设置一变就立即）。以门户为准的：服务是否还在、名称、协议、是否暂停或额度用完、账号名、设备名、`pool`、中继地址。以本机为准的：目标、模板、连接数、`allow_lan`、更新与睡眠设置。

**门户上没有的服务，会从本机的 `whale.yaml` 里删除，连同它的目标。** 运营者从旧备份恢复数据库时要特别注意这一点，见 [operations.md](operations.md#恢复)。

### 目标范围

`services[].target` 在写入时检查一次，**实际拨号时按解析后的 IP 再查一次**，手工改文件绕不过去。

| 目标 | 默认 | `--allow-lan` |
|---|---|---|
| 回环地址、`localhost` | 可以 | 可以 |
| 私有网段：`10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`、`fc00::/7` | 不行 | 可以 |
| `100.64.0.0/10` | 不行 | 可以 |
| 公网地址、链路本地（含云主机的 `169.254.169.254`）、组播、广播、`0.0.0.0` | 不行 | 不行 |
| `localhost` 以外的域名 | 不行 | 不行 |

手工模式的 `routes[].target` 不受这个限制。

### 模板

模板只是一组默认值：协议、常用端口、访问方式和连接数。由它添加的服务与别的服务没有区别。

| 模板 | 协议 | 默认方式 | 默认端口 | 连接数 |
|---|---|---|---|---|
| `ssh` | tcp | private | 22 | 2 |
| `web` | http | login | 要写明 | 4 |
| `api` | http | private | 要写明 | 4 |
| `ws` | ws | private | 要写明 | 4 |
| `nas` | http | login | 要写明 | 4 |
| `rdp` | tcp | private | 3389 | 2 |
| `vnc` | tcp | private | 5900 | 2 |
| `tcp` | tcp | private | 要写明 | 4 |
| `orca` | ws | link | 6768 | 8 |

默认要网页域名（`login`）而门户没有配置 `tunnel.domain` 时，自动改用 `private` 并说明。添加模板见 [development.md](development.md#添加服务模板)。

### 后台服务与日志

| | 用户级 | 系统级 |
|---|---|---|
| macOS | LaunchAgent，`~/Library/LaunchAgents/net.birditch.whalebridge.plist` | 没有 |
| Linux | systemd 用户单元，`~/.config/systemd/user/whalebridge.service`（或 `$XDG_CONFIG_HOME` 下） | systemd 单元 `whalebridge.service`，由 deb 或 rpm 包提供，以 `whalebridge` 账户运行 |
| Windows | 没有自动安装，自己运行 `whale --user daemon` | 服务 `WhaleBridge`，以 `LocalService` 运行，由管理员终端里的 `whale login` 登记 |

**一条命令指的是哪一个服务**，依次看：命令最前面的 `--system` 或 `--user`（如 `sudo whale --system login`）、环境变量 `WHALE_SCOPE`（`system` 或 `user`）、都没有时的默认。默认是用户级，两种情况例外：Linux 上以 root 运行并且装了那个单元；Windows 上在管理员终端里运行。

- 系统级服务的状态目录只对服务账户和管理员开放，所以管理它的每条命令都要管理员权限。Linux 上命令以 root 启动后立即换成 `whalebridge` 的身份，只在调用 `systemctl` 时用回 root。
- 没有登录时，系统级的后台服务以状态码 78 结束，systemd 单元据此不再拉起它。登录之后由 `whale login` 启用。
- Windows 服务读不到用户目录里的程序，程序要装在例如 Program Files 下。这个服务是实验性的：只在 GitHub 的 Windows Server 机器上真实地运行过。
- Linux 上要让用户级服务在退出登录后继续运行，执行一次 `sudo loginctl enable-linger <用户名>`。

| 日志在哪 | |
|---|---|
| macOS | `~/Library/Logs/WhaleBridge/whale.log`；`WHALE_HOME` 不是默认位置时是 `<状态目录>/logs/whale.log` |
| Linux | `journalctl --user -u whalebridge.service`，系统级 `sudo journalctl -u whalebridge.service` |
| Windows | `<状态目录>\logs\whale.log` |

写文件的日志超过 4 MiB 时，末尾 512 KiB 存为 `whale.log.1`，原文件清空。`whale logs` 在哪个系统上都能看。

## 环境变量

### 程序

| 变量 | 作用 |
|---|---|
| `WHALE_KEY` | API 密钥 `wbk_…`。`login`、`up` 用它跳过浏览器（需要 `enroll`）；`device revoke` 吊销另一台设备时用它（需要 `manage`）。不要写在命令行参数里 |
| `WHALE_HUB` | 门户地址。低于 `--hub`，高于内置的 `https://whalebridge.dev` |
| `WHALE_HOME` | 状态目录 |
| `WHALE_SCOPE` | `system` 或 `user`，见上一节 |
| `WHALE_LOG_LEVEL` | `debug`、`info`（默认）、`warn`、`error`。对 `whale run` 同样有效 |
| `WHALE_LOG_FORMAT` | `text`（默认）或 `json`。json 每行一个对象，字段 `time`、`level`、`msg`，连接事件另有 `code`、`route`、`peer` |
| `WHALE_COLOR` | `auto`（默认）、`always` 或 `never`：输出要不要颜色，见[命令行参考](cli.md#颜色) |
| `WHALE_NO_BROWSER` | 非空时不打开浏览器，只打印地址 |
| `WHALE_ORCA` | `whale pair` 用的 Orca 命令行程序的路径 |
| `WHALE_POLL_MS` | 登录轮询的间隔，仅供测试 |

两个日志变量写错时按默认处理，并在日志里说一次。后台服务不继承终端的环境变量：要改它的日志级别，请写进服务管理器的配置，例如 `systemctl --user edit whalebridge.service`。macOS 的 plist 由程序生成，手工加的内容会在下一次 `whale start` 时被改回。

程序还读这些系统变量：`XDG_DATA_HOME`、`XDG_CONFIG_HOME`、`LocalAppData`、`ProgramData`；判断能不能打开浏览器时读 `SSH_CONNECTION`、`DISPLAY`、`WAYLAND_DISPLAY`。隧道不走 HTTP 代理，访问门户的请求按系统惯例走。

### 安装脚本

| 变量 | 脚本 | 作用 |
|---|---|---|
| `WHALE_BIN` | `install.sh` | 安装目录，默认 `~/.local/bin` |
| `WHALE_NO_PATH` | 两个脚本 | 非空时不改动 PATH |
| `WHALE_VERSION` | 两个脚本，只在从 GitHub 安装时 | 指定版本 |
| `WHALE_RELEASES` | 同上 | 发布页的镜像地址，签名照样核对 |

### 部署与测试

| 变量 | 用在哪 | 作用 |
|---|---|---|
| `WB_HOME` | `scripts/deploy-hub.sh` | 部署目录，默认 `/opt/whalebridge` |
| `WB_IMAGE` | 各 Compose 文件 | 镜像标签 |
| `WB_RELAY_DIR` | `compose.yaml`、`deploy/compose.hub.yaml` | 中继配置目录 |
| `WB_BIND`、`WB_PORT`、`WB_ADMIN_PORT` | `compose.yaml` | 发布地址与端口，默认 `127.0.0.1`、`24443`、`19441` |
| `WB_DEVICE_DIR` | `deploy/compose.device.yaml` | 手工模式设备端的配置目录 |
| `WB_SUBNET` | `deploy/compose.subnet.yaml` | Docker 默认网段用尽时指定的私有网段 |

构建与测试用的变量见 [development.md](development.md)，发布用的见 [releasing.md](releasing.md)。

## 门户：hub.yaml

放在中继的 `bridge.yaml` 旁边，**文件存在即启用门户**。增加或移除它需要重启。`whale init -hub` 会生成一份待填的模板。规则与 `bridge.yaml` 相同：小于 1 MiB，一个 YAML 文档，出现未知键就拒绝加载。

```yaml
url: https://bridge.example.com
listen: 127.0.0.1:19480
relay: bridge.example.com:30643
database: postgres://whalebridge@127.0.0.1:5432/whalebridge?sslmode=disable
proxies: [127.0.0.1]
proxy_header: X-Real-IP
github:
  client_id: <GitHub OAuth App 的 Client ID>
admins: [<你的 GitHub 数字 ID>]
limits:
  devices: 5
  services: 8
  keys: 10
  streams: 32
  quota: 107374182400      # 每个账号每月 100 GiB，示例值
  rate: 0
tunnel:
  domain: t.example.net
```

### 键

| 键 | 默认 | 取值 | 说明 |
|---|---|---|---|
| `url` | 必填 | `https://域名`，不带路径 | 门户的访问地址，也是凭地址访问的前缀。只有回环地址可以用 `http` |
| `aliases` | 空 | 地址的列表，最多 8 个，写法和 `url` 一样 | 0.6.0 起。门户以前用过的地址，换域名时用。在这些地址上：以前登录的电脑照常被认可，并被告知现在的地址；人打开的页面转到 `url`；接口、凭地址访问的链接、下载和安装脚本原地回答。步骤见 [operations.md](operations.md#更换门户的域名) |
| `listen` | 必填 | 回环 IP 加端口 | 门户的 HTTP 监听，公网的 HTTPS 交给反向代理 |
| `relay` | 必填 | `host:port` | 设备要拨的中继地址。主机部分必须在中继证书里 |
| `database` | 空 | `postgres://用户@主机:端口/库名` | 空表示自带的 SQLite（`data/hub.db`）。**写口令会被拒绝**，口令放 `database.secret`。可带查询参数；没写时自动补 `connect_timeout=5` 和 `application_name=whalebridge` |
| `proxies` | 空 | IP 或 CIDR 的列表 | 哪些来源的 `proxy_header` 可信 |
| `proxy_header` | 空 | 请求头名称 | 反向代理写入真实来源 IP 的请求头 |
| `github.client_id` | 空 | 8 到 80 个字符 | GitHub OAuth App 的 Client ID。填了就必须有 `github.secret`；不填则无法登录 |
| `admins` | 空 | GitHub 数字 ID，或用户名 | 管理员 |
| `allow` | 空 | 同上 | 空表示任何 GitHub 账号都能用；非空时只有名单里的账号和管理员 |
| `block` | 空 | 同上 | 禁止的账号，优先于 `allow` 和 `admins` |
| `limits.devices` | 5 | 1 到 1000 | 每个账号的设备数 |
| `limits.services` | 8 | 1 到 64 | 每台设备的服务数 |
| `limits.keys` | 10 | 1 到 100 | 每个账号的 API 密钥数 |
| `limits.streams` | 32 | 1 到 4096 | 每个服务同时进行的流，含排队中的。访问端为同一个服务在中继上预先保持的连接（`whale connect` 的 `--pool`）合计也不超过这个数 |
| `limits.quota` | 0 | 不小于 0，字节 | 每个账号每个自然月（UTC）可以经过的字节数，上下行相加。0 不限 |
| `limits.rate` | 0 | 0，或不小于 4096，字节每秒 | 每条流每个方向的速率。0 表示用 `bridge.yaml` 的 `rate` |
| `limits.bridges` | — | — | 0.3 的键。没写 `devices` 时当作它 |
| `limits.access` | — | — | 0.3 的键。仍可以写，不起作用，记一条 `limit_unused` |
| `region` | 空 | 最多 32 个字符 | 显示用的地区说明 |
| `repo` | `https://github.com/Birditch/WhaleBridge` | `https` 地址 | 门户没有某个下载文件时，转到这里的发布页 |
| `tunnel.domain` | 空 | 小写域名，最长 190 | 网页服务的域名，`https://<名字>-<随机>.<域名>`。空时没有 `login`、`public`。不能是门户的域名或它的上级域名。它的解析、证书与反向代理要求见 [operations.md](operations.md#网页域名tunneldomain) |

名单的匹配：纯数字的条目只当作数字 ID，其余只当作用户名，不区分大小写。**管理员请写数字 ID**：用户名可以更改，让出来的名字谁都能注册。查法是打开 `https://api.github.com/users/<用户名>`，取返回里的 `id`。

`allow`、`block` 管的是能不能使用这个门户：一个账号被挡住的那一刻，名下设备的连接立即断开，效果与管理员停用它相同，登记保留，放行后自动恢复。

### 套餐、流量包与收款：billing

0.6.0 起才有，更早的门户见到这个键不肯启动。可以整节不写，门户就不卖任何东西，所有账号都按 `limits` 算。怎样定套餐、怎样接入支付平台、钱和东西怎样对上，见 [operations.md](operations.md#套餐流量包与收款)。

```yaml
billing:
  plans:
    - id: plus
      name: 进阶版
      note: 10 台设备，每月 200 GiB
      price: 9.90
      limits:
        devices: 10
        quota: 214748364800
  packs:
    - id: p50
      name: 50 GiB 流量包
      price: 5.00
      bytes: 53687091200
      days: 90
  epay:
    url: https://pay.example.com/
    pid: "1001"
    channels: [alipay, wxpay]
```

| 键 | 默认 | 取值 | 说明 |
|---|---|---|---|
| `billing.plans[].id`、`billing.packs[].id` | 必填 | 小写字母、数字、连字符，以字母或数字开头，最多 24 个 | 套餐和流量包合在一起不能重名。订单和账号上记的是它，卖出去之后不要改 |
| `….name` | 必填 | 最多 40 个字 | 网页上显示的名字 |
| `….note` | 空 | 最多 120 个字 | 网页上名字下面的一句说明 |
| `….price` | 必填 | 0.01 到 99999.99，最多两位小数 | 人民币元。套餐是每月的价钱，流量包是一次的价钱 |
| `billing.plans[].limits` | 必填，至少一项 | 同上面的 `limits`：`devices`、`services`、`keys`、`streams`、`quota`、`rate` | 持有这个套餐期间，这几项换成这里的数字，没写的跟着 `limits`。`quota: 0` 是不限流量 |
| `billing.packs[].bytes` | 必填 | 不小于 1048576（1 MiB），字节 | 这个流量包有多少流量 |
| `billing.packs[].days` | 必填 | 1 到 3650 | 买到之后有效多少天 |
| `billing.epay.url` | 空 | `https://` 地址 | 易支付平台的地址。只有本机调试用的替身可以是回环地址上的 `http`。`url` 和 `pid` 要么都写，要么都不写 |
| `billing.epay.pid` | 空 | 平台给的商户 ID | 写了就必须有 `epay.key` 和 `epay.pub` 两个文件，见[旁路文件](#旁路文件) |
| `billing.epay.channels` | `[alipay, wxpay]` | 小写字母开头的字母数字，2 到 16 个，不重复 | 让人选的支付方式，写平台给你开通的那几种 |

只写 `plans`、`packs` 而不写 `epay`：网页上看得到有哪些，但不能买，由管理员发给账号。

### 不安全的设置与提示

拒绝加载的（启动失败；运行中则沿用旧配置）：

| 情况 | 错误 |
|---|---|
| `url` 不是 https，也不是回环 | `hub.yaml url 必须是 https 地址，只有本机调试才可以用 http` |
| `aliases` 里有一项不是合法的门户地址，或者超过 8 个 | `hub.yaml aliases 请填写这个门户以前用过的地址，最多 8 个，写法和 url 一样，例如 https://old.example.com` |
| `aliases` 里有一项和 `url` 相同，或者重复 | `hub.yaml aliases 里的地址不能和 url 相同，也不能重复` |
| 管理端不是回环 | `admin 请使用 127.0.0.1:端口`（`bridge.yaml`） |
| `listen` 不是回环 | `hub.yaml listen 请使用 127.0.0.1:端口，公网的 HTTPS 交给反向代理` |
| `database` 里有口令 | `hub.yaml database 不要写口令，口令请放进同目录的 database.secret` |
| `limits` 超出范围 | `hub.yaml limits 需要 devices 1..1000、services 1..64、keys 1..100、streams 1..4096` |
| `quota`、`rate` 不对 | `hub.yaml limits 的 quota 是每个账号每月可以经过的字节数，rate 是每条连接每秒的字节数（至少 4096），0 表示不限` |
| `tunnel.domain` 与门户重叠 | `hub.yaml tunnel.domain 不能是门户自己的域名，也不能是它的上级域名：服务的页面要和门户分开` |
| 套餐或流量包的 `id` 不对或重名 | `hub.yaml billing 里每个套餐和流量包要有一个不重复的 id：小写字母、数字和连字符，最多 24 个` |
| 没有 `name`，或 `name`、`note` 太长 | `hub.yaml billing 的 <id> 请填写 name（最多 40 个字），note 最多 120 个字` |
| `price` 不对 | `hub.yaml billing 的 <id> 请填写 price：以元为单位，最多两位小数，例如 9.90` |
| 套餐的 `limits` 是空的或超出范围 | `hub.yaml billing 的套餐 <id> 请在 limits 里写它改变的额度：…` |
| 流量包的 `bytes`、`days` 不对 | `hub.yaml billing 的流量包 <id> 请填写 bytes（字节数，至少 1 MiB）和 days（有效天数，1..3650）` |
| `channels` 写法不对或重复 | `hub.yaml billing.epay.channels 请填写支付平台开通的支付方式，例如 alipay、wxpay` |
| `epay.url` 不是 https | `hub.yaml billing.epay.url 请填写支付平台的 https 地址，例如 https://pay.example.com/` |
| 写了 `epay` 而缺密钥文件 | `epay.key 请检查文件和读权限`（或 `epay.pub`） |
| 密钥文件的内容不是密钥，或没写 `pid` | `hub.yaml billing.epay：…（商户私钥放在同目录的 epay.key，平台公钥放在 epay.pub）`。报错里不带文件的内容 |

照常运行但会记事件的，启动时和内容变化时各记一次：

| 事件 | 级别 | 含义 |
|---|---|---|
| `admin_by_name` | warn | `admins` 里有按用户名写的条目 |
| `no_quota` | warn | 没有设 `quota`，而任何 GitHub 账号都能登录：`hub.yaml 没有设置 limits.quota，而任何 GitHub 账号都可以登录：每个账号能经过这台服务器的流量没有上限。按流量计费的主机请设一个每月额度` |
| `limit_unused` | info | 写了 `limits.access` |
| `accounts_barred` | warn | 名单变化后有账号被挡在外面，写明断开了几条线路 |
| `file_limit` | warn | 进程能打开的文件数低于 `2 × limit + queue + 256`，只在启动时查 |

### 旁路文件

口令和密钥不进 YAML，各放一个文件，权限 0600。口令的文件只含一行。

| 文件 | 何时需要 | 要求 |
|---|---|---|
| `github.secret` | 填了 `github.client_id` | Client secret，16 到 256 个字符，不含空白 |
| `database.secret` | 数据库需要口令 | 不存在或为空表示无口令 |
| `epay.key` | 写了 `billing.epay` | 易支付的**商户私钥**（RSA）。PEM 文件，或平台后台页面上那一长串 base64，都可以。可以有多行 |
| `epay.pub` | 写了 `billing.epay` | 易支付的**平台公钥**。同上 |

OAuth App 的回调地址填 `<url>/auth/github/callback`。门户换域名期间（`aliases` 里列着老地址时），App 里登记的是老地址还是新地址都登录得上，见 [operations.md](operations.md#更换门户的域名)。数据库驱动是 `lib/pq`。本项目只用 `sslmode=disable` 连过本机数据库，跨主机连接与其他取值没有验证过，请以驱动文档为准。

### 下载目录

`<配置目录>/downloads/` 是门户对外提供的程序文件。没有这个目录时，下载请求会被转到 `repo` 的发布页。

| 文件 | 用途 |
|---|---|
| `whalebridge-<系统>-<架构>` | 六个程序文件：`darwin`、`linux`、`windows` 与 `amd64`、`arm64` 的组合，Windows 的带 `.exe` |
| `SHA256SUMS` | 门户提供的安装脚本用它核对下载 |
| `SHA256SUMS.sig` | 可选。`SHA256SUMS` 的发布签名，给手工核对的人用，办法见 [releasing.md](releasing.md#一个-release-里有什么)。门户提供的安装脚本不核对它 |
| `RELEASE.json` | 版本清单：版本号与每个程序文件的 SHA-256、大小 |
| `RELEASE.json.sig` | 清单的 Ed25519 签名，须出自程序内置的发布公钥。**设备拿不到与清单配套的有效签名时不会自动更新**：目录里没有它时，请求按下面的规则转到发布页上同一个版本的签名，那一份只对发布的原样清单有效 |

- 门户每 5 秒看一次 `RELEASE.json`，把其中的版本当作自己提供的版本。
- 请求带 `?v=版本` 且与提供的版本不同时，应答 302 到 `<repo>/releases/download/v<版本>/<文件>`。
- 目录里缺某个文件时，应答 302 到发布页上**门户正在提供的那个版本**的同名文件，不是最新版本：最新的可能是另一个版本，它的文件和这里给出的 `SHA256SUMS`、清单对不上。
- 目录是空的（没有 `RELEASE.json`）时，不带版本的请求转到 `<repo>/releases/latest/download/<文件>`。发布页上带签名清单的版本会因此直接到达这个门户的设备，节奏不由门户决定。这条路径没有验证过。
- 文件须对容器用户（UID 65532）可读。[scripts/deploy-hub.sh](../scripts/deploy-hub.sh) 会整套替换这个目录并保留上一套。

### 数据目录

中继的数据目录是 `<配置目录>/data`。以 `-container` 运行时是 `/data`。它必须对进程可写。

| 文件 | 内容 | 丢失的后果 |
|---|---|---|
| `management.db` | 管理端的规则（SQLite） | 暂停与并发上限规则丢失 |
| `hub-ca.crt`、`hub-ca.key` | 登记 CA，两个文件都不存在时自动生成 | **所有设备的证书失效**，每台都要重新登录，见 [operations.md](operations.md#登记-ca) |
| `hub.db` | 没配 `database` 时的门户数据库（SQLite） | 账号、设备、服务全部丢失 |

### 来源地址：proxies 与 proxy_header

门户用来源 IP 做限流和审计。它怎样确定来源：

1. 连接的对端地址在 `proxies` 里，并且设置了 `proxy_header`：取该请求头里**最右边**的一个值。
2. 否则：就用连接的对端地址。

由此带来两种配置错误，后果相反：

| 错误 | 后果 |
|---|---|
| 门户在 nginx 后面，却没有配 `proxies` 和 `proxy_header` | 所有请求的来源都是 `127.0.0.1`。全站共用同一组限流额度，很快互相挤占；审计里的来源也没有意义 |
| `proxies` 写得太宽（例如整个内网段或 `0.0.0.0/0`），而这些地址能直接连到门户 | 客户端可以自己写这个请求头来伪造来源，绕过按 IP 的限流，并污染审计 |

与 [deploy/nginx-hub.conf](../deploy/nginx-hub.conf) 配套的写法是 `proxies: [127.0.0.1]` 与 `proxy_header: X-Real-IP`。模板里 nginx 用 `$remote_addr` 覆盖这个头，客户端自带的值不会传进来。门户前面还有一层代理或 CDN 时，要让 nginx 先把真实来源算对（例如用它的 realip 模块），再原样传给门户。

### 哪些改动不用重启

门户每 3 秒看一次文件。

| 改动 | 生效方式 |
|---|---|
| `admins`、`allow`、`block`、`limits`、`billing`、`region`、`repo`、`proxies`、`proxy_header`、`relay`、`aliases`、`tunnel.domain`、`github.client_id`、`github.secret`、`epay.key`、`epay.pub` | 3 秒内生效，不动数据面。只断开被名单新挡住的账号 |
| `url`、`listen`、`database`、`database.secret` | 需要重启。此前记错误 `hub.yaml 的 url、listen 或 database 变化，请重新启动`，沿用旧配置 |
| 增加或移除 `hub.yaml` | 需要重启 |

新的 `relay` 在设备下一次对账时送到。老地址已经不通的，设备十几秒后就会来问，不用等满 15 分钟。改 `tunnel.domain` 会让所有网页地址随之改变。

## 中继与手工模式：bridge.yaml

中继总要有它。手工模式的设备端、接入端也用它；用 `whale login` 登录的设备不用。

- 时长写成 Go 的写法，例如 `500ms`、`15s`、`12h`。
- 默认值在读文件之前就已填好，除身份、地址和路由外的键都可以省略。
- 私钥是不带口令的 PKCS#8 PEM，靠文件权限（0600）和磁盘加密保护。
- 改动前先在副本上运行 `whale check -config <文件>`，再原子替换。

### 身份与地址

| 键 | 默认 | 取值 | 说明 |
|---|---|---|---|
| `role` | 必填 | `relay`、`device`、`access` | 这个进程的职责 |
| `server` | 设备端、接入端必填 | 域名或 IP，加端口 | 要拨的中继。主机部分必须出现在中继证书里，没有跳过校验的选项。中继不得填写 |
| `listen` | 中继必填 | IP 加端口，不接受域名 | 中继监听地址。设备端、接入端不得填写 |
| `admin` | 中继必填 | 回环 IP 加端口 | 管理端地址。只能是回环 |
| `pins` | 无 | 身份名 → 指纹列表 | 仅中继。键是证书的名称（CN），值是一个或多个证书指纹：证书 DER 的 SHA-256，64 位小写十六进制。列表不得为空 |

### 路由

`routes` 是一个列表，1 到 64 项。带 `hub.yaml` 的中继可以一项都没有。门户登记的服务不写在这里。

| 键 | 用于 | 说明 |
|---|---|---|
| `routes[].name` | 全部 | 路由名，进程内唯一。格式 `^[a-z][a-z0-9_-]{0,39}$`。三端须一致 |
| `routes[].device` | 中继 | 提供服务的设备身份，须已在 `pins` 里 |
| `routes[].access` | 中继 | 1 到 128 个可以使用这条路由的接入身份，都须在 `pins` 里，不能包含 `device` 自己 |
| `routes[].target` | 设备端 | **唯一的固定目标**，`host:port`。优先写回环 IP；写域名时以这台设备的解析结果为准。**这里不限制范围**，写什么就连什么 |
| `routes[].local` | 接入端 | 本机监听地址，回环 IP 加端口，进程内唯一 |
| `routes[].proto` | 设备端、接入端 | 0.5.0 起。`tcp`（默认）或 `udp`。写 `udp` 时，设备端的 `target` 是一个 UDP 端口，接入端的 `local` 监听的也是 UDP。两端要写得一样。中继不认这个键，它不分辨路由里走的是什么 |

每个角色只能写属于自己的键。例如设备端的路由里出现 `local` 或 `device` 会被拒绝。

### 容量

| 键 | 默认 | 范围 | 说明 |
|---|---|---|---|
| `pool` | 8 | 1 到 `limit` | 每条路由的基础空闲通道数。中继：每条路由接纳的基础通道上限。设备端：保持的基础通道数。接入端：预热连接数，实际取 `min(pool, limit ÷ 路由数)` |
| `burst_pool` | 0 | 0 到 128 | 每条路由可临时增加的通道数，0 表示关闭。实际上限是 `min(burst_pool, max(0, (limit ÷ 路由数 − pool) ÷ 2))`。`init`、`issue` 为中继与设备端写 16；后台服务也用 16 |
| `burst_hold` | 45s | 1s 到 10m | 临时通道在最后一次占用后保留多久 |
| `limit` | 256 | 1 到 32768 | 中继：全部设备通道（空闲加承载中）的总数。设备端：本进程通道总数。接入端：本机同时处理的连接数。中继与设备端须满足 `路由数 × pool ≤ limit` |
| `queue` | 32 | 1 到 8192 | 中继：全局同时等待空闲通道的请求数。设备掉线超过 30 秒后，找它的请求不再排队，立即得到「不在线」 |
| `rate` | 536870912 | 4096 到 1099511627776 | 每条流每个方向的字节每秒上限（默认 512 MiB/s）。每一段各自限速，整条路径受最低的一段约束。突发不超过 100 毫秒的量，且不超过 256 KiB |

由这些键推出的其他上限（中继）：

| 上限 | 值 |
|---|---|
| 尚未认证的握手 | `min(limit + 2 × queue + 路由数, 8192)` |
| 已认证的访客（含排队） | `limit + queue` |
| 接入端预热连接 | `limit` |
| 同一来源尚未认证的握手 | 256。来源按 IPv4 地址或 IPv6 的 /64 计，回环、私有和链路本地地址不计 |
| 带门户时可登记的**服务**数 | `limit ÷ (2 × pool) − 配置里的路由数`：每个服务预留 `pool` 条空闲通道和同样多条在用通道。见[容量与限额](operations.md#容量与限额) |

`limit` 不是进程的文件描述符总数。监测连接、目标连接、管理端和数据库另外占用描述符。中继启动时会核对进程能打开的文件数，低于 `2 × limit + queue + 256` 就记一条 `file_limit` 警告事件：调高 `nofile`（Compose 的 `ulimits`、systemd 的 `LimitNOFILE`），或调低 `limit`。

### 时间

| 键 | 默认 | 范围 | 说明 |
|---|---|---|---|
| `dial` | 5s | 50ms 到 168h | 拨中继、拨固定目标的超时。中继等设备确认占用的期限是 `dial + pong` |
| `handshake` | 8s | 同上 | TLS 握手加首条消息的期限 |
| `wait` | 12s | 同上 | 中继：一次请求等到可用通道的总预算。接入端：从本地连接进来到中继放行的总预算 |
| `heartbeat` | 15s | 同上 | 中继对空闲通道和监测连接的心跳周期。0.3 的中继会把它告诉对端，设备端和接入端以中继的为准；自己的值只在连 0.2 中继时起作用 |
| `pong` | 6s | 同上 | 心跳应答的最后期限 |
| `idle` | 12h | 同上 | 一条流两个方向都没有数据时的回收时间。每一段各自计时，最短的一段生效 |
| `drain` | 20s | 同上 | 进程退出时等现有流自己结束的最长时间。后台服务用 3s |
| `retry_min` | 500ms | 100ms 到 `retry_max` | 设备端、接入端：重连节奏的基准。中继毫无应答（TCP 没有建立，或握手得到应答之前就被断开）时，断线的头 30 秒每次歇它的四分之一到二分之一，之后的 5 分钟里每次歇 `retry_min` 到 `2 × retry_min`，不退避（连本机都没有出去的尝试，这 5 分钟里一直歇四分之一到二分之一）；探测的那次拨号没有回音时，每隔 `retry_min` 的五分之四（不短于 200ms）再发起一次。中继应答过却没有成功时，第一次歇它的一半到全部 |
| `retry_max` | 5s | `retry_min` 到 168h | 最长间歇。中继应答过却没有接受，或者断线已满 5 分钟时，从 `2 × retry_min` 指数退避到它。它也是上面那段勤探测的上限。0.2.0 的默认是 30s |

节奏的完整说明见 [architecture.md](architecture.md#重连的节奏)。

某个角色用不到的键也要通过范围校验。

### 0.3 新增的键

| 键 | 默认 | 范围 | 用于 | 说明 |
|---|---|---|---|---|
| `keepalive` | 30s | 0，或 3s 到 10m | 全部 | 对端失联多久算断。空闲的连接：一半时间后首次探测，共探 3 次，间隔为预算的六分之一。有数据在途的流：Linux 上每 `max(keepalive ÷ 6, 1 秒)` 巡查一遍，数据一再重发仍无确认、并且静默满这个时间就断开（`stream_stranded`）；macOS 上由系统按同样的时限断开；Windows 沿用系统的重传上限。设备端的监测连接和接入端的在线连接探得更密：静默 `keepalive ÷ 15` 后开始，每 `keepalive ÷ 30` 一次（不低于 1 秒），连续 5 次没有回音就重建，默认合计 7 秒。0 表示沿用系统默认，巡查、复核和这种更密的探测也一并关闭。见 [architecture.md](architecture.md#失联的流怎样发现) |
| `selftest` | 1m | 0，或 5s 到 24h | 中继 | 让设备空拨一次固定目标的间隔，不发业务数据。近期有成功的流就跳过。0 表示关闭 |
| `allow_sleep` | false | 布尔 | 设备端 | macOS：允许电脑照常闲置睡眠。不写时程序阻止闲置睡眠，但用电池并且合上盖子、或电量不到 20% 时不拦。登录的设备在 `whale.yaml` 里有同名的键。写在其他角色里会被拒绝 |

### 0.5.0 新增的键

0.5.0 起才有。0.4.0 和更早的程序拒绝未知键，读不了写着它们的文件。

| 键 | 默认 | 可填 | 用于 | 说明 |
|---|---|---|---|---|
| `direct` | `auto` | `auto`、`off`；接入端还可以填 `only` | 全部 | 两端之间的数据能不能不经中继。`auto`：打得通就直连，打不通经中继。`off`：只经中继。写在中继上表示这台中继不安排直连，它也不再打开 UDP 端口，**中继上改这个键要重启**，不热更新；写在设备端或接入端只管这一端。`only`：接入端只走直连，直连建立之前本机的连接直接被关闭 |
| `routes[].proto` | `tcp` | `tcp`、`udp` | 设备端、接入端 | 见[路由](#路由) |

**中继的 UDP 端口。** 没有写 `direct: off` 的中继会在 `listen` 的同一个端口号上再打开一个 UDP 端口。两端各自往它发一个很小的数据报，它答复“我看到你从哪个地址来”，两端靠这个知道自己在公网上的地址。它不在这个端口上转发任何数据，答复不比收到的长，每秒答复的次数有上限。打不开这个端口（被占用、没有权限）时中继照常启动，日志里有一行 `reflect_unavailable`：这时只有同一个网络里的两端能直连。

**回滚提示。** 0.2.0 同样拒绝未知键，读不了含 0.3 那三个键的文件。程序自己生成配置时，值等于默认就不写出 `keepalive` 和 `selftest`，为的就是回滚后旧程序还能读。手工加上这些键之前，请先确认不再需要回滚到 0.2.0。

### 各角色用到的键

| 键 | 中继 | 设备端 | 接入端 |
|---|---|---|---|
| `role` | 必填 | 必填 | 必填 |
| `server` | 禁止 | 必填 | 必填 |
| `listen`、`admin` | 必填 | 禁止 | 禁止 |
| `pins` | 有配置路由时需要 | 禁止 | 禁止 |
| `routes[].device`、`routes[].access` | 使用 | 禁止 | 禁止 |
| `routes[].target` | 禁止 | 必填 | 禁止 |
| `routes[].local` | 禁止 | 禁止 | 必填 |
| `pool` | 使用 | 使用 | 使用 |
| `burst_pool`、`burst_hold` | 使用 | 使用 | 不用 |
| `limit` | 使用 | 使用 | 使用 |
| `queue` | 使用 | 不用 | 不用 |
| `rate`、`idle`、`drain`、`handshake`、`keepalive` | 使用 | 使用 | 使用 |
| `dial`、`pong` | 使用 | 使用 | 使用 |
| `wait` | 使用 | 不用 | 使用 |
| `heartbeat` | 使用，并通告给对端 | 以中继通告的为准。自己的值用于连 0.2 中继时，以及判断是否跳过一次目标探测 | 以中继通告的为准。预热连接的心跳取自己与中继两者中较短的 |
| `retry_min`、`retry_max` | 不用 | 使用 | 使用 |
| `selftest` | 使用 | 不用 | 不用 |
| `allow_sleep` | 禁止 | 使用 | 禁止 |
| `direct` | 使用 | 使用 | 使用，可以填 `only` |
| `routes[].proto` | 禁止 | 使用 | 使用 |

### 同目录的其他文件

进程只读 `bridge.yaml` 所在的目录。

| 文件 | 角色 | 内容 |
|---|---|---|
| `ca.crt` | 全部 | 信任根。设备端、接入端用它校验中继；中继用它校验手工模式的两端 |
| `identity.crt` | 全部 | 本机证书。加载时校验有效期、用途和信任链，**过期即加载失败** |
| `identity.key` | 全部 | 本机私钥，须与证书匹配 |
| `issuer.crt` | 设备端、接入端，可选 | 本机证书由另一个 CA 签发时，那个 CA 的证书。只用来解释本机证书，不用来信任中继 |
| `admin.token` | 中继 | 管理端口令。单行，32 到 256 个字符 |
| `hub.yaml` | 中继 | 存在即启用门户，见[上一节](#门户hubyaml) |
| `data/` | 中继 | 可写的数据目录，见[数据目录](#数据目录) |

设备端和接入端的证书名称必须符合路由名的格式。中继的证书须可用于服务器认证，其余的须可用于客户端认证。

### 示例

仓库的 [examples/](../examples) 里有三份只用于对照字段的示例，指纹是占位符，不能直接使用。真实的配置由 `whale init`、`whale issue` 生成。

```yaml
# 手工模式的中继
role: relay
listen: 0.0.0.0:24443
admin: 127.0.0.1:19441
pins:
  desk: ["<设备证书指纹，64 位小写十六进制>"]
  laptop: ["<接入端证书指纹>"]
routes:
  - name: orca
    device: desk
    access: [laptop]
burst_pool: 16
```

```yaml
# 手工模式的设备端
role: device
server: relay.example.com:24443
routes:
  - name: orca
    target: 127.0.0.1:6768
burst_pool: 16
```

```yaml
# 手工模式的接入端
role: access
server: relay.example.com:24443
routes:
  - name: orca
    local: 127.0.0.1:17681
```

## 手工模式的命令

<a id="运维命令"></a>

这些命令都接受 `-config <文件>`，默认是当前目录的 `bridge.yaml`。

| 命令 | 适用角色 | 作用 |
|---|---|---|
| `whale check` | 全部 | 校验结构、地址、时长、证书链和用途，不发起连接。带门户时另外打印门户地址、监听、GitHub 登录是否配置、数据库类型 |
| `whale run` | 全部 | 前台运行。`-container` 只用于专用 Docker 网络里的中继：它让管理端和门户监听所有地址，并要求进程确实在容器里 |
| `whale health` | 中继 | 用 `admin.token` 访问管理端的 `/health`，成功输出 `ok` |
| `whale diagnose` | 中继 | 输出管理端的 `/diagnose`（JSON）。不主动拨号，不改变状态 |
| `whale probe` | 设备端 | 逐条路由对固定目标做一次 TCP 连接 |
| `whale doctor` | 接入端 | 分四步定位到中继这条路上哪一段不通。最后一步让设备空拨一次固定目标，不发业务数据 |

`whale diagnose` 的输出：

| 字段 | 含义 |
|---|---|
| `Version` | 中继版本 |
| `ReloadFailed` | 最近一次热重载是否失败。为真表示磁盘上的配置有错，进程在用上一份 |
| `Expires` | 中继自身证书的到期时间 |
| `Limit` | `limit` 的值 |
| `Rules` | 管理端的规则 |
| `Routes` | **只包含 `bridge.yaml` 里配置的路由**，不包含门户里的服务。后者在控制台里看 |

`Routes` 里每一项的主要字段：

| 字段 | 含义 |
|---|---|
| `Online`、`Since` | 设备的监测连接是否在，上次变化的时间 |
| `Target`、`Checked` | 固定目标是否可达（`可达`、`不可达`、`未知`），采样时间 |
| `Ready` | 在线、有可用空闲通道、目标可达，且没有被暂停或到达并发上限 |
| `Spare`、`Extra`、`Unverified` | 可分配的空闲通道数、其中的临时通道数、等待复核的通道数 |
| `Active`、`Waiting`、`Warm` | 进行中的流、排队的请求、接入端的预热连接 |
| `Up`、`Down`、`Bytes`、`Streams` | 上行、下行、合计字节数，已确认的流数。按进程当前这份配置计，重启或重载后清零 |
| `RTTms`、`RTTminMs`、`Beat` | 中继到设备的心跳往返、最小值、最近一次应答时间 |
| `Handshakes`、`Resumed` | 已认证的连接数、其中复用 TLS 会话的次数 |
| `Failovers`、`Evictions`、`QueueTimeouts` | 确认前换通道的次数、顶替旧通道的次数、等不到通道的请求数 |
| `Reconnects`、`ReconnectReason`、`ReconnectAt` | 监测连接重建的次数与最近一次的原因、时间 |
| `LastOK`、`LastError`、`ErrorCode`、`ErrorAt` | 最近一次成功转发业务字节的时间；最近一次故障 |
| `Probe` | 最近一次端到端自检的结果、时间、耗时 |
| `Version`、`Platform` | 设备端的版本和系统。0.2 的对端为空 |
| `Expires` | 各身份最近一次连接时证书的到期时间 |

### 签发命令

| 命令 | 作用 |
|---|---|
| `whale init` | 生成一整套材料：离线 CA、一个中继、一个设备端、一个接入端。加 `-hub <门户地址>` 时改为生成带门户的中继：离线 CA、中继目录和待填的 `hub.yaml` |
| `whale issue` | 用离线 CA 为一个身份签发证书并生成它的目录，输出一行 `pins.<身份> = <指纹>` |

0.3 的 `whale join` 已经移除，运行它只会得到说明。

`whale init` 的参数与默认值：

| 参数 | 默认 | 含义 |
|---|---|---|
| `-dir` | `kit` | 输出目录，必须是新目录 |
| `-server` | `127.0.0.1:24443` | 两端要拨的中继地址，也写进中继证书 |
| `-listen` | `127.0.0.1:24443` | 中继监听地址 |
| `-admin` | `127.0.0.1:19441` | 管理端地址 |
| `-route` | `orca` | 路由名 |
| `-target` | 无 | 设备端的固定目标。不带 `-hub` 时必填 |
| `-local` | `127.0.0.1:17681` | 接入端的本机监听地址 |
| `-alt` | 无 | 中继证书额外包含的域名或 IP，逗号分隔 |
| `-hub` | 无 | 门户的访问地址。给了它就生成带门户的中继 |
| `-web` | `127.0.0.1:19480` | 门户监听的回环地址，配合 `-hub` |

`whale init` 的输出：

| 目录 | 内容 |
|---|---|
| `offline/` | `ca.crt`、`ca.key`。CA 十年有效。**私钥离线保管，不要放到任何在线机器上** |
| `relay/` | 中继的 `bridge.yaml`、证书、私钥、`admin.token`。带 `-hub` 时还有 `hub.yaml`，且 `limit` 为 16384、`queue` 为 2048、`routes` 为空（约可容纳 1024 个服务） |
| `device/`、`access/` | 设备端和接入端各自的目录。带 `-hub` 时没有这两个 |

`init` 生成的身份名是固定的：设备端 `japan`、接入端 `home`、中继 `relay`。它们只是标识符，想用别的名字就用 `issue` 另行签发。

`whale issue` 另有 `-ca <离线 CA 目录>`、`-id <身份名>`、`-role device|access|relay`。签出的证书一年有效。`-role relay` 只生成证书和私钥，不写 `bridge.yaml`。

## 热更新

每个长期运行的进程每 3 秒重新读一遍配置目录。

| 情况 | 结果 |
|---|---|
| 内容没有变化 | 什么都不做 |
| 新内容没通过校验 | 沿用上一份，日志提示一次。中继的 `ReloadFailed` 为真 |
| `role`、`admin`、`listen` 或接入端的 `local` 变了 | 视为错误，需要重启 |
| 增加或移除了 `hub.yaml` | 视为错误，需要重启 |
| 其余任何变化，包括证书、私钥、`admin.token`，甚至只是注释 | 换上新引擎，**立即断开全部连接和正在进行的流** |
| 只有 `hub.yaml` 及其旁路文件变了 | 门户策略即时生效，不动数据面 |

断开全部连接是有意为之：这样撤销一个指纹或一条路由才会立刻生效。因此中继上的配置变更请安排在低峰。

## 管理端与管理库

中继的管理端（`admin`）除了 `/health` 和 `/diagnose`，还有 `/metrics`、`/vitals`、一个网页和它的写接口 `/rule`。指标见 [operations.md](operations.md#指标)。

- 所有路径都要 HTTP Basic 认证：用户 `admin`，口令是 `admin.token` 的内容。
- 写操作另外要求 `POST`、`Content-Type: application/json`、请求头 `X-Whale-Admin: edit`，并且不是跨站请求。
- 规则存在 `<数据目录>/management.db`，只有三样：别名、暂停、并发上限。
- 规则的对象只能是 `bridge.yaml` 里的身份（`peer/<身份>`）和路由（`route/<路由>`）。并发上限只能设在路由上，且不超过 `limit`。
- **规则只能收紧，不能放宽。** 它不能增加目标、签发密钥或越过证书授权。
- 暂停会立即关闭相关连接。恢复后由对端自己重连。
- 编辑带版本号；别人先保存时返回 409，刷新后再改。
- 从 `bridge.yaml` 里移除的身份或路由，它的规则不再显示；同名的再加回来时旧规则重新生效。不要复用已经废弃的名字。
- 门户里的服务不归这里管，用 `whale service disable` 或门户的控制台暂停。

<a id="私有模式签发撤销与轮换"></a>

## 手工模式：签发、撤销与轮换

以下只适用于 `bridge.yaml` 里手工配置的路由。用 `whale login` 登录的设备由门户管理，证书自动续期。只有“中继证书”和“管理口令”两节对带门户的中继同样适用。

### 增加一台设备和一个接入端

在保管离线 CA 的机器上，为每个身份签发到一个新目录：

```sh
whale issue -ca kit/offline -dir desk-device -id desk -role device \
  -server relay.example.com:24443 -route lab -target 127.0.0.1:18081
whale issue -ca kit/offline -dir desk-access -id laptop -role access \
  -server relay.example.com:24443 -route lab -local 127.0.0.1:17682
```

1. 把两条输出的指纹分别加进中继的 `pins.desk` 和 `pins.laptop`。
2. 在中继的 `routes` 里增加 `{name: lab, device: desk, access: [laptop]}`。
3. 在副本上 `whale check`，通过后替换中继的 `bridge.yaml`。注意这会断开中继上现有的流。
4. 把两个新目录分别送到两台电脑。

同一台设备要提供多条路由时，沿用它的一个身份，在设备端配置里多写一条固定目标，在接入端多写一个本机地址，再在中继上分别授权。

### 紧急撤销

1. 在管理端暂停该身份，确认它的连接已断开。
2. 从 `pins` 和 `routes` 里移除它；不再使用的路由一并移除。
3. 不要留下空的指纹列表，那样配置通不过校验。只剩这一条路由时，保持暂停，签发替代身份后再改配置。

暂停只是应急。长期的撤销必须落实到 `bridge.yaml`。

### 正常轮换

1. 用同一个身份名、角色和目标签发到新目录。
2. 中继的 `pins` 里同时保留新旧两个指纹。
3. 把新证书和私钥送到那台电脑，确认它用新证书连上了。
4. 从 `pins` 里删除旧指纹。

管理端会显示每个身份最近一次连接时证书的到期时间。没连接的身份在它自己的机器上用 `whale check` 查看。

### 中继证书

```sh
whale issue -ca kit/offline -dir relay-new -id relay -role relay \
  -server relay.example.com:24443
```

- 用原来的 CA、同样的域名和端口重签，只替换 `identity.crt` 和 `identity.key`，其余文件保持不变。
- 两端靠 CA 和证书里的名称校验中继，没有单独钉住中继的指纹，所以换证书不需要改两端。
- 证书一年有效。**到期后中继不再接受任何握手**，请提前续签，见 [operations.md](operations.md#证书)。
- CA 私钥或中继私钥泄露时：停用服务，重新 `init` 一整套，逐端切换。

### 管理口令

生成一个 32 到 256 个字符的随机单行字符串，替换 `admin.token`（权限 0600）。3 秒内生效，同时会断开中继上现有的连接；浏览器里保存的旧口令随之失效。

## 凭据泄露后的处置

| 泄露的东西 | 对方能做什么 | 处置 |
|---|---|---|
| `link` 地址，或含有它的 Orca 链接 | 连到那个服务，之后还要过服务自己的认证 | `whale service address <服务> --renew`，或在控制台换地址：旧地址立即作废，经它进来的流断开 |
| 网页域名 | `login`：没有用，还要主人的账号。`public`：本来就是公开的 | 需要时同样可以换 |
| 设备的 `identity.key` 或整个状态目录 | 冒充那台设备：接收连进来的流，访问账号里允许它的私有服务，也能以它的名义新增服务 | `whale device revoke <设备>`（要 `WHALE_KEY`）或在控制台吊销，立即生效。再在那台电脑上 `whale login` |
| API 密钥 `wbk_…` | `enroll`：往你的账号里登记设备，登记后的设备能访问账号里没有名单的私有服务。`read`：读设备、服务和 `link` 地址，还有设备事件和流量，看不到来源 IP。`manage`：改名、暂停、收窄、移除、换地址、吊销设备。都不能放宽访问 | 在控制台删除密钥，立即失效。检查设备列表里有没有不认识的，移除它们。带 `read` 或 `manage` 的，把 `link` 地址都换一遍 |
| 门户会话 Cookie | 30 天内以你的身份操作控制台，打开你的 `login` 网页服务 | 在控制台退出登录，结束这一个会话，它换来的通行证一并失效。要结束全部会话，由管理员停用再恢复账号 |
| 登录用的 `wbt_…`、`wbd_…` | 10 分钟内替那一次批准登记一台设备 | 检查设备列表，移除不认识的 |
| `admin.token` | 能连到回环管理端的人可以看诊断、收紧规则 | 换一个，见[管理口令](#管理口令) |
| 中继的 `identity.key` | 再加上劫持线路，可以冒充中继 | 用离线 CA 重签并替换。旧证书到期前仍被设备信任，没有吊销机制；后果严重时重新 `init`，所有设备重新登录 |
| 离线 CA 私钥 | 签出被信任的中继证书，以及手工模式的身份 | 重新 `init` 一整套 |
| 登记 CA 私钥 `hub-ca.key` | 签出设备证书。中继与门户还要求公钥是登记过的那一把，单凭它连不上任何服务 | 影响有限。更换等于所有设备重新登录，见 [operations.md](operations.md#登记-ca) |
| `github.secret` | 配合用户的授权码，冒充你的门户向 GitHub 换取令牌 | 在 GitHub 上重置 Client secret，更新文件，3 秒内生效 |
| `database.secret` | 读写门户的全部数据 | 改数据库口令，更新文件，重启 |
| 发布签名私钥 | 再加上控制下载来源，可以向已安装的设备推送任意程序 | 按 [releasing.md](releasing.md#轮换) 轮换，通知用户升级 |

处理完之后核对操作记录，见 [operations.md](operations.md#审计日志)。记录保留 180 天。
