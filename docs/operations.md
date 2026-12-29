# 运维手册

本文面向自己运行门户和中继的人，对应 0.7.1：怎样部署、要开哪些端口、网页域名还需要什么、证书怎样续、怎样备份和恢复、容量和限额在哪里、怎样升级和回滚、有人滥用怎么办。

- 只想用最短的步骤搭起来，看 [self-hosting.md](self-hosting.md)。本文是长期运行一台公共中继的完整版。
- 结构与原理见 [architecture.md](architecture.md)，每个配置键见 [configuration.md](configuration.md)，安全模型见 [security.md](security.md)，构建、签名与发布见 [releasing.md](releasing.md)。
- 命令、端口和数字取自源码与 `deploy/`、`scripts/` 下的文件。示例域名是 `bridge.example.com` 和 `t.example.net`，换成你自己的。
- 没有在真实环境走通过的步骤会标出来，汇总在[尚未验证](#尚未验证)。
- 官方门户的地址是 `https://whalebridge.dev`。它原来在 `https://bridge.birditch.net`，2026-12-26 随 0.6.0 按[更换门户的域名](#更换门户的域名)搬了过来。中继的地址 2026-12-29 也换了，现在是 `relay.whalebridge.dev:30643`，中继证书同一天重新签发，到 2027-12-29。老域名从这一天起停用：解析、nginx 站点和网站证书的续期都撤了，还只认得老地址的电脑要用 `whale login --hub https://whalebridge.dev` 接回。自建运营配置中需要由运营者补充的项见[需要运营者提供](#需要运营者提供)。

只是使用鲸桥的人不需要读这份文档，看 [guide.md](guide.md)。

## 自建门户

一台 Linux 服务器上同时运行：

```text
公网 443 ───► nginx ──► 127.0.0.1:19480 门户 ┐
公网 30643 ──────────────────────────► 中继  ├─ 同一个进程（容器，主机网络）
             127.0.0.1:19441 管理端 ─────────┘
             127.0.0.1:5432  PostgreSQL（可选）
```

今天一个门户只对应一个中继，两者在同一个进程里。多个地区、多个中继是**计划中**的事，见 [roadmap.md](roadmap.md)。选服务器的位置时，请在实际要用的设备上测到候选机器的往返时间，按测得的数字选，不要按地图距离选。

下面的清单按脚本和模板的要求整理，**没有在一台全新的机器上逐条重放过**，执行时请逐步核对输出。

### 准备

| 需要 | 说明 |
|---|---|
| 门户的域名 | 例如 `bridge.example.com`，A 记录直接指向服务器。中继端口是裸 TCP，不能经 HTTP 代理或 CDN |
| 网页服务的域名 | 可选，例如 `t.example.net`。不提供 `login`、`public` 两种访问方式时不需要。要求见[网页域名](#网页域名tunneldomain) |
| 服务器 | Linux，`amd64` 或 `arm64`；Docker（含 Compose 插件和 BuildKit）、nginx、`sha256sum` |
| PostgreSQL | 可选。不配就用自带的 SQLite 文件 |
| GitHub OAuth App | 门户只支持 GitHub 登录 |
| 一台你自己的电脑 | 生成配置和保管离线 CA。自己构建时还要 Go、Git 和 Node.js（构建门户的网页），见 [development.md](development.md)。服务器上不需要它们 |

### 一、生成中继与门户的配置

在你自己的电脑上执行，不要在服务器上执行：

```sh
whale init -dir kit -hub https://bridge.example.com \
  -server bridge.example.com:30643 -listen 0.0.0.0:30643
```

| 参数 | 含义 |
|---|---|
| `-hub` | 门户的访问地址 |
| `-server` | 设备要拨的中继地址。主机名会写进中继证书，也会写进 `hub.yaml` 的 `relay` |
| `-listen` | 中继在服务器上的监听地址，必须是 IP 加端口 |

得到两个目录：

| 目录 | 内容 | 去向 |
|---|---|---|
| `kit/offline/` | 离线 CA 的证书与**私钥** | 加密后离线保存。续签中继证书时才用，**不要上传到服务器** |
| `kit/relay/` | `bridge.yaml`、`hub.yaml`、中继证书与私钥、`ca.crt`、`admin.token` | 上传到服务器 |

编辑 `kit/relay/hub.yaml`：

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
  quota: 107374182400        # 每个账号每月 100 GiB，示例值，按你的流量成本定
# tunnel:
#   domain: t.example.net    # 要提供网页服务时再打开
```

- **管理员写数字 ID**，不要写用户名：用户名可以更改，让出来的名字谁都能注册。查法和名单的匹配规则见 [configuration.md](configuration.md#门户hubyaml)。
- 不写 `database` 就用 `relay/data/hub.db`。
- 不写 `quota` 而又对任何 GitHub 账号开放时，门户会记 `no_quota` 警告。按流量计费的主机请务必设一个。

再在同一目录里写只含一行的口令文件，权限 0600：

| 文件 | 内容 |
|---|---|
| `github.secret` | GitHub OAuth App 的 Client secret |
| `database.secret` | `<数据库口令>`。用 SQLite 时不需要 |

上传之前先校验：

```sh
whale check -config kit/relay/bridge.yaml
```

应当看到「配置有效，角色 relay，隧道 0，证书到期 …」和一行门户信息，其中写着「GitHub 登录已配置」和数据库类型。`check` 不连数据库，也不连 GitHub。

### 二、准备服务器目录

部署目录默认是 `/opt/whalebridge`（可用 `WB_HOME` 改）。

```text
/opt/whalebridge/
├── compose.yaml        ← 仓库的 deploy/compose.hub.yaml
├── .env                ← WB_IMAGE 与 WB_RELAY_DIR
├── deploy-hub.sh       ← 仓库的 scripts/deploy-hub.sh
├── build/              ← 构建镜像用
│   ├── Dockerfile
│   ├── .dockerignore
│   └── deploy/volume/.keep
└── relay/              ← 中继配置目录，属主 65532
    ├── bridge.yaml  hub.yaml  ca.crt  identity.crt  identity.key
    ├── admin.token  github.secret  database.secret
    ├── data/           ← 唯一可写的目录
    └── downloads/      ← 对外提供的程序文件
```

把仓库里的 `Dockerfile`、`.dockerignore`、`deploy/volume/.keep`、`deploy/compose.hub.yaml`、`scripts/deploy-hub.sh` 和整个 `kit/relay/` 传到服务器后：

```sh
sudo mkdir -p /opt/whalebridge/build/deploy/volume
sudo install -m 0644 Dockerfile .dockerignore /opt/whalebridge/build/
sudo install -m 0600 deploy/volume/.keep /opt/whalebridge/build/deploy/volume/.keep
sudo install -m 0644 deploy/compose.hub.yaml /opt/whalebridge/compose.yaml
sudo install -m 0755 scripts/deploy-hub.sh /opt/whalebridge/deploy-hub.sh

sudo cp -R kit/relay /opt/whalebridge/relay
sudo mkdir -p /opt/whalebridge/relay/data /opt/whalebridge/relay/downloads
sudo chown -R 65532:65532 /opt/whalebridge/relay
sudo chmod 700 /opt/whalebridge/relay /opt/whalebridge/relay/data

printf 'WB_RELAY_DIR=/opt/whalebridge/relay\n' | sudo tee /opt/whalebridge/.env >/dev/null
sudo chmod 600 /opt/whalebridge/.env
```

两处容易漏掉的地方：

- `.env`、`compose.yaml` 和 `relay/` 必须先存在。部署脚本发现缺了任何一个就停下，不会替你建。`.env` 里的 `WB_IMAGE=` 一行由部署脚本写入和改写，不用自己加。
- 容器以 UID 65532 运行，配置目录只读挂载，只有 `data/` 可写。属主不对会启动失败。

### 三、数据库

```sh
sudo -u postgres psql <<'SQL'
CREATE ROLE whalebridge LOGIN PASSWORD '<口令>';
CREATE DATABASE whalebridge OWNER whalebridge;
SQL
```

- 口令写进 `relay/database.secret`，不要写进 `hub.yaml`。写进去会被拒绝加载。
- 门户启动时自己建表（`wb_` 前缀，共 18 张），不需要迁移脚本。
- 数据库只需要对本机开放。门户启动时最多尝试连接 5 次，连不上就退出。
- 本机回环上的数据库可以用 `sslmode=disable`。跨主机连接请按数据库驱动 `lib/pq` 的文档启用 TLS；这一点没有在本项目验证过。

### 四、GitHub OAuth App

在 GitHub 的 Developer settings 里新建 OAuth App：

| 字段 | 值 |
|---|---|
| Homepage URL | `https://bridge.example.com` |
| Authorization callback URL | `https://bridge.example.com/auth/github/callback` |

把 Client ID 填进 `hub.yaml` 的 `github.client_id`，Client secret 写进 `relay/github.secret`。服务器需要能出站访问 `github.com` 和 `api.github.com` 的 443 端口。

### 五、nginx 与网站证书

1. 把 [deploy/nginx-hub.conf](../deploy/nginx-hub.conf) 放进 nginx 的 `http` 块，把 `bridge.example.com` 换成你的域名，证书路径换成实际路径。模板用的是独立的 `http2 on;` 写法，较旧的 nginx 不认识它时改成 `listen 443 ssl http2;`。
2. 先只启用 80 端口那一段，用任意 ACME 客户端按 HTTP-01 方式签发证书。模板里的验证目录是 `/var/www/bridge-acme`。
3. 证书到位后启用 443 那一段，`nginx -t` 通过后重新加载。
4. 让 ACME 客户端在续期后自动重新加载 nginx。

模板里有几处不要改动的地方：

| 设置 | 原因 |
|---|---|
| `/t/` 关闭访问日志和错误日志 | `link` 地址本身就是密钥，写进日志等于泄露 |
| `/t/` 上不是 WebSocket 握手就返回 426，并清空 `Cookie`、隐藏 `Set-Cookie` | `link` 地址与门户同名，不能让浏览器把它当页面打开。门户自己也检查，这里是第二道 |
| 80 端口上的 `/t/` 直接 403，不跳转 | 明文请求里已经带着密钥，不应再被引导重试 |
| `X-Real-IP` 用 `$remote_addr` 覆盖 | 门户据此限流和审计，客户端自带的值不能传进来 |
| 不添加安全响应头 | 门户自己设置全部安全响应头，重复添加会冲突 |
| `proxy_cache off` | 每个人看到的内容不同 |

`/t/` 的读写超时是 1 小时。经 `link` 地址的连接空闲超过它会被 nginx 断开，两端的应用需要自己发心跳。

### 六、准备程序文件

部署脚本要一个目录，里面有九个文件：六个程序、`SHA256SUMS`、`RELEASE.json`、`RELEASE.json.sig`，缺一个就停下。来源有两种：

| 来源 | 做法 | 已安装的设备会从你的门户自动更新吗 |
|---|---|---|
| 官方 Release 的资产 | 把那一版的资产下载到同一个目录。清单带着官方的签名 | 会。门户部署到哪个版本，它的设备就更新到哪个版本 |
| 自己构建，用自己的发布密钥 | 先把自己的公钥写进 `internal/agent/update.go` 的 `ReleaseKeys`，再构建、签名 | 会，但只限从你这里安装的程序 |
| 自己构建，不改源码，随便用一把密钥签 | 部署脚本能通过 | 不会。程序不认这份签名，要重新运行安装脚本升级 |

- 官方门户用的就是第一种。0.4.0 之前的 Release 没有签名清单，部署脚本不接受。
- 构建与签名的命令见 [releasing.md](releasing.md#在自己的电脑上构建与签名)。
- 发布私钥不放在门户服务器上，见 [releasing.md](releasing.md#发布签名密钥)。

### 七、上线

把那个目录传到服务器上的任意位置，然后：

```sh
sudo /opt/whalebridge/deploy-hub.sh /path/to/dist
```

脚本依次做这些事，任何一步失败都会停下：

1. 确认九个文件都在。服务器上放了 `/opt/whalebridge/allowed_signers`（发布公钥，取自[你信任的来源](releasing.md)）时，先用它验证 `SHA256SUMS.sig`：缺这个签名、没有 `ssh-keygen` 或者验证不过都会停下。**没有放这个文件时不核对签名。**
2. 用 `SHA256SUMS` 核对在场的文件；`RELEASE.json` 里列着各个文件的校验和时，再按它把程序核对一遍。
3. 运行本机架构的 Linux 程序，读出版本和修订；确认清单写的是这个版本。再确认程序里带着这一版的网页：没有网页的程序也能启动并通过健康检查，但首页、控制台和批准登录的页面都打不开，所以这里直接拒绝。
4. 用 `build/` 构建镜像 `whalebridge:<版本>-<修订>`。
5. 把新的程序文件备在 `relay/downloads.new`，先不换上：新容器没有通过健康检查之前，别人下载到的仍然是上一版。
6. 把 `.env` 的 `WB_IMAGE` 改成新镜像，`docker compose up -d`，每 3 秒看一次容器的健康状态，最多 40 次。
7. 健康：`relay/downloads.new` 换成 `relay/downloads`，原来的一套留作 `relay/downloads.previous`，把上一个镜像记进 `.previous-image`，结束。不健康：打印最近 40 行日志，丢掉 `relay/downloads.new`，换回上一个镜像，以非零状态退出。

- 第一次部署没有上一版可换，失败时看打印出来的日志。
- **自动换回只换镜像和下载文件，不动数据库。** 跨越表结构版本的升级（0.3 到 0.4）换回之后旧程序会拒绝启动，见[从 0.3 升级](#从-03-升级)。

### 上线后核对

```sh
docker inspect -f '{{.State.Health.Status}}' whalebridge-relay   # healthy
docker exec whalebridge-relay /whale check -config /etc/whalebridge/bridge.yaml
curl -fsS https://bridge.example.com/healthz                    # ok
curl -fsS https://bridge.example.com/api/v1/public/summary
curl -fsSI https://bridge.example.com/dl/RELEASE.json            # 200
nc -vz bridge.example.com 30643                                  # 从外部网络执行
```

再看一眼容器日志（`docker logs whalebridge-relay`），不应有 `admin_by_name`、`no_quota`、`file_limit` 这几种警告。

然后在浏览器里用 GitHub 登录一次，确认控制台里有管理员的页面（说明 `admins` 生效）。最后找一台测试电脑：

```sh
curl -fsSL https://bridge.example.com/install.sh | sh
whale login --hub https://bridge.example.com
```

登录后接出一个测试服务，再从另一台设备访问它，见 [guide.md](guide.md#接出服务)。

## 网页域名（tunnel.domain）

`login` 和 `public` 两种访问方式给每个网页服务一个 `https://<名字>-<随机>.<tunnel.domain>`。不配 `tunnel.domain` 时这两种方式不可用，其余不受影响。启用它，除了 `hub.yaml` 里那一行，还需要：

| 需要 | 说明 |
|---|---|
| 一个单独的域名 | 不能是门户的域名，也不能是它的上级域名，否则拒绝加载。公共中继建议专门注册一个不作他用的域名，并申请加入 [Public Suffix List](https://publicsuffix.org/) |
| 泛解析 | `*.t.example.net` 指向这台服务器 |
| 泛域名证书 | `*.t.example.net`。只能用 DNS-01 方式验证，ACME 客户端需要能改这个域名的 DNS 记录 |
| 反向代理多一段 | 原样传 `Host`，支持 WebSocket 升级，不限请求体大小，不缓冲，放宽超时。仓库里有模板，见下面 |

**为什么要单独的域名。** 同一个 `tunnel.domain` 下的服务由不同的人提供，在浏览器看来却是同一个站点：一个服务的页面可以给上级域名写 Cookie，影响别的服务。登记进 Public Suffix List 之后浏览器才把它们分开。细节见 [security.md](security.md#56-网页域名之间同站问题)。只给自己人用的门户风险小得多，但仍不要用门户所在的那个注册域名。

门户按 `Host` 请求头判断一个请求属于哪个服务。TLS 在 nginx 终结，**nginx 和门户都能看到明文**。

反向代理的这一段在 [deploy/nginx-tunnel.conf](../deploy/nginx-tunnel.conf) 里：把 `t.example.net` 换成你的 `tunnel.domain`，证书路径换成实际路径，和 `nginx-hub.conf` 放进同一个 `http` 块（它用到那个文件里定义的 `$whale_connection`）。模板里有几处不要改动的地方：

| 设置 | 原因 |
|---|---|
| `Host` 原样传给门户 | 门户按它判断请求属于哪个服务 |
| 访问日志和错误日志都关闭 | 请求行里有访问者看了什么，登录时还有通行证的一次性代码（`/_whale/pass?code=…`）。出错时 nginx 会把请求行写进错误日志 |
| `client_max_body_size 0`，不缓冲请求和应答 | 上传多大由服务自己决定；流式应答要立刻送到，大文件不要先落在这台服务器上 |
| `Upgrade` 与 `Connection` 照传 | 网页服务里的 WebSocket |
| 不清除 `Cookie` | 那是服务自己的 Cookie。门户的通行证由门户自己摘掉，不会转给服务 |
| `X-Real-IP` 用 `$remote_addr` 覆盖 | 门户据此限流 |

两个模板原样通过了 nginx 1.29.8 的 `nginx -t`，并在一次性容器里对着一个真实的 0.4 门户走过：门户域名上的接口照常，`/t/` 没有握手时回答 426、带握手时交给门户；网页域名上不存在的名字得到门户的 404，明文请求被 301 到 HTTPS；用一个回显请求的上游核对了 `Host`、`Upgrade`、`Connection`、`X-Real-IP` 和 5 MiB 的上传都原样到达；访问日志里没有 `/t/` 与网页域名的任何一行，上游不可用时网页域名上的请求也没有进错误日志。用的是自签证书和 `curl`。`nginx -t` 这一步在 `scripts/check-deploy.sh` 里，可以重跑。**没有验证的**：真实的泛域名证书与 DNS-01 签发，以及在真实浏览器里经 nginx 走完 `login` 方式的登录。

门户自己的时限：等服务给出应答头最多 5 分钟；一个方向上 2 分钟没有任何进展就断开；升级成 WebSocket 之后按普通的流对待。nginx 的 `proxy_read_timeout` 应当不短于 5 分钟，否则由它先断开。

启用后核对：

```sh
curl -fsS https://bridge.example.com/api/v1/public/summary   # web 字段表明是否提供网页服务
curl -sSI https://nothing-here.t.example.net/                # 门户的 404，说明解析、证书、转发都通
```

改 `tunnel.domain` 在 3 秒内生效，**所有网页地址随之改变**，不会从旧域名跳转。

## 更换门户的域名

门户换一个域名，已经登录的电脑不用重新登录。条件是老域名再留一段时间：每台电脑记着的是它登录时的地址，要靠老地址把新地址告诉它。

一台服务器上有三个地址，可以分开换：

| 地址 | 在哪里配 | 怎么换 |
|---|---|---|
| 门户的地址：网页、接口、凭地址访问的 `wss://…/t/…` | `hub.yaml` 的 `url` | 本节 |
| 中继的地址：设备拨的那个 | `hub.yaml` 的 `relay` | 主机名要在中继证书里，换名字先重新签发，见[中继证书](#中继证书)。改了之后设备在下一次对账时拿到，老地址不通的设备十几秒后就来问，步骤见[换中继的地址](#换中继的地址)。可以晚做，也可以不做 |
| 网页服务的域名 | `hub.yaml` 的 `tunnel.domain` | 一改，所有网页地址都变，见[网页域名](#网页域名tunneldomain) |

### 步骤

下面把老地址写作 `https://old.example.com`，新地址写作 `https://new.example.com`。

1. **解析和证书。** 新域名解析到同一台服务器，给它签发网站证书。
2. **nginx 两个名字都接。** 把 [deploy/nginx-hub.conf](../deploy/nginx-hub.conf) 里 80 和 443 两段照原样再写一份给新域名，证书用新域名的，转给同一个门户。老域名那一份不动。这一步做完，新域名上已经能打开页面、下载和安装；登录和接口还不行，门户此时只认老地址。
3. **门户升级到认得 `aliases` 的版本**（0.6.0 起）。老版本看到这个键会拒绝启动。
4. **改 `hub.yaml`，重启：**

   ```yaml
   url: https://new.example.com
   aliases: [https://old.example.com]
   ```

   `url` 的变化要重启才生效；`aliases` 以后增减不用重启。
5. **改 GitHub OAuth App，早晚都行**：Homepage URL 和 Authorization callback URL 换成新域名，回调是 `https://new.example.com/auth/github/callback`。GitHub 只把人送回 App 里登记的回调地址，请求里写着没登记的地址就算出错（`redirect_uri_mismatch`）；请求里不写，就用登记的那个（登记了不止一个时用第一个）。所以 `hub.yaml` 里列着 `aliases` 的门户不在请求里写回调地址：登记的还是老地址，人登录之后先回到老地址，门户再把他转到新地址；改成新地址之后直接回来。两种情况下都登录得上，不用和第 4 步掐着点做。
6. **核对**，见下面。
7. **老域名留着。** 解析、证书和 nginx 里的那一份都不动，证书照常续期。

带新默认地址的客户端版本，要等第 4 步做完再发布：否则新装的电脑会到一个还登录不了的地址上去。

把老地址从 `aliases` 里拿掉之前，先确认第 5 步已经做了：没有 `aliases` 的门户在请求里写明自己的地址，App 里还是老地址的话 GitHub 会拒绝。

### 换了之后各处是什么样

| 谁 | 会怎样 |
|---|---|
| 已经登录的电脑，程序认得新办法（0.6.0 起） | 下一次向门户对账时在老地址上得知新地址，到新地址上核对：那里要用同一把密钥认得它，并且自称就是这个地址。对上了就把 `whale.yaml` 里的门户地址改过去，日志里一行「门户换了地址」。不重启，不掉线。一切正常时每 15 分钟对一次账 |
| 已经登录的电脑，0.5.0 或更早 | 一直用老地址，照常工作，`whale status` 和 `whale pair` 给出的服务地址也是老域名下面的。自动更新到新版本之后自己跟过去 |
| 0.5.0 或更早的程序新登录 | 内置的是它发布时的地址，或者当初 `--hub` 给的地址。在老地址上从头到尾走完登录，浏览器里的确认页被转到新域名 |
| 浏览器里打开老地址 | 转到新地址（308），路径和参数不变。新域名上要重新登录一次：登录状态是跟着域名的 |
| 用 GitHub 登录 | 照常，不管 OAuth App 里的回调地址改了没有。没改时地址栏里会经过一下老地址 |
| 凭地址访问的链接 `wss://old.example.com/t/…` | 照常，两个域名下面的地址通向同一个服务。控制台显示新域名的。命令行显示的跟着那台电脑记着的门户地址走：还记着老地址的看到老域名的，跟过去之后看到新域名的。程序只把自己那个门户下面的地址当作鲸桥地址，所以门户要照它问的地址回答，这是 0.6.1 起的做法；0.6.0 的门户一律给新域名的，见下面的提醒 |
| 脚本里写着老地址的接口调用、安装命令、下载 | 照常，在老地址上原地回答 |
| 网页服务的地址、中继 | 不变，除非另外改了 `tunnel.domain`、`relay` |

**换域名的门户请用 0.6.1 或更新的版本。** 0.6.0 的门户对还记着老地址的电脑也报新域名下面的服务地址，那些电脑上的 `whale pair` 不认，报「门户给出的地址不是 … 上的鲸桥地址，没有交给 Orca」，直到它跟到新地址为止；0.5.0 和更早的程序不会自己跟，要先更新。官方门户 2026-12-26 搬家时就是这样被人碰到的。门户升级之后不用动电脑。

没有列进 `aliases` 的地址，和以前一样不认：照别的地址签名的请求得到 401 `unverified`。**只改 `url` 不写 `aliases`，所有已登录的电脑都会这样被挡在外面**，它们的日志里是「门户没有认可这台电脑的请求」；把老地址补进 `aliases` 就恢复，不用重启。

### 核对

```sh
curl -fsS https://new.example.com/healthz                       # ok
curl -sSI https://old.example.com/app | grep -i '^location'      # https://new.example.com/app
curl -fsS https://old.example.com/healthz                       # ok：老地址上给程序用的没有被转走
curl -fsS https://old.example.com/install.sh | grep -c new.example.com   # 安装脚本里已经是新地址
```

服务器上 `whale check` 在门户那一行下面列出「以前的地址」，写错了在这里看得出来。

再在浏览器里用新域名登录一次，在一台已经登录的电脑上运行 `whale status`：它应当照常回答；程序够新的话，过一会儿 `whale.yaml` 里的 `hub` 变成新地址。

### 什么时候可以撤掉老域名

没有时限，能留就留着。要撤的话，看 nginx 里老域名那一份的访问日志：`/api/v1/device/` 开头的请求是还没有跟过去的电脑发的，一段时间里一条都没有了，才说明在线的电脑都已经搬走。关着机的电脑不在这里面。

撤掉之后才回来的电脑问不到门户，自己得不到新地址。在那台电脑上运行一次：

```sh
whale login --hub https://new.example.com
```

门户在新地址上用同一把密钥认出这台电脑，登记和服务原样接上，不用卸载重装。这需要那台电脑上的程序认得新办法；0.5.0 和更早的先升级程序。把老地址从 `aliases` 里去掉之前，老地址上的电脑也可以这样提前搬。

### 回退

把 `url` 改回老地址、`aliases` 里写上新地址，重启。OAuth App 的回调已经改成新域名的，可以晚些再改回去，这期间照样登录得上。已经跟到新地址的电脑照同样的办法跟回来。

## 端口

### 门户服务器

| 端口 | 方向 | 谁在用 | 放行 |
|---|---|---|---|
| 443/tcp | 入 | 浏览器、经地址访问的客户端、`whale`（登录、对账、续期、下载） | 对公网放行 |
| 80/tcp | 入 | ACME 验证，其余跳转到 443 | 对公网放行 |
| 中继端口，示例 30643/tcp | 入 | 设备的后台服务、`whale connect`、手工模式的两端。TLS 1.3 双向认证 | 对公网放行 |
| 同一个端口号的 UDP，示例 30643/udp | 入 | 0.5.0 起才有。两台电脑直连之前，各自在这里问到自己在公网上的地址。不转发数据 | 要让不同网络的电脑直连就放行，见[直连](#直连) |
| 19480/tcp | 回环 | 门户 HTTP，只给 nginx | **不要放行** |
| 19441/tcp | 回环 | 管理端 | **不要放行** |
| 5432/tcp | 回环 | PostgreSQL | **不要放行** |
| 443/tcp | 出 | 门户访问 `github.com`、`api.github.com` | 允许出站 |

云厂商的安全组和主机防火墙两层都要放行中继端口。

### 设备

提供服务的设备和用 `whale connect` 访问的设备都不需要入站端口、公网地址或改路由器，只需要出站访问门户的 443 和中继端口。凭地址或用浏览器访问的一方只需要出站 443。

两台电脑直连时各自从一个随机的 UDP 端口向外发包，同样不需要入站端口或改路由器。它们的网络不放行出站 UDP 时就不直连，数据照常经中继。

## 证书

系统里有三种证书和两个 CA，续期方式各不相同。

| 证书 | 有效期 | 续期 | 到期的后果 |
|---|---|---|---|
| 网站证书（nginx） | 由证书机构定 | ACME 客户端自动续期 | 浏览器、凭地址访问的客户端、`whale` 都连不上门户 |
| 中继证书（`relay/identity.crt`） | 1 年 | **手工**，需要离线 CA | **中继不再接受任何握手，全部隧道中断** |
| 设备证书（设备上） | 1 年 | 自动，到期前 30 天起 | 那一台设备连不上，见[设备证书](#设备证书) |
| 离线 CA（`kit/offline/`） | 10 年 | 无。到期需重建，每台设备重新登录 | 无法再续签中继证书 |
| 登记 CA（`relay/data/hub-ca.*`） | 10 年 | 无 | 设备证书无法通过校验 |

### 中继证书

这是唯一需要人记着的一张。**请在日历上设提醒，至少提前一个月处理。**

查看到期日：

```sh
docker exec whalebridge-relay /whale check -config /etc/whalebridge/bridge.yaml
# 配置有效，角色 relay，隧道 0，证书到期 2027-12-23
```

`whale diagnose` 输出最外层的 `Expires` 也是它。

续签（在保管离线 CA 的电脑上）：

```sh
whale issue -ca kit/offline -dir relay-new -id relay -role relay \
  -server bridge.example.com:30643
```

- `-server` 必须与原来一致。中继还以别的域名或 IP 被访问时，用 `-alt` 逐个列出。
- 只把 `relay-new/identity.crt` 和 `relay-new/identity.key` 传到服务器，替换 `relay/` 里的同名文件，属主改回 65532。
- 先放到临时文件名再 `mv` 过去，避免进程读到一半。两个文件之间仍有一瞬间不匹配，这时热重载会失败并沿用旧证书，下一轮（3 秒后）恢复。
- 进程 3 秒内载入新证书，**同时断开全部连接**，设备几秒内自动连回。请安排在低峰。
- 各台设备不需要任何改动：它们靠 `ca.crt` 和证书里的名称校验中继，不钉具体的证书。

### 换中继的地址

设备拨哪个地址是门户说了算，不用到每台电脑上去改。

1. 新域名解析到这台服务器，端口照旧。
2. 重新签发中继证书，`-server` 写新地址，`-alt` 里**同时列上老域名**，照上一节换上。
3. `hub.yaml` 的 `relay` 改成新地址，3 秒内生效，不用重启。
4. 等一段时间再撤老域名的解析。平时对账是 15 分钟一次，开着的电脑一刻钟内都换完了；关着的电脑开机后自己问到新地址。

先撤了老域名也能恢复：设备连不上中继满 10 到 20 秒就问门户，拿到新地址自己换过去。这是 0.8.2 之后的版本才有的，更早的要等到下一次对账，最长 15 分钟，急的话在那台电脑上运行 `whale restart`，一分多钟后换过去。0.5.0 和更早的程序只认得当时的门户地址，门户的域名也换过的话，要先升级再用 `whale login --hub` 接回。

### 设备证书

- 常驻进程在剩余不足 30 天时自动续期，优先挑没有连接的时候；剩余不足 7 天时不再等。
- 续期失败时：剩余 7 天以上，6 小时后再试；不足 7 天或已经过期，从 5 秒起翻倍，最慢每 5 分钟一次。门户明确拒绝（登记已移除、账号停用、未通过验证）或电脑时钟不对时，也是每 5 分钟一次。
- 续期用的是设备自己的私钥签名的请求，不需要人登录。每个登记每小时最多续期 6 次。
- 续期不换密钥。门户按密钥识别一台设备，它为这把密钥签过的每一张证书在各自到期前都有效。所以续期的应答丢了也没有损失，下次再要一张就行。
- 控制台和 `whale status` 都显示证书到期日。

证书真的过期了，也会自己恢复，名称和地址都不变：

| 情况 | 表现 | 恢复 |
|---|---|---|
| 进程一直在运行，只是续不上（门户长期连不上，或账号长期被停用） | 到期那一刻中继断开它的连接，之后拒绝握手。进程继续重试续期 | 自动。门户接受用已过期证书签名的续期请求，续上后 3 秒内恢复 |
| 进程启动时证书已经过期（设备在最后 30 天里一直关机） | 进程留着运行，不建隧道，反复续期。不会退出，也不会被系统反复拉起 | 自动。续上就恢复服务 |

门户只要求登记还在、账号没有停用、签名用的是登记时的那把密钥。续期一直不成时，先看那台设备的 `whale status`：

- 时钟不对：校准时间。门户只容许相差 10 分钟。
- 账号停用：恢复账号，之后 5 分钟内续上。
- 设备已移除：运行 `whale login` 重新登录。

测试覆盖了启动时已经过期的情况，没有用真的放了一年的登记演练过。

手工模式用 `issue` 得到的证书不会自动续期，轮换步骤见 [configuration.md](configuration.md#手工模式签发撤销与轮换)。

### 登记 CA

`relay/data/hub-ca.crt` 和 `hub-ca.key` 在门户第一次启动时自动生成。**两个文件都不存在时会重新生成一对新的。** 届时所有设备手里的证书都不再被接受，而且设备自己无从得知：门户验证不了它们的请求，只会回答「未通过验证」，它们会一直重试下去。每台设备都要先 `whale logout --force`，再 `whale login --replace` 接管原来的条目。接出的服务和地址都保留，因为库里的记录没有动。

务必把这两个文件列入备份，见[备份与恢复](#备份与恢复)。这个恢复办法是按代码推出来的，没有演练过。

## 发布签名密钥

<a id="生成与保管"></a>
<a id="轮换"></a>
<a id="六构建与签名"></a>

这一节移到了 [releasing.md](releasing.md)：[密钥保护什么、怎样生成和保管](releasing.md#发布签名密钥)，[轮换](releasing.md#轮换)，[在自己的电脑上构建与签名](releasing.md#在自己的电脑上构建与签名)。

对运维者只有一条要记住：**这把私钥不放在门户服务器上。** 已安装的程序只采用带有效签名的更新，门户服务器被攻破也不足以让设备运行被篡改的程序，前提就是私钥不在那里。

## 日志

| 位置 | 内容 | 轮转 |
|---|---|---|
| 容器日志（`docker logs whalebridge-relay`） | 中继与门户的运行事件 | Compose 模板里是 `json-file`，10 MB × 5 个 |
| nginx 访问日志 | 除 `/t/` 和网页域名以外的请求（按上面的示例） | 由你的 logrotate 负责 |
| 数据库表 `wb_audit` | 账号、设备、服务的每一次变更 | 保留 180 天，门户每小时删一次更早的 |
| 数据库表 `wb_events` | 设备上线、下线和原因、换版本、换来源地址这些事，见[查一个账号或一台设备](#查一个账号或一台设备) | 保留 90 天，同上 |
| 设备上的日志 | 后台服务的运行事件 | 见 [configuration.md](configuration.md#后台服务与日志) |

- 级别和格式由环境变量 `WHALE_LOG_LEVEL`、`WHALE_LOG_FORMAT` 决定，取值见 [configuration.md](configuration.md#环境变量)。Compose 模板没有设它们，要改就在服务下加 `environment:`。
- 程序的运行事件不含对端地址、证书指纹和任何凭据。同一条路由上的同一种事件 5 秒内只写一行。
- `/t/` 不写日志是有意的：地址本身就是密钥。排查时看容器日志里的事件，以及控制台里那台设备的状态。
- nginx 默认的格式会记下完整的请求行。其中 `/link?code=…` 带着登录验证码（10 分钟有效），`/auth/github/callback?code=…` 带着 OAuth 的一次性代码，网页域名上的 `/_whale/pass?code=…` 带着 1 分钟有效的一次性代码。它们过期很快，但日志仍应限制读取权限并控制保留时间。
- `wb_audit` 里的来源 IP 属于个人信息，所以只保留 180 天。期限写在代码里，不可配置。要留得更久，请自己导出；要更短，可以自己删（`at` 是毫秒时间戳）：

```sql
DELETE FROM wb_audit WHERE at < (extract(epoch from now() - interval '90 days') * 1000)::bigint;
```

`wb_audit` 和 `wb_events` 只被追加、读取和按时间删除，运行中手工清理是安全的。

除了这两张表，来源 IP 还在两个地方：`wb_facts` 里每台设备登记时、最近一次查询时和最近一次连上中继时的地址，移除设备时删掉；`wb_logins` 里每个账号第一次和最近一次网页登录的地址，账号在就在。

## 健康检查与指标

| 地址 | 在哪里 | 说明 |
|---|---|---|
| `/healthz` | 门户，公网可见 | 进程在就回答 `ok`。**不检查数据库** |
| `/api/v1/public/summary` | 门户，公网可见 | 是否开放注册、怎么登录、来的人是否已登录、仓库地址。不含版本、设备数和流量：这些只有管理员在 `/admin` 里看得到 |
| `/health` | 管理端 | 管理端应答，并且磁盘上的配置能通过校验。`whale health` 用的就是它 |
| `/diagnose` | 管理端 | JSON，见 [configuration.md](configuration.md#手工模式的命令) |
| `/metrics` | 管理端 | Prometheus 文本格式，见下 |
| `/vitals` | 管理端 | 中继在做什么的 JSON：连接、路由、流和流量的计数。不含版本、内存和处理器用量，这些在 `/metrics` 里 |

### 指标

管理端只听回环，并且每个路径都要 HTTP Basic 认证（用户 `admin`，口令是 `admin.token` 的内容）。Prometheus 要跑在同一台主机上，或者经 SSH 转发来取：

```yaml
scrape_configs:
  - job_name: whalebridge
    static_configs:
      - targets: ["127.0.0.1:19441"]
    basic_auth:
      username: admin
      password_file: /etc/prometheus/whalebridge.token   # admin.token 的副本，权限 0600
```

| 指标 | 类型 | 含义 |
|---|---|---|
| `whalebridge_build_info{version}` | gauge | 正在运行的版本 |
| `whalebridge_uptime_seconds`、`whalebridge_cpu_seconds_total` | gauge、counter | 运行时间、占用的处理器时间 |
| `whalebridge_memory_bytes`、`whalebridge_heap_bytes`、`whalebridge_goroutines` | gauge | 内存、堆、协程 |
| `whalebridge_open_files`、`whalebridge_file_limit` | gauge | 打开的描述符与上限 |
| `whalebridge_slot_limit` | gauge | `limit` 的值 |
| `whalebridge_connections{kind}` | gauge | `slot` 设备通道、`visitor` 访客、`waiting` 排队、`handshaking` 握手中、`standby` 预热 |
| `whalebridge_devices_online` | gauge | 在线的门户设备 |
| `whalebridge_routes{state}` | gauge | `known`、`online`、`ready` |
| `whalebridge_streams_active`、`whalebridge_streams_total` | gauge、counter | 进行中的流、累计流数 |
| `whalebridge_bytes_total{direction}` | counter | `up` 发往设备，`down` 返回。只算经中继的，直连上的不在里面 |
| `whalebridge_direct_connections` | gauge | 0.5.0 起才有。中继此刻安排着的直连有几对。它们之间的数据不经过中继，量不到 |
| `whalebridge_handshakes_total`、`whalebridge_handshakes_resumed_total` | counter | 接受的认证连接、其中复用会话的 |
| `whalebridge_reconnects_total`、`whalebridge_anomalies_total`、`whalebridge_failovers_total`、`whalebridge_queue_timeouts_total` | counter | 设备重新报到、值得注意的事件、确认前换通道、排队超时 |
| `whalebridge_stream_setup_seconds_sum`、`_count` | counter | 从请求到设备确认的耗时 |
| `whalebridge_device_rtt_seconds` | gauge | 到在线设备的平均往返 |

- 没有按账号、设备或服务分的标签。这些数字在数据库里，见[流量](#流量)。
- `bridge.yaml` 或证书变化会换上新的引擎，路由上的累计值从零开始，`rate()` 能处理这种重置。
- 仓库没有附带告警规则。值得设的几条：`whalebridge_open_files / whalebridge_file_limit > 0.8`；`whalebridge_connections{kind="slot"} / whalebridge_slot_limit > 0.8`；`whalebridge_devices_online` 突然归零；`whalebridge_queue_timeouts_total` 持续增长。中继证书的到期日不在指标里，要另外盯着。

## 备份与恢复

### 备份什么

| 内容 | 位置 | 何时备份 | 丢失的后果 |
|---|---|---|---|
| 门户数据库 | PostgreSQL，或 `relay/data/hub.db` | 每天，升级前另做一次 | 账号、设备、服务、地址全部丢失 |
| 登记 CA | `relay/data/hub-ca.crt`、`hub-ca.key` | 首次启动后一次 | 所有设备要重新登录 |
| 中继配置目录 | `relay/` 下除 `downloads/` 以外的文件 | 每次改动后 | 需要重新生成并重新签发 |
| 离线 CA | `kit/offline/` | 生成后一次 | 无法续签中继证书 |
| 发布签名私钥 | 维护者手里 | 生成后一次 | 无法发布可自动更新的版本 |
| 管理端的规则 | `relay/data/management.db` | 改动后 | 只影响手工模式路由的暂停与上限 |

- 中继配置目录里有中继私钥、`admin.token`、`github.secret`、`database.secret`，接了支付平台的还有 `epay.key`，备份必须加密。
- 离线 CA 与发布签名私钥不与服务器备份放在一起。
- 数据库与登记 CA 要成对保存：换了 CA，库里的设备都无法通过校验。先备份文件，再备份数据库即可：CA 生成之后不再变化，不要求两者在同一瞬间。
- 网站证书可以重新签发，不必备份。

### 备份数据库

```sh
pg_dump -h 127.0.0.1 -U whalebridge -Fc whalebridge > whalebridge-$(date +%F).dump
```

`pg_dump` 取的是一致的快照，门户不用停。用自带 SQLite 时，先停止容器再复制 `relay/data/hub.db`。

**从 0.6.1 或更早的版本升级时，不要和备份撞在一起。** 新版本第一次启动要给操作记录表 `wb_audit` 加一列，而 `pg_dump` 没结束之前谁也改不了表。撞上时门户等 5 秒，然后不启动，说「门户数据库没能升级：操作记录表 wb_audit 要加一列…」。原来的数据没有改动，等备份结束再启动一次就好。加过之后再启动，就不受备份影响了。

### 恢复

**恢复之前先读这一段。** 带着空库、错库或旧备份对外服务的门户，会让设备清掉自己的东西，换回正确的库也回不来：

| 库里缺什么 | 设备怎么做 | 有多快 |
|---|---|---|
| 设备本身 | 门户回答「已移除」（HTTP 410）。连续三次、首末相隔至少 10 分钟之后，设备删除本机的登记并停止后台服务，要重新 `whale login` | 十几分钟 |
| 设备在，某个服务不在 | 设备在下一次对账成功时，从自己的 `whale.yaml` 里**删掉那个服务**，目标地址随之丢失，要重新 `whale service add` | 立即 |

账号停用、请求没通过验证、门户报错或连不上，都不会触发这些，设备只是继续重试。

因此：

1. 停止门户：`cd /opt/whalebridge && docker compose stop`。门户停着的时候设备只是连不上。
2. 让 nginx 对设备的两组接口返回 503，给自己留出检查的时间。加在门户的 443 `server` 块里，重新加载：

   ```nginx
   location /api/v1/device/  { return 503; }
   location /api/v1/machine/ { return 503; }
   ```

3. 恢复数据库：`pg_restore -h 127.0.0.1 -U whalebridge -d whalebridge --clean --if-exists whalebridge-<日期>.dump`。
4. 恢复 `relay/data/hub-ca.crt` 与 `hub-ca.key`（如果它们也丢了），属主 65532。
5. 核对行数与预期一致：

   ```sql
   SELECT (SELECT count(*) FROM wb_users) AS users,
          (SELECT count(*) FROM wb_devices) AS devices,
          (SELECT count(*) FROM wb_services) AS services;
   ```

6. 启动：`docker compose up -d`。用管理员账号打开 `/admin`，再核对一遍设备数和服务数。
7. 去掉第 2 步的两段，重新加载 nginx。

第 2 步是按代码的判断逻辑推出来的做法，**整个恢复流程没有实际演练过**。

**用旧备份恢复的后果**（恢复前请权衡）：

| 备份之后发生过的事 | 恢复后的表现 | 处置 |
|---|---|---|
| 新登录的设备 | 十几分钟后清理本机登记 | 重新 `whale login`，再接出服务 |
| 新接出的服务 | 从设备的配置里消失 | 重新 `whale service add`，地址是新的 |
| 换过地址的服务 | 旧地址重新生效，新地址失效 | 让主人再换一次 |
| 收窄过访问方式或名单的服务 | **恢复成较宽的旧设置** | 让主人重新收窄 |
| 吊销过的设备 | **重新有效**：那把密钥又能连上来 | 立即再吊销一次 |
| 删除过的 API 密钥 | **重新有效** | 立即再删一次 |
| 停用过的账号 | **重新可用** | 立即再停用一次 |
| 续期过证书的设备 | 不受影响：登记按密钥识别，续期不换密钥 | 无 |

- 不要让两个门户进程同时使用同一个数据库。门户把记录读进内存后只按内存回答，两个进程会互相不知道对方的改动。
- 同理，门户运行时直接用 SQL 改 `wb_users`、`wb_devices`、`wb_services` 不会生效，重启后才会读到。请用控制台或接口。
- 恢复演练请在隔离环境里做，不要指向正在使用的设备。

## 容量与限额

### 每个账号、设备和服务

一个账号能用多少，分三层定，后面的盖过前面的：

1. `hub.yaml` 的 `limits`：所有账号都一样，改动 3 秒内生效。
2. 账号持有的套餐：在有效期内改掉其中几项。套餐写在 `hub.yaml` 的 `billing.plans` 里，见[套餐、流量包与收款](#套餐流量包与收款)。
3. 管理员为这一个账号单独设的：见[给一个账号单独调](#给一个账号单独调)。

下表是第一层。

| 限额 | 默认 | 范围 | 超出时 |
|---|---|---|---|
| 每个账号的设备数 `devices` | 5 | 1 到 1000 | 登录时提示先移除不用的 |
| 每台设备的服务数 `services` | 8 | 1 到 64 | `whale service add` 报错 |
| 每个服务同时的流 `streams` | 32 | 1 到 4096 | 429「这个地址上同时进行的连接太多了。」排队中的也计入。访问端为这个服务预先保持的连接合计也以它为限，见下面“整个中继” |
| 每个账号的 API 密钥 `keys` | 10 | 1 到 100 | 提示先删除不用的 |
| 每个账号每月的流量 `quota` | 0，不限 | 字节 | 见[流量](#流量) |
| 每条流每个方向的速率 `rate` | 0，用 `bridge.yaml` 的 `rate` | 至少 4096 字节每秒 | 限速，不断开 |

调小限额不会移除已有的设备和服务，只是不能再增加。套餐到期、被拿掉，或管理员把单独设的数字调小，也是一样。

### 给一个账号单独调

管理员在管理后台的「用户管理」里，点一个账号后面的「调整」或「流量包」，可以做四件事，都立即生效，都记进审计：

| 做什么 | 效果 |
|---|---|
| 单独设额度 | 设备数、每台设备的服务数、API 密钥数、每个服务同时的流、每月流量、速率，六项各自可设可不设。没设的那几项跟着套餐和 `hub.yaml` 走。范围和上表相同；流量和速率的 0 表示不限 |
| 给套餐或拿掉套餐 | 套餐从 `hub.yaml` 的 `billing.plans` 里选，可以填到期时间，不填就是长期有效。不需要接支付平台 |
| 发流量包、收回流量包 | 发：填多少流量、有效多少天。本月额度用完之后接着用，见[流量](#流量)。收回：账号名下每个没过期的流量包都列在那里，买来的写着订单号；收回之后已经用掉的不退 |
| 写备注 | 最多 200 个字，只有管理员看得到 |

用接口做同样的事（需要管理员的网页会话）：

```sh
# 只给这个账号：20 台设备，每月不限流量。limits 是整体替换，{} 表示全部清掉
PATCH /api/v1/admin/users/<GitHub 数字 ID>   {"limits": {"devices": 20, "quota": 0}}
# 给套餐到某一天；"until" 留空是长期，"id" 留空是拿掉
PATCH /api/v1/admin/users/<GitHub 数字 ID>   {"plan": {"id": "plus", "until": "2027-06-30T00:00:00Z"}}
# 发一个 50 GiB、90 天的流量包
POST  /api/v1/admin/users/<GitHub 数字 ID>/packs   {"bytes": 53687091200, "days": 90}
```

- 账号被流量额度挡住时，调大额度、给套餐或发流量包之后**立即恢复**，不用等下个月。
- 套餐到期后，账号回到 `hub.yaml` 的额度。写在账号上的套餐如果已经不在 `hub.yaml` 里，它不再起作用，用户列表里会标出来。
- 单独设的额度没有到期时间，要管理员自己改回去。

### 整个中继

来自中继的 `bridge.yaml`。改动会重建引擎并断开全部连接。

| 项 | `init -hub` 写的值 | 含义 |
|---|---|---|
| `limit` | 16384（上限 32768） | 全部设备通道的总数，空闲的和承载中的都算 |
| `pool` | 8 | 每个服务的基础空闲通道数 |
| 可登记的服务总数 | `limit ÷ (2 × pool) − 配置里的路由数` = 1024 | 满了以后不能再新增：「服务器的容量已满，暂时不能增加新的服务。」 |
| `queue` | 2048（上限 8192） | 全局同时等待空闲通道的请求数 |
| 已认证访客上限 | `limit + queue` = 18432 | 含排队 |
| 访问端的预备连接 | `limit` = 16384 | 全部 `whale connect` 预先保持的连接合计，每个默认 4 条（`--pool`，1 到 16）。每个服务另以 `limits.streams` 为限，默认 32 条 |
| 未认证握手上限 | `min(limit + 2 × queue + 路由数, 8192)` = 8192 | 还没出示证书的连接总数 |
| 同一来源的未认证握手 | 256 | 一个 IPv4 地址或一个 IPv6 /64。回环、私有和链路本地地址不计 |
| `rate` | 536870912（512 MiB/s） | 每条流每个方向的速率上限 |
| `burst_pool` | 16 | 每个服务可临时增加的通道数，受剩余额度限制 |

- **容量按服务算，不按设备算。** 每个服务预留 `pool` 条空闲通道和同样多条在用通道。1024 个服务，在每个账号都用满 5 台设备、每台 8 个服务的时候只够 25 个账号；开放给公众时，请按预期的服务数定 `limits` 和 `limit`。
- 接近上限、又有很多服务同时超过 `pool` 条并发流时，设备补拨的通道会被拒绝（事件 `device_limit`），流结束后恢复。
- 预备连接是空着的：它不占设备通道，也不计入 `streams`，用到的那一刻才算一条流。两个上限里任何一个满了，多要的预备连接被拒绝，`whale connect` 在它的输出里记一条 `register_failed`，隔几秒再要；这期间连到它的连接照常承载，只是每条都要现连。一个服务的名额默认够 8 个默认设置的 `whale connect` 同时用；`limits.streams` 设得比 4 小时，默认设置的 `whale connect` 也会有一部分要不到。
- 要容纳更多，把 `limit` 调到最多 32768（`pool` 为 8 时是 2048 个服务），或者调小 `pool`。再多就需要另一套部署，目前不支持多实例。
- 中继启动时核对进程能打开的文件数，低于 `2 × limit + queue + 256` 就记 `file_limit` 警告。Compose 模板给的 65536 够默认值用（需要 35072）；`limit` 调到 32768 时不够，要同时调高 `nofile`。
- 握手名额被占满时记 `handshake_limit`，同一来源超过 256 时记 `source_limit`。中继前面如果有按公网地址转发的四层代理，所有设备会来自同一个地址，共用这 256 个名额。
- 设备掉线超过 30 秒后，找它的请求不再排队，立即得到「不在线」。所以关机的设备不占 `queue`。
- Compose 模板给容器 4 核、1 GB 内存、512 个进程、65536 个描述符。实际占用见 [performance.md](performance.md)：各种负载下的数字是 0.3.0 的，0.4.0 的复测里各端多占不到 1 MiB。调大 `limit` 前请先按那里的方法测一遍内存。
- **空着的预备连接也占内存。** 实测每条约 30 kB 常驻内存，每分钟约 0.7 毫秒 CPU 用于心跳（只量过一次，到 330 条为止，见 [performance.md](performance.md#预备连接的代价)）。按比例推算，16384 条全满约 0.5 GiB，是模板给容器的一半；`whalebridge_connections{kind="standby"}` 是当前的条数。

### 限流

全部按固定窗口计数，写在代码里，不可配置。

| 对象 | 上限 | 适用于 |
|---|---|---|
| 每个来源 IP | 每分钟 900 次 | 接口、`link` 地址、网页服务的登录跳转、设备的签名请求，合并计数 |
| 每个来源 IP | 每分钟 2400 次 | 网页域名上的请求 |
| 每个来源 IP | 每分钟 60 次 | 带 API 密钥或 ticket 的调用，加上对无效地址和域名的请求，合并计数 |
| 每个来源 IP | 每分钟 240 次 | 设备的签名请求，单独计数 |
| 每个来源 IP | 每分钟 30 次 | 发起网页登录、登录回调，合并计数 |
| 每个来源 IP | 每 10 分钟 20 次 | `whale login` 申请验证码 |
| 每个来源 IP | 每分钟 600 次 | `whale login` 轮询。超限时回答 429，命令行会继续等 |
| 每个来源 IP | 每分钟 120 次 | 下载 |
| 每个账号 | 每分钟 40 次 | 在批准页查看验证码 |
| 每个账号 | 每分钟 240 次 | 写操作 |
| 每个账号 | 每分钟 120 次 | 查看流量明细 |
| 每个管理员 | 每分钟 20 次 | 导出一个账号 |
| 每个管理员 | 每分钟 60 次 | 查一个地址、ID 或名字是谁的 |
| 每个账号 | 每小时 60 次 | 登记设备 |
| 每台设备 | 每分钟 240 次 | 设备的签名请求 |
| 每台设备 | 每小时 6 次 | 证书续期 |

- 用 API 密钥的脚本请注意：同一个 IP 上所有带密钥的调用合起来每分钟 60 次，读取也算。
- 许多用户共用一个出口 IP（公司网络、运营商级 NAT）时，这些是他们合起来的额度。
- 限流表最多同时计 100000 个键。满了以后，还没有在计数的来源一律被拒，已经在计数的不受影响；窗口结束后在下一次例行整理（每 30 秒）时让出位置。按完整 IP 计键，面对大量来源地址（尤其是 IPv6）时仍可能被占满。需要时请在 nginx 或更前面的一层按网段限流。
- 来源 IP 取自 `proxy_header`，配置不当会让限流失效或全站共用额度，见 [configuration.md](configuration.md#来源地址proxies-与-proxy_header)。

### 其他上限

| 项 | 值 |
|---|---|
| 接口请求体 | 64 KiB（nginx 模板 256 KB） |
| 请求头 | 16 KiB |
| 等待批准的命令行登录 | 总共 5000；同一来源 12 个，再发起就顶掉它自己最旧的一个 |
| 进行中的网页登录 | 总共 20000；同一来源 20 个，规则同上 |
| 记住的设备签名（防重放） | 200000。记不下时设备的请求暂时被拒（503），不会放行无法判断的请求 |
| 网页服务的通行证 | 总共 100000 |
| 数据库连接 | 最多 8 个，空闲保留 2 个 |
| 单条数据库语句 | 5 秒。PostgreSQL 连着 7 秒没有任何回音时，放弃这条连接 |

等待中的登录、签名和通行证只在内存里，重启即清空；网页服务的访问者会被重新带去登录一次。

#### 数据库没有回音

线路断了却没有报错，或者表被别的程序锁着的时候，门户这样做：

- 已经连上的设备和正在用的服务不受影响。登录、控制台和 API 密钥的调用要等上几秒，然后回答 503。
- 用完了本月流量的账号照样在下一次结算时断开，不等数据库。
- 流量、设备事件和设备的情况先留在内存里，每 30 秒再试一次，恢复之后补上。一轮里已经等过一次没等到的，剩下的留到下一轮，不会一条一条地等下去。
- 这时停止门户会慢一些，见[升级与回滚](#升级与回滚)。没写进去的那些随进程一起没有了。

<a id="流量没有配额"></a>

### 直连

0.5.0 起才有。同一个账号的两台电脑之间打得通时，`whale connect` 的数据不经过中继。运营者要知道的：

| 事情 | 情况 |
|---|---|
| 计量和限额 | **直连上的数据不计流量、不计额度、不限速，也不占并发上限。** 它不经过这台服务器，量不到，也不花这里的带宽 |
| 还管得了的 | 暂停服务、吊销或移除设备、停用账号、额度用完、移出允许名单，直连和经中继的连接一样立刻断开。中继重启时全部直连断开，重启完两边自己重新建立 |
| 看得到的 | 有几对在直连：`/metrics` 的 `whalebridge_direct_connections`、`/vitals` 的 `direct`、门户接口里每个服务的 `direct`。一条路由同时最多 16 对 |
| 要开的端口 | 和中继端口同号的 UDP。只开了 TCP 时，不在同一个网络的电脑不直连，照常经中继，不是故障 |
| 关掉 | 在中继的 `bridge.yaml` 里写 `direct: off`，然后重启中继。这个键在中继上不热更新：只改文件不重启，程序会报“中继的 direct 变化需要重新启动”并继续用原来的设置。重启之后不再安排直连，UDP 端口也不再打开 |

关于 UDP 端口：

- 它只回答“我看到你从哪个地址来”，答复不比问询长，每秒答复的次数有上限（每个来源地址每秒 20 次、最多攒下 100 次，合计每秒 2000 次），不认的数据报直接丢掉。详见[安全模型](security.md#513-直连)。
- [deploy/compose.hub.yaml](../deploy/compose.hub.yaml) 用的是主机网络，程序自己会打开这个端口，只要云厂商的安全组和主机防火墙放行。
- [compose.yaml](../compose.yaml) 把它和 TCP 端口一起发布。
- **来源地址要原样到达程序。** 经过会改写来源地址的转发（Docker Desktop、无根模式的 Docker、关掉了 iptables 的 Docker、放在前面的四层负载均衡）时，中继看到的是转发那一层的地址，告诉两端的也就是它，跨网络的直连因此建不起来。建不起来时数据照常经中继。Linux 上默认设置的 Docker 没有这个问题。
- 打不开这个端口时中继照常启动，日志里有一行 `reflect_unavailable`。
- 设备上运行 `whale netcheck`，“直连”一项会说中继的 UDP 有没有回应。

官方门户的中继在 2026-12-26 升级到 0.5，会安排直连；它的 UDP 端口（和 TCP 同号）在主机防火墙和云安全组上都是放行的，从外面的一台电脑问过，有回应。

### 流量

`limits.quota` 是每个账号每个自然月（UTC）可以经过的字节数，上下行相加，名下所有服务合计。直连上的数据不在其中，见[直连](#直连)。有套餐或被管理员单独设过的账号按自己的数字算，见[每个账号、设备和服务](#每个账号设备和服务)。

| 环节 | 行为 |
|---|---|
| 计量 | 中继按服务计数，每 30 秒结算一次到 `wb_usage` |
| 用完 | 最迟约 30 秒内断开现有的流；新的请求回答 403「这个地址所属的账号本月的流量额度已经用完。」；容器日志记 `quota_reached` |
| 登记 | 设备和服务都保留，设备照常在线 |
| 恢复 | 下个 UTC 月自动恢复。把 `quota` 调大、给这个账号套餐或单独调大额度、账号买到或被发了流量包，都会立即恢复 |
| 流量包 | 本月额度用完之后才开始用。超出额度的部分在结算时记到最早到期的那个包上；用不完的留到下个月，到期作废。每月不限流量的账号用不到它 |

- 默认是 0，**不限**。对任何 GitHub 账号开放又没有设额度时，门户会记 `no_quota`。
- 结算有间隔，额度会被超出一点：最多是 30 秒里能传的量。高带宽主机上请同时用 `limits.rate` 压住单条流的速率。
- 经过服务器的流量入站和出站各算一遍。计费按出站算的主机，付费的字节数约等于这里的数字。
- 云厂商的流量告警和带宽上限仍然应当设，作为最后一道。

查谁用得多（PostgreSQL）：

```sql
-- 本月，按账号
SELECT u.login, g.bytes
FROM wb_usage g JOIN wb_users u ON u.id = g.uid
WHERE g.period = to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM')
ORDER BY g.bytes DESC LIMIT 20;

-- 累计，按服务
SELECT u.login, d.name AS device, s.name AS service, t.up, t.down, t.streams
FROM wb_totals t
JOIN wb_services s ON s.id = t.route
JOIN wb_devices d ON d.id = s.device
JOIN wb_users u ON u.id = s.uid
ORDER BY t.up + t.down DESC LIMIT 20;
```

`up` 是发往设备的字节数，`down` 是返回的。`wb_usage` 保留 13 个月。

#### 流量明细

每个账号的人看得到自己的明细，管理员看得到全部。每个服务传了多少，按小时和按天各记一份：

| 表 | 一行是什么 | 保留 |
|---|---|---|
| `wb_traffic_hours` | 一个服务在一个小时（UTC）里的上行、下行字节和新开的流 | 35 天 |
| `wb_traffic_days` | 一个服务在一天（UTC）里的，同上 | 400 天 |

- 和 `wb_usage` 用的是同一次结算、同一笔数，所以一个月里每天的 `up + down` 加起来就是这个账号那个月的用量。升级到这个版本之前的没有明细，也补不出来。
- 接口的回答里有两个时刻：`kept` 是保留到哪里，更早的已经删了；`since` 是从什么时候起才有记录，取 `kept` 和这个门户开始记明细的时刻中较晚的一个。在 `since` 之前就结束了的那些段，0 只说明没有记，不说明没有流量；`since` 落在中间的那一段只记了后面一部分。中途退回旧版本运行过的话，那段时间也是 0，从回答里看不出来。
- 写不进数据库时先留在内存里，下一轮连同新的一起写。写的是这个小时的总数而不是增加了多少，所以重写不会多算。门户被强行结束（断电、`kill -9`）时，最近 30 秒的会丢，`wb_usage` 也是这样。
- 服务和设备移除之后，它们的明细还在，行里留着当时的名字。
- `bridge.yaml` 里手工配置的路由也记，账号写的是 0。
- 占多大：一个服务一直有流量，最多 840 行加 400 行。用 SQLite 量过，100 个这样的服务一共 12.4 万行，约 21 MB。没有流量的小时不写。

`direct_up`、`direct_down` 是**直连**上的字节数，经不到中继，是接出服务的那台电脑自己报来的：

- 只供参考。门户核对不了，报多少记多少；**不计入额度、流量包和 `wb_usage`**，接口里总是单独列出。
- 每次和门户对账时报一次（平时 15 分钟），记在报来的那个小时里，所以会晚一些。程序正常退出时再报最后一次；被强行结束，或服务在两次对账之间被移除，那一段就没有了。
- 0.6.1 和更早的设备不报，看上去是 0。
- **门户比设备晚升级时，图上会有一个尖峰。** 设备报的是程序启动以来的总数，门户第一次收到时，把之前攒下的全部记在那一个小时里。只有这一次，不是那个小时真的传了这么多。
- 为了不重复计数，门户在 `wb_direct` 里记着每台设备上次报到哪里，不用管它。

接口：

| 接口 | 谁能用 | 给什么 |
|---|---|---|
| `GET /api/v1/traffic` | 每个人自己登录之后；有 `read` 权限的 API 密钥 | 自己账号的 |
| `GET /api/v1/admin/traffic` | 管理员 | 整个门户的，另列出传得最多的账号、设备和服务；加 `user=<GitHub 数字 ID>` 只看一个账号 |

参数都可以不写：`span=hour` 或 `day`（默认按小时），`from`、`to`（RFC 3339，默认最近 24 小时或 30 天），`device`、`service`（只看一个），`limit`（列出多少项，1 到 100）。一次最多 900 段。没有流量的段也在，值是 0。

用 SQL 查（PostgreSQL）：

```sql
-- 最近 7 天，每个账号每天多少
SELECT to_char(to_timestamp(t.at) AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day, u.login, SUM(t.up + t.down) AS bytes, SUM(t.direct_up + t.direct_down) AS direct
FROM wb_traffic_days t JOIN wb_users u ON u.id = t.uid
WHERE t.at >= extract(epoch from now() - interval '7 days')
GROUP BY 1, 2 ORDER BY 1 DESC, 3 DESC;

-- 昨晚 20 点到 24 点（UTC）是谁、哪台设备的哪个服务
SELECT u.login, t.device_name, t.service_name, SUM(t.up) AS up, SUM(t.down) AS down, SUM(t.streams) AS streams
FROM wb_traffic_hours t LEFT JOIN wb_users u ON u.id = t.uid
WHERE t.at >= extract(epoch from timestamptz '2026-12-25 20:00+00') AND t.at < extract(epoch from timestamptz '2026-12-26 00:00+00')
GROUP BY 1, 2, 3 ORDER BY SUM(t.up + t.down) DESC LIMIT 20;
```

`at` 是那一段开始的时间，以秒计。最近 30 秒以内的还没有写进表里。

## 套餐、流量包与收款

不写 `hub.yaml` 的 `billing` 一节，这一章的东西都不存在，门户和以前一样。

### 卖什么

两样，名字、内容和价钱都由你在 `hub.yaml` 里定：

| | 是什么 | 怎么算 |
|---|---|---|
| 套餐 `billing.plans` | 在有效期内改掉账号的几项额度，例如设备更多、每月流量更多 | 按月卖，一次可以买 1 到 36 个月。一个账号同一时间只有一个套餐 |
| 流量包 `billing.packs` | 一笔流量，本月额度用完之后接着用 | 一次性。有效期内用不完的跨月保留，到期作废。可以同时有多个，先用最早到期的 |

```yaml
billing:
  plans:
    - id: plus                 # 小写字母、数字和连字符，最多 24 个。卖出去之后不要改
      name: 进阶版              # 网页上显示的名字，最多 40 个字
      note: 10 台设备，每月 200 GiB    # 一句说明，最多 120 个字，可以不写
      price: 9.90              # 每月，人民币元，最多两位小数
      limits:                  # 只写它改变的那几项，其余跟着上面的 limits
        devices: 10
        quota: 214748364800
  packs:
    - id: p50
      name: 50 GiB 流量包
      price: 5.00
      bytes: 53687091200       # 至少 1 MiB
      days: 90                 # 买到之后有效多少天，1 到 3650
```

这只是写法的示例，不是建议的定价。各项的取值范围见 [configuration.md](configuration.md#套餐流量包与收款billing)。

- 只写 `plans`、`packs` 而不接支付平台也可以：网页上看得到有哪些，但不能买，由管理员[发给账号](#给一个账号单独调)。
- 续费同一个套餐，时间接在原来的到期时间后面。换成另一个套餐，新套餐从付款那一刻算起，原套餐剩下的时间按价钱折算进去：例如还剩 30 天的 9.90 元套餐，换成 19.80 元的，折成 15 天。
- 改 `price` 只影响之后下的订单。改 `limits` 对正持有这个套餐的账号 3 秒内生效。
- **把一个套餐从 `hub.yaml` 里删掉，持有它的账号立即失去它给的额度**（钱不会自动退）。要停售而不影响已经买的人，目前没有“下架但保留”的开关：先留着，等他们到期。
- 流量包有多少流量、有效多少天，在下单时就记在订单上。之后改 `bytes`、`days`，或把它从 `hub.yaml` 里删掉，都不影响已经下单的和已经买到的。
- 套餐不一样，它给的额度一直跟着 `hub.yaml`。有人下了单、还没付款，你就把这个套餐删了：钱到账时套餐照样记在账号上，日志里记一条 `plan_missing`，等 `hub.yaml` 里重新有它才起作用。

### 接入易支付

门户对接的是易支付（彩虹易支付）的 V2 接口，RSA 签名。只用到“跳转到收银台”这一种下单方式和平台的付款通知，不做退款、不主动查单。

1. 在易支付的商户后台取三样：**商户 ID**、**商户私钥**（你自己生成，公钥交给平台）、**平台公钥**。
2. 把两把密钥各放进一个文件，和 `hub.yaml` 同一个目录，权限 600，属主和 `github.secret` 一样：

   | 文件 | 内容 |
   |---|---|
   | `epay.key` | 商户私钥。PEM 文件，或后台页面上那一长串 base64，都可以 |
   | `epay.pub` | 平台公钥。同上 |

3. 在 `hub.yaml` 的 `billing` 下面加：

   ```yaml
     epay:
       url: https://pay.example.com/     # 支付平台的地址，必须是 https
       pid: "1001"                       # 商户 ID
       channels: [alipay, wxpay]         # 平台给你开通的支付方式，不写就是这两个
   ```

4. 在副本上跑一遍 `whale check`，应当有一行「套餐 N 个，流量包 N 个，已接入易支付：账号可以在网页上购买」。密钥文件缺了或格式不对，这里就会报错，报错里不带密钥的内容。
5. 替换 `hub.yaml`，3 秒内生效，不用重启，不断开任何连接。

下单时门户把两个地址告诉平台，**不需要在平台后台另外填**；如果平台要求登记回调域名，填门户的域名：

| 地址 | 谁来访问 | 作用 |
|---|---|---|
| `<url>/api/v1/billing/epay/notify` | 支付平台的服务器 | 付款通知。必须能从公网访问：nginx 模板里 `location /` 已经放行，前面另有防火墙或 CDN 的话不要拦它 |
| `<url>/billing/return` | 付完款的人的浏览器 | 回到控制台的「套餐与用量」 |

### 钱和东西怎样对上

| 环节 | 门户做什么 |
|---|---|
| 下单 | 先在 `wb_orders` 里记一张“待付款”的订单，再把人送到平台的收银台。订单号以 `wb` 开头，后面是时间（到毫秒）和随机数，只有小写字母和数字。金额按下单那一刻 `hub.yaml` 的价钱算 |
| 平台通知 | 用 `epay.pub` 核对签名，核对商户 ID，通知里的时间和服务器相差不能超过 5 分钟。任何一项不对，回答 `fail`，什么也不给 |
| 入账 | 通知说“已付款”，并且**金额和订单一致**，才把订单改成已付款，并在同一次数据库事务里给出套餐或流量包。回答 `success` |
| 重复的通知 | 平台会重发，浏览器回跳也带着同样的内容。已付款的订单不再给第二次，照样回答 `success` |
| 留痕 | 审计里有 `order.create`、`order.paid`；容器日志里有 `order_paid` |

- 门户不经手也不保存任何付款信息：卡号、支付账号都只在平台那边。门户知道的只有订单号、金额、支付方式和平台的交易号。
- 一个账号一小时最多下 12 张订单。没有付款的订单一直留着，状态是待付款，不占用任何东西。
- 管理员在管理后台的「订单」里看全部订单，接口是 `GET /api/v1/admin/orders?limit=<1 到 500>`。

查账（PostgreSQL）：

```sql
-- 最近的已付订单
SELECT o.id, u.login, o.title, o.amount / 100.0 AS yuan, o.channel, o.trade, to_timestamp(o.paid) AS paid
FROM wb_orders o JOIN wb_users u ON u.id = o.uid
WHERE o.status = 'paid' ORDER BY o.paid DESC LIMIT 50;

-- 谁有套餐，到什么时候（plan_until 为 0 是长期）
SELECT u.login, a.plan, CASE WHEN a.plan_until = 0 THEN NULL ELSE to_timestamp(a.plan_until) END AS until, a.own, a.note
FROM wb_accounts a JOIN wb_users u ON u.id = a.uid;
```

`amount` 以分为单位。

### 退款与撤回

门户**不会自己退款**，也不知道你在平台那边退了款。要退：

1. 在易支付的商户后台按交易号退款（交易号在订单的 `trade` 里）。
2. 退的是套餐：在管理后台的「用户管理」里点这个账号的「调整」，把套餐拿掉，或把到期时间改回去。
3. 退的是流量包：在同一个地方找到那个流量包（上面写着是哪张订单买的），点「收回」。已经用掉的流量不会退回去。接口是 `DELETE /api/v1/admin/users/<GitHub 数字 ID>/packs/<流量包 ID>`。

订单本身不会变，仍然是“已付款”：门户里没有“已退款”这个状态，退没退以平台后台为准。

### 出了问题

| 现象 | 检查与处理 |
|---|---|
| 付了款，套餐没到 | 多半是平台的通知没有到门户。看容器日志有没有 `order_paid` 或 `order_unsettled`；看 nginx 日志里有没有对 `/api/v1/billing/epay/notify` 的请求。没有请求：平台到门户的网络不通，或被防火墙、CDN 拦了。平台一般会重发几次；仍然没有的，在平台后台核实这笔钱确实到了，再由管理员手工发给账号 |
| 日志里出现 `order_unsettled` | 平台带着有效的签名说某张订单已付款，门户却没能入账，后面写明原因：「没有这个订单」是订单号不在这个门户的库里（换过数据库，或同一个商户号给别的系统用了）；「金额和订单不符」是平台说的金额和订单上的不一样，**不要手工放行，先查清楚**；其余的是数据库当时写不进去，平台重发时会再试 |
| 日志里出现 `plan_missing` | 有人买的套餐在付款到账时已经不在 `hub.yaml` 里。钱已经收了，套餐记在了账号上但不起作用：把这个套餐加回 `hub.yaml`，或给这个账号换一个套餐并在平台后台处理差价 |
| 通知一律回答 `fail`，日志里什么都没有 | 签名对不上：`epay.pub` 不是这个平台的公钥，或 `pid` 写错了。服务器时间不准也会这样（相差超过 5 分钟） |
| 收银台报签名错误 | `epay.key` 和交给平台的那把公钥不是一对 |
| 网页上不能买，只显示有哪些套餐 | 没有 `billing.epay`，或它没有加载成功：`whale check` |

对接只用测试里扮演的平台验证过，见[尚未验证](#尚未验证)。上线前请用一笔最小金额的真实订单走一遍。

## 日常巡检

```sh
# 容器是否健康
docker inspect -f '{{.State.Health.Status}}' whalebridge-relay

# 磁盘上的配置是否有效，中继证书何时到期
docker exec whalebridge-relay /whale check -config /etc/whalebridge/bridge.yaml

# 诊断：版本、热重载是否失败、手工配置的路由
docker exec whalebridge-relay /whale diagnose -config /etc/whalebridge/bridge.yaml

# 正在运行的版本与修订
docker exec whalebridge-relay /whale version

# 最近的事件
docker logs --since 1h whalebridge-relay

# 从外部看
curl -fsS https://bridge.example.com/healthz
curl -fsS https://bridge.example.com/api/v1/public/summary
```

每条能说明什么、不能说明什么：

| 检查 | 说明 | 不说明 |
|---|---|---|
| 容器 `healthy` | 进程在，管理端应答，**磁盘上的配置能通过校验**（含证书有效期） | 数据库、中继端口、nginx |
| `/healthz` | nginx 到门户这一段是通的 | 数据库。它恒返回 `ok` |
| `/api/v1/public/summary` | 门户在应答 | 数据库，以及有多少设备在线：那要用管理员账号在 `/admin` 里看 |
| `whale diagnose` | `ReloadFailed`、中继证书到期日、`bridge.yaml` 里配置的路由 | **不含门户里的设备和服务**，它们在控制台里看 |

容器变成 `unhealthy` 不一定是进程出了问题：健康检查会重新读磁盘上的配置，改坏了配置或证书过期也会这样。先运行 `whale check` 看它怎么说。

检查数据库是否可用，用一把只读的 API 密钥请求 `/api/v1/me`（放在 `Authorization` 头里，写法见 [cli.md](cli.md#环境变量)里的 `WHALE_KEY`）：数据库不可用时返回 503，错误码 `unavailable`。

建议每周看一次：

- 中继证书到期日。
- `wb_audit` 里有没有异常的 `login.denied`、`cli.refuse`、成批的 `device.enrol`。
- `wb_usage` 的增长。
- 磁盘：容器日志、nginx 日志、数据库。
- 服务器时钟。设备签名请求的时间戳只容许相差 10 分钟。

## 升级与回滚

**顺序：先门户和中继，后设备。** 新门户认得旧设备，反过来没有保证：设备从自己的门户取更新，门户没升级时它们本来也不会先升。

| 环节 | 行为 |
|---|---|
| 容器替换 | 旧进程收到停止信号后停止接受新连接，最多等 `drain`（默认 20 秒）让现有的流结束，再把流量和事件写进数据库。Compose 模板给了 35 秒的宽限，平时足够。PostgreSQL [没有回音](#数据库没有回音)时，光是写数据库这一步在测试里就用了 17 秒，加上等流结束可能超过 35 秒，进程会被强行结束；丢掉的是那些本来也写不进去的记录 |
| 对用户的影响 | 所有流中断一次。设备在头 5 分钟里每隔一秒左右试一次，中继一回来就连上，见[重连的节奏](architecture.md#重连的节奏)。中继启动后的 30 秒内，找设备的请求会等它连回来，而不是立刻回答「不在线」 |
| 健康检查失败 | 脚本自动换回上一个镜像和上一套下载文件，**不换回数据库**。新版本已经转换过数据库时，上一个版本不肯在它上面启动：脚本会说明原因和两条出路，然后停下，见[回滚](#回滚) |
| 设备 | 从门户的下载目录取到新版本后自动更新，见[设备的自动更新](#设备的自动更新) |

### 从 0.3 升级

0.4 换了数据库的表结构（`wb_meta` 里的 `schema` 从 `1` 变成 `2`），第一次启动时自动迁移，整个过程在一个事务里：

| 0.3 | 0.4 |
|---|---|
| 一台电脑（`wb_bridges`） | 一台设备，加上它的一个服务：名字 `orca`，协议 `ws`，访问方式 `link`。**地址不变**，暂停状态保留 |
| 接入端登记 | 一台设备，并列进那个服务的允许名单。没有接入端登记的，名单里只有提供服务的设备自己，要让别的设备用 `whale connect` 访问，主人自己放开 |
| 账号、API 密钥、会话、审计、累计流量 | 原样保留 |
| 旧的表 | 留着不动，供回滚用 |

步骤：

1. **先备份数据库**，见[备份数据库](#备份数据库)。
2. `hub.yaml` 不改也能启动：`limits.bridges` 当作 `limits.devices`，`limits.access` 不再起作用。建议改成新的键，并决定要不要设 `quota` 和 `tunnel.domain`。
3. 按[上线](#七上线)部署 0.4。看日志里有没有迁移失败的提示：「门户数据库没能从旧版本的格式升级，原来的数据没有改动：…」。
4. 核对设备数与升级前的电脑数加接入端数相符，抽查一两个地址仍然能用。

升级之后：

- 0.3 的设备端照常工作：报到、续期、注销走保留的兼容接口。自动更新开着的会自己升到 0.4。
- 0.3 的程序**不能新登录**：门户回答 426 `upgrade_required`，提示先升级。
- 设备升级到 0.4 之后，第一次启动时把原来的登记写成新格式的 `whale.yaml`，其中有一个名叫 `orca` 的服务。原来的文件不动。目标既不在本机也不在私有网段的，不再接出，要用 `whale service update orca --target …` 重新指定。

迁移有测试覆盖：用构造的 0.3 数据库，在 SQLite 和 PostgreSQL 18 上都跑过。官方门户也做过从结构 1 到 2 的转换，账号和记录原样保留，但那时它上面还没有电脑，**电脑和接入端的转换没有在真实数据上验证过**，升级之前请先拿备份在隔离的库上启动一次 0.4 试试。

### 回滚

同一表结构之间：

```sh
sudo /opt/whalebridge/deploy-hub.sh --rollback
```

- 只能回到**上一次**部署，镜像和下载文件一起换回。再执行一次会换回来。
- 退回 0.5.0 或更早的版本之前，**先把 `hub.yaml` 里的 `billing` 一节拿掉**：旧程序不认识这个键，见到它不肯启动。数据库不用动：套餐、流量包和订单在另外三张表里（`wb_accounts`、`wb_packs`、`wb_orders`），旧程序不看它们，照常启动；这期间所有账号都按 `hub.yaml` 的 `limits` 算，流量包不计。再升回来时，套餐、流量包和订单都还在。这条路在 SQLite 上用发布的 0.5.0 程序试过，PostgreSQL 上没有。
- 退回 0.6.1 或更早的版本时，流量明细、设备的情况、设备事件和登录的情况也是这样：它们在另外六张表里（`wb_traffic_hours`、`wb_traffic_days`、`wb_direct`、`wb_facts`、`wb_events`、`wb_logins`），旧程序不看它们，照常启动。原有的表里只有 `wb_audit` 在末尾多了一列 `name`（操作记录里当时的名字），它有默认值，旧程序照常读写，只是那时写下的记录没有名字。退回去的那段时间不记，再升回来时以前记的还在，从那时起接着记。只是旧程序也不会清理它们，长期停在旧版本上又在意里面的来源 IP 时，可以整张删掉，新程序启动时会重建空的。在 SQLite 上用 0.6.0 的程序试过一个来回，PostgreSQL 上没有。
- 更早的镜像还在本机时，可以手工把 `.env` 的 `WB_IMAGE` 改成它再 `docker compose up -d`，下载文件自己对应处理。

从 0.4 退回 0.3，旧程序见到更高的 `schema` 会拒绝启动，要先把它改回去：

```sh
cd /opt/whalebridge && docker compose stop
psql -h 127.0.0.1 -U whalebridge whalebridge \
  -c "UPDATE wb_meta SET v = '1' WHERE k = 'schema'"
sudo /opt/whalebridge/deploy-hub.sh --rollback
```

旧程序读的是留下来的旧表，所以：

| 会丢失 | 说明 |
|---|---|
| 0.4 期间新登录的设备、新接出的服务 | 旧表里没有它们。设备会得到「已移除」，十几分钟后清理本机登记 |
| 0.4 期间的改名、换地址、暂停、吊销、允许名单 | 恢复成升级那一刻的样子。**吊销过的要重新吊销，换过的旧地址重新有效** |
| 之后再次升级到 0.4 | 从旧表重新迁移，先清空 `wb_devices` 和 `wb_services`。上面两类改动不会回来 |

部署脚本自动换回失败、并且说明原因是数据库已经转换时，镜像和下载文件已经换回到位，不要再运行 `--rollback`（那次部署没有成功，没有记下可以回到的版本）。改完 `schema` 之后用 `docker compose --project-directory /opt/whalebridge up -d` 启动即可；或者不退，查明新版本没有起来的原因，修好后重新部署它。

所以决定要不要回滚，应当在升级后尽早做。用自带 SQLite 时，同一条语句对 `relay/data/hub.db` 执行（容器里没有 `sqlite3`，在主机上装一个）。这条回滚路径在 PostgreSQL 上演练过一次（2026-12-25，官方门户数据库的副本）：0.3 在转换过的库上拒绝启动，执行这条语句之后正常启动。SQLite 上没有演练过。

**回滚门户不会让已经升级的设备降级。** 自动更新只升不降。0.4 的设备连 0.3 的门户不在支持范围内。发现新版本有问题时，除了回滚门户，还需要尽快发布一个版本号更高的修复版，见 [releasing.md](releasing.md#出了问题怎样退回去)。

### 只改配置

| 改动 | 影响 |
|---|---|
| `hub.yaml` 的策略（名单、限额、`tunnel.domain` 等） | 3 秒内生效。被名单新挡住的账号，名下设备的连接随即断开；其余连接不受影响 |
| `bridge.yaml`、证书、`admin.token` | 3 秒内生效，**断开全部连接** |
| `hub.yaml` 的 `url`、`listen`、`database`，或 `database.secret` | 需要重启容器 |

### 设备的自动更新

- 后台服务启动 2 到 5 分钟后第一次检查门户的 `/dl/RELEASE.json`，之后每 6 到 7 小时一次。
- 依次核对：清单的签名、版本更高、大小与 SHA-256、能运行并报告同一个版本、用这台设备的登记预检一次中继和门户。预检只有新程序不行时才算失败，累计两次就不再自动尝试这个版本。
- 换上之后先试用：旧程序留在旁边，新程序连上中继才算确认。启动 3 次都连不上，就换回旧版本并跳过这个版本。门户不通、账号停用时不下结论。
- 被跳过的版本显示在 `whale status` 里。更高的版本照常更新；手动 `whale update` 会重试被跳过的那个。
- 用 deb、rpm、MSI、Scoop、Homebrew 安装的不自己更新，由包管理器负责。
- 用户可以用 `whale update --auto off` 关掉。
- 要按住某个版本不发给设备：不要把它放进门户的下载目录。目录里没有带签名的清单，自动更新就不会发生。注意目录**整个不存在或为空**时，门户会把下载转到 `repo` 的发布页，见 [configuration.md](configuration.md#下载目录)。

手工模式从 0.2.0 升级的顺序与兼容性见 [migration.md](migration.md)。

## 管理端

中继的管理端提供 `/health`、`/diagnose`、`/metrics`、`/vitals` 和一个本机网页。两条不可放松的规则：

1. **只听回环。** `admin` 只接受回环地址，写别的会被拒绝加载。不要用 nginx 把它代理出去。
2. **没有匿名访问。** 每个路径都要 HTTP Basic 认证，用户 `admin`，口令是 `admin.token` 的内容。

从自己的电脑访问：

```sh
ssh -N -L 19441:127.0.0.1:19441 <服务器>
# 然后在浏览器里打开 http://127.0.0.1:19441/
```

- 用主机网络部署门户时**不要**给 `run` 加 `-container`。它会让管理端和门户改为监听所有地址。`deploy/compose.hub.yaml` 里的命令已经是不带它的。
- `-container` 只用于仓库根目录 `compose.yaml` 那种专用 Docker 网络：容器内监听所有地址，再由 Docker 只发布到宿主机的 `127.0.0.1`。
- `admin.token` 是 `init` 生成的 64 位十六进制随机串。更换方法见 [configuration.md](configuration.md#管理口令)。
- 这个网页只管 `bridge.yaml` 里配置的路由。门户里的设备和服务在门户的控制台里管理，凭 GitHub 登录和 `admins` 名单，与这里无关。

## 滥用处置

### 有哪些手段，没有哪些

| 有 | 没有 |
|---|---|
| 停用账号、`block` 名单、`allow` 邀请制 | 管理员单独暂停或移除别人的一台设备、一个服务 |
| 每账号的月流量、设备数、服务数、并发、速率，可以给某个账号单独设 | 自动按用量降级或封停 |
| 按来源 IP、账号、设备的请求限流；同一来源的握手名额 | 按来源 IP 的封禁名单（请在防火墙或 nginx 做） |
| 审计管理动作，保留 180 天 | 记录谁访问了哪个服务、访问了什么 |
| 设备端只能把目标指向本机，除非它的主人明确放开 | 内容检查、举报入口、自动识别恶意站点 |

`public` 服务会让你的域名出现在别人提供的网页上。开放注册之前，请先准备一个能收到举报的联系方式，并想好收到之后怎么做。门户没有现成的举报页面。

### 谁能做什么

| 操作 | 谁能做 | 效果 |
|---|---|---|
| 暂停服务 | 设备的主人 | 立即断开它的连接；地址保留 |
| 更换地址 | 设备的主人 | 旧地址立即失效并回答 404，经它进来的流立即断开 |
| 吊销设备 | 设备的主人，或设备自己（`whale logout`） | 那把密钥立即失效，设备、服务和地址保留；重新 `whale login` 即可再登记 |
| 移除设备 | 设备的主人，或设备自己（`whale uninstall`） | 设备、服务、地址一并删除 |
| 删除 API 密钥 | 密钥的主人 | 立即失效 |
| 停用账号 | 管理员 | 名下的服务全部算作暂停：已有的流立即关闭，地址回答 403，设备连不上中继；网页会话结束；API 密钥被拒。登记保留 |
| 恢复账号 | 管理员 | 可以重新登录；设备自动连回，地址不变 |
| 给一个账号单独设额度、给或拿掉套餐、发流量包、写备注 | 管理员 | 立即生效，见[给一个账号单独调](#给一个账号单独调) |
| 查看全部设备、用户、订单、审计 | 管理员 | 只读。看不到别人的 `link` 地址；手里已经有一个地址时，可以[查它是谁的](#查一个账号或一台设备) |

### 处置步骤

1. **确认对象。** 举报里给的是地址时，把它原样交给 `POST /api/v1/admin/lookup`，回答是哪个账号、哪台设备、哪个服务，见[查一个账号或一台设备](#查一个账号或一台设备)。没有地址时，在控制台的全部设备里找，或用[上面的查询](#流量)按流量排序。

2. **停用账号。** 在控制台的用户列表里点「停用」，立即生效。
3. **需要时加进 `block`。** 停用已经切断了一切。把它的数字 ID 写进 `hub.yaml` 的 `block` 是第二层：即使有人在控制台里恢复了账号，名单仍然挡住它。3 秒内生效。
4. **留证。** [导出这个账号](#查一个账号或一台设备)：文件里是这一刻还保存着的全部，已经过了保留期的（设备事件 90 天，审计 180 天）不在里面，所以要早点导。只要相关的审计记录时见下。
5. **需要时收紧**：只是用得太多而不是恶意的账号，可以不停用，[单独给它调小](#给一个账号单独调)流量或速率。要动所有人的，调小 `limits`，或设 `allow` 改为邀请制。

停用和 `block` 对设备的效果相同，都可以撤销：设备得到的回答是「账号停用，登记保留」，它留着登记继续重试，恢复后自动连回，地址不变。名单生效时容器日志记一条 `accounts_barred`。停用期间证书续不了期；正好在此期间到期的设备，恢复后先续期再连回，最多多等 5 分钟。

### 审计日志

管理员在控制台里可以看到最近的记录，接口是 `GET /api/v1/admin/audit?limit=<1 到 500>`。完整的记录在数据库里：

```sql
SELECT to_timestamp(at / 1000.0) AS at, uid, action, subject, name, origin
FROM wb_audit
WHERE uid = <GitHub 数字 ID>
ORDER BY at DESC;
```

| 动作 | 含义 |
|---|---|
| `login`、`logout`、`login.denied` | 登录、退出、被名单或停用状态拒绝的登录 |
| `key.create`、`key.delete` | 创建、删除 API 密钥 |
| `device.enrol`、`device.replace`、`device.rename`、`device.revoke`、`device.delete`、`device.renew`、`device.leave` | 登记、接管、改名、吊销、移除、续期、设备自己注销 |
| `service.add`、`service.public`、`service.rename`、`service.mode.<方式>`、`service.allow`、`service.pause`、`service.resume`、`service.delete`、`service.readdress` | 接出、公开、改名、改访问方式、改名单、暂停、恢复、移除、换地址 |
| `cli.approve`、`cli.refuse` | 在批准页批准或拒绝一次 `whale login` |
| `user.disable`、`user.enable` | 管理员停用、恢复账号 |
| `user.limits`、`user.plan`、`user.note`、`user.pack`、`user.pack.delete` | 管理员给一个账号单独设额度、给或拿掉套餐、写备注、发流量包、收回流量包。记的是管理员和被改的账号 |
| `user.export` | 管理员导出了一个账号的全部情况。记的是管理员和被导出的账号 |
| `admin.lookup` | 管理员查一个地址、ID 或名字是谁的，并且查到了。记的是管理员和查到的账号，不记查的是什么：那可能就是一个 `link` 地址 |
| `order.create`、`order.paid` | 账号下了一张订单；支付平台确认这张订单已付款。后面带订单号和买的东西 |

0.3 留下的记录用旧的名字（`bridge.*`、`identity.*`、`machine.leave`），在 180 天内会一直混在里面。

- `subject` 是对什么做的，设备、服务、密钥和账号写的是 ID；`name` 是它**当时**的名字，移除或改名之后仍然是那时的：服务写成 `设备/服务`，改名记的是新名字，管理员对账号做的事记那个账号的用户名，订单记买的是什么。`subject` 本来就是名字的（登录、退出、批准或拒绝 `whale login`）没有 `name`，是空的；升级到这个版本之前的记录也是空的。
- 操作记录只有管理员看得到，账号自己看不到。
- 审计记的是管理动作，不记每一次连接，也不记内容。
- 记录是在动作生效之后写的。数据库当时写不进去，动作不会被撤销，这一条就缺了，容器日志里会有一条 `audit_lost`，写明是哪一种动作。

用户自己的地址或密钥泄露了，不算滥用，处置见 [configuration.md](configuration.md#凭据泄露后的处置)。

### 查一个账号或一台设备

有人说“昨天晚上连不上”，从这里查起。下面的接口都只有管理员能用；设备事件和流量，每个人也看得到自己的，见[后面](#设备事件)。

| 接口 | 给什么 |
|---|---|
| `GET /api/v1/admin/users/<GitHub 数字 ID>` | 账号：额度、套餐、用量，第一次和最近一次登录的时间、来源 IP 和浏览器，一共登录过几次，GitHub 账号的建立时间、公开邮箱和主页 |
| `GET /api/v1/admin/users/<GitHub 数字 ID>/timeline?limit=<1 到 500>` | 按时间排好的一张单子，新的在前：这个账号做了什么、管理员对它做了什么、它的设备发生了什么 |
| `GET /api/v1/admin/devices?account=<GitHub 数字 ID>` | 这个账号现在有的设备和服务；不带 `account` 是全部账号的 |
| `GET /api/v1/admin/devices/<设备 ID>` | 设备：第一次登录时和现在各是什么系统、版本和设置，登记、最近一次查询和最近一次连上中继的时间与来源 IP（`enrolled`、`called`、`linked`） |
| `GET /api/v1/admin/devices/<设备 ID>/events?limit=<1 到 500>` | 这台设备发生过的事，每条写明是哪个账号的（`owner`），移除之后也还查得到 |
| `POST /api/v1/admin/lookup`，请求体 `{"q": "<手里有的东西>"}` | 它是谁的：哪个账号，哪台设备，哪个服务。见下 |
| `GET /api/v1/admin/users/<GitHub 数字 ID>/export` | 这个账号还保存着的情况，合成一个 JSON 文件，见下。导出这件事记进审计（`user.export`） |

导出的文件里有：

- 账号、名下的设备和服务、每个月的用量、全部订单；
- 全部设备事件（保留期内的，90 天）。现有的设备，事件写在它自己名下；已经移除的设备和整个账号的，另外排成一列，新的在前；
- 审计记录（180 天）：这个账号做的，和管理员对它做的，这次导出也算；
- 每天的流量，**只有最近 35 天**。更早的和按小时的用[流量的接口](#流量明细)查。

有多少给多少，不截断，所以经常掉线的设备多的账号，文件会比较大。导到一半读不出来时连接会断开，浏览器显示下载失败，这时重新导一次，不要用那个不完整的文件。

它是给本人看也合适的一份：管理员做的那些，只写做了什么、什么时候，**不写是哪个管理员、从哪个地址**（`user` 是 `null`，`origin` 是空的）；导出的是管理员自己的账号时，这个管理员对别的账号做过什么也不在里面。要看是谁做的，用时间线或 `GET /api/v1/admin/audit`。

文件里**没有**：服务的地址（`link` 地址谁拿到谁能进）、API 密钥和会话以及它们的摘要、支付密钥。它里面有这个人自己的来源 IP、邮箱，还有**你写的备注**，转给别人之前先看一遍。

只有一个地址或一个名字，不知道是谁的，用 `lookup`。要查的内容放在请求体里，不放在网址里：`link` 地址谁拿到谁能进，而网址会留在一路上的访问日志里。`q` 是 1 到 300 个字符，可以是：

- 网页服务的地址（`https://<名字>.<tunnel.domain>/随便什么路径`）、只有域名，或者只有域名里的名字；
- `link` 地址，不管写的是门户现在的还是以前的域名，或者只有后面那 26 个字符；
- 服务 ID、设备 ID、账号的 GitHub 数字 ID，或者完整的 GitHub 用户名（不分大小写）。

回答是 `{"matches": [{"what", "account", "device", "service"}]}`，`what` 是 `service`、`device` 或 `account`，最多 20 项，没有查到就是空的。回答里不会有地址。**只查得到现在还有效的地址**：主人换过地址、把服务改回 `private` 或移除之后，旧地址查不到是谁的。

#### 设备事件

每个人看得到自己账号的：

| 接口 | 谁能用 | 给什么 |
|---|---|---|
| `GET /api/v1/events?limit=<1 到 500>` | 每个人自己登录之后；有 `read` 权限的 API 密钥 | 自己账号的全部事件，新的在前，包括已经移除的设备的。加 `scope=account` 只要整个账号的（流量用完、又可以用了） |
| `GET /api/v1/devices/<设备 ID>/events?limit=<1 到 500>` | 同上 | 其中一台设备的，连同它在的时候整个账号发生的 |

用 API 密钥的程序**看不到来源 IP**，自己登录网页才看得到。事件一条不少，只是没有 `origin` 这一项；`address` 那一种还在，`args` 是 `{}`，`detail` 是空的，不说从哪个地址到哪个地址。用密钥读设备（`GET /api/v1/devices`）时也一样：`enrolled`、`called`、`linked` 只有时间。

每条事件有 `kind`（种类）、`code`（代码）、`args`（参数）和 `detail`（一句中文说明）。给程序用的是 `code` 和 `args`，它们不会变；`detail` 是给人看的，以后可能改写。没有参数时 `args` 是 `{}`。整个账号的事件 `device` 是 `null`。

事件的时间（`at`）一条比一条晚，列表按它排。一毫秒里来了不止一条时，每条记成上一条的下一毫秒：几百台设备同时掉线，最后一条的时间会比实际晚零点几秒。门户重新启动之后接着最新一条的时间往下记，所以重启前后的事件不会排反；最新一条比时钟超前一分钟以上时不接着记（那是时钟错过一次留下的），此后按时钟记。

| `kind` | `code` | 什么时候记 | `args` |
|---|---|---|---|
| `enrolled` | `enrolled.new` | 一台电脑登录成新设备 | |
| | `enrolled.back` | 退出登录或被撤销之后重新登录，回到原来的位置 | |
| `replaced` | `replaced` | 一次新的登录接替了它（另一台机器，或者同一台重装之后），原来的密钥失效 | |
| `online` | `online` | 连上了中继 | |
| | `online.reconnected` | 连上了，并且顶掉了一条还没断开的旧连接 | |
| `offline` | `offline.closed` | 设备那一侧关闭了连接：程序退出或重启了 | |
| | `offline.silent` | 设备不再应答，由操作系统的探测发现 | |
| | `offline.timeout` | 设备不再应答，由心跳发现 | |
| | `offline.reset` | 连接被重置 | |
| | `offline.cut` | 门户或中继断开了它，例如密钥被撤销、账号被停用 | |
| | `offline.relay` | 中继自己停止或重新加载 | |
| | `offline.garbled` | 对方发来了不该有的内容 | |
| | `offline.broken` | 其他原因 | |
| `version` | `version` | 换了一个版本的 whale | `from`、`to`：版本号 |
| `address` | `address` | 来源 IP 变了。电脑到中继和到门户可能各用一个地址（IPv4 和 IPv6），两边都没见过的才算 | `from`、`to`：IP 地址 |
| `renewed` | `renewed` | 更新了证书 | `until`：新证书到什么时候（RFC 3339） |
| `revoked` | `revoked.console`、`revoked.key`、`revoked.device` | 密钥被撤销：在控制台里、用 API 密钥、这台设备自己退出了登录 | |
| `removed` | `removed.console`、`removed.key`、`removed.device` | 设备被移除：在控制台里、用 API 密钥、由这台设备自己 | |
| `quota_used` | `quota_used` | 账号用完了本月流量。整个账号的事 | `period`：哪个月，如 `2026-12` |
| `quota_restored` | `quota_restored` | 账号又可以用了。整个账号的事 | `period`：同上 |
| `dropped` | `dropped` | 见下 | `count`：有多少条没有逐条记（数字） |

断开的几种原因和日志里的 `monitor_lost` 是同一句话，含义见[按现象查](#门户与中继)。管理员的时间线里，操作记录和事件排在一起，每一项的字段相同：操作记录的 `code` 是空的，`name` 是当时的名字；事件反过来，`name` 是空的。

- 保留 90 天。`online`、`offline`、`version`、`address`、`renewed` 这些设备自己就能反复引起的，一台设备一小时最多逐条记 60 条，多出来的合计在一条 `dropped` 里。人做的事始终逐条记。
- 数据库写不进去时先留在内存里，最多一万条，恢复之后补上，时间是当时的。再多就丢，日志里有一条 `events_lost`。
- 中继被强行结束时来不及记 `offline`，看到的是接连两条 `online`。
- 占多大：10 万条在 SQLite 里约 22 MB（量过）。下面几个数是按上限算出来的，没有量过。上限是**按设备**算的，不是按账号：一台不停掉线的设备，一小时最多 61 条（60 条加一条 `dropped`），90 天约 13.2 万条，29 MB；一个账号默认 5 台设备都这样，约 66 万条，145 MB。有人存心不停地登记新设备再移除（一个账号一小时最多登记 60 次），90 天最多约 816 万条，1.8 GB。平时远远到不了。`wb_events` 长得不正常时，用下面的查询看是谁，再[停用那个账号](#滥用处置)。

直接查数据库（PostgreSQL），例如哪些设备最近一天掉线最多：

```sql
SELECT e.device, e.name, u.login, COUNT(*) AS times, MAX(e.code) AS why
FROM wb_events e JOIN wb_users u ON u.id = e.uid
WHERE e.kind = 'offline' AND e.at > (extract(epoch from now() - interval '1 day') * 1000)::bigint
GROUP BY 1, 2, 3 ORDER BY 4 DESC LIMIT 20;
```

## 已知的运维注意事项

代码当前的行为，需要运维者留意：

- **中继证书一年到期，手工续**，没有到期前的告警。见[中继证书](#中继证书)。
- **恢复旧备份会让设备删除自己的服务**。见[恢复](#恢复)。
- **部署脚本的自动换回不处理数据库**。见[从 0.3 升级](#从-03-升级)。
- 默认没有流量额度，只有一条警告。见[流量](#流量)。
- `admins` 按用户名写时只警告，不拒绝。请写数字 ID。
- 自动更新只升不降。见[回滚](#回滚)。
- 门户与中继是同一个进程：重启、换证书、改 `bridge.yaml` 都会断开所有人。

## 按现象查

面向用户的排查见 [troubleshooting.md](troubleshooting.md)。

<a id="运行维护"></a>

### 门户与中继

| 现象 | 检查与处理 |
|---|---|
| 容器起不来或 `unhealthy` | `docker logs --tail 40 whalebridge-relay`；`whale check`。常见原因：目录属主不是 65532、`data/` 不可写、证书过期、`hub.yaml` 有未知键、数据库连不上（启动时重试 5 次后退出） |
| 网页打不开 | 依次看：域名解析、nginx 是否在听 443、网站证书是否过期、`curl http://127.0.0.1:19480/healthz` 在服务器本机是否返回 `ok` |
| 首页能开但不能登录 | `whale check` 是否显示「GitHub 登录已配置」；服务器能否出站访问 GitHub；OAuth App 的回调地址是否与 `url` 完全一致（换域名期间也可以是 `aliases` 里的老地址）；容器日志里的「GitHub 登录未完成」 |
| 登录后被弹回首页 | 账号在 `block` 里、不在非空的 `allow` 里，或已被停用。审计里有 `login.denied` |
| 接口返回 503 `unavailable` | 数据库不可用。已建立的流不受影响，登录和控制台受影响。要等好几秒才回答的，是数据库[没有回音](#数据库没有回音)：查到数据库的网络，或者有没有别的程序锁着表 |
| 升级后门户起不来，日志说「门户数据库没能升级：操作记录表 wb_audit 要加一列…」 | 多半正在备份（`pg_dump`）。数据没有改动，等备份结束再启动一次。没有备份在跑时，检查数据库账号能不能改表。见[备份数据库](#备份数据库) |
| `whale login` 或网页登录报「登录请求过多」 | 等待中的登录到了总数上限（命令行 5000，网页 20000）。过期的每 30 秒清一次，稍后重试即可。持续出现说明有大量来源在同时发起登录，看 nginx 日志里 `/api/v1/cli/start` 和 `/auth/github` 的来源 |
| `whale service add` 报「服务器的容量已满」 | 见[容量与限额](#整个中继) |
| 日志里出现 `file_limit` | 进程能打开的文件数不够 `limit` 满载时用，调高 `nofile` 或调低 `limit` |
| 日志里出现 `handshake_limit` 或 `source_limit` | 未完成握手的连接太多：全局名额用尽，或同一来源超过 256。多半是扫描或攻击；也可能是中继前面有一层按公网地址转发的代理 |
| 日志里出现 `admin_by_name` | `admins` 里有按用户名写的条目，换成数字 ID |
| 日志里出现 `audit_lost` | 一条操作记录没能写进数据库。动作本身已经生效，只是没有留下记录。检查数据库是否可用 |
| 日志里出现 `events_lost` | 数据库很久写不进去，等着写的设备事件超过了一万条，多出来的丢了，写明有多少条。检查数据库是否可用 |
| 日志里出现 `accounts_barred` | `hub.yaml` 的 `allow`、`block` 变化后，有账号被挡在了外面，它们名下设备的连接已被断开。不是本意的话把名单改回去，设备会自己连回 |
| 日志里出现「网页服务停止应答」或「管理端停止应答」 | 进程还在，但对应的 HTTP 服务已经退出。重启容器 |
| 换了 `url` 之后，设备都说「门户没有认可这台电脑的请求」，`whale status` 报 401 | 老地址没有写进 `aliases`。补上即可，3 秒内生效，见[更换门户的域名](#更换门户的域名) |
| 换了域名之后登录不了：从 GitHub 回来就是「登录失败」，回来的地址里带着 `error=redirect_uri_mismatch` | OAuth App 的回调地址还是老域名，而老地址没有写进 `aliases`，或者已经从里面拿掉了。把 App 的回调改成新域名；一时改不了就把老地址写回 `aliases` |
| 老域名上的页面没有转到新域名 | 老地址没有写进 `aliases`，或者写法和当时的 `url` 不一样（协议、端口都要相同） |
| 换了域名之后，电脑上的 `whale pair` 报「门户给出的地址不是 … 上的鲸桥地址，没有交给 Orca」 | 门户是 0.6.0，这台电脑还记着老地址。把门户升到 0.6.1。一时升不了，就让这台电脑先跟过去：程序是 0.6.0 或更新的，运行 `whale restart`（后台服务一启动就对账）或 `whale login --hub 新地址`；更早的先 `whale update` |
| 所有设备同时离线 | 中继端口是否被防火墙拦住；**中继证书是否过期**；是否刚换过 `bridge.yaml` 或证书（会断开全部连接，几秒内应恢复） |
| 许多用户报 429 | 他们是否共用出口 IP；`proxies` 与 `proxy_header` 是否配对（配错时全站共用一个额度） |
| 日志里反复出现 `pool_full` | 同一个登记被两个进程同时使用：把状态目录复制到了另一台电脑，或者手工模式下开了两个进程。`whale daemon` 在同一份状态目录上只有一个在工作，不会这样 |
| 日志里出现 `stream_stranded` 或 `stream_timeout` | 某一端没有告别就消失了（断网、休眠、换了网络），发给它的数据一直没有被确认，这条流已被断开，通道和并发名额随之释放。偶尔出现是正常的；同一台设备反复出现时检查它的网络。见[失联的流怎样发现](architecture.md#失联的流怎样发现) |
| 日志里出现 `monitor_lost` | 一台设备的监测连接断了，冒号后面是原因。「对端关闭了连接」是那台设备上的程序退出或重启了；「对端不再应答」和「心跳应答超时」是线路无声无息地断了（断网、休眠、路由器换了映射），前一种由操作系统的探测发现，约 7 秒，后一种由心跳发现。设备会自己连回来，随后有一条 `device_online`。设备换网络时也会先记这一条。偶尔出现是正常的；同一台设备反复出现时检查它的网络。**同一台设备的每个服务在同一秒里各断一次、马上又连上，隔几秒到几十秒再来一轮**，是那台电脑上的程序比 0.7.0 旧，而电脑上有容器在起停（或别的原因让网卡地址频繁增减）：旧程序把任何地址变化都当成换了网络，把监测连接全部重新登记。进行中的连接不受影响，把那台电脑更新到 0.7.0 就不再这样。见[监测连接](architecture.md#监测连接) |
| 日志里出现 `device_limit` | `limit` 被占满，见[容量与限额](#整个中继) |
| 热重载失败（`ReloadFailed` 为真，或日志提示保留上一份配置） | 在副本上 `whale check`，修好后原子替换。监听地址、角色的变化需要重启 |
| 日志里出现 `no_quota` | 没有设 `limits.quota` 又对所有人开放，见[流量](#流量) |
| 日志里出现 `quota_reached` | 有账号用完了本月额度，写明有几个。见[流量](#流量) |
| 日志里出现 `order_unsettled`、`plan_missing`，或有人付了款没拿到东西 | 见[套餐、流量包与收款](#出了问题) |
| 0.3 的设备登录时报要先升级 | 门户是 0.4，不再接受 0.4.0 以前的程序新登录。升级那台设备上的程序 |
| 网页域名打不开，门户本身正常 | 依次看：`hub.yaml` 有没有 `tunnel.domain`；泛解析；证书是不是 `*.` 的；nginx 有没有对应的 `server` 块；`Host` 有没有原样传给门户 |
| 网页服务能打开，WebSocket 或流式内容不通 | nginx 那一段有没有传 `Upgrade`、关掉缓冲、放宽超时 |

### 公开地址返回的状态码

`link` 地址（`wss://<门户>/t/<密钥>`）：

| 状态码 | 含义 | 处理 |
|---|---|---|
| 426 | 不是 WebSocket 握手 | 地址不能在浏览器里打开，要填进支持 WebSocket 的客户端 |
| 404 | 地址无效或已更换 | 在设备上 `whale service info <服务>` 看当前地址 |
| 403「这个地址已暂停使用。」 | 服务被暂停，或账号被停用、被名单挡住 | 主人恢复服务；账号由管理员恢复 |
| 403「…本月的流量额度已经用完。」 | 账号到了 `quota` | 等下个 UTC 月，或调大额度 |
| 429「这个地址上同时进行的连接太多了。」 | 超过 `limits.streams` | 关掉不用的连接，或调高限额 |
| 429「请求过于频繁…」 | 来源 IP 超过限流 | 稍后重试 |
| 502 | 设备在线，但它上面的这个服务没有运行 | 在那台设备上启动它 |
| 503「提供这个服务的设备现在不在线。」 | 设备没有连上中继。掉线不到 30 秒时请求会先等它回来，最长 `wait`；超过 30 秒立即回答 | 在那台设备上 `whale status` |
| 503「线路正忙…」 | 在 `wait` 时间内没有等到空闲通道，或中继正在重启、换配置 | 多为瞬时，持续出现时看设备的网络 |
| 505 | 请求不是 HTTP/1.1 | 反向代理到门户这一段要用 `proxy_http_version 1.1` |

网页域名返回同样的 403、429、502、503，另外还有：

| 状态码 | 含义 |
|---|---|
| 401 | `login` 服务，没有通行证，而且不是打开页面的请求（打开页面的请求会被带去登录） |
| 403 | `login` 服务，别的站点发起的请求 |
| 404 | 这个域名没有对应的服务，或者已经更换 |

### 手工模式

| 现象 | 检查与处理 |
|---|---|
| 设备离线 | 设备到中继的出站是否通；`server` 与中继证书里的名称是否一致；系统时间；指纹是否在 `pins` 里；路由名是否一致；是否被暂停。设备端日志里的诊断只会说「中继未接受本机身份」，具体原因要在中继一侧查 |
| 在线但目标不可达 | 在设备端运行 `whale probe`。注意容器里的 `127.0.0.1` 是容器自己 |
| 目标可达但没有空闲通道 | 看 `Active`、`Spare`、`Unverified`、`Waiting`、并发上限和暂停。网络刚恢复时等几个心跳周期 |
| `Ready` 但接入端连不上 | 在接入端运行 `whale doctor`，它会指出是第几步失败 |
| 频繁断线 | 看 `RTTms`、`Reconnects`、`ReconnectReason`；检查沿途的 NAT 和代理超时 |
| 管理页 401 | 口令与 `admin.token` 是否一致；SSH 转发的目标端口是否正确 |
| 管理页 409 | 别人先保存了，刷新后再改 |

<a id="私有模式的安装"></a>

## 手工模式的安装

以下适用于不带门户、两端各自运行 `whale run` 的部署。用 `whale login` 登录的设备不需要这些。怎样生成证书见 [self-hosting.md](self-hosting.md#手工模式)。

程序文件在门户的 `/dl/` 下，或自己构建，名字是 `whalebridge-<系统>-<架构>`。装到哪里、叫什么名字由你决定，只要与服务文件里的路径一致。下面沿用仓库模板里的路径。

### 中继（Docker）

仓库根目录的 [compose.yaml](../compose.yaml) 是不带门户的中继：专用 Docker 网络，中继端口默认只发布到 `127.0.0.1`，管理端只发布到 `127.0.0.1`。

```sh
export WB_RELAY_DIR="$PWD/kit/relay"
docker compose up -d
docker compose ps
docker compose logs --tail 40 relay
```

- 容器里中继要监听 `0.0.0.0:24443`，`bridge.yaml` 的 `listen` 相应填写。
- 对外开放中继端口时设 `WB_BIND` 为要绑定的地址。0.5.0 起，同一个端口号的 UDP 也一起发布，用途见[直连](#直连)。
- Docker 默认网段用尽时，选一个不与现有网络重叠的私有小网段设为 `WB_SUBNET`，并在每条命令里加上 `-f compose.yaml -f deploy/compose.subnet.yaml`。不要清理其他项目的网络。
- 这个模板的数据目录是命名卷 `relay-data`（容器内 `/data`）。备份时先 `docker compose stop relay`，再 `docker compose cp relay:/data/. <备份目录>/`。

### macOS

```sh
mkdir -p "$HOME/.local/bin" "$HOME/.config/whalebridge"
install -m 0755 whalebridge-darwin-arm64 "$HOME/.local/bin/whalebridge"
# 把本机的配置目录放到 ~/.config/whalebridge/device 或 access
```

- 发布的程序没有 Apple Developer ID 签名和公证。请核对 `SHA256SUMS`，不要为了运行它而关闭系统的安全机制。
- 可选的登录启动项模板是 [deploy/com.whalebridge.device.plist](../deploy/com.whalebridge.device.plist)。把两处 `REPLACE_ME` 换成本机用户名。接入端另存一份，同时改标签和配置路径。

```sh
plutil -lint deploy/com.whalebridge.device.plist
item="$HOME/Library/LaunchAgents/com.whalebridge.device.plist"
install -m 0600 deploy/com.whalebridge.device.plist "$item"
launchctl bootstrap "gui/$(id -u)" "$item"
launchctl print "gui/$(id -u)/com.whalebridge.device"
# 停用
launchctl bootout "gui/$(id -u)" "$item"
```

这个启动项只在用户登录后运行。它和 `whale login` 安装的后台服务（标签 `net.birditch.whalebridge`）是两回事，不要在同一台电脑上用同一个登记同时运行两者。

### Linux

```sh
sudo install -m 0755 whalebridge-linux-amd64 /usr/local/bin/whalebridge
```

- 为服务建一个不能登录的用户和组 `whalebridge`。
- 配置放 `/etc/whalebridge/device`（或 `access`、`relay`），目录 0700、文件 0600，属主是这个用户。
- 中继还需要预先建好它可写的 `data` 子目录。
- 把 [deploy/whalebridge@.service](../deploy/whalebridge@.service) 装到 `/etc/systemd/system/`。

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now whalebridge@device
sudo systemctl status whalebridge@device
sudo journalctl -u whalebridge@device -n 40
# 停用
sudo systemctl disable --now whalebridge@device
```

### Windows

手工模式在 Windows 上没有现成的服务，只能前台运行或用任务计划程序。（`whale login` 用的后台服务是另一回事。）

```powershell
$Config = Join-Path $env:LOCALAPPDATA 'WhaleBridge\device\bridge.yaml'
.\whalebridge.exe check -config $Config
.\whalebridge.exe probe -config $Config
.\whalebridge.exe run -config $Config
```

- 只让运行账号、必要的管理员和 SYSTEM 能读配置目录。Windows 上不能依赖文件创建时的权限位来保护私钥。
- 用任务计划程序时，填程序的完整路径，参数为 `run -config "绝对路径"`，并禁止同时运行多个实例。
- 手工模式在 Windows 上没有做过验证。

### Docker 设备端

```sh
export WB_DEVICE_DIR="$PWD/kit/device"
docker compose -p whalebridge-device -f deploy/compose.device.yaml run --rm --no-deps device \
  probe -config /etc/whalebridge/bridge.yaml
docker compose -p whalebridge-device -f deploy/compose.device.yaml up -d
docker compose -p whalebridge-device -f deploy/compose.device.yaml ps
docker compose -p whalebridge-device -f deploy/compose.device.yaml down
```

- 容器里的 `127.0.0.1` 是容器自己。目标在同一编排网络里时用服务名；目标在宿主机上时用 `host.docker.internal`，前提是那个服务不是只听宿主机回环。
- 不要为了让容器够得着而扩大目标服务的监听范围。Mac 上建议直接用原生的设备端。
- 镜像架构要与宿主机一致，挂载的文件要对 UID 65532 可读。设备容器不发布任何端口，健康检查只看固定目标是否可达。

## 可选 WSS 直连

仅用于手工模式，并且只适用于有独立设备认证的专用网络。动态公网、共享出口、没有专网隔离的环境请用接入端，或者改用门户的 `link` 地址。

[deploy/nginx-wss.conf](../deploy/nginx-wss.conf) 让一台网关把 `wss://专网域名` 转给同机的接入端：

1. 在网关上为这个入口单独签发一个接入身份，只授权对应的路由，监听 `127.0.0.1:17681`。
2. 网关的证书须由客户端信任的 CA 签发，域名与客户端使用的一致，并带完整的证书链。
3. 域名解析到专网地址；nginx 只听这个接口；防火墙和 nginx 都只允许获准的来源地址。来源必须真实可验证，不依赖客户端自己写的转发头。
4. 替换模板里的监听地址、来源、域名和证书路径。模板关闭了这个虚拟主机的访问日志，以免记下配对数据。
5. 先用测试域名和模拟目标验证：获准的来源能完成升级，其他来源被拒绝。
6. 再由被连接电脑上的 Orca 用它自己支持的方式生成通告 `wss://专网域名` 的链接。

不要把固定目标或中继的管理端直接暴露出去。这种方式没有在真实 Orca 上验证过，验证之前不要把主线路切过去。

## 尚未验证

下列各项在本文里按代码和模板的行为描述，但没有在真实环境里走通过：

| 事项 | 状态 |
|---|---|
| 首次搭建清单在全新机器上逐条执行 | 未重放。0.3 时脚本和模板在官方门户上使用过 |
| `tunnel.domain` 的泛域名证书（DNS-01），在真实浏览器里经 nginx 走完 `login` 方式的登录 | nginx 模板本身在容器里用自签证书验证过，见[网页域名](#网页域名tunneldomain)。官方门户 2026-12-27 启用了 `t.whalebridge.dev`：证书是 DNS-01 手工签的真实泛域名证书（`*.t.whalebridge.dev`，2027-03-26 到期，没有自动续期），nginx 那一段照 `deploy/nginx-tunnel.conf` 写、`nginx -t` 通过。从外面核对过：`/api/v1/public/summary` 的 `web` 为真，不存在的名字得到门户的 404 和有效的证书，明文请求被 301 到 HTTPS，门户新老两个地址照常。**还没有验证的：** 拿真实的网页服务在浏览器里经它走完 `login` 方式的登录。这个域名用的是门户域名的泛解析，没有另备可注册的域名，也没有登记进 Public Suffix List，不符合上面对开放注册的门户的建议；`public` 方式的残余风险见 [security.md](security.md#56-网页域名之间同站问题) |
| 0.3 到 0.4 的数据库迁移 | 测试用构造的 0.3 数据库，在 SQLite 和 PostgreSQL 18 上都通过。官方门户转换时还没有电脑；**电脑和接入端的转换没有在真实数据上验证过**，升级前先用副本演练 |
| 从 0.4 退回 0.3 | 在官方门户数据库的副本上演练过一次（PostgreSQL），SQLite 上没有 |
| 0.6 到 0.7：数据库加六张表、给操作记录加一列 | 测试从 0.6 的布局起，带着数据，在 SQLite 和 PostgreSQL 上都通过。官方门户（PostgreSQL 18）2026-12-27 用 `v0.7.0-rc.1` 从 0.6.1 升级：先等 `pg_dump` 结束，再部署；启动时表和列自动建好，四台在线的设备两秒内连回，日志里没有警告，一分钟后流量明细里已经有了记录。升级前核对过，线上的表和测试用的 0.6 布局逐列一致，另有更早的版本留下的两张旧表，新版本不碰它们。**没有试过的：** 备份和升级撞在一起时“说明原因、不启动”只在测试里走过；从 0.7 退回 0.6 只在 SQLite 上试过 |
| 更换门户的域名 | 有测试覆盖：老地址上的电脑照常被认可、自己跟到新地址、假的新地址不跟、老地址撤掉后用 `whale login --hub` 接回。搬家期间的 GitHub 登录也有测试，扮演 GitHub 的一方照“只认登记的那一个回调地址”办。测试里两个地址是同一台机器的两个名字。官方门户 2026-12-26 真的搬了一次（`bridge.birditch.net` 到 `whalebridge.dev`，真实的 nginx 和证书）：老地址上的页面 308 到新域名并带着参数，接口、下载原地回答，安装脚本里是新地址，登录请求里不带回调地址，已经登录的两台 0.5 电脑在老地址上照常对账，都核对过。0.6.0 发布之后在干净的容器里从新域名的安装脚本、新域名的 APT 源各装了一遍，装上的都是 0.6.0。**搬家当天漏掉、被人碰到的一样：** 0.6.0 的门户对在老地址上问的电脑也报新域名下面的服务地址，那些电脑上的 `whale pair` 不认；测试当时只看了老地址上被不被认可，没有看回答里的地址。0.6.1 改了门户和命令行两头，测试里两个地址下面的链接都真的连了一遍；正式发布的 0.4.0、0.5.0、0.6.0 程序在容器里对着门户跑过，没修的门户上三个都报这句错，修好的门户上都照常。官方门户 2026-12-27 用 `v0.6.1-rc.1` 升级，新老两个地址照常；修复在真实的门户上起没起作用，要由碰到问题的那台电脑确认。电脑更新到 0.6.0 之后自己跟到新地址，在官方门户的访问日志里看到过一次：一台 0.6.0 的电脑先在老地址上对账，同一秒到新地址上核对，此后每 15 分钟只在新地址上对账。**还没有看到的一样：** 搬家期间用真实的 GitHub 账号登录（OAuth App 里登记的还是老地址时，经老地址转回来） |
| 数据库恢复，以及恢复期间屏蔽设备接口 | 按代码推导，未演练 |
| 登记 CA 丢失后的恢复 | 按代码推导，未演练 |
| 证书过期后的自动续期 | 有测试覆盖，未用真实过期的登记演练 |
| 对正式发布版本的自动更新、预检、换回旧版本 | 有测试覆盖。手动的 `whale update` 对着官方门户走过七次：从 `v0.4.0-rc.2` 到 0.4.0，0.5.0 发布当天在容器里从 0.4.0 到 0.5.0，0.6.0 发布当天在容器里从 0.5.0 到 0.6.0（那时门户已经搬到新域名，0.5.0 问的是老地址），0.6.1 发布当天在容器里从 0.5.0 和从 0.6.0 各到 0.6.1，0.7.0 发布当天在容器里从 0.5.0、0.6.0、0.6.1 和两个候选版本（`v0.7.0-rc.1`、`v0.7.0-rc.4`）各到 0.7.0，0.7.1 发布当天在容器里从 0.6.1、0.7.0 和两个候选版本（`v0.7.1-rc.1`、`v0.7.1-rc.2`）各到 0.7.1。每次那台电脑都没有登录，所以没有经过预检；后台服务的自动更新、预检和换回，要有一台登录了的电脑才走得到，还没有人做过 |
| 跨主机的 PostgreSQL 连接与 `sslmode` 的其他取值 | 未在本项目验证 |
| Prometheus 抓取 `/metrics` | 输出格式有测试，未接过真实的 Prometheus |
| 真实的 Orca 配对，以及经地址的实际 Orca 连接 | 未验证 |
| 经真实的易支付平台下单、付款、收到通知 | 未验证。签名和验签按易支付 V2 接口的公开约定实现，测试里由测试自己扮演平台，密钥是现场生成的；没有用任何真实商户走过一笔 |
| 24 小时以上的长时间运行 | 未验证。0.3.0 在实验台上最长连续跑过 2 小时，见 [performance.md](performance.md#长时间运行) |
| 可选 WSS 直连 | 未在真实 Orca 上验证 |

各平台后台服务和安装包的验证情况见 [roadmap.md](roadmap.md)、[releasing.md](releasing.md) 和 [packaging/README.md](../packaging/README.md#what-was-verified-2026-12-24)。

## 需要运营者提供

官方门户 `whalebridge.dev` 的下列事项，本仓库里没有依据，**待运营者确定**。文档里凡是涉及它们的地方都没有写具体数字：

| 事项 | 影响 |
|---|---|
| 是否提供网页服务，`tunnel.domain` 用哪个域名，是否登记进 Public Suffix List | `login`、`public` 能不能用 |
| 每个账号的 `quota`、`rate`，以及 `devices`、`services`、`streams` 的取值 | 用户能用多少 |
| 卖不卖套餐和流量包，各是什么内容、什么价钱；易支付的商户与密钥 | 用户能不能自己加额度。仓库里没有任何定价，也没有任何商户信息 |
| 开放注册还是邀请制（`allow`） | 谁能登录 |
| 服务器所在地区（`region`）、带宽与流量计费方式 | 延迟、额度怎样定 |
| 数据库的备份频率、保存位置和恢复演练安排 | 出事故时能找回什么 |
| 中继证书到期日与负责续签的人，离线 CA 由谁保管 | 一年一次的手工续签 |
| 滥用举报与安全问题的联系方式 | `public` 服务开放之前必须有 |
| 指标由谁收集，告警发给谁 | 仓库只提供 `/metrics` |
| 软件包仓库的地址、签名密钥与发布渠道的账号 | 见 [releasing.md](releasing.md#需要运营者提供) |
