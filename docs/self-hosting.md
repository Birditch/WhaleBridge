# 自建中继

本文是把中继搭在自己服务器上的最短步骤，对应 0.5.0。长期给别人用的门户，请看完整的 [operations.md](operations.md)。

命令按代码和模板整理，**没有在一台全新的服务器上逐条走过**。示例里的 `bridge.example.com`、`relay.example.com` 换成你自己的。

## 该不该自建

| | 用别人运营的门户 | 自建，带门户 | 自建，手工模式 |
|---|---|---|---|
| 要准备的 | 一个 GitHub 账号 | 服务器、域名、HTTPS 证书、GitHub OAuth App | 一台两端都连得上的机器 |
| 中继能看到流量的是谁 | 门户的运营者 | 你 | 你 |
| 增加设备 | `whale login` | `whale login --hub …` | 每个身份签一张证书，改中继配置 |
| 访问方式 | 取决于运营者开放哪些 | 私有、`link`，配了 `tunnel.domain` 还有 `login`、`public` | 只有两端都装程序的私有访问 |
| 证书续期 | 自动 | 设备自动；**中继证书每年手工续一次** | 全部手工，一年一次 |
| 程序更新 | 自动 | 由你把新版本放上去，设备再自动更新（要有自己的签名密钥，或用官方 Release） | 手工 |
| 依赖 GitHub | 登录时 | 登录时 | 不依赖 |
| 出了问题找谁 | 运营者 | 你自己 | 你自己 |

自建换来的是：转发你流量的机器在你手里，限额由你定，延迟取决于你选的位置。要付出的是：服务器、备份、证书续期、升级和安全更新都归你管。

两件事自建也不会改变：

- **中继仍然能读到它转发的内容**，没有端到端加密。自建只是让这个“能读到”的人变成你自己。被转发的服务请保留自己的加密和认证。见 [security.md](security.md)。
- 一个门户只有一个中继。多地区中继是计划中的事，见 [roadmap.md](roadmap.md)。

选位置：在你实际要用的设备上，对候选机器各测一段时间的往返，按测得的延迟和丢包选。地图上近的不一定快。

选模式：

- 设备会增减、要给浏览器或不装程序的客户端用、想要自动续期：**带门户**。
- 只有固定的两三台机器、不想依赖 GitHub、没有域名：**手工模式**。
- 一个中继可以同时有门户和手工配置的路由。

## 准备程序

直接用 [Release](https://github.com/Birditch/WhaleBridge/releases) 里的 `whalebridge-<系统>-<架构>`，门户的网页已经编在里面，核对的办法见[发布说明](../RELEASE.md#资产)。也可以自己构建，需要 Git 和 Go；带门户的话还需要 Node.js，用来构建门户的网页（版本见 [development.md](development.md#环境)）：

```sh
git clone https://github.com/Birditch/WhaleBridge.git
cd WhaleBridge
WHALE_WEB=build ./scripts/build.sh      # 只用手工模式、不要门户的：WHALE_WEB=skip
```

`dist/` 里会有六个平台的程序和 `SHA256SUMS`。运行门户的服务器上不需要 Node.js，网页已经编在程序里。构建出来的 `whalebridge-<系统>-<架构>` 就是 `whale`，同一个程序担任所有角色。下文的 `whale` 指你自己电脑上的那一个。

<a id="带门户"></a>

## 带门户：六步

目标：一台 Linux 服务器，systemd 运行中继与门户，nginx 提供 HTTPS，数据库用自带的 SQLite。不需要 Docker 和 PostgreSQL。

### 1. 生成配置

在自己的电脑上：

```sh
whale init -dir kit -hub https://bridge.example.com \
  -server bridge.example.com:30643 -listen 0.0.0.0:30643
```

`kit/offline/` 里有离线 CA 的私钥，**留在自己这边，加密保存，不要上传**。`kit/relay/` 是要放到服务器上的。

### 2. GitHub OAuth App

在 GitHub 的 Developer settings 里新建 OAuth App，回调地址填 `https://bridge.example.com/auth/github/callback`。然后编辑 `kit/relay/hub.yaml`：

```yaml
github:
  client_id: <Client ID>
admins: [<你的 GitHub 数字 ID>]
allow: [<可以使用的 GitHub 数字 ID>]   # 只给自己人用时写上；留空表示任何 GitHub 账号都能用
```

其余的键保持生成时的样子。数字 ID 在 `https://api.github.com/users/<用户名>` 返回的 `id` 里。把 Client secret 写进 `kit/relay/github.secret`（只有一行，权限 0600），再校验：

```sh
chmod 600 kit/relay/github.secret
whale check -config kit/relay/bridge.yaml
```

### 3. 放到服务器上

把 `dist/`、`kit/relay/` 和 `deploy/whalebridge@.service` 传上去，在服务器上：

```sh
sudo groupadd --system whalebridge 2>/dev/null || true
sudo useradd --system --gid whalebridge --home-dir /etc/whalebridge --shell /usr/sbin/nologin whalebridge
sudo install -m 0755 dist/whalebridge-linux-amd64 /usr/local/bin/whalebridge
sudo mkdir -p /etc/whalebridge
sudo cp -R kit/relay /etc/whalebridge/relay
sudo mkdir -p /etc/whalebridge/relay/data /etc/whalebridge/relay/downloads
sudo cp dist/whalebridge-* dist/SHA256SUMS /etc/whalebridge/relay/downloads/
sudo chown -R whalebridge:whalebridge /etc/whalebridge
sudo chmod 700 /etc/whalebridge/relay
sudo install -m 0644 deploy/whalebridge@.service /etc/systemd/system/whalebridge@.service
sudo systemctl daemon-reload
sudo systemctl enable --now whalebridge@relay
sudo journalctl -u whalebridge@relay -n 20
curl -fsS http://127.0.0.1:19480/healthz      # ok
```

`downloads/` 让其他设备能从你的门户安装程序。不放这些文件时，下载会被转到 GitHub 的 Release：没有指定版本时是最新的那个。

### 4. HTTPS

把 [deploy/nginx-hub.conf](../deploy/nginx-hub.conf) 里的域名和证书路径换成你的，放进 nginx 的 `http` 块，签发网站证书，`nginx -t` 通过后重新加载。逐步说明见 [operations.md](operations.md#五nginx-与网站证书)。

防火墙和云厂商的安全组放行 80、443 和中继端口（示例 30643）。中继端口是裸 TCP，不能走 CDN。**不要**放行 19480 和 19441。

### 5. 让设备指向它

在每台设备上：

```sh
curl -fsSL https://bridge.example.com/install.sh | sh
whale login --hub https://bridge.example.com
```

- 从你的门户下载的安装脚本只核对 `SHA256SUMS`，不核对签名：信任来自你的 HTTPS。
- 也可以设环境变量 `WHALE_HUB=https://bridge.example.com`，之后 `whale login` 不用再带 `--hub`。登录以后门户地址记在设备的配置里，不用一直设着。
- 已经登录在别的门户上的设备不能直接换：先 `whale uninstall`（它会把设备从原来的账号里移除，并删掉本机的程序），再按上面两条重新安装、登录。两个门户的账号、设备、服务和地址互不相通，服务要重新接出。
- 登录后的用法与官方门户完全一样，见 [guide.md](guide.md)。

### 6. 开始用之前

- [ ] 备份 `/etc/whalebridge/relay/`（除 `downloads/`）。`data/hub.db` 要先停服务再复制；`data/hub-ca.*` 丢了，所有设备都要重新登录。见[备份与恢复](operations.md#备份与恢复)。
- [ ] 在日历上记下**中继证书一年后到期**，提前一个月续，见[中继证书](operations.md#中继证书)。
- [ ] 对任何 GitHub 账号开放的，设 `limits.quota`，见[流量](operations.md#流量)。
- [ ] 需要 `login`、`public` 两种网页访问方式的，配 `tunnel.domain`，并把 [deploy/nginx-tunnel.conf](../deploy/nginx-tunnel.conf) 加进 nginx，见[网页域名](operations.md#网页域名tunneldomain)。

升级：构建新版本，先停服务并备份，替换 `/usr/local/bin/whalebridge` 和 `downloads/` 里的文件，再启动。这样放的目录里没有带签名的清单，设备不会自动更新，要在设备上重新运行安装脚本。想让设备自动更新，见[准备程序文件](operations.md#六准备程序文件)里的三种来源。

## 手工模式

目标：一台中继、一个提供服务的设备端、一个访问它的接入端。没有门户、没有账号、没有网页，谁能连到哪里全写在中继的配置里。

### 1. 生成一整套

在自己的电脑上，`-target` 是设备端那台机器上要接出的服务：

```sh
whale init -dir kit -server relay.example.com:24443 -listen 0.0.0.0:24443 \
  -route web -target 127.0.0.1:3000 -local 127.0.0.1:17681
```

`-server` 可以写 IP。得到四个目录：

| 目录 | 放到哪里 |
|---|---|
| `kit/offline/` | 留在自己这边，加密保存。以后增加身份和续期都要它 |
| `kit/relay/` | 中继 |
| `kit/device/` | 提供服务的机器 |
| `kit/access/` | 访问的机器 |

每个目录里都有私钥，用 `scp` 之类的加密方式传，传完确认权限是 0600。`-target` 在这里**不限制范围**，写什么就连什么。

### 2. 启动三端

```sh
whale run -config kit/relay/bridge.yaml     # 中继
whale run -config kit/device/bridge.yaml    # 设备端
whale run -config kit/access/bridge.yaml    # 接入端
```

中继放行 24443 端口，另外两端不需要入站端口。再放行同一个端口号的 UDP，不在同一个网络的两端才会[直连](guide.md#直连)；不放行时数据都经中继。然后在接入端那台机器上打开 `http://127.0.0.1:17681`，看到的就是设备端 3000 端口上的服务。

不通时，按顺序查：

```sh
whale probe  -config kit/device/bridge.yaml    # 设备端能不能连到目标
whale doctor -config kit/access/bridge.yaml    # 从接入端看，哪一段不通
```

### 3. 长期运行

做成系统服务或容器的模板（systemd、launchd、Docker、Windows 任务计划）见[手工模式的安装](operations.md#手工模式的安装)。

### 4. 以后要做的

- 增加设备或接入端、撤销一个身份、每年轮换证书：[configuration.md](configuration.md#手工模式签发撤销与轮换)。
- **所有证书一年到期**，包括中继的，没有自动续期。
- 要改用门户：在中继目录里加上 `hub.yaml` 并重启，原来的路由可以继续留着。各键见 [configuration.md](configuration.md#门户hubyaml)；中继的 `limit` 默认只有 256，带门户要调大。

## 换回去

自建的门户不用了：在每台设备上 `whale uninstall`，再从别的门户安装、登录，重新接出服务。`link` 和网页地址都会变，用过旧地址的客户端要更新。然后停掉服务器上的服务，销毁 `kit/` 和服务器上的私钥，在 GitHub 上删除 OAuth App。
