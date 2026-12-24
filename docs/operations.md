# 运维手册

本文面向自己运行门户或中继的人：怎样部署、要开哪些端口、证书和密钥怎样保管、怎样备份、容量在哪里、出了问题怎么查、有人滥用怎么办。

- 结构与原理见 [architecture.md](architecture.md)，每个配置键见 [configuration.md](configuration.md)，从旧版本升级见 [migration.md](migration.md)，威胁模型见 [SECURITY.md](../SECURITY.md)。
- 命令、端口和数字都取自源码与 `deploy/`、`scripts/` 下的文件。
- 示例域名是 `bridge.example.com`。官方门户是 `https://bridge.birditch.net`。
- 本文不含性能数字，见 [performance.md](performance.md)。
- 没有在真实环境验证过的步骤会明确标出，汇总在[尚未验证](#尚未验证)。

普通用户不需要读这份文档，用官方门户只要 `whale up`。

## 自建门户

目标：一台 Linux 服务器上同时运行中继与门户（一个容器）、nginx 和 PostgreSQL。

```text
公网 443 ──► nginx ──► 127.0.0.1:19480 门户 ┐
公网 30643 ─────────────────────────► 中继  ├─ 同一个容器，主机网络
            127.0.0.1:19441 管理端 ─────────┘
            127.0.0.1:5432  PostgreSQL
```

官方门户就是用这一套模板和脚本部署的。下面的首次搭建清单是按脚本和模板的要求整理的，**清单本身没有在一台全新的机器上逐条重放过**，执行时请逐步核对输出。

### 准备

| 需要 | 说明 |
|---|---|
| 一个域名 | 例如 `bridge.example.com`，A 记录直接指向服务器。中继端口是裸 TCP，不能经 HTTP 代理或 CDN |
| 服务器 | Linux，`amd64` 或 `arm64`；Docker（含 Compose 插件和 BuildKit）、nginx、`sha256sum` |
| PostgreSQL | 可选。不配就用自带的 SQLite 文件，适合试用 |
| GitHub OAuth App | 门户只支持 GitHub 登录 |
| 构建用的电脑 | Go（版本与 `.github/workflows/ci.yml` 里的 `GO_VERSION` 一致）、Git |
| 一个放密钥的安全位置 | 离线 CA 私钥不上服务器。自己签署更新清单的话，发布签名私钥也不上服务器 |

### 一、生成中继与门户的配置

在你自己的电脑上执行，不要在服务器上执行：

```sh
whale init -dir kit -hub https://bridge.example.com \
  -server bridge.example.com:30643 -listen 0.0.0.0:30643
```

| 参数 | 含义 |
|---|---|
| `-hub` | 门户的访问地址 |
| `-server` | 设备端要拨的中继地址。主机名会写进中继证书，也会写进 `hub.yaml` 的 `relay` |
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
  bridges: 5
  access: 8
  keys: 10
  streams: 32
```

**管理员一律写数字 ID。** GitHub 用户名可以更改，让出来的名字谁都能注册；按用户名写的管理员，就是今天拿着那个名字的人。数字 ID 不会变，查法是打开 `https://api.github.com/users/<用户名>`，取返回里的 `id`。名单的匹配规则：

- 纯数字的条目只当作数字 ID，不会匹配恰好叫这个数字的用户名。
- 其余条目只当作用户名，不区分大小写。
- `admins` 里只要有按用户名写的条目，门户启动和每次重新加载 `hub.yaml` 时都会记一条 `admin_by_name` 警告事件。
- `allow`、`block` 用同一套规则，同样建议写数字 ID。

再在同一目录里写两个只含一行的口令文件，权限 0600：

| 文件 | 内容 |
|---|---|
| `github.secret` | GitHub OAuth App 的 Client secret |
| `database.secret` | 数据库口令 |

上传之前先校验：

```sh
whale check -config kit/relay/bridge.yaml
```

应当看到「配置有效，角色 relay，隧道 0」和一行门户信息，其中写着「GitHub 登录已配置」「数据库 PostgreSQL」。`check` 不连数据库，也不连 GitHub。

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

第一次部署没有“上一版”：新版本起不来时脚本如实报告并停下，不会换回任何东西。从第二次起，失败会自动换回上一个镜像和上一套下载文件。

### 三、数据库

```sh
sudo -u postgres psql <<'SQL'
CREATE ROLE whalebridge LOGIN PASSWORD '<口令>';
CREATE DATABASE whalebridge OWNER whalebridge;
SQL
```

- 口令写进 `relay/database.secret`，不要写进 `hub.yaml`。写进去会被拒绝加载。
- 门户启动时自己建表（`wb_` 前缀，共 8 张），不需要迁移脚本。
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
| `/t/` 关闭访问日志和错误日志 | 公开地址本身就是密钥，写进日志等于泄露 |
| `/t/` 上不是 WebSocket 握手就返回 426，并清空 `Cookie`、隐藏 `Set-Cookie` | 公开地址与门户同名，不能让浏览器把它当页面打开。门户自己也检查，这里是第二道 |
| 80 端口上的 `/t/` 直接 403，不跳转 | 明文请求里已经带着密钥，不应再被引导重试 |
| `X-Real-IP` 用 `$remote_addr` 覆盖 | 门户据此限流和审计，客户端自带的值不能传进来 |
| 不添加安全响应头 | 门户自己设置全部安全响应头，重复添加会冲突 |
| `proxy_cache off` | 每个人看到的内容不同 |

`/t/` 的读写超时是 1 小时。经公开地址的连接空闲超过它会被 nginx 断开；Orca 两端自己会发心跳，正常使用碰不到。

### 六、构建与签名

在构建用的电脑上，从一份干净导出的源码构建。这样本地未提交的改动和未跟踪的文件都进不了产物。

```sh
rev=$(git rev-parse --short=12 HEAD)
src=$(mktemp -d)
git archive HEAD | tar -xf - -C "$src"
cd "$src"

REVISION=$rev ./scripts/build.sh
./dist/whalebridge-linux-amd64 version   # 在对应系统上核对版本与修订
```

- 导出的目录里没有 Git 仓库，所以**必须**用 `REVISION` 指明修订。否则程序不带修订，部署脚本会把版本横幅里的下一个词当成修订，镜像标签就错了。
- 产物在 `dist/`：六个程序文件和 `SHA256SUMS`。

接着生成签名清单。部署脚本要求目录里同时有 `RELEASE.json` 和 `RELEASE.json.sig`：

```sh
go run scripts/sign-release.go -key <发布签名私钥> -dir dist -version 0.3.0
```

`dist/` 里多出 `RELEASE.json` 和 `RELEASE.json.sig`。清单只列六个程序文件。`-version` 必须等于程序的版本，部署脚本会核对。

**自建门户与自动更新。** 已安装的程序只接受由程序内置公钥（`update.go` 里的 `releaseKeys`）签名的清单。未改动的源码内置的是官方的公钥，而官方的私钥不在你手里。所以自建有三条路：

| 做法 | 结果 |
|---|---|
| 不自己构建，用官方 Release 的资产部署 | 你分发的就是官方的程序，清单带着官方的签名。门户部署到哪个版本，登记在它上面的电脑就自动更新到哪个版本 |
| 自己构建：生成自己的密钥，把公钥写进 `update.go` 的 `releaseKeys` 再构建，用自己的私钥签名 | 你分发的程序会从你的门户自动更新。这是一处源码改动，需要在你自己的分支里提交 |
| 自己构建：不改源码，随便用一把密钥生成清单 | 部署脚本能通过，但你分发的程序不认这份清单，不会自动更新。升级靠重新运行安装脚本 |

**用官方 Release 的资产部署。** 从 0.3.0 起，每个 Release 都带有 `RELEASE.json` 和发布流程签好的 `RELEASE.json.sig`。这条路不需要本节的构建和签名：

1. 把那一版 Release 的资产下载到同一个目录。部署脚本要用其中九个文件：六个程序、`SHA256SUMS`、`RELEASE.json` 和 `RELEASE.json.sig`，缺一个就停下。
2. `build/` 里的 `Dockerfile` 等文件仍按前面的步骤准备，取自同一版本的源码。
3. 把这个目录交给下一节的部署脚本。

- 脚本只把这九个文件放进下载目录。目录里别的资产（镜像归档、完整包、Homebrew 公式）它不动；在场的文件会按 `SHA256SUMS` 一并校验，有一个对不上就停下。
- 这条路用仿造的资产目录和假的 `docker` 把脚本的各个分支走过一遍（首次部署、再次部署、失败换回、缺文件、文件被改动）。0.3.0 还没有发布到 GitHub，所以没有用真实的 Release 走过。

密钥的生成与保管见[发布签名密钥](#发布签名密钥)。

### 七、上线

把整个 `dist/` 传到服务器上的任意目录，然后：

```sh
sudo /opt/whalebridge/deploy-hub.sh /path/to/dist
```

脚本依次做这些事，任何一步失败都会停下：

1. 确认目录里有 `RELEASE.json` 和 `RELEASE.json.sig`。
2. `sha256sum -c SHA256SUMS`。
3. 运行本机架构的 Linux 程序，读出版本和修订；确认签名清单是这个版本的。
4. 用 `build/` 构建镜像 `whalebridge:<版本>-<修订>`。
5. 把新的程序文件放进 `relay/downloads.new`，再整体换成 `relay/downloads`；原来的一套留作 `relay/downloads.previous`。
6. 把 `.env` 的 `WB_IMAGE` 改成新镜像，`docker compose up -d`。
7. 每 3 秒看一次容器的健康状态，最多 40 次。
8. 健康：把上一个镜像记进 `.previous-image`，结束。
9. 不健康：打印最近 40 行日志，换回上一套程序文件和上一个镜像，以非零状态退出。

第一次部署没有「上一个」可换，失败时请直接看打印出来的日志。

### 上线后核对

```sh
docker inspect -f '{{.State.Health.Status}}' whalebridge-relay   # healthy
docker exec whalebridge-relay /whale check -config /etc/whalebridge/bridge.yaml
curl -fsS https://bridge.example.com/healthz                    # ok
curl -fsS https://bridge.example.com/api/v1/public/summary
curl -fsSI https://bridge.example.com/dl/RELEASE.json            # 200
nc -vz bridge.example.com 30643                                  # 从外部网络执行
```

再看一眼容器日志（`docker logs whalebridge-relay`），不应有 `admin_by_name`、`file_limit` 这两种警告。

然后在浏览器里用 GitHub 登录一次，确认面板里出现「用户」「审计」（说明 `admins` 生效）。最后找一台测试电脑：

```sh
curl -fsSL https://bridge.example.com/install.sh | sh -s -- up
```

安装脚本会自动带上 `--hub https://bridge.example.com`。

## 端口

### 门户服务器

| 端口 | 方向 | 谁在用 | 放行 |
|---|---|---|---|
| 443/tcp | 入 | 浏览器、Orca 客户端（公开地址）、`whale`（登记、自证、续期、下载） | 对公网放行 |
| 80/tcp | 入 | ACME 验证，其余跳转到 443 | 对公网放行 |
| 中继端口，示例 30643/tcp | 入 | `whale daemon`、私有模式的两端。TLS 1.3 双向认证 | 对公网放行 |
| 19480/tcp | 回环 | 门户 HTTP，只给 nginx | **不要放行** |
| 19441/tcp | 回环 | 管理端 | **不要放行** |
| 5432/tcp | 回环 | PostgreSQL | **不要放行** |
| 443/tcp | 出 | 门户访问 `github.com`、`api.github.com` | 允许出站 |

云厂商的安全组和主机防火墙两层都要放行中继端口。

### 被连接的电脑

不需要任何入站端口，不需要公网地址，不需要改路由器。只需要出站访问门户的 443 和中继端口。

### 连接的设备

只需要出站访问门户的 443。

## 证书

系统里有三种证书和两个 CA，续期方式各不相同。

| 证书 | 有效期 | 续期 | 到期的后果 |
|---|---|---|---|
| 网站证书（nginx） | 由证书机构定 | ACME 客户端自动续期 | 浏览器、Orca 客户端、`whale` 都连不上门户 |
| 中继证书（`relay/identity.crt`） | 1 年 | **手工**，需要离线 CA | **中继不再接受任何握手，全部隧道中断** |
| 设备证书（被连接的电脑上） | 1 年 | 自动，到期前 30 天起 | 那一台电脑连不上，见[设备证书](#设备证书) |
| 离线 CA（`kit/offline/`） | 10 年 | 无。到期需重建并让每台电脑重新登记 | 无法再续签中继证书 |
| 登记 CA（`relay/data/hub-ca.*`） | 10 年 | 无 | 设备证书无法通过校验 |

### 中继证书

这是唯一需要人记着的一张。**请在日历上设提醒，至少提前一个月处理。**

查看到期日：

```sh
docker exec whalebridge-relay /whale check -config /etc/whalebridge/bridge.yaml
# 配置有效，角色 relay，隧道 0，证书到期 2027-12-23
```

`whale diagnose` 输出里的 `Expires` 也是它。

续签（在保管离线 CA 的电脑上）：

```sh
whale issue -ca kit/offline -dir relay-new -id relay -role relay \
  -server bridge.example.com:30643
```

- `-server` 必须与原来一致。中继还以别的域名或 IP 被访问时，用 `-alt` 逐个列出。
- 只把 `relay-new/identity.crt` 和 `relay-new/identity.key` 传到服务器，替换 `relay/` 里的同名文件，属主改回 65532。
- 先放到临时文件名再 `mv` 过去，避免进程读到一半。两个文件之间仍有一瞬间不匹配，这时热重载会失败并沿用旧证书，下一轮（3 秒后）恢复。
- 进程 3 秒内载入新证书，**同时断开全部连接**，设备端几秒内自动连回。请安排在低峰。
- 各台电脑不需要任何改动：它们靠 `ca.crt` 和证书里的名称校验中继，不钉具体的证书。

### 设备证书

- 常驻进程在剩余不足 30 天时自动续期，优先挑没有连接的时候；剩余不足 7 天时不再等。
- 续期失败时：剩余 7 天以上，6 小时后再试；不足 7 天或已经过期，从 5 秒起翻倍，最慢每 5 分钟一次。门户明确拒绝（登记已移除、账号停用、未通过验证）或电脑时钟不对时，也是每 5 分钟一次。
- 续期用的是电脑自己的私钥签名的请求，不需要人登录。每个登记每小时最多续期 6 次。
- 续期不换密钥。门户按密钥识别一台电脑，它为这把密钥签过的每一张证书在各自到期前都有效。所以续期的应答丢了也没有损失，下次再要一张就行。
- 面板和 `whale status` 都显示证书到期日。

证书真的过期了，也会自己恢复，名称和地址都不变：

| 情况 | 表现 | 恢复 |
|---|---|---|
| 进程一直在运行，只是续不上（门户长期连不上，或账号长期被停用） | 到期那一刻中继断开它的连接，之后拒绝握手。进程继续重试续期 | 自动。门户接受用已过期证书签名的续期请求，续上后 3 秒内恢复 |
| 进程启动时证书已经过期（电脑在最后 30 天里一直关机） | 进程留着运行，不建隧道，反复续期。不会退出，也不会被系统反复拉起 | 自动。续上就建立隧道。不想等，可以在那台电脑上运行 `whale up`，它先当场续期 |

门户只要求登记还在、账号没有停用、签名用的是登记时的那把密钥。续期一直不成时，先看那台电脑的 `whale status`：

- 时钟不对：校准时间。门户只容许相差 10 分钟。
- 账号停用：恢复账号，之后 5 分钟内续上。
- 登记已移除：运行 `whale up` 重新登记。

测试覆盖了启动时已经过期的情况，没有用真的放了一年的登记演练过。

私有模式用 `issue` 或 `join` 得到的证书不会自动续期，轮换步骤见 [configuration.md](configuration.md#私有模式签发撤销与轮换)。

### 登记 CA

`relay/data/hub-ca.crt` 和 `hub-ca.key` 在门户第一次启动时自动生成。**两个文件都不存在时会重新生成一对新的。** 届时所有已登记电脑手里的证书都不再被接受，而且电脑自己无从得知：门户验证不了它们的请求，只会回答「未通过验证」，它们会一直重试下去。每台电脑都要先 `whale uninstall`，重新安装后运行 `whale up --replace` 接管原来的条目（地址不变；当初用 `--name` 起过名字的，这次也要带上同一个名字）。务必把这两个文件列入备份，见[备份与恢复](#备份与恢复)。

## 发布签名密钥

### 它保护什么

已安装的程序自动更新时，只采用同时满足下面各条的版本：

1. `RELEASE.json` 带有内置公钥之一的有效签名。
2. 清单里的版本比当前的高。只升不降。
3. 下载的程序大小和 SHA-256 与清单一致。
4. 新程序试运行 `version` 成功，且报告的就是那个版本。
5. 已登记的电脑上，新程序通过预检：用这台电脑的登记实际连一次中继和门户。

之后才原子地替换程序文件。前三条保证程序的来历，后两条防止换上一个在这台电脑上不能工作的版本。因此门户服务器、发布页或线路被攻破，都不足以让用户的电脑运行被篡改的程序。**能做到这一点的只有这把私钥，所以它不能放在门户服务器上。**

它不保护首次安装：`curl … | sh` 的完整性只靠 HTTPS 和同源的 `SHA256SUMS`，见 [SECURITY.md](../SECURITY.md#已知限制)。

### 生成与保管

```sh
go run scripts/sign-release.go -new release.key
```

- 生成一个 PKCS#8 格式的 Ed25519 私钥文件（权限 0600，已存在则拒绝覆盖），并打印公钥。
- 把公钥加进 `update.go` 的 `releaseKeys`。
- 原件离线保管：加密的移动介质、硬件密钥或密码管理器。至少两份，分开存放。
- 不放进源码、镜像和门户服务器。

签名可以在两个地方做。两处的做法相同，都是对 `RELEASE.json` 的字节做 Ed25519 签名，得到 `RELEASE.json.sig`：

| 在哪里签 | 私钥从哪来 | 签的是哪一份 |
|---|---|---|
| GitHub 的发布流程，`.github/workflows/release.yml` 的 `publish` 作业 | 机密 `RELEASE_SIGNING_KEY`，内容是私钥文件的 PEM 全文。这个作业在名为 `release` 的环境里运行，机密可以放在这个环境里（推荐），也可以放在仓库一级 | GitHub Release 资产里的清单 |
| 维护者自己的电脑，`sign-release.go -key` | 离线保管的原件 | 门户下载目录里的清单 |

发布流程里的那一步有三道检查：机密没有配置，不发布；机密里的私钥不是这一版 `releaseKeys` 里某把公钥对应的私钥，不发布；签完用公钥再验证一遍。

把私钥放到 GitHub 上，有几件事要清楚：

- **放在哪一级，决定了谁接触得到它。** GitHub 的文档写明：对仓库有写权限的人读得到仓库一级的全部机密。放在仓库一级，这把私钥的保密程度就不高于仓库的写权限。放在 `release` 环境里，并给这个环境加上保护规则，作业要等规则通过之后才拿得到机密。
- **推荐的设置**（仓库设置 → Environments → `release`，需所有者执行）：
  1. 先建好环境再放机密。工作流引用一个不存在的环境时，GitHub 会自动建一个没有任何规则的同名环境。
  2. Required reviewers 填所有者自己：每一次发布都要本人点一次批准。
  3. Deployment branches and tags 选 Selected branches and tags，加一条类型为 Tag、模式为 `v*` 的规则：只有版本标签触发的运行能进入这个环境。
  4. 取消 Allow administrators to bypass configured protection rules。
  5. 把 `RELEASE_SIGNING_KEY` 加为这个环境的机密，并删掉仓库一级的同名机密（两处同名时作业拿到的是环境里的那一份）。
- **GitHub 本身始终接触得到。** 这是把签名放进发布流程的代价，换来的是发布不依赖某一台电脑。
- **它不是备份。** 机密只能被工作流使用，不能从设置页面读回。原件丢了，机密里的那一份取不出来。

上面的设置没有在本仓库实际配置和运行过：环境与机密都要所有者在 GitHub 上操作。

用自己的密钥、又不打算用 GitHub 发布的自建者，不需要配置这个机密，只在自己的电脑上签。

### 轮换

`releaseKeys` 是一个列表，可以同时列两把公钥。轮换分三次发布完成：

| 发布 | `releaseKeys` | 用哪把私钥签 | 目的 |
|---|---|---|---|
| N | 旧 + 新 | 旧 | 现有程序认旧钥，升级后开始同时认新钥 |
| N+1 及以后 | 旧 + 新 | 新 | 已升级到 N 的程序都能验证 |
| 再晚一些 | 只有新 | 新 | 去掉旧钥 |

- 跳过了版本 N 的电脑不认新钥签的清单，会停在旧版本，需要重新运行安装脚本。所以 N 发布后要等足够久再换用新钥。
- 改用新私钥签的那一次发布之前，把机密 `RELEASE_SIGNING_KEY` 换成新私钥。发布流程会核对机密里的私钥对应 `releaseKeys` 里的某一把公钥，对不上就不发布。
- **没有吊销机制。** 旧私钥一旦泄露，在还没升级的电脑上它始终有效。攻击者还需要控制下载来源才能利用，但这不能当作保障。泄露后应尽快完成上面的轮换并通知用户升级。
- 这套轮换流程是按代码的校验逻辑推出来的，尚未实际演练。

## 日志

| 位置 | 内容 | 轮转 |
|---|---|---|
| 容器日志（`docker logs whalebridge-relay`） | 中继与门户的运行事件 | Compose 模板里是 `json-file`，10 MB × 5 个 |
| nginx 访问日志 | 除 `/t/` 以外的请求 | 由你的 logrotate 负责 |
| 数据库表 `wb_audit` | 账号、电脑、登记的每一次变更 | 保留 180 天，门户每小时删一次更早的 |
| 被连接电脑的 `whale.log`（macOS） | 常驻进程的运行事件 | 超过 4 MiB 时保留末尾 512 KiB |
| 被连接电脑的 journal（Linux） | 同上 | 由 journald 负责 |

需要知道的几点：

- 程序的运行事件不含对端地址、证书指纹和任何凭据。同一条路由上的同一种事件 5 秒内只写一行。
- `/t/` 不写日志是有意的。排查公开地址的问题请看容器日志里的事件，以及面板里那台电脑的状态。
- nginx 默认的日志格式会记录完整的请求行。其中 `/link?code=…` 带着登录验证码（10 分钟有效），`/auth/github/callback?code=…` 带着 OAuth 的一次性代码。两者过期很快，但日志仍应限制读取权限并控制保留时间。
- `wb_audit` 记下的来源 IP 属于个人信息，所以门户只保留 180 天。这个期限写在代码里，不可配置。需要留得更久，请在到期前自己导出归档；需要留得更短，可以自己再删（`at` 是毫秒时间戳）：

```sql
DELETE FROM wb_audit WHERE at < (extract(epoch from now() - interval '90 days') * 1000)::bigint;
```

审计表只被追加、读取和按时间删除，运行中手工清理是安全的。

## 备份与恢复

### 备份什么

| 内容 | 位置 | 何时备份 | 丢失的后果 |
|---|---|---|---|
| 门户数据库 | PostgreSQL，或 `relay/data/hub.db` | 每天 | 账号、电脑、登记、地址全部丢失 |
| 登记 CA | `relay/data/hub-ca.crt`、`hub-ca.key` | 首次启动后一次 | 所有电脑要重新登记 |
| 中继配置目录 | `relay/` 下除 `downloads/` 以外的文件 | 每次改动后 | 需要重新生成并重新签发 |
| 离线 CA | `kit/offline/` | 生成后一次 | 无法续签中继证书 |
| 发布签名私钥 | 维护者手里 | 生成后一次 | 无法发布可自动更新的版本 |
| 本机控制台的规则 | `relay/data/management.db` | 改动后 | 只影响私有模式路由的暂停与上限 |

- 中继配置目录里有中继私钥、`admin.token`、`github.secret`、`database.secret`，备份必须加密。
- 离线 CA 与发布签名私钥不与服务器备份放在一起。GitHub 机密里的那一份私钥读不回来，不算备份。
- 网站证书可以重新签发，不必备份。

### 备份数据库

```sh
pg_dump -h 127.0.0.1 -U whalebridge -Fc whalebridge > whalebridge-$(date +%F).dump
```

`pg_dump` 取的是一致的快照，门户不用停。用自带 SQLite 时，请先停止容器再复制 `relay/data/hub.db`。

### 恢复

**恢复之前先读这一段。** 设备在连不上中继满 1 分钟后会询问门户。门户查不到这条登记时回答「已移除」，连续三次、并且首末相隔至少 10 分钟之后，设备就**删除本机的登记并移除后台服务**。所以：一个带着空库、错库或旧备份对外服务的门户，十几分钟后就会让库里查不到的那些电脑清掉自己的登记，之后换回正确的库也回不来，每台都要重新 `whale up`。这十几分钟是留给你发现并停下门户的时间；中间只要有一次别的回答，设备就重新数起。

只有「已移除」这一种回答会触发清理。账号被停用、请求没通过验证、门户报错或连不上，设备都只是继续重试。

因此：

1. 停止门户：`cd /opt/whalebridge && docker compose stop`。门户停着的时候设备只是连不上，不会清理登记。
2. 恢复数据库：`pg_restore -h 127.0.0.1 -U whalebridge -d whalebridge --clean whalebridge-<日期>.dump`。
3. 恢复 `relay/data/hub-ca.crt` 与 `hub-ca.key`（如果它们也丢了），属主 65532。
4. 核对行数与预期一致：`SELECT count(*) FROM wb_users; SELECT count(*) FROM wb_bridges; SELECT count(*) FROM wb_identities;`
5. 临时让 nginx 对电脑自证接口返回 503，给自己留出检查的时间：

   ```nginx
   location /api/v1/machine/ { return 503; }
   ```

   设备只把明确的「已移除」（HTTP 410）算数，503 不会触发清理。
6. 启动：`docker compose up -d`。在面板或 `/api/v1/public/summary` 里确认电脑数和在线数正常。
7. 去掉第 5 步的那一段，重新加载 nginx。

第 5 步是按代码的判断逻辑推出来的做法，尚未实际演练。

**用旧备份恢复的后果**（恢复前请权衡）：

| 备份之后发生过的事 | 恢复后的表现 | 处置 |
|---|---|---|
| 新登记的电脑 | 门户查不到它，电脑十几分钟后清理本机登记 | 在电脑上重新 `whale up` |
| 续期过证书的电脑 | 不受影响：登记按密钥识别，续期不换密钥。面板显示的到期日是旧的，下次续期后更正 | 无 |
| 更换过地址的电脑 | 旧地址重新生效，新地址失效 | 让主人再更换一次地址并重新配对 |
| 吊销过的登记 | **重新有效**：那把密钥又能连上来 | 立即再吊销一次 |
| 删除过的 API 密钥 | **重新有效** | 立即再删一次 |
| 停用过的账号 | **重新可用** | 立即再停用一次 |
| 移除过的电脑 | 记录和地址都回来了，但电脑早已注销 | 由主人在面板里移除 |

早期预发布版本登记的电脑，库里记的是某一张证书的指纹而不是密钥，第一次续期时才换成密钥。这类电脑如果在备份之后续过期，恢复后会连不上，也不会自己清理：在面板里吊销它的登记，再在电脑上运行 `whale up` 即可（批准时勾选沿用原地址）。

其余注意事项：

- 不要让两个门户进程同时使用同一个数据库。门户把记录读进内存后只按内存回答，两个进程会互相不知道对方的改动。
- 同理，门户运行时直接用 SQL 改 `wb_users`、`wb_bridges`、`wb_identities` 不会生效，重启后才会读到。请用面板或接口。
- 恢复演练请在隔离环境里做，不要指向正在使用的设备。

## 容量与限额

### 每个账号、每台电脑

来自 `hub.yaml` 的 `limits`，改动 3 秒内生效。

| 限额 | 默认 | 范围 | 超出时 |
|---|---|---|---|
| 每个账号的电脑数 `bridges` | 5 | 1 到 1000 | 批准页与登记接口提示先移除不用的 |
| 每台电脑同时的流 `streams` | 32 | 1 到 4096 | 429「这个地址上同时进行的连接太多了。」排队中的也计入 |
| 每个账号的 API 密钥 `keys` | 10 | 1 到 100 | 提示先删除不用的 |
| 每台电脑的接入端登记 `access` | 8 | 1 到 128 | 仅私有模式经门户登记时用到 |

### 整个中继

来自中继的 `bridge.yaml`。改动会重建引擎并断开全部连接。

| 项 | `init -hub` 写的值 | 含义 |
|---|---|---|
| `limit` | 16384（上限 32768） | 全部设备通道的总数，空闲的和承载中的都算 |
| `pool` | 8 | 每台电脑的基础空闲通道数 |
| 可登记的电脑总数 | `limit ÷ (2 × pool) − 配置里的路由数` = 1024 | 满了以后登记被拒：「服务器的容量已满，暂时不能增加新的电脑。」 |
| `queue` | 2048（上限 8192） | 全局同时等待空闲通道的请求数 |
| 已认证访客上限 | `limit + queue` = 18432 | 含排队 |
| 未认证握手上限 | `min(limit + 2 × queue + 路由数, 8192)` = 8192 | 还没出示证书的连接总数 |
| 同一来源的未认证握手 | 256 | 一个 IPv4 地址或一个 IPv6 /64 同时能占的握手名额。回环、私有和链路本地地址不计 |
| `rate` | 536870912（512 MiB/s） | 每条流每个方向的速率上限 |
| `burst_pool` | 16 | 每台电脑可临时增加的通道数，受剩余额度限制 |

- 容量按每台电脑「`pool` 条空闲通道，再加同样多条在用通道」预留。登记接近上限、又有很多电脑同时超过 `pool` 条并发流时，设备补拨的通道会被拒绝（事件 `device_limit`），流结束后恢复。
- 要容纳更多电脑，把 `limit` 调到最多 32768（`pool` 为 8 时是 2048 台）。再多就需要另一套部署，目前不支持多实例。
- 中继启动时核对进程能打开的文件数：低于 `2 × limit + queue + 256` 就记一条 `file_limit` 警告事件。Compose 模板给的 65536 够 `init -hub` 的默认值用（需要 35072）；`limit` 调到 32768 时不够，要同时调高模板里的 `nofile`。
- 握手名额被占满时记 `handshake_limit`，同一来源超过 256 时记 `source_limit`。事件里不含地址。中继前面如果有按公网地址转发的四层代理，所有对端会来自同一个公网地址，共用这 256 个名额。
- 设备掉线超过 30 秒后，找它的请求不再排队，立即得到「不在线」。所以关机的电脑不占 `queue`。
- Compose 模板给容器的资源上限是 4 核、1 GB 内存、512 个进程、65536 个文件描述符。实际占用见 [performance.md](performance.md)；调大 `limit` 前请先按那里的方法测一遍内存。

### 限流

全部按固定窗口计数，写在代码里，不可配置。

| 对象 | 上限 | 适用于 |
|---|---|---|
| 每个来源 IP | 每分钟 900 次 | 全部接口、公开地址、电脑自证，合并计数 |
| 每个来源 IP | 每分钟 60 次 | 带 API 密钥或 ticket 的调用，加上对无效公开地址的请求，合并计数 |
| 每个来源 IP | 每分钟 120 次 | 电脑自证请求，单独计数 |
| 每个来源 IP | 每分钟 30 次 | 发起网页登录、登录回调，合并计数 |
| 每个来源 IP | 每 10 分钟 20 次 | `whale up` 申请验证码 |
| 每个来源 IP | 每分钟 600 次 | `whale up` 轮询。超限时回答 429，命令行会继续等 |
| 每个来源 IP | 每分钟 120 次 | 下载 |
| 每个账号 | 每分钟 40 次 | 在批准页查看验证码 |
| 每个账号 | 每分钟 240 次 | 写操作 |
| 每个账号 | 每小时 60 次 | 登记 |
| 每个登记 | 每分钟 240 次 | 电脑自证请求 |
| 每个登记 | 每小时 6 次 | 证书续期 |

- 用 API 密钥的脚本请注意第二行：同一个 IP 上所有带密钥的调用合起来每分钟 60 次，读取也算。
- 许多用户共用一个出口 IP（公司网络、运营商级 NAT）时，每分钟 900 次是他们合起来的额度。
- 限流表最多同时计 100000 个键。满了以后，还没有在计数的来源一律被拒，已经在计数的不受影响；窗口结束后在下一次例行整理（每 30 秒）时让出位置。按完整 IP 计键，所以面对大量来源地址（尤其是 IPv6）时仍可能被占满。需要时请在 nginx 或更前面的一层按网段限流。
- 来源 IP 取自 `proxy_header`，配置不当会让限流失效或全站共用额度，见 [configuration.md](configuration.md#来源地址proxies-与-proxy_header)。

### 其他上限

| 项 | 值 |
|---|---|
| 接口请求体 | 64 KiB（nginx 模板 256 KB） |
| 请求头 | 16 KiB |
| 目标应答的第一个头部 | 16 KiB |
| 等待批准的命令行登录 | 总共 5000；同一来源 12 个，再发起就顶掉它自己最旧的一个 |
| 进行中的网页登录 | 总共 20000；同一来源 20 个，再发起就顶掉它自己最旧的一个 |
| 记住的电脑自证签名（防重放） | 200000。记不下时电脑自证请求暂时被拒（503），不会放行无法判断的请求 |
| 数据库连接 | 最多 8 个，空闲保留 2 个 |
| 单条数据库语句 | 5 秒 |

前三项都只在内存里，过期的每 30 秒清理一次，重启即清空。

### 流量没有配额

**公开服务目前没有按账号或按电脑的流量配额。** `wb_totals` 只是计数，不做限制。任何能登录的 GitHub 账号都可以让流量经过你的服务器，每条流的上限是 `rate`（默认每方向 512 MiB/s），每个账号最多 `bridges × streams` 条流。

出口流量的成本需要运维者自己关注。可用的手段：

| 手段 | 做法 |
|---|---|
| 降低单流速率 | 调小中继 `bridge.yaml` 的 `rate` |
| 降低并发 | 调小 `limits.streams`、`limits.bridges` |
| 限制谁能用 | 在 `hub.yaml` 里设 `allow`，改为邀请制 |
| 看谁用得多 | 查 `wb_totals`，见下 |
| 主机层面兜底 | 云厂商的流量告警和带宽上限，或主机上的流量整形 |

```sql
SELECT u.login, b.name, t.up, t.down, t.streams
FROM wb_totals t
JOIN wb_bridges b ON b.id = t.route
JOIN wb_users u ON u.id = b.uid
ORDER BY t.up + t.down DESC
LIMIT 20;
```

`up` 是发往被连接电脑的字节数，`down` 是返回的字节数，都是自电脑登记以来的累计，每 30 秒落库一次。经过服务器的总流量是两者之和，入站和出站各算一遍。

## 日常巡检

### 门户服务器

```sh
# 容器是否健康
docker inspect -f '{{.State.Health.Status}}' whalebridge-relay

# 管理端是否应答（需要读 admin.token，所以在容器里执行）
docker exec whalebridge-relay /whale health -config /etc/whalebridge/bridge.yaml

# 磁盘上的配置是否有效，中继证书何时到期
docker exec whalebridge-relay /whale check -config /etc/whalebridge/bridge.yaml

# 诊断：版本、热重载是否失败、证书到期、配置路由的状态
docker exec whalebridge-relay /whale diagnose -config /etc/whalebridge/bridge.yaml

# 正在运行的版本与修订
docker exec whalebridge-relay /whale version

# 最近的事件
docker logs --since 1h whalebridge-relay

# 从外部看
curl -fsS https://bridge.example.com/healthz
curl -fsS https://bridge.example.com/api/v1/public/summary
```

每条命令能说明什么、不能说明什么：

| 检查 | 说明 | 不说明 |
|---|---|---|
| 容器 `healthy` | 进程在，管理端应答，**磁盘上的配置能通过校验**（含证书有效期） | 数据库、中继端口、nginx |
| `/healthz` | nginx 到门户这一段是通的 | 数据库。它恒返回 `ok` |
| `/api/v1/public/summary` | 门户在应答；可看到电脑总数、在线数、进行中的流、累计流量 | 数据库 |
| `whale diagnose` | `ReloadFailed`、中继证书到期日、`bridge.yaml` 里配置的路由 | **不含经门户登记的电脑**，它们只在面板里看 |

容器变成 `unhealthy` 不一定是进程出了问题：健康检查会重新读磁盘上的配置，改坏了配置或证书过期也会这样。先运行 `whale check` 看它怎么说。

检查数据库是否可用，需要一把只读的 API 密钥：

```sh
curl -fsS -H "Authorization: Bearer $WHALE_KEY" https://bridge.example.com/api/v1/me
```

数据库不可用时这个接口返回 503，错误码 `unavailable`。

建议每周看一次：

- 中继证书到期日。
- `wb_audit` 里有没有异常的 `login.denied`、`cli.refuse`、成批的 `identity.enrol`。
- `wb_totals` 的增长，见[流量没有配额](#流量没有配额)。
- 磁盘：容器日志、nginx 日志、数据库。
- 服务器时钟。电脑自证请求的时间戳只容许相差 10 分钟。

### 被连接的电脑

```sh
whale status            # 状态、地址、后台服务、证书到期日
whale status --json     # 给脚本读
whale update --check    # 有没有新版本
```

日志位置见 [configuration.md](configuration.md#后台服务与日志)。面向用户的排查步骤见 [troubleshooting.md](troubleshooting.md)。

### 私有模式

```sh
whale check  -config <目录>/bridge.yaml    # 任一端：配置与证书
whale probe  -config <目录>/bridge.yaml    # 设备端：固定目标是否能连上
whale doctor -config <目录>/bridge.yaml    # 接入端：分四步定位哪一段不通
whale diagnose -config <目录>/bridge.yaml  # 中继：每条路由的状态
```

`diagnose` 各字段的含义见 [configuration.md](configuration.md#运维命令)。

## 升级与回滚

### 门户

升级就是再走一遍[构建与签名](#六构建与签名)和[上线](#七上线)。

| 环节 | 行为 |
|---|---|
| 容器替换 | 旧进程收到停止信号后停止接受新连接，最多等 `drain`（默认 20 秒）让现有的流结束，Compose 模板给了 35 秒的宽限 |
| 对用户的影响 | 所有隧道中断一次。设备端在头 5 分钟里每隔一秒左右试一次，中继一回来就连上（见[重连的节奏](architecture.md#重连的节奏)），Orca 自己重连。中继启动后的 30 秒内，经公开地址来的请求会等设备连回来，而不是立刻回答「不在线」 |
| 健康检查失败 | 脚本自动换回上一个镜像和上一套下载文件 |
| 数据库 | 表结构版本记在 `wb_meta` 的 `schema` 里，目前是 `1`。程序遇到更高的版本会拒绝启动 |

手工回滚到上一次部署：

```sh
sudo /opt/whalebridge/deploy-hub.sh --rollback
```

- 只能回到**上一次**部署，镜像和下载文件一起换回。再执行一次会换回来。
- 更早的镜像还在本机时，可以手工把 `.env` 的 `WB_IMAGE` 改成它再 `docker compose up -d`；下载文件需要自己对应处理。
- **回滚门户不会让已经升级的电脑降级。** 自动更新只升不降。发现新版本有问题时，除了回滚门户，还需要尽快发布一个版本号更高的修复版。电脑自己换回旧版本只发生在一种情况下：新版本刚换上，一直连不上中继，见下。

只改配置不换程序时：

| 改动 | 影响 |
|---|---|
| `hub.yaml` 的策略（名单、限额等） | 3 秒内生效。被 `allow`、`block` 新挡在外面的账号，名下电脑的连接随即断开；其余连接不受影响 |
| `bridge.yaml`、证书、`admin.token` | 3 秒内生效，**断开全部连接** |
| `hub.yaml` 的 `url`、`listen`、`database`，或 `database.secret` | 需要重启容器 |

### 被连接的电脑

- 默认自动更新：常驻进程启动 2 到 5 分钟后第一次检查，之后大约每 6 小时一次。新程序就位后，等到没有连接满 1 分钟再重启，最多等 24 小时。
- 换上之前先预检：由新程序用这台电脑的登记连一次中继和门户。新程序不行而现行程序正常，就不采用；这样的失败累计两次，不再自动尝试这个版本。两者都不行时说明不是版本的问题，以后再试。
- 换上之后先试用：旧程序留在旁边，新程序连上中继才算确认，旧程序随即删除。启动 3 次都连不上，就换回旧版本，并跳过这个版本；一次启动里要等门户在 10 分钟里每次都说这台电脑没有问题，才算它连不上。门户不通、账号停用、电脑暂停时不下结论。
- 被跳过的版本显示在 `whale status` 里。更高的版本照常自动更新；手动运行 `whale update` 会重试被跳过的那个。
- 手工：`whale update`。只看不装：`whale update --check`。
- 关闭自动更新：`whale update --auto off`。
- 门户的下载目录里没有带签名的清单时，自动更新不会发生。
- 回退到旧版本：自动更新不会降级。需要时用旧版本的程序文件手工替换，并先关闭自动更新。

### 私有模式

0.2.0 升级到 0.3.0 的顺序、兼容性和回滚见 [migration.md](migration.md)。

## 管理端

中继的管理端提供 `/health`、`/diagnose` 和本机控制台。两条不可放松的规则：

1. **只听回环。** `admin` 只接受回环地址，写别的会被拒绝加载。不要用 nginx 把它代理出去。
2. **没有匿名访问。** 每个路径都要 HTTP Basic 认证，用户 `admin`，口令是 `admin.token` 的内容。

从自己的电脑访问：

```sh
ssh -N -L 19441:127.0.0.1:19441 <服务器>
# 然后在浏览器里打开 http://127.0.0.1:19441/
```

注意事项：

- 用主机网络部署门户时**不要**给 `run` 加 `-container`。它会让管理端和门户改为监听所有地址。Compose 模板 `deploy/compose.hub.yaml` 里的命令已经是不带它的。
- `-container` 只用于仓库根目录 `compose.yaml` 那种专用 Docker 网络：容器内监听所有地址，再由 Docker 只发布到宿主机的 `127.0.0.1`。
- `admin.token` 是 `init` 生成的 64 位十六进制随机串。更换方法见 [configuration.md](configuration.md#管理口令)。
- 本机控制台只管 `bridge.yaml` 里配置的路由。经门户登记的电脑在门户面板里管理。
- 门户的管理功能（全部电脑、用户、审计）在门户面板里，凭 GitHub 登录和 `admins` 名单，与这里的管理端无关。

## 滥用处置

### 谁能做什么

| 操作 | 谁能做 | 效果 |
|---|---|---|
| 暂停电脑 | 电脑的主人 | 立即断开它的全部连接；地址保留；恢复后继续可用 |
| 更换地址 | 电脑的主人 | 旧地址立即失效并回答 404，包括更换那一瞬间赶上的连接；经旧地址进来的流立即断开；每台设备都要重新配对 |
| 吊销登记 | 电脑的主人 | 那台电脑的密钥立即失效；名称和地址保留；在电脑上重新 `whale up` 即可再次登记 |
| 移除电脑 | 电脑的主人，或电脑自己（`whale uninstall`） | 电脑、地址、登记一并删除 |
| 删除 API 密钥 | 密钥的主人 | 立即失效 |
| 停用账号 | 管理员 | 名下的电脑全部算作暂停：已有的流立即关闭，公开地址回答 403，设备和私有模式的接入端都连不上中继；网页会话结束；API 密钥被拒。登记保留 |
| 恢复账号 | 管理员 | 可以重新登录；名下的电脑几秒内自动连回，地址不变 |
| 查看全部电脑、用户、审计 | 管理员 | 只读。看不到别人的公开地址 |

**管理员不能暂停或移除别人的某一台电脑。** 面对别人的滥用，管理员手里只有「停用账号」这一个开关。

### 处置步骤

1. **确认对象。** 在面板「全部电脑」里找到那台电脑和它的主人；或用[上面的查询](#流量没有配额)按流量排序。
2. **停用账号。** 面板「用户」里点「停用」。立即生效。
3. **需要时加进 `block`。** 停用已经切断了一切。把它的数字 ID 写进 `hub.yaml` 的 `block` 是写在配置里的第二层：即使有人在面板里把账号恢复了，名单仍然把它挡在外面。3 秒内生效。
4. **留证。** 导出相关的审计记录，见下。记录只保留 180 天。
5. **需要时收紧全局设置**：调小 `limits`，或设 `allow` 改为邀请制。

关于停用账号，有三件事要事先知道：

- **停用可以撤销。** 被停用账号的电脑连不上中继后会询问门户，得到的回答是「账号停用，登记保留」，于是它们留着登记继续重试。恢复账号后几秒内自动连回，地址不变，不需要主人做任何事。
- **停用期间证书续不了期。** 一台电脑如果在停用期间走到了证书到期日，恢复账号后它会先续期再连回，最多多等 5 分钟，不需要主人做任何事。见[设备证书](#设备证书)。
- **写进 `block`（或者不在非空的 `allow` 里）与停用等效。** 名单生效的那一刻，这个账号名下电脑的连接被断开，中继不再接纳它们，公开地址回答“已暂停使用”（403），登录和电脑自证同样被拒绝；容器日志里记一条 `accounts_barred` 事件，写明涉及几台电脑。登记都保留，从名单里拿掉之后电脑自己连回，地址不变。两者的区别只在于谁来操作：停用在面板里点，名单要改服务器上的 `hub.yaml`。

### 审计日志

管理员在面板「审计」里可以看到最近的记录，接口是 `GET /api/v1/admin/audit?limit=<1 到 500>`。记录保留 180 天，更早的由门户自动删除；要留作证据请及时导出。完整的记录在数据库里：

```sql
SELECT to_timestamp(at / 1000.0) AS at, uid, action, subject, origin
FROM wb_audit
WHERE uid = <GitHub 数字 ID>
ORDER BY at DESC;
```

| 动作 | 含义 |
|---|---|
| `login`、`logout`、`login.denied` | 登录、退出、被名单或停用状态拒绝的登录 |
| `key.create`、`key.delete` | 创建、删除 API 密钥 |
| `bridge.create`、`bridge.rename`、`bridge.pause`、`bridge.resume`、`bridge.delete`、`bridge.readdress` | 添加电脑、改名、暂停、恢复、移除、更换地址 |
| `identity.enrol`、`identity.replace`、`identity.revoke`、`identity.renew` | 登记、接管、吊销、续期 |
| `cli.approve`、`cli.refuse` | 在批准页批准或拒绝一次 `whale up` |
| `machine.leave` | 电脑自己注销（`whale uninstall`，或用 Homebrew 卸载程序后的自清理）。只是删掉程序文件不会注销 |
| `user.disable`、`user.enable` | 管理员停用、恢复账号 |

审计记的是管理动作，不记每一次连接，也不记流量的内容。公开地址上的访问有意不留日志。

记录是在动作生效之后写的。数据库当时写不进去，动作不会被撤销，这一条记录就缺了，容器日志里会有一条 `audit_lost` 警告，写明是哪一种动作。

### 用户自己的地址泄露了

这不是滥用，但处置在同一处：让用户在面板里「更换地址」，然后在被连接的电脑上重新运行 `whale pair`，把新链接交给自己的设备。各类凭据泄露后的处置见 [configuration.md](configuration.md#凭据泄露后的处置)。

## 已知的运维注意事项

这些是代码当前的行为，修复之前需要运维者留意。

### 管理员按用户名写

`admins` 里按用户名写的条目，认的是今天拿着那个名字的人。门户会记 `admin_by_name` 警告，但不会拒绝启动。请换成数字 ID，见[生成中继与门户的配置](#一生成中继与门户的配置)。

### 回滚后的客户端

见[升级与回滚](#升级与回滚)：自动更新只升不降。

### 没有流量配额

见[流量没有配额](#流量没有配额)。

## 运行维护

按现象查。更完整的面向用户的排查见 [troubleshooting.md](troubleshooting.md)。

### 门户与中继

| 现象 | 检查与处理 |
|---|---|
| 容器起不来或 `unhealthy` | `docker logs --tail 40 whalebridge-relay`；`whale check`。常见原因：目录属主不是 65532、`data/` 不可写、证书过期、`hub.yaml` 有未知键、数据库连不上（启动时重试 5 次后退出） |
| 网页打不开 | 依次看：域名解析、nginx 是否在听 443、网站证书是否过期、`curl http://127.0.0.1:19480/healthz` 在服务器本机是否返回 `ok` |
| 首页能开但不能登录 | `whale check` 是否显示「GitHub 登录已配置」；服务器能否出站访问 GitHub；OAuth App 的回调地址是否与 `url` 完全一致；容器日志里的「GitHub 登录未完成」 |
| 登录后被弹回首页 | 账号在 `block` 里、不在非空的 `allow` 里，或已被停用。审计里有 `login.denied` |
| 接口返回 503 `unavailable` | 数据库不可用。已建立的隧道不受影响，登录和面板受影响 |
| `whale up` 或网页登录报「登录请求过多」 | 等待中的登录到了总数上限（命令行 5000，网页 20000）。过期的每 30 秒清一次，稍后重试即可。持续出现说明有大量来源在同时发起登录，看 nginx 日志里 `/api/v1/cli/start` 和 `/auth/github` 的来源 |
| `whale up` 报「服务器的容量已满」 | 见[容量与限额](#整个中继) |
| 日志里出现 `file_limit` | 进程能打开的文件数不够 `limit` 满载时用，调高 `nofile` 或调低 `limit` |
| 日志里出现 `handshake_limit` 或 `source_limit` | 未完成握手的连接太多：全局名额用尽，或同一来源超过 256。多半是扫描或攻击；也可能是中继前面有一层按公网地址转发的代理 |
| 日志里出现 `admin_by_name` | `admins` 里有按用户名写的条目，换成数字 ID |
| 日志里出现 `audit_lost` | 一条操作记录没能写进数据库。动作本身已经生效，只是没有留下记录。检查数据库是否可用 |
| 日志里出现 `accounts_barred` | `hub.yaml` 的 `allow`、`block` 变化后，有账号被挡在了外面，它们名下电脑的连接已被断开。不是本意的话把名单改回去，电脑会自己连回 |
| 日志里出现「网页服务停止应答」或「管理端停止应答」 | 进程还在，但对应的 HTTP 服务已经退出。重启容器 |
| 所有电脑同时离线 | 中继端口是否被防火墙拦住；**中继证书是否过期**；是否刚换过 `bridge.yaml` 或证书（会断开全部连接，几秒内应恢复） |
| 许多用户报 429 | 他们是否共用出口 IP；`proxies` 与 `proxy_header` 是否配对（配错时全站共用一个额度） |
| 日志里反复出现 `pool_full` | 同一个登记被两个进程同时使用：把状态目录复制到了另一台电脑，或者私有模式下开了两个进程。`whale daemon` 在同一台电脑上只有一个在工作，不会这样 |
| 日志里出现 `stream_stranded` 或 `stream_timeout` | 某一端没有告别就消失了（断网、休眠、换了网络），发给它的数据一直没有被确认，这条流已被断开，通道和并发名额随之释放。偶尔出现是正常的；同一台电脑反复出现时检查它的网络。见[失联的流怎样发现](architecture.md#失联的流怎样发现) |
| 日志里出现 `monitor_lost` | 一台电脑的监测连接断了，冒号后面是原因。「对端关闭了连接」是那台电脑上的程序退出或重启了；「对端不再应答」和「心跳应答超时」是线路无声无息地断了（断网、休眠、路由器换了映射），前一种由操作系统的探测发现，约 7 秒，后一种由心跳发现。电脑会自己连回来，随后有一条 `device_online`。电脑换网络时也会先记这一条。偶尔出现是正常的；同一台电脑反复出现时检查它的网络。见[监测连接](architecture.md#监测连接) |
| 日志里出现 `device_limit` | `limit` 被占满，见[容量与限额](#整个中继) |
| 热重载失败（`ReloadFailed` 为真，或日志提示保留上一份配置） | 在副本上 `whale check`，修好后原子替换。监听地址、角色的变化需要重启 |

### 公开地址返回的状态码

| 状态码 | 含义 | 处理 |
|---|---|---|
| 426 | 不是 WebSocket 握手 | 地址不能在浏览器里打开，要填进 Orca |
| 404 | 地址无效或已更换 | 在被连接的电脑上 `whale status` 看当前地址，重新 `whale pair` |
| 403 | 电脑被暂停，或账号被停用 | 主人在面板里恢复电脑；账号由管理员恢复 |
| 503「这台电脑现在不在线。」 | 设备没有连上中继。掉线不到 30 秒时请求会先等它回来，最长 `wait`；超过 30 秒立即回答 | 在那台电脑上 `whale status` |
| 502 | 设备在线，但它上面的 Orca 没有应答 | 在那台电脑上打开 Orca |
| 429「这个地址上同时进行的连接太多了。」 | 超过 `limits.streams` | 关掉不用的窗口，或调高限额 |
| 429「请求过于频繁…」 | 来源 IP 超过限流 | 稍后重试 |
| 503「线路正忙…」 | 在 `wait` 时间内没有等到空闲通道 | 多为瞬时，持续出现时看设备的网络 |
| 505 | 请求不是 HTTP/1.1 | 检查反向代理到门户这一段是否用了 `proxy_http_version 1.1` |

### 私有模式

| 现象 | 检查与处理 |
|---|---|
| 设备离线 | 设备到中继的出站是否通；`server` 与中继证书里的名称是否一致；系统时间；指纹是否在 `pins` 里；路由名是否一致；是否被暂停。设备端日志里的诊断只会说「中继未接受本机身份」，具体原因要在中继一侧查 |
| 在线但目标不可达 | 在设备端运行 `whale probe`。注意容器里的 `127.0.0.1` 是容器自己 |
| 目标可达但没有空闲通道 | 看 `Active`、`Spare`、`Unverified`、`Waiting`、并发上限和暂停。网络刚恢复时等几个心跳周期 |
| `Ready` 但接入端连不上 | 在接入端运行 `whale doctor`，它会指出是第几步失败 |
| 频繁断线 | 看 `RTTms`、`Reconnects`、`ReconnectReason`；检查沿途的 NAT 和代理超时 |
| 管理页 401 | 口令与 `admin.token` 是否一致；SSH 转发的目标端口是否正确 |
| 管理页 409 | 别人先保存了，刷新后再改 |

## 私有模式的安装

以下适用于自管中继、两端各自运行 `whale run` 的部署。默认用法（`whale up`）不需要这些。

程序文件在发布页和门户的 `/dl/` 下，名字是 `whalebridge-<系统>-<架构>`。装到哪里、叫什么名字由你决定，只要与服务文件里的路径一致。下面沿用仓库模板里的路径。

### 中继（Docker）

仓库根目录的 [compose.yaml](../compose.yaml) 是不带门户的私有中继：专用 Docker 网络，中继端口默认只发布到 `127.0.0.1`，管理端只发布到 `127.0.0.1`。

```sh
export WB_RELAY_DIR="$PWD/kit/relay"
docker compose up -d
docker compose ps
docker compose logs --tail 40 relay
```

- 容器里中继要监听 `0.0.0.0:24443`，`bridge.yaml` 的 `listen` 相应填写。
- 对外开放中继端口时设 `WB_BIND` 为要绑定的地址。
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

这个启动项只在用户登录后运行。它和 `whale up` 安装的后台服务（标签 `net.birditch.whalebridge`）是两回事，不要在同一台电脑上用同一个登记同时运行两者。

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

Windows 上没有安装脚本和后台服务，只能前台运行或用任务计划程序。

```powershell
$Config = Join-Path $env:LOCALAPPDATA 'WhaleBridge\device\bridge.yaml'
.\whalebridge.exe check -config $Config
.\whalebridge.exe probe -config $Config
.\whalebridge.exe run -config $Config
```

- 只让运行账号、必要的管理员和 SYSTEM 能读配置目录。Windows 上不能依赖文件创建时的权限位来保护私钥。
- 用任务计划程序时，填程序的完整路径，参数为 `run -config "绝对路径"`，并禁止同时运行多个实例。
- Windows 上的行为没有做过验证。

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
- 不要为了让容器够得着而扩大 Orca 的监听范围。Mac 上建议直接用原生的设备端。
- 镜像架构要与宿主机一致，挂载的文件要对 UID 65532 可读。设备容器不发布任何端口，健康检查只看固定目标是否可达。

## 可选 WSS 直连

仅用于私有模式，并且只适用于有独立设备认证的专用网络。动态公网、共享出口、没有专网隔离的环境请用默认的接入端，或者直接用默认用法的公开地址。

[deploy/nginx-wss.conf](../deploy/nginx-wss.conf) 让一台网关把 `wss://专网域名` 转给同机的接入端：

1. 在网关上为这个入口单独签发一个接入身份，只授权对应的路由，监听 `127.0.0.1:17681`。
2. 网关的证书须由客户端信任的 CA 签发，域名与客户端使用的一致，并带完整的证书链。
3. 域名解析到专网地址；nginx 只听这个接口；防火墙和 nginx 都只允许获准的来源地址。来源必须真实可验证，不依赖客户端自己写的转发头。
4. 替换模板里的监听地址、来源、域名和证书路径。模板关闭了这个虚拟主机的访问日志，以免记下配对数据。
5. 先用测试域名和模拟目标验证：获准的来源能完成升级，其他来源被拒绝。
6. 再由被连接电脑上的 Orca 用它自己支持的方式生成通告 `wss://专网域名` 的链接。

不要把固定目标或中继的管理端直接暴露出去。这种方式没有在真实 Orca 上验证过，验证之前不要把主线路切过去。

## 配对与迁移清单

从旧线路或 0.2.0 迁到 0.3.0 的步骤、回退和验证清单已移到 [migration.md](migration.md)。

## Orca 兼容性核对

鲸桥依赖的 Orca 行为（地址格式、配对、心跳、重连）及其核对范围见 [orca-integration.md](orca-integration.md)。真实的 Orca 配对没有做过，见下。

## 尚未验证

下列各项在本文里按代码和模板的行为描述，但没有在真实环境里走通过：

| 事项 | 状态 |
|---|---|
| 首次搭建清单在全新机器上逐条执行 | 未重放。脚本和模板在官方门户上使用过 |
| 数据库恢复，以及恢复期间屏蔽 `/api/v1/machine/` | 按代码推导，未演练 |
| 证书过期后的自动续期 | 有测试覆盖，未用真实过期的登记演练 |
| 对正式发布版本的自动更新、预检、换回旧版本 | 有测试覆盖。0.3.0 还没有发布，未实际走过 |
| 登记 CA 丢失后的恢复 | 按代码推导，未演练 |
| 发布签名密钥的轮换 | 按代码推导，未演练 |
| 发布流程里签署更新清单 | 已写进工作流，未实际运行。0.3.0 还没有发布 |
| 用官方 Release 的资产部署自建门户 | 按脚本推导，未实际走过 |
| 跨主机的 PostgreSQL 连接与 `sslmode` 的其他取值 | 未在本项目验证 |
| launchd 与 systemd 用户服务的真实行为 | 未验证 |
| 用真实 GitHub 账号走完登录与批准 | 未验证 |
| 真实的 Orca 配对，以及经公开地址的实际 Orca 连接 | 未验证 |
| Windows | 未验证，且没有后台服务和安装脚本 |
| Homebrew | 公式随发布生成。tap 仓库尚不存在，公式未经 `brew install` 验证 |
| 0.2.0 与 0.3.0 混合部署 | 只在隔离实验台里测过：六种组合的平时负载、其中四种的故障恢复，各 2 轮。真实部署上没有做过，见 [migration.md](migration.md#兼容性已知的和未知的) |
| 24 小时以上的长时间运行 | 未验证。实验台上最长连续跑过 2 小时，见 [performance.md](performance.md#长时间运行) |
| 可选 WSS 直连 | 未在真实 Orca 上验证 |
