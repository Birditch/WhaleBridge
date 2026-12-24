# 开发

本文面向要读、改、测鲸桥代码的人，对应 0.4.0（尚未发布）。安全红线、提交与 PR 的规矩在 [CONTRIBUTING.md](../CONTRIBUTING.md)，这里不重复；结构与线协议见 [architecture.md](architecture.md)，发布见 [releasing.md](releasing.md)。

## 环境

| 工具 | 用途 |
|---|---|
| Go | 构建与测试。`go.mod` 要求至少 1.26.0；CI 和发布用的是 `.github/workflows/ci.yml` 里的 `GO_VERSION`，目前 1.27.5 |
| Python 3.11 或更高 | 安装、演示与打包脚本 |
| Docker 与 Compose 插件 | `check.sh` 的 `deploy`、`docker` 阶段，以及 PostgreSQL 测试 |
| shellcheck | `scripts` 阶段 |
| golangci-lint、govulncheck、actionlint | `./scripts/check.sh tools` 安装 CI 用的固定版本 |

开发和测试只用临时证书、模拟服务和回环端口，不连接真实的中继、门户、设备或 Orca。

## 构建

```sh
go build -o whale ./cmd/whale           # 只构建当前平台
./scripts/build.sh                      # 六个平台到 dist/，附 SHA256SUMS
./scripts/build.sh linux/arm64          # 只要其中几个
```

| 环境变量 | 作用 |
|---|---|
| `VERSION` | 覆盖 `main.version`，`主.次.修订` 或 `主.次.修订-rc.N` |
| `REVISION` | 覆盖 `whale version` 显示的修订。从没有 Git 仓库的导出目录构建时必须给 |
| `DIST` | 输出目录，默认 `dist` |

构建关闭 CGO，带 `-trimpath` 和 `-buildvcs=false`。工作区有未提交的改动时，修订后面带 `-dirty`。直接用 `go build` 得到的程序没有修订。

本机试用刚构建的程序时，把状态目录指到别处，不要碰自己正在用的登录：

```sh
WHALE_HOME=$(mktemp -d) ./whale status
```

要看门户页面，运行下面的[页面预览](#页面预览)，不用搭环境。要看手工模式的完整通路，运行 `python3 scripts/demo.py`：它用 `dist/` 里的程序启动临时三端，退出即销毁。

## 检查

`scripts/check.sh` 是本地和 CI 共用的入口。可以给一个或多个阶段；不带参数等于 `all`。前面的阶段失败，后面的仍会运行，最后打印汇总。

| 阶段 | 做什么 | 需要 |
|---|---|---|
| `fmt` | `gofmt` | Go |
| `mod` | `go mod verify`，`go.mod` 与 `go.sum` 没有漂移 | Go |
| `vet` | `go vet`，darwin、linux、windows 各一遍 | Go |
| `lint` | `golangci-lint`，同样三遍，规则在 `.golangci.yml` | 固定版本的工具 |
| `vuln` | `govulncheck`，同样三遍 | 工具，联网 |
| `scripts` | Python 语法、打包脚本与安装脚本的自测、shellcheck、actionlint | Python、shellcheck、actionlint。`install.ps1` 的测试在没有 PowerShell 的机器上自动跳过 |
| `deploy` | 各份 Compose 文件与 launchd 清单的语法。**不检查 nginx 配置和 systemd 单元** | Docker CLI，不需要守护进程 |
| `package` | 发布文件白名单、敏感内容、各处版本号一致 | Python |
| `bench` | `bench/` 下各子模块的 vet 与 build | Go |
| `test` | `go test -count=1 -timeout 5m ./...` | Go |
| `race` | 同上加 `-race`，时限 8 分钟 | Go，CGO |
| `build` | 六个平台交叉编译到临时目录 | Go |
| `integration` | 复制一份源码，从中安装、演示、用 `whale check` 核对 `examples/` | Go、Python |
| `docker` | 构建上下文里只有该有的三个文件；amd64 与 arm64 镜像的内容。不推送 | Docker |
| `tools` | 安装 golangci-lint、govulncheck、actionlint 的固定版本。不在 `all` 里 | 联网 |

日常改动后：

```sh
./scripts/check.sh fmt vet test
```

检查不写 `dist/`，不动 Git 索引和已有的镜像。

CI（`.github/workflows/ci.yml`）在 PR 和 `main` 上运行同样的阶段，另外加两件事：在 macOS 与 Windows 上跑测试（`native`，目前允许失败）；按发布流程打一遍包，再在两种架构的 Linux 上安装它（`package`、`integration`）。

## 测试

```sh
go test ./... -count=1                  # 全部，大约两分钟
go test ./... -run TestConfig -count=1  # 只跑一个
```

- 测试与代码同在 `package main`。除了标成跳过的，都不需要网络、root 或外部服务。
- 断线、黑洞和恢复类的测试含真实等待，对机器负载敏感。偶发失败先在空闲时复测，**不要靠放宽断言或时限解决**。

### 测试用的门户

`rig_test.go` 是大多数门户测试的底座：在回环上启动真实的中继与门户，GitHub 换成替身。

| 函数 | 作用 |
|---|---|
| `hubStage(t, tune)` | 起一套门户与中继，`tune` 可以改 `HubConfig` |
| `(*hubRig).signIn`、`newKey` | 用某个账号登录，建一把 API 密钥 |
| `(*hubRig).device` | 登记一台设备，走的是命令行用的同一套接口 |
| `(*hubRig).offer`、`run`、`ready` | 从模板接出服务、让设备连上中继、等服务可用 |
| `(*hubRig).reach` | 从一台设备私有访问一个服务，得到本机地址 |
| `(*hubRig).do` | 直接调用一个接口 |
| `quicken` | 把各种时长调短，让断线类的场景能在几秒内走完 |

新的门户功能从这里开始写测试，不要自己另搭一套。

### 默认跳过的测试

| 测试 | 打开的办法 |
|---|---|
| PostgreSQL 后端 | 见下 |
| `TestPreview` | `WHALE_PREVIEW=1`，见[页面预览](#页面预览) |
| `strand_linux_test.go` 里需要改内核网络的 | 在有 `NET_ADMIN` 权限的独立容器里，`WB_KERNEL_TEST=1` |
| `system_linux_test.go` 的 `TestAdministratorActsAsTheService` | 以 root 运行，并且系统里有 `whalebridge` 账户，也就是在容器里跑 |
| `netopt_darwin_test.go` 里要一台会失去应答的对端的 | `WB_SILENT_PEER`、`WB_SILENT_CUT`、`WB_SILENT_HEAL` 指定对端和让它断开、恢复的命令 |

门户的测试默认用 SQLite。要在 PostgreSQL 上再跑一遍，用仓库附带的一次性实例：数据在 tmpfs 里，停止即销毁，端口只在回环上，口令是测试专用的固定值。

```sh
docker compose -p wbtest-pg -f scripts/compose.test-postgres.yaml up -d --wait
WHALEBRIDGE_TEST_POSTGRES='postgres://wbtest@127.0.0.1:55439/wbtest?sslmode=disable' \
WHALEBRIDGE_TEST_POSTGRES_PASSWORD=wbtest-only go test -run TestHub -count=1 ./...
docker compose -p wbtest-pg -f scripts/compose.test-postgres.yaml down
```

**测试会清空它连到的数据库里的表**，不要指向别的库。端口冲突时设 `WBTEST_PG_PORT`，连接串里的端口一起改。从 0.3 迁移的测试和模拟写入失败的测试只用 SQLite，在 PostgreSQL 上会跳过。

只能在 Linux 上跑的测试，先交叉编译成一个程序再放进容器：

```sh
CGO_ENABLED=0 GOOS=linux go test -c -o /tmp/whale.test .
docker run -d --name whale-test debian:stable-slim sleep 1800
docker exec whale-test useradd --system whalebridge
docker cp /tmp/whale.test whale-test:/whale.test
docker exec whale-test /whale.test -test.run TestAdministratorActsAsTheService -test.v
docker rm -f whale-test
```

`GOARCH` 要与容器一致。上面的命令是示意，按你手边的镜像调整。需要改内核网络的那几个，给 `docker run` 加 `--cap-add NET_ADMIN`，`docker exec` 加 `-e WB_KERNEL_TEST=1`，用 `-test.run Kernel` 选中，镜像里还要有 `tc`（`iproute2` 包）。

### 页面预览

```sh
WHALE_PREVIEW=1 go test ./... -run TestPreview -timeout 60m -count=1 -v
```

它起一套有内容的门户：几个账号、设备和服务，都在回环上，通过与命令行相同的接口建出来。启动后打印地址；打开 `/as/<账号>` 选择以谁的身份登录。`Ctrl+C` 结束。它不检查任何东西，只是让人看页面。

### 性能

工具在 `bench/` 和 `scripts/measure.py`，方法和记录见 [performance.md](performance.md)。要写进文档的数字须按 [CONTRIBUTING.md](../CONTRIBUTING.md#性能改动) 的要求给出条件。

## 代码在哪里

整个程序是一个 `package main`，一个可执行文件担任所有角色。

| 部分 | 文件 |
|---|---|
| 命令行 | `main.go`、`cli.go`、`cliservice.go`（服务）、`clireach.go`（访问与诊断） |
| 引擎，三种角色共用 | `engine.go`、`session.go`（一条流）、`wire.go`（线协议）、`gate.go`（重连的节奏）、`burst.go`、`netopt*.go`、`strand*.go`（失联的流） |
| 各角色 | `relay.go`、`device.go`、`access.go` |
| 登录的设备 | `client.go`、`state.go`（`whale.yaml`）、`fleet.go`（服务与引擎的对应）、`daemon.go`（后台进程）、`scope.go`（目标范围）、`templates.go`、`hubjoin.go`（调用门户） |
| 后台服务 | `service.go`、`system*.go`、`lock_*.go`、`awake_*.go`、`terminal_*.go` |
| 门户 | `hub.go`（配置、存储、策略）、`hubsvc.go`（服务）、`hubcli.go`（命令行与设备的接口）、`hubweb.go`（网页与 API）、`hublink.go`（`link` 地址）、`hubhost.go`（网页域名）、`hubca.go`、`hubdist.go`（下载）、`hubmigrate.go` |
| 中继的进程与管理端 | `runtime.go`、`management.go`、`metrics.go`、`events.go`、`logging.go` |
| 证书与配置 | `pki.go`、`config.go`、`roots.go` |
| 更新 | `update.go` |
| Orca 适配 | `orca.go` |
| 页面 | 编译进程序，由门户和管理端直接提供 |

## 约定

- **一个包，不拆目录。** 平台差异用文件名后缀和构建标签区分。
- **注释用英文，说明为什么**；用户看得到的文字用简体中文，直接说清楚发生了什么、下一步做什么。
- **日志、诊断和错误里不出现**密钥、口令、网络地址、证书指纹和业务内容。新的运行事件用一个稳定的代码（`journal.add` 的第四个参数），并写进 [operations.md](operations.md)。
- **退出码有含义**，在 `cli.go` 顶部：0 成功、1 失败、2 用法不对、3 没有登录、4 被拒绝、5 连不上、6 找不到、7 冲突或到了上限。新的失败归进其中一类，不要随手返回 1。含义见 [cli.md](cli.md#退出码)。
- **`--json` 的字段是接口。** 可以增加，不要改名或改含义。
- **有两条输出不能变**：`whale version` 的格式和 `whale daemon --check` 的结论行。已安装的程序更新时靠它们判断新程序能不能用，改了会让旧版本无法升上来。
- **兼容上一个版本。** 线协议、`bridge.yaml`、`whale.yaml`、设备与门户之间的接口都要让两端可以分别升级。
- **没有必要不加依赖。** 直接依赖只有五个：

  | 模块 | 用途 |
  |---|---|
  | `github.com/lib/pq` | PostgreSQL |
  | `modernc.org/sqlite` | SQLite，纯 Go，因此可以关闭 CGO |
  | `go.yaml.in/yaml/v3` | 配置文件 |
  | `golang.org/x/sys` | 各平台的系统调用、Windows 服务 |
  | `golang.org/x/crypto/x509roots/fallback` | 容器里没有系统根证书时用 |

  增删或换版本时同步更新 `NOTICE`。

### 什么不能进核心

鲸桥是通用的隧道，核心不认识任何应用。中继、引擎、门户和线协议里**不写**应用的名字、默认端口或应用自己的认证方式，只认协议（`tcp`、`http`、`ws`）和访问方式。

与某个应用有关的东西只能放在两个地方：

- `templates.go` 里的一项：默认协议、方式、端口和一句提示。
- 单独的适配文件，像 `orca.go`：只有一个应用非要额外的步骤时才加，由命令行调用，引擎不引用它。

历史原因有几处例外：`whale init` 的默认路由名、从 0.3 读入的状态和数据库迁移里的服务名是 `orca`。不要再增加。

## 添加服务模板

模板是 `whale service add` 的一组默认值，加一个只要在 `templates.go` 的 `templates` 里加一项：

```go
{name: "jupyter", about: "Jupyter 笔记本（端口 8888）", proto: "http", mode: "login", port: 8888, pool: 4},
```

| 字段 | 填什么 |
|---|---|
| `name` | 命令里用的名字，小写，也是服务的默认名字 |
| `about` | 列表里的一句说明 |
| `proto` | `tcp`、`http`、`ws` 之一 |
| `mode` | 默认访问方式，必须是这个协议允许的，见[协议与访问方式](architecture.md#协议与访问方式) |
| `port` | 程序在本机通常监听的端口；没有惯例就不写，用户必须自己给 |
| `pool` | 中继上保持的空闲连接数。并发少的 2，一般的 4；它乘以服务数占用中继的容量 |
| `next` | 可选，接出之后告诉用户怎么用。`{name}`、`{device}` 会被替换 |

规则：

- **默认方式不能是 `public`。** 公开要用户自己写出来。
- 应用自己没有认证的，默认用 `private`，或者 `http` 的 `login`。
- 应用拒绝陌生的 `Host` 或 `Origin`、需要改写内容才能用的，说明清楚，不要在核心里为它做改写。
- 应用只走 UDP 的，现在加不了。`planned` 里列着还没有实现的种类和给用户的说明。
- 没有用真实的应用试过，就在说明里写未验证。

加完之后：运行 `whale service templates` 看一眼；补一个测试；更新 [guide.md](guide.md#接出服务) 和 [cli.md](cli.md#whale-service-templates)。

## 提交

- 一个提交只做一件事，能独立通过编译和相关测试。
- 信息用一句简短的中文说明改了什么，不加前缀，例如「中继的运行指标：/metrics 与 /vitals」「判断有没有人在终端前，不再把 /dev/null 当成终端」。只加测试的写成「……：测试」。
- 需要解释原因时空一行再写正文。
- 新增的文件要能通过 `./scripts/check.sh package`：需要随源码包分发的新路径，在 `scripts/package.py` 的 `ALLOW` 里登记。
- 不要改版本号，不要打标签，见 [releasing.md](releasing.md)。
