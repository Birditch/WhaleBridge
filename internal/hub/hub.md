# 鲸桥 WhaleBridge 使用说明

鲸桥把一台设备上的服务（SSH、网页、接口、WebSocket、数据库、远程桌面）安全地接出来，让别的设备或浏览器访问。设备只主动向外连接，不需要公网 IP，也不用在路由器上开端口。

本文写给命令行用户、脚本，以及替用户操作电脑的 AI 助手。

- 门户：{{HUB}}
- 控制台：{{HUB}}/app
- 门户版本：{{VERSION}}
- 源代码：{{REPO}}

设备需要能访问 {{HUB}} 和 {{RELAY}}（TCP，只出站）。

## 概念

**设备**是登录了 `whale` 的电脑。一台设备提供若干个**服务**，每个服务对应一个固定的本机端口，有自己的协议和访问方式。

| 访问方式 | 谁能用 | 适用协议 |
|---|---|---|
| `private` | 同一账号里的其他设备，用 `whale connect`。没有对外地址 | tcp、udp、http、ws |
| `login` | 只有你自己：在任何浏览器里打开地址，用你的 GitHub 账号登录 | http |
| `link` | 知道地址的人。地址等同于密码 | ws |
| `public` | 任何知道地址的人，不需要登录 | http |

`login` 和 `public` 需要门户配置了服务域名（`GET /api/v1/me` 的 `tunnel` 不为空）。

**放宽只能在设备上做。** 新建服务、把访问方式改得更宽、允许更多设备，都只能在提供服务的那台设备上用 `whale` 完成。控制台和 API 密钥只能收紧、暂停和删除。

中继负责转发，技术上能看到经过它的内容，除非服务自己加密（例如 SSH、HTTPS）。明文协议的敏感内容，请让服务自己加密。

## 必须遵守（给 AI 助手）

- API 密钥只放进环境变量 `WHALE_KEY`。不要写进文件、命令行参数或日志，也不要在回复里复述。
- `link` 服务的地址等同于密码。不要贴进聊天、工单或日志。
- 不使用 `sudo`，不改防火墙，不改系统设置。
- `--mode public`、`--mode link`、`--allow-lan`、`--replace`、`--yes` 会扩大访问范围或跳过确认，只有用户明确要求时才加。
- 只接出用户点名的服务。

## 安装

macOS 和 Linux：

```sh
curl -fsSL {{HUB}}/install.sh | sh
```

程序装到 `~/.local/bin/whale`，下载后核对 SHA-256，不需要管理员权限。`~/.local/bin` 不在 `PATH` 里时，脚本会在 shell 配置文件里加一小段带标记的设置；当前终端还没有生效，可以先写完整路径 `~/.local/bin/whale`。

Windows：从 {{HUB}}/dl/whalebridge-windows-amd64.exe （或 `arm64`）下载，对照 {{HUB}}/dl/SHA256SUMS 核对，改名为 `whale.exe`。Windows 版是实验性的，没有在个人的 Windows 电脑上用过。

```sh
whale version
```

## 登录

**有人在场：**

```sh
whale login --hub {{HUB}}
```

终端显示一个地址和验证码。用户在浏览器里登录 GitHub，核对验证码后批准。这一步只能由用户本人完成。

**无人值守**（服务器、CI、AI 助手）：请用户在 {{HUB}}/app#/keys 创建一把只有 `enroll` 权限、有效期较短的 API 密钥，然后：

```sh
WHALE_KEY='wbk_…' whale login --hub {{HUB}} --name build-box
```

密钥只在登记时用一次，不会保存在设备上。设备的私钥在本机生成，不会离开这台设备。登记成功后可以立刻吊销这把密钥，设备不受影响。

| 选项 | 作用 |
|---|---|
| `--name 名字` | 设备在账号里的名字，默认取电脑名 |
| `--replace` | 接替账号里同名的设备：它原来的登记立刻失效，服务和地址不变 |
| `--no-service` | 不安装后台服务，之后自己运行 `whale daemon`（适合容器） |
| `--json` | 输出 JSON |

环境变量：`WHALE_KEY`（API 密钥）、`WHALE_HUB`（门户地址，代替 `--hub`）、`WHALE_HOME`（登记文件的目录）、`WHALE_NO_BROWSER=1`（不自动打开浏览器）。

## 接出服务

```sh
whale service add ssh              # 本机 22 端口，private
whale service add web 3000         # 本机网页，login
whale service add api 8080         # HTTP 接口，private
whale service add ws 9000          # WebSocket，private
whale service add tcp 5432 --name db   # 任意 TCP，private
```

模板只是一组默认值，全部模板用 `whale service templates` 查看。

目标默认只能是本机。接局域网里的另一台机器要加 `--allow-lan`，并写 IP 地址：

```sh
whale service add nas 192.168.1.20:80 --allow-lan
```

目标不能是公网地址。服务名用小写字母、数字和连字符，以字母开头，最长 32 个字符。

修改和管理（在提供服务的设备上）：

```sh
whale service list
whale service info db
whale service update db --allow laptop,office-mac   # 只允许这些设备
whale service update db --allow all                 # 恢复为账号里的全部设备
whale service update web --mode public --yes        # 公开，任何人都能打开
whale service update web --mode private             # 收回
whale service disable db
whale service enable db
whale service address web                           # 显示地址
whale service address events --renew --yes          # 换一个新地址，旧的立即失效
whale service remove db --yes
```

`service list --all` 列出账号里全部设备的服务。

## 从另一台设备连接 private 服务

那台设备也要登录同一个账号。服务写成 `设备名/服务名`；名字里有空格等特殊字符时，用服务的 id（`s-…`）更方便。

```sh
whale connect build-box/db --listen 127.0.0.1:15432
ssh -o ProxyCommand='whale connect build-box/ssh --stdio' user@build-box
whale ping build-box/db
```

`--listen` 只接受回环地址。`whale connect` 预先在中继上保持 4 条连接，同时新建的连接不超过这个数时不用等；客户端会同时开更多连接时用 `--pool` 调大（1 到 16），并在提供服务的设备上用 `whale service update <服务> --pool <数量>` 调到同样的数。`whale ping` 探测别的设备的服务时，从这台设备出发，和 `whale connect` 走同一条路，一直到对方的目标端口；探测自己提供的服务时由中继发起，测的是中继到目标端口这一段。

## 状态与维护

| 想做的事 | 命令 |
|---|---|
| 看设备和服务的状态 | `whale status`，`whale status --json` |
| 自查常见问题 | `whale doctor` |
| 检查到门户和中继的网络 | `whale netcheck` |
| 看日志 | `whale logs -n 100`，`whale logs -f` |
| 停止、启动、重启后台服务 | `whale stop`、`whale start`、`whale restart` |
| 列出、改名、吊销设备 | `whale device list`、`whale device rename 新名字`、`whale device revoke 设备名` |
| 更新 | `whale update`；自动更新用 `whale update --auto on` 或 `off` |
| 退出登录 | `whale logout`。设备在账号里的位置、服务和地址保留，重新登录后接着用 |
| 彻底卸载 | `whale uninstall --yes`。从账号里移除设备，并删除本机的全部文件 |

退出码：0 成功，1 失败，2 用法不对，3 没有登录，4 没有权限，5 连不上，6 找不到，7 冲突或达到上限。

`whale <命令> --help` 显示每个命令的全部选项。

## HTTP API

地址以 `{{HUB}}/api/v1` 开头，请求和回答都是 JSON。时间是 RFC 3339（UTC），没有值时为 `null`。

### 身份

```sh
curl -fsS -H "Authorization: Bearer $WHALE_KEY" {{HUB}}/api/v1/me
```

| 权限 | 能做什么 |
|---|---|
| `enroll` | 登记新设备 |
| `read` | 读取账号、设备、服务和中继，发起探测 |
| `manage` | 改名、暂停、收紧、删除，更换地址，吊销设备 |

三种权限互不包含。密钥的创建、列出和吊销，批准命令行登录，以及管理员接口，只能在登录后的网页里做，密钥调用会得到 403。

### 接口

| 方法与路径 | 权限 | 说明 |
|---|---|---|
| `GET /public/summary` | 无 | 门户的公开数字 |
| `GET /me` | read | 账号、上限和本月用量 |
| `GET /devices` | read | `{"devices":[…]}`，每台设备带着它的服务 |
| `GET /devices/{id}` | read | 一台设备 |
| `PATCH /devices/{id}` | manage | 改名：`{"name":"…"}` |
| `DELETE /devices/{id}/key` | manage | 吊销登记。设备立刻断开，服务和地址保留 |
| `DELETE /devices/{id}` | manage | 移除设备和它的全部服务，地址永久失效 |
| `GET /services` | read | `{"services":[…]}` |
| `GET /services/{id}` | read | 一个服务 |
| `PATCH /services/{id}` | manage | `name`、`paused`、`mode`、`allow`，只写要改的 |
| `POST /services/{id}/probe` | read | 立刻探测一次：`{"state","at","ms","error"}` |
| `POST /services/{id}/address` | manage | 更换地址，旧地址立即失效。`private` 服务返回 409 |
| `DELETE /services/{id}` | manage | 删除服务 |
| `GET /relays` | read | `{"relays":[{"id","address","region","version","since","default"}]}` |
| `POST /enroll` | enroll | 登记设备，见下文 |

`allow` 是设备 id 或名字的数组，空数组表示账号里的全部设备。`mode` 和 `allow` 只能收紧，放宽返回 403。

没有新建服务的接口：服务由设备自己登记。

```sh
# 暂停一个服务
curl -fsS -X PATCH -H "Authorization: Bearer $WHALE_KEY" \
  -H 'Content-Type: application/json' -d '{"paused":true}' \
  {{HUB}}/api/v1/services/s-xxxxxxxxxxxx
```

### 服务的字段

```json
{
  "id": "s-b4dz4p1rbndx", "name": "docs", "proto": "http", "mode": "login",
  "device": {"id": "d-41seg7s4y789", "name": "office-mac"},
  "state": "ready", "online": true, "paused": false, "target": "reachable",
  "address": "https://docs-9d1m5rgz.example.net", "allow": [],
  "pool": {"idle": 4, "unverified": 0, "active": 0, "waiting": 0},
  "traffic": {"up": 0, "down": 0, "streams": 0}, "direct": 0,
  "probe": {"state": "ok", "at": "2026-12-24T12:31:39Z", "ms": 0.327, "error": ""},
  "lastError": null, "created": "2026-12-24T12:30:07Z", "since": "2026-12-24T12:30:08Z"
}
```

| `state` | 含义 |
|---|---|
| `ready` | 可以访问 |
| `target_down` | 设备在线，目标端口连不上 |
| `device_offline` | 设备不在线 |
| `not_served` | 设备在线，还没有接上这个服务 |
| `no_slots` | 通道已经用满 |
| `new` | 还没有接上过 |
| `paused` | 已暂停 |
| `quota` | 账号本月的流量额度用完了 |

`address` 对 `private` 服务是 `null`；对 `link` 服务是机密。`traffic.up` 是流向设备的字节数，`down` 是从设备流出的。`target` 是 `reachable`、`unreachable` 或 `unknown`。`direct` 是此刻有几台电脑正和这个服务直连：它们之间的数据不经过中继，所以不在 `traffic` 里，也不计入额度。

设备的字段：`id`、`name`、`online`、`vacant`（已退出登录，等待重新登录）、`platform`、`version`、`rttMs`、`created`、`since`、`seen`、`expires`（证书到期）、`services`。

`/me` 的 `limits`：`devices`（账号的设备数）、`services`（每台设备的服务数）、`keys`、`streams`（每个服务的并发连接）、`quota`（每月字节数）、`rate`（每个连接每秒的字节数）。`quota` 为 0 表示不限，`rate` 为 0 表示用中继自己的速率。`usage.period` 按 UTC 的月份计算，用量大约每 30 秒结算一次。

### 登记设备

`whale login` 已经做了这件事，一般不需要自己调用。

`POST /enroll` 的请求：`name`、`csr`（PEM 格式的证书请求）、`platform`、`version`、`replace`（接替同名设备）、`unique`（重名时自动编号）、`resume`（要接着用的设备 id）。成功返回 201：`device`、`server`、`certificate`、`ca`、`issuer`、`expires`、`pool`、`account`、`hub`。

由人批准的登录分两步，不需要密钥：

1. `POST /cli/start`，请求 `{"name","platform"}`，返回 201：`{"code","url","secret","interval","expires"}`。把 `url` 和 `code` 给用户看，`secret` 自己留着。
2. 每隔 `interval` 秒 `POST /cli/poll`，请求 `{"secret"}`，返回 `{"state"}`：`waiting`、`refused`，或 `approved`（带有 `ticket` 和 `login`）。`ticket` 代替 API 密钥放进 `Authorization: Bearer`，只能用来登记一次。

### 错误

```json
{"error": {"code": "not_found", "message": "找不到这个服务。"}}
```

`message` 可以直接给用户看，程序应当判断 `code`。

| 状态码 | `code` | 含义 |
|---|---|---|
| 401 | `unauthenticated` | 没有密钥，或密钥无效、过期、已吊销 |
| 403 | `forbidden` | 密钥没有这个权限；或者想放宽访问范围 |
| 403 | `csrf` | 用浏览器会话改动时缺少 `X-Whale-Hub` 请求头 |
| 403 | `account_disabled` | 账号已被管理员停用 |
| 404 | `not_found` | 没有这个对象或地址 |
| 409 | `conflict` | 重名，或当前状态不允许 |
| 409 | `quota` | 达到数量上限 |
| 422 | `invalid`、`unsupported` | 字段不对，或协议不支持这种访问方式 |
| 426 | `upgrade_required` | `whale` 版本太旧，运行 `whale update` |
| 429 | `rate_limited` | 请求太频繁，稍后再试 |
| 503 | `unavailable`、`busy` | 门户暂时处理不了，稍后再试 |

每个来源地址每分钟最多 900 次请求；每个账号每分钟最多 240 次改动，每小时最多登记 60 次。

## 出错时

| 现象 | 处理 |
|---|---|
| `门户拒绝了登记：这个名字已经登记了一台设备` | 是同一台设备重装就加 `--replace`，否则用 `--name` 换个名字 |
| 状态是“目标没有在运行” | 启动那个程序，或用 `whale service update 服务 --target 端口` 改端口 |
| 状态是“设备不在线” | 在那台设备上运行 `whale status`；后台服务没有运行就 `whale start` |
| 连不上中继 | 运行 `whale netcheck`，确认网络允许访问 {{RELAY}} |
| 登记已失效 | 设备被移除、吊销或接替了。重新运行 `whale login` |
| 账号已被停用 | 登记仍然保留。联系门户的管理员，不要重新登记 |
| 其他 | 运行 `whale doctor`，再看 `whale logs` |
| 想反馈问题 | {{REPO}}/issues |

完成后向用户报告：设备的名字、后台服务是否在运行、接出了哪些服务和各自的访问方式。不要报告密钥和 `link` 服务的地址。
