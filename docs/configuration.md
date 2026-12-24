# 配置参考

本文列出 WhaleBridge 鲸桥 0.3.0 读取的每一个配置键、文件和环境变量。默认值与范围取自 `config.go` 和 `hub.go`，以源码为准。

- 整体结构见 [architecture.md](architecture.md)，部署步骤见 [operations.md](operations.md)。
- 普通用户不需要读这份文档：`whale up` 会写好一切。它面向自建门户、自管中继和排查问题的人。

## 谁读哪个文件

| 场景 | 进程 | 读取 |
|---|---|---|
| 被连接的电脑（默认用法） | `whale daemon` | 状态目录里的 `bridge.yaml`、证书和 `join.json`，全部由 `whale up` 生成 |
| 门户服务器 | `whale run`，角色 `relay` | 配置目录里的 `bridge.yaml`、`hub.yaml` 及旁路文件 |
| 私有模式的中继 | `whale run`，角色 `relay` | 配置目录里的 `bridge.yaml`，没有 `hub.yaml` |
| 私有模式的设备端、接入端 | `whale run`，角色 `device` 或 `access` | 各自目录里的 `bridge.yaml` 与证书 |

通用规则：

- 每个文件须小于 1 MiB。YAML 只允许一个文档，**出现未知键即拒绝加载**。
- 时长写成 Go 的写法，例如 `500ms`、`15s`、`12h`。
- 默认值在读文件之前就已填好，所以除身份、地址和路由外的键都可以省略。
- 私钥是不带口令的 PKCS#8 PEM，靠文件权限（0600）和磁盘加密保护。
- 改动前先在副本上运行 `whale check -config <文件>`，再原子替换。

## bridge.yaml

### 身份与地址

| 键 | 默认 | 取值 | 说明 |
|---|---|---|---|
| `role` | 必填 | `relay`、`device`、`access` | 这个进程的职责 |
| `server` | 设备端、接入端必填 | 域名或 IP，加端口 | 要拨的中继。主机部分必须出现在中继证书里，没有跳过校验的选项。中继不得填写 |
| `listen` | 中继必填 | IP 加端口，不接受域名 | 中继监听地址。设备端、接入端不得填写 |
| `admin` | 中继必填 | 回环 IP 加端口 | 管理端地址。只能是回环 |
| `pins` | 无 | 身份名 → 指纹列表 | 仅中继。键是证书的名称（CN），值是一个或多个证书指纹：证书 DER 的 SHA-256，64 位小写十六进制。列表不得为空 |

### 路由

`routes` 是一个列表，1 到 64 项。带 `hub.yaml` 的中继可以一项都没有。

| 键 | 用于 | 说明 |
|---|---|---|
| `routes[].name` | 全部 | 路由名，进程内唯一。格式 `^[a-z][a-z0-9_-]{0,39}$`。三端须一致 |
| `routes[].device` | 中继 | 提供服务的设备身份，须已在 `pins` 里 |
| `routes[].access` | 中继 | 1 到 128 个可以使用这条路由的接入身份，都须在 `pins` 里，不能包含 `device` 自己 |
| `routes[].target` | 设备端 | **唯一的固定目标**，`host:port`。优先写回环 IP；写域名时以这台设备的解析结果为准 |
| `routes[].local` | 接入端 | 本机监听地址，回环 IP 加端口，进程内唯一 |

每个角色只能写属于自己的键。例如设备端的路由里出现 `local` 或 `device` 会被拒绝。

### 容量

| 键 | 默认 | 范围 | 说明 |
|---|---|---|---|
| `pool` | 8 | 1 到 `limit` | 每条路由的基础空闲通道数。中继：每条路由接纳的基础通道上限。设备端：保持的基础通道数。接入端：预热连接数，实际取 `min(pool, limit ÷ 路由数)` |
| `burst_pool` | 0 | 0 到 128 | 每条路由可临时增加的通道数，0 表示关闭。实际上限是 `min(burst_pool, max(0, (limit ÷ 路由数 − pool) ÷ 2))`。`init`、`issue`、`join` 和 `whale up` 为中继与设备端写 16 |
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
| 带门户时可登记的电脑数 | `limit ÷ (2 × pool) − 配置里的路由数`：每台电脑预留 `pool` 条空闲通道和同样多条在用通道。见[容量与限额](operations.md#容量与限额) |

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
| `drain` | 20s | 同上 | 进程退出时等现有流自己结束的最长时间。`whale up` 写 3s |
| `retry_min` | 500ms | 100ms 到 `retry_max` | 设备端、接入端：重连节奏的基准。中继毫无应答（TCP 没有建立，或握手得到应答之前就被断开）时，断线的头 30 秒每次歇它的四分之一到二分之一，之后的 5 分钟里每次歇 `retry_min` 到 `2 × retry_min`，不退避（连本机都没有出去的尝试，这 5 分钟里一直歇四分之一到二分之一）；探测的那次拨号没有回音时，每隔 `retry_min` 的五分之四（不短于 200ms）再发起一次。中继应答过却没有成功时，第一次歇它的一半到全部 |
| `retry_max` | 5s | `retry_min` 到 168h | 最长间歇。中继应答过却没有接受，或者断线已满 5 分钟时，从 `2 × retry_min` 指数退避到它。它也是上面那段勤探测的上限。0.2.0 的默认是 30s |

节奏的完整说明见[架构文档](architecture.md#重连的节奏)。

某个角色用不到的键也要通过范围校验。

### 0.3 新增的键

| 键 | 默认 | 范围 | 用于 | 说明 |
|---|---|---|---|---|
| `keepalive` | 30s | 0，或 3s 到 10m | 全部 | 对端失联多久算断。空闲的连接：一半时间后首次探测，共探 3 次，间隔为预算的六分之一。有数据在途的流：Linux 上每 `max(keepalive ÷ 6, 1 秒)` 巡查一遍，数据一再重发仍无确认、并且静默满这个时间就断开（`stream_stranded`）；macOS 上由系统按同样的时限断开；Windows 沿用系统的重传上限。设备端的监测连接和接入端的在线连接探得更密：静默 `keepalive ÷ 15` 后开始，每 `keepalive ÷ 30` 一次（不低于 1 秒），连续 5 次没有回音就重建，默认合计 7 秒。0 表示沿用系统默认，巡查、复核和这种更密的探测也一并关闭。见[架构文档](architecture.md#失联的流怎样发现) |
| `selftest` | 1m | 0，或 5s 到 24h | 中继 | 让设备空拨一次固定目标的间隔，不发业务数据。近期有成功的流就跳过。0 表示关闭 |
| `allow_sleep` | false | 布尔 | 设备端 | macOS：允许电脑照常闲置睡眠。写在其他角色里会被拒绝 |

**回滚提示。** 0.2.0 同样拒绝未知键，读不了含这三个键的文件。程序自己生成配置时，值等于默认就不写出 `keepalive` 和 `selftest`，为的就是回滚后旧程序还能读。手工加上这些键之前，请先确认不再需要回滚到 0.2.0。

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

### 同目录的其他文件

进程只读 `bridge.yaml` 所在的目录。

| 文件 | 角色 | 内容 |
|---|---|---|
| `ca.crt` | 全部 | 信任根。设备端、接入端用它校验中继；中继用它校验私有模式的两端 |
| `identity.crt` | 全部 | 本机证书。加载时校验有效期、用途和信任链，**过期即加载失败** |
| `identity.key` | 全部 | 本机私钥，须与证书匹配 |
| `issuer.crt` | 经门户登记的设备端、接入端 | 门户登记 CA 的证书。只用来解释本机证书，不用来信任中继 |
| `admin.token` | 中继 | 管理端口令。单行，32 到 256 个字符 |
| `hub.yaml` | 中继 | 存在即启用门户，见下一节 |
| `data/` | 中继 | 可写的数据目录，见[数据目录](#数据目录) |

设备端和接入端的证书名称必须符合路由名的格式。中继的证书须可用于服务器认证，其余的须可用于客户端认证。

### 示例

仓库的 [examples/](../examples) 里有三份只用于对照字段的示例，指纹是占位符，不能直接使用。真实的配置由 `whale init`、`whale issue`、`whale join` 或 `whale up` 生成。

```yaml
# 私有模式的中继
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
# 私有模式的设备端
role: device
server: relay.example.com:24443
routes:
  - name: orca
    target: 127.0.0.1:6768
burst_pool: 16
```

```yaml
# 私有模式的接入端
role: access
server: relay.example.com:24443
routes:
  - name: orca
    local: 127.0.0.1:17681
```

## hub.yaml

`hub.yaml` 放在中继的 `bridge.yaml` 旁边。**这个文件存在，门户就启用。** 增加或移除它需要重启进程。`whale init -hub <门户地址>` 会生成一份待填的模板。

### 键

| 键 | 默认 | 取值 | 说明 |
|---|---|---|---|
| `url` | 必填 | `https://域名`，不带路径 | 人们在浏览器里打开的地址，也是公开地址的前缀。只有回环地址可以用 `http`（本机调试） |
| `listen` | 必填 | 回环 IP 加端口 | 门户的 HTTP 监听。公网的 HTTPS 交给反向代理 |
| `relay` | 必填 | `host:port` | 设备端要拨的中继地址，会写进每台电脑的配置。主机部分必须在中继证书里 |
| `database` | 空 | `postgres://用户@主机:端口/库名` | 留空用自带的 SQLite（`data/hub.db`）。**不能写口令**，口令放 `database.secret`。可以带查询参数，例如 `?sslmode=disable` |
| `proxies` | 空 | IP 或 CIDR 的列表 | 哪些来源的 `proxy_header` 可信，见[来源地址](#来源地址proxies-与-proxy_header) |
| `proxy_header` | 空 | 请求头名称 | 反向代理写入真实来源 IP 的请求头，例如 `X-Real-IP` |
| `github.client_id` | 空 | 8 到 80 个字符 | GitHub OAuth App 的 Client ID。填了它，就必须有 `github.secret` 文件。不填则无法登录 |
| `admins` | 空 | GitHub 数字 ID；也接受用户名，但不建议 | 管理员：可以看全部电脑、用户和审计，可以停用账号。有按用户名写的条目时，启动和每次重新加载都会记一条 `admin_by_name` 警告事件 |
| `allow` | 空 | 同上 | 留空表示任何 GitHub 账号都可以使用。非空时只有名单里的账号和管理员可以使用，首页显示为邀请制 |
| `block` | 空 | 同上 | 禁止使用的账号。优先于 `allow` 和 `admins` |
| `limits.bridges` | 5 | 1 到 1000 | 每个账号最多几台电脑 |
| `limits.access` | 8 | 1 到 128 | 每台电脑最多几个接入端登记（私有模式经门户登记时） |
| `limits.keys` | 10 | 1 到 100 | 每个账号最多几个 API 密钥 |
| `limits.streams` | 32 | 1 到 4096 | 每台电脑同时进行的流数，含排队中的 |
| `region` | 空 | 最多 32 个字符 | 显示在首页的地区说明 |
| `repo` | `https://github.com/Birditch/WhaleBridge` | `https` 地址 | 项目地址。门户没有某个下载文件时，会把请求转到这里的发布页 |

三份名单的条目怎样匹配：

- 纯数字的条目只当作 GitHub 数字 ID。它不会匹配恰好叫这个数字的用户名。
- 其余条目只当作用户名，不区分大小写。
- 空条目谁也不匹配。

**管理员请一律写数字 ID。** GitHub 用户名可以更改，让出来的名字谁都能注册；按用户名写的管理员，就是今天拿着那个名字的人。数字 ID 不会变，打开 `https://api.github.com/users/<用户名>`，返回里的 `id` 就是它。`allow` 与 `block` 同理。

`allow` 与 `block` 管的是“能不能使用这个门户”，不只是能不能登录。一个账号被名单挡在外面时，效果与在面板里停用它相同：名下电脑的连接立即断开，中继不再接纳它们，公开地址回答“已暂停使用”（403），登录、登记和电脑自证都被拒绝。登记保留；名单重新放行后电脑自己连回，地址不变。名单变化时容器日志里有一条 `accounts_barred` 事件。把一个公开的门户改成邀请制（给 `allow` 填上内容）会因此断开所有不在名单里的账号，动手之前请先想清楚。详见 [operations.md](operations.md#滥用处置)。

### 旁路文件

口令不进 YAML，各放一个只含一行的文件，权限 0600。

| 文件 | 何时需要 | 要求 |
|---|---|---|
| `github.secret` | 填了 `github.client_id` | GitHub OAuth App 的 Client secret。16 到 256 个字符，不含空白 |
| `database.secret` | `database` 指向的库需要口令 | 数据库口令。文件不存在或为空表示无口令 |

GitHub OAuth App 的回调地址填 `<url>/auth/github/callback`。

连接数据库时，门户会自动补上 `connect_timeout=5` 和 `application_name=whalebridge`（你已经写了就不覆盖）。数据库驱动是 `lib/pq`。它对 `sslmode` 的默认处理请以驱动文档为准；本项目只在测试编排里用过 `sslmode=disable` 连本机数据库，其余取值未在本项目验证。

### 下载目录

`<配置目录>/downloads/` 是门户对外提供的程序文件。没有这个目录时，下载请求会被转到 `repo` 的发布页。

| 文件 | 用途 |
|---|---|
| `whalebridge-<系统>-<架构>` | 六个程序文件：`darwin`、`linux`、`windows` 与 `amd64`、`arm64` 的组合，Windows 的带 `.exe` |
| `SHA256SUMS` | 安装脚本用它核对下载 |
| `RELEASE.json` | 版本清单：版本号与每个程序文件的 SHA-256、大小 |
| `RELEASE.json.sig` | 清单的 Ed25519 签名，须出自程序内置的发布公钥。**目录里的清单没有配套的签名时，已安装的程序不会自动更新** |

- 门户每 5 秒看一次 `RELEASE.json`，把其中的版本当作自己提供的版本。
- 请求带 `?v=版本` 且与提供的版本不同，或文件不存在时，应答 302 到 `<repo>/releases/download/v<版本>/<文件>`；不带版本则到 `<repo>/releases/latest/download/<文件>`。
- 目录是空的时候，所有请求都按上一条转到 `repo` 的发布页。从 0.3.0 起，发布页上的每个版本都带有签好名的清单，所以这样的门户上的电脑会跟着发布页的最新版本安装和更新，节奏不由门户决定。0.3.0 还没有发布，这条路径没有验证过。
- 文件须对容器用户（UID 65532）可读。[scripts/deploy-hub.sh](../scripts/deploy-hub.sh) 会整套替换这个目录并保留上一套。

### 数据目录

中继的数据目录是 `<配置目录>/data`。以 `-container` 运行时是 `/data`。它必须对进程可写。

| 文件 | 内容 | 丢失的后果 |
|---|---|---|
| `management.db` | 本机控制台的规则（SQLite） | 暂停与并发上限规则丢失 |
| `hub-ca.crt`、`hub-ca.key` | 登记 CA，两个文件都不存在时自动生成 | **所有已登记电脑的证书失效**，每台都要重新 `whale up` |
| `hub.db` | 没配 `database` 时的门户数据库（SQLite） | 账号、电脑、登记全部丢失 |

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

| 改动 | 生效方式 |
|---|---|
| `admins`、`allow`、`block`、`limits`、`region`、`repo`、`proxies`、`proxy_header`、`relay`、`github.client_id`、`github.secret` | 3 秒内自动生效。除了被 `allow`、`block` 新挡在外面的账号，不影响已有连接 |
| `url`、`listen`、`database`、`database.secret` | 需要重启。重启前进程会报配置错误并沿用旧配置 |
| 增加或移除 `hub.yaml` | 需要重启 |

`hub.yaml` 的摘要与 `bridge.yaml` 分开计算，所以改门户策略不会重建数据面。

## whale up 写在本机的文件

### 状态目录

| 系统 | 位置 |
|---|---|
| macOS | `~/Library/Application Support/WhaleBridge/` |
| Linux | `$XDG_DATA_HOME/whalebridge/`，未设置时为 `~/.local/share/whalebridge/` |
| Windows | `%LocalAppData%\WhaleBridge\` |
| 任何系统 | 设了 `WHALE_HOME` 就用它 |

目录权限 0700，文件 0600。登记时先写进一个临时目录，校验通过后一次改名就位，不会留下半份配置。

| 文件 | 内容 |
|---|---|
| `bridge.yaml` | 设备端配置，见下 |
| `identity.key` | 本机生成的 Ed25519 私钥。从不离开这台电脑 |
| `identity.crt` | 门户签发的证书，一年有效，自动续期 |
| `ca.crt` | 用来校验中继的信任根 |
| `issuer.crt` | 门户登记 CA 的证书 |
| `join.json` | 登记记录，见下 |
| `daemon.lock` | 单实例锁。`whale daemon` 运行期间占着它，后启动的那个等它释放。文件本身没有内容，不用删除 |
| `update.json` | 更新的记录：正在试用的版本、它从哪个版本来、启动过几次，以及被跳过的版本 |
| `no-service` | 你对后台服务的选择：`manual` 表示用 `--no-service` 登记，`stopped` 表示用 `whale down` 停掉。`whale up` 会重写它 |
| `.<文件名>.whale-*` | 原子写入时的临时文件，正常情况下不会留下。早期版本写成 `*.new`，也认得 |

登记做到一半被打断时，旁边可能留下 `<状态目录>.tmp-<8 位十六进制>`。常驻进程启动时清理这些 10 分钟以上的残留。

卸载和自清理只删除上表列出的文件名。目录里若有别的文件，程序不会动它们，也不会删除目录。

### 生成的 bridge.yaml

```yaml
role: device
server: <门户给出的中继地址>
routes:
  - name: <门户分配的电脑编号，b- 开头>
    target: 127.0.0.1:6768
pool: 8
burst_pool: 16
burst_hold: 45s
limit: 256
queue: 32
rate: 536870912
dial: 5s
handshake: 8s
wait: 12s
heartbeat: 15s
pong: 6s
idle: 12h0m0s
drain: 3s
retry_min: 500ms
retry_max: 5s
```

- `pool` 取 8 与门户给出的值中较小的一个。
- `target` 默认是 Orca 的 `127.0.0.1:6768`，用 `whale up --target host:port` 修改。常驻进程 3 秒内自动载入，载入时会断开正在进行的流。
- `whale up --allow-sleep` 会多写一行 `allow_sleep: true`，`whale up --allow-sleep=false` 去掉它。登记以后随时可以改，生效方式同上。
- 不建议手工编辑这个文件。写坏了，常驻进程会沿用上一份并在日志里提示。

### join.json

| 字段 | 含义 |
|---|---|
| `hub` | 登记所在的门户地址 |
| `bridge` | 电脑编号（`b-…`） |
| `name` | 电脑在列表里的名字 |
| `identity` | 登记编号（`h-…`），也是证书的名称 |
| `role` | 固定为 `device` |
| `at` | 登记时间 |
| `update` | 值为 `off` 时不自动更新。由 `whale update --auto off` 写入 |

### 后台服务与日志

| 系统 | 服务文件 | 日志 |
|---|---|---|
| macOS | `~/Library/LaunchAgents/net.birditch.whalebridge.plist`（LaunchAgent，标签 `net.birditch.whalebridge`） | `~/Library/Logs/WhaleBridge/whale.log`，超过 4 MiB 时把末尾 512 KiB 存为 `whale.log.1` 并清空原文件 |
| Linux | `$XDG_CONFIG_HOME/systemd/user/whalebridge.service`（用户服务）。没有设置这个变量，或者 systemd 不读那里时，是 `~/.config/systemd/user/` | `journalctl --user -u whalebridge.service` |
| Windows | 无。需自行让 `whale daemon` 保持运行 | 标准输出 |

- 状态目录不是默认位置时（设了 `WHALE_HOME`），macOS 的日志在 `<状态目录>/logs/whale.log`。
- 服务文件里总是写明 `WHALE_HOME=<状态目录>`，所以服务和装它的那条命令用的一定是同一份登记，与登录会话的环境变量无关。
- 服务运行的命令是 `<程序路径> daemon`。Homebrew 安装的程序通过 `opt` 链接引用。
- Linux 上要让服务在退出登录后继续运行，需执行一次 `sudo loginctl enable-linger <用户名>`，`whale up` 会给出提示。
- 以上服务文件由程序生成。它们在真实 launchd 与 systemd 上的行为尚未做过完整验证。

- 更新换下来的旧程序留在程序的同一个目录里，名字是 `.whale-previous`，新版本连上中继后删除。Windows 上是 `<程序名>.old`；换回旧版本时，没有成功的那个改名为 `<程序名>.failed`。

### 安装脚本改动的文件

| 内容 | 位置 |
|---|---|
| 程序 | `~/.local/bin/whale`，或 `WHALE_BIN` 指定的目录 |
| PATH | 仅当装在默认目录且它不在 `PATH` 里时，往 shell 配置文件追加一个带标记的块。zsh 是 `~/.zshrc`（或 `$ZDOTDIR/.zshrc`），bash 在 macOS 是 `~/.bash_profile`、`~/.bash_login`、`~/.profile` 中第一个已有的，都没有时新建 `~/.bash_profile`；在 Linux 是 `~/.bashrc` |

标记块以 `# >>> whale (WhaleBridge) >>>` 开始，以 `# <<< whale (WhaleBridge) <<<` 结束。`whale uninstall` 会把它去掉，文件的其余部分不动。

## 环境变量

### 运行时

| 变量 | 读它的命令 | 作用 |
|---|---|---|
| `WHALE_KEY` | `whale up`、`whale join` | API 密钥（`wbk_…`，需要 `enroll` 权限）。`up` 有它就跳过浏览器登录；`join` 必须有它。不要写在命令行参数里 |
| `WHALE_HUB` | `whale up`、`whale update` | 门户地址。优先级低于 `--hub`，高于内置的 `https://bridge.birditch.net` |
| `WHALE_HOME` | 全部客户端命令 | 状态目录的位置 |
| `WHALE_ORCA` | `whale pair` | Orca 命令行程序的路径。不设时 macOS 找 `orca`，Linux 找 `orca-ide` |
| `WHALE_NO_BROWSER` | `whale up` | 非空时不尝试打开浏览器，只打印地址 |
| `WHALE_POLL_MS` | `whale up` | 轮询间隔的毫秒数。仅供测试 |

程序还会读这些系统变量：`SSH_CONNECTION`（macOS 上有它就不开浏览器）、`DISPLAY` 与 `WAYLAND_DISPLAY`（Linux 上都没有就不开浏览器）、`XDG_DATA_HOME`、`XDG_CONFIG_HOME`、`LocalAppData`、`ZDOTDIR`、`USER`。

### 安装脚本

| 变量 | 作用 |
|---|---|
| `WHALE_BIN` | 安装目录，默认 `~/.local/bin` |
| `WHALE_NO_PATH` | 非空时不改动 shell 配置文件 |

### 构建与发布

| 变量 | 读它的脚本 | 作用 |
|---|---|---|
| `VERSION` | `scripts/build.sh` | 覆盖程序里的版本号，格式 `主.次.修订` |
| `REVISION` | `scripts/build.sh` | 源码修订标识。不设时取 `git rev-parse --short=12 HEAD`，有未提交改动时加 `-dirty`。**从导出的源码树构建时必须显式给出** |
| `DIST` | `scripts/build.sh` | 输出目录，默认 `dist` |
| `SOURCE_DATE_EPOCH` | `scripts/release.sh` | 归档里的时间戳，用于可复现构建 |

### 部署

| 变量 | 用在哪 | 作用 |
|---|---|---|
| `WB_HOME` | `scripts/deploy-hub.sh` | 门户的部署目录，默认 `/opt/whalebridge` |
| `WB_IMAGE` | 各 Compose 文件 | 镜像标签 |
| `WB_RELAY_DIR` | `compose.yaml`、`deploy/compose.hub.yaml` | 中继配置目录 |
| `WB_BIND`、`WB_PORT`、`WB_ADMIN_PORT` | `compose.yaml` | 私有中继的发布地址与端口，默认 `127.0.0.1`、`24443`、`19441` |
| `WB_DEVICE_DIR` | `deploy/compose.device.yaml` | 设备端配置目录 |
| `WB_SUBNET` | `deploy/compose.subnet.yaml` | Docker 默认网段用尽时指定的私有网段 |

### 测试

| 变量 | 作用 |
|---|---|
| `WHALEBRIDGE_TEST_POSTGRES`、`WHALEBRIDGE_TEST_POSTGRES_PASSWORD` | 让门户的测试连一个 PostgreSQL。只能指向测试库 |
| `WBTEST_PG_PORT` | `scripts/compose.test-postgres.yaml` 发布的端口 |

## 命令参考

### 日常命令

| 命令 | 参数 | 作用 |
|---|---|---|
| `whale up` | `--name`、`--replace`、`--target`、`--hub`、`--no-service`、`--allow-sleep`、`--json` | 登录并登记这台电脑，安装后台服务，等它连上（最多 20 秒）。已登记时确保服务在运行；证书剩余不足 7 天或已经过期时先续期；登记已失效时重新登记 |
| `whale pair` | `--mobile`；`--` 之后的参数原样交给 Orca | 向门户查询公开地址，再运行 `orca pair --address <公开地址>` 生成访问链接。已登记的电脑不改动后台服务，未登记的先走一遍 `up` |
| `whale status` | `--json` | 显示状态、地址、后台服务、日志位置、流量、睡眠（macOS）、证书和可用的更新 |
| `whale down` | 无 | 停止后台服务并取消自启，保留登记。服务没有停掉，或者还有手动运行的 `whale daemon` 时，退出码非 0 |
| `whale update` | `--check`、`--auto on\|off` | 检查、预检并安装新版本；开关自动更新。会重试被自动更新跳过的版本 |
| `whale uninstall` | `--yes` | 向门户注销，移除服务、登记、日志、PATH 设置和程序。有没完成的部分时，退出码非 0 |
| `whale version` | 无 | 输出 `WhaleBridge <版本> (<修订>) <系统> <架构> <Go 版本>` |
| `whale daemon` | 无 | 后台服务运行的命令。`--no-service` 登记后需自行保持它运行。同一份登记只有一个在工作 |
| `whale daemon --check` | — | 更新时由旧版本用来预检新版本，平时不用运行。只读，最后一行输出 `whale-check: ok`，或 `whale-check: state`、`relay`、`hub <原因>`。每个版本都要保留它，见[发布说明](../RELEASE.md) |

`whale up` 的参数：

| 参数 | 含义 |
|---|---|
| `--name` | 电脑在列表里的名字，默认取电脑名。1 到 48 个字符，不能含换行、不可见或改变文字方向的字符。不带它时，名字被另一台电脑占着就自动改成「名字-2」；带了它，重名时会要求你换名或加 `--replace` |
| `--replace` | 接管账号里同名的那台电脑：原来的登记立即失效，地址不变。在浏览器里批准时需要勾选「这是我自己的电脑，让它沿用这个地址」 |
| `--target` | Orca 在这台电脑上的地址，默认 `127.0.0.1:6768` |
| `--hub` | 门户地址，默认 `https://bridge.birditch.net` |
| `--no-service` | 只登记，不安装后台服务 |
| `--allow-sleep` | macOS：接着电源时也允许闲置睡眠。`--allow-sleep=false` 改回来。已登记的电脑也能改，进行中的连接会重连一次 |
| `--json` | 结果以 JSON 输出到标准输出，提示信息改走标准错误 |

`--name` 和 `--replace` 只在登记时起作用。对已登记的电脑使用时，会提示这次没有用到。

`whale status --json` 的字段：

| 字段 | 含义 |
|---|---|
| `version` | 程序版本 |
| `enrolled` | 是否已登记 |
| `name`、`account`、`hub`、`address` | 电脑名、所属账号、门户、公开地址 |
| `state` | 门户看到的状态：`ready`、`device_offline`、`target_down`、`no_slots`、`paused` |
| `online` | 是否连上了中继 |
| `orca` | 固定目标是否可达：`reachable`、`unreachable`、`unknown` |
| `target` | 本机转发到的地址 |
| `service.installed`、`service.running`、`service.pid` | 后台服务的状态 |
| `service.disabled` | macOS：在系统设置里被关掉，登录后不会自动启动 |
| `service.byHand` | 有一个手动运行的 `whale daemon` 在工作 |
| `certificate`、`certificateExpired` | 证书到期日；已经过期时后者为 `true` |
| `offered` | 门户当前提供的版本 |
| `skipped` | 在这台电脑上没有通过检查、不再自动安装的版本 |
| `autoUpdate` | 是否自动更新 |
| `managed` | 由 Homebrew 管理时为 `homebrew` |
| `problem` | 无法从门户取得状态时的原因，一句话 |
| `reason` | 同一原因的代码：`unreachable`、`machine_removed`、`account_disabled`、`unverified`、`clock`、`rate_limited`、`busy`、`unavailable`、`error` |
| `awake` | 仅 macOS：`mains`（接电源时不闲置睡眠，有连接时用电池也保持唤醒）或 `never`（允许闲置睡眠） |

`version`、`enrolled`、`online`、`service`、`autoUpdate` 总是出现，其余字段没有值时省略。

### 运维命令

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
| `Rules` | 本机控制台的规则 |
| `Routes` | **只包含 `bridge.yaml` 里配置的路由**，不包含经门户登记的电脑。后者在门户面板里看 |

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
| `whale init` | 生成一整套私有模式的材料：离线 CA、一个中继、一个设备端、一个接入端。加 `-hub <门户地址>` 时改为生成带门户的中继：离线 CA、中继目录和待填的 `hub.yaml` |
| `whale issue` | 用离线 CA 为一个身份签发证书并生成它的目录。输出一行 `pins.<身份> = <指纹>` |
| `whale join` | 用 API 密钥在门户登记一台私有模式的设备端或接入端 |

`whale init` 的参数与默认值：

| 参数 | 默认 | 含义 |
|---|---|---|
| `-dir` | `kit` | 输出目录，必须是新目录 |
| `-server` | `127.0.0.1:24443` | 两端要拨的中继地址，也写进中继证书 |
| `-listen` | `127.0.0.1:24443` | 中继监听地址 |
| `-admin` | `127.0.0.1:19441` | 管理端地址 |
| `-route` | `orca` | 路由名 |
| `-target` | 无 | 设备端的固定目标。私有模式必填 |
| `-local` | `127.0.0.1:17681` | 接入端的本机监听地址 |
| `-alt` | 无 | 中继证书额外包含的域名或 IP，逗号分隔 |
| `-hub` | 无 | 门户的访问地址。给了它就生成带门户的中继 |
| `-web` | `127.0.0.1:19480` | 门户监听的回环地址，配合 `-hub` |

`whale init` 的输出：

| 目录 | 内容 |
|---|---|
| `offline/` | `ca.crt`、`ca.key`。CA 十年有效。**私钥离线保管，不要放到任何在线机器上** |
| `relay/` | 中继的 `bridge.yaml`、证书、私钥、`admin.token`。带 `-hub` 时还有 `hub.yaml`，且 `limit` 为 16384、`queue` 为 2048、`routes` 为空（约可容纳 1024 台电脑） |
| `device/`、`access/` | 设备端和接入端各自的目录。带 `-hub` 时没有这两个 |

`init` 生成的身份名是固定的：设备端 `japan`、接入端 `home`、中继 `relay`。它们只是标识符，想用别的名字就用 `issue` 另行签发。

`whale issue` 另有 `-ca <离线 CA 目录>`、`-id <身份名>`、`-role device|access|relay`。签出的证书一年有效。`-role relay` 只生成证书和私钥，不写 `bridge.yaml`。

`whale join` 的参数：

| 参数 | 默认 | 含义 |
|---|---|---|
| `-hub` | 必填 | 门户地址 |
| `-bridge` | 必填 | 隧道名称，没有会自动创建 |
| `-role` | 必填 | `device` 或 `access` |
| `-target` | 无 | 设备端：本机要接出去的固定服务 |
| `-local` | `127.0.0.1:17681` | 接入端：本机监听地址 |
| `-dir` | `~/.config/whalebridge/<角色>` | 配置目录，必须不存在。Windows 上是用户配置目录下的 `WhaleBridge\<角色>` |
| `-label` | 主机名 | 面板里显示的名字 |
| `-replace` | 关 | 替换隧道上已有的设备端，或同名的接入端 |

`join` 得到的是一个普通的配置目录，用 `whale run -config <目录>/bridge.yaml` 启动。它不安装后台服务，证书也不会自动续期。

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

## 本机控制台与管理库

中继的管理端（`admin`）除了 `/health` 和 `/diagnose`，还有一个本机控制台页面和它的写接口 `/rule`。

- 所有路径都要 HTTP Basic 认证：用户 `admin`，口令是 `admin.token` 的内容。
- 写操作另外要求 `POST`、`Content-Type: application/json`、请求头 `X-Whale-Admin: edit`，并且不是跨站请求。
- 规则存在 `<数据目录>/management.db`，只有三样：别名、暂停、并发上限。
- 规则的对象只能是 `bridge.yaml` 里的身份（`peer/<身份>`）和路由（`route/<路由>`）。并发上限只能设在路由上，且不超过 `limit`。
- **规则只能收紧，不能放宽。** 它不能增加目标、签发密钥或越过证书授权。
- 暂停会立即关闭相关连接。恢复后由对端自己重连。
- 编辑带版本号；别人先保存时返回 409，刷新后再改。
- 从 `bridge.yaml` 里移除的身份或路由，它的规则不再显示；同名的再加回来时旧规则重新生效。不要复用已经废弃的名字。
- 经门户登记的电脑不归这里管，它们的暂停在门户面板里操作。

## 私有模式：签发、撤销与轮换

以下只适用于 `bridge.yaml` 里手工配置的路由。经门户登记的电脑由门户管理，证书自动续期。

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

1. 在本机控制台暂停该身份，确认它的连接已断开。
2. 从 `pins` 和 `routes` 里移除它；不再使用的路由一并移除。
3. 不要留下空的指纹列表，那样配置通不过校验。只剩这一条路由时，保持暂停，签发替代身份后再改配置。

暂停只是应急。长期的撤销必须落实到 `bridge.yaml`。

### 正常轮换

1. 用同一个身份名、角色和目标签发到新目录。
2. 中继的 `pins` 里同时保留新旧两个指纹。
3. 把新证书和私钥送到那台电脑，确认它用新证书连上了。
4. 从 `pins` 里删除旧指纹。

控制台会显示每个身份最近一次连接时证书的到期时间。没连接的身份在它自己的机器上用 `whale check` 查看。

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

怀疑某样东西泄露时，按这张表处理。每一行的做法都以代码的行为为准。

| 泄露的东西 | 对方能做什么 | 处置 |
|---|---|---|
| 公开地址，或含有它的 Orca 链接、二维码 | 连到那台电脑上的 Orca，之后还要过 Orca 自己的认证 | 主人在面板里「更换地址」：旧地址立即回答 404，经它进来的流立即断开。再在被连接的电脑上运行 `whale pair`，逐台设备重新配对。Orca 一侧的凭据按 Orca 自己的办法处理 |
| API 密钥 `wbk_…` | 有 `enroll` 权限：往你的账号里登记电脑，或带 `replace` 接管同名的电脑，那个地址随之指向对方的机器。有 `read` 权限：读电脑列表和每台电脑的公开地址 | 在面板里删除这把密钥，立即失效。检查电脑列表里有没有不认识的条目。密钥带 `read` 权限的，把每台电脑的地址都更换一遍 |
| 被连接电脑的 `identity.key`（状态目录被复制走） | 冒充那台电脑，接收连进来的流 | 主人在面板里「吊销登记」，那把密钥立即失效。再在那台电脑上运行 `whale up`，批准时勾选沿用原地址 |
| 网页会话 Cookie | 在 30 天有效期内以你的身份操作面板 | 在面板里退出登录，结束的是当前这一个会话。要结束一个账号的全部会话，只能由管理员停用再恢复这个账号 |
| ticket `wbt_…`、轮询秘密 `wbd_…` | 10 分钟内替那一次批准登记一台电脑，落在批准时显示的那个位置 | 它们只在内存里，10 分钟过期。检查电脑列表，吊销或移除不认识的条目 |
| `admin.token` | 能连到回环管理端的人可以看诊断、收紧规则 | 换一个新的，见[管理口令](#管理口令) |
| 中继的 `identity.key` | 再加上劫持线路，可以冒充中继 | 用离线 CA 重签中继证书并替换。旧证书到期前仍被两端信任，没有吊销机制；后果严重时重新 `init` 一整套 |
| 离线 CA 私钥 | 签出两端都信任的中继证书，以及私有模式的身份 | 重新 `init` 一整套，逐端切换 |
| 登记 CA 私钥 `data/hub-ca.key` | 能签出设备证书。但中继还要求证书的密钥是门户登记过的，所以单凭它连不上任何一条隧道 | 影响有限。更换它意味着每台电脑重新登记，见 [operations.md](operations.md#登记-ca) |
| `github.secret` | 配合用户的授权码，冒充你的门户向 GitHub 换取令牌 | 在 GitHub 上重置 Client secret，更新文件，3 秒内生效 |
| `database.secret` | 读写门户的全部数据 | 改数据库口令，更新文件，重启容器 |
| 发布签名私钥 | 再加上控制下载来源，可以向已安装的电脑推送任意程序 | 按 [operations.md](operations.md#发布签名密钥) 的流程轮换，把 GitHub 上的机密 `RELEASE_SIGNING_KEY` 换成新私钥，并通知用户升级 |

处理完之后，到审计记录里核对那段时间发生过什么，见 [operations.md](operations.md#审计日志)。记录保留 180 天。
