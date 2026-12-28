# 开发

本文面向要读、改、测鲸桥代码的人，对应 0.7.1。安全红线、提交与 PR 的规矩在 [CONTRIBUTING.md](../CONTRIBUTING.md)，这里不重复；结构与线协议见 [architecture.md](architecture.md)，发布见 [releasing.md](releasing.md)。

## 环境

| 工具 | 用途 |
|---|---|
| Go | 构建与测试。`go.mod` 要求至少 1.26.0；CI 和发布用的是 `.github/workflows/ci.yml` 里的 `GO_VERSION`，目前 1.27.5 |
| Node.js 22.18 或更高，带 npm | 构建门户的网页（`web/`）。只改 Go 时可以没有：程序照样能编译，只是不带网页。CI 和发布用的是 `ci.yml` 里的 `NODE_VERSION`，目前 26.15.1 |
| Python 3.11 或更高 | 安装、演示与打包脚本 |
| Docker 与 Compose 插件 | `check.sh` 的 `deploy`、`docker` 阶段，PostgreSQL 测试，以及 `release.sh` |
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
| `VERSION` | 覆盖源码里的版本号，`主.次.修订` 或 `主.次.修订-rc.N` |
| `REVISION` | 覆盖 `whale version` 显示的修订。从没有 Git 仓库的导出目录构建时必须给 |
| `DIST` | 输出目录，默认 `dist` |
| `WHALE_WEB` | 编译之前要不要先构建网页。`build`：一定构建，做不到就失败，发布用的是它；`skip`：不构建，有什么带什么；`auto`（默认）：有 npm 就构建，没有就照 `skip` 继续并说明 |

构建关闭 CGO，带 `-trimpath` 和 `-buildvcs=false`。工作区有未提交的改动时，修订后面带 `-dirty`。直接用 `go build` 得到的程序没有修订。

门户的网页是 `web/` 里的 Next.js 应用。它构建成一组静态文件，放进 `internal/webui/dist/`，再由编译器编进程序；这个目录不进 Git。所以：

- `./scripts/build.sh` 会先构建网页再编译。安装依赖用 `npm ci`，只装 `web/package-lock.json` 里的版本。
- 直接 `go build` 不会替你构建网页。先在仓库根目录运行 `npm --prefix web ci && npm --prefix web run build`，之后的 `go build` 就带着它。
- 没有构建过网页，程序照样能编译，命令行、中继和 API 都不受影响；只有门户的页面地址会回 503 并说明原因，启动日志里有一条 `no_pages`。
- 运行门户的机器上不需要 Node.js：程序里带的是构建好的文件。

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
| `scripts` | Python 语法，打包脚本、安装脚本与部署脚本的自测，shellcheck、actionlint | Python、shellcheck、actionlint。`install.ps1` 的测试在没有 PowerShell 的机器上自动跳过 |
| `web` | 在一份源码副本里：`npm ci`、ESLint、类型检查、网页自己的测试、构建、运行时依赖的漏洞审计，最后让 Go 核对构建结果（每个页面有自己的内容安全策略，引用的文件齐全） | Go、Node.js，联网 |
| `deploy` | 各份 Compose 文件与 launchd 清单的语法。**不检查 nginx 配置和 systemd 单元** | Docker CLI，不需要守护进程 |
| `package` | 发布文件白名单、敏感内容、各处版本号一致 | Python |
| `bench` | `bench/` 下各子模块的 vet 与 build | Go |
| `test` | `go test -count=1 -timeout 5m ./...` | Go |
| `race` | 同上加 `-race`，时限 8 分钟 | Go，CGO |
| `build` | 六个平台交叉编译到临时目录。不构建网页，那是 `web` 阶段的事 | Go |
| `integration` | 复制一份源码，从中安装、演示、用 `whale check` 核对 `examples/` | Go、Python |
| `docker` | 构建上下文里只有该有的三个文件；amd64 与 arm64 镜像的内容。不推送 | Docker |
| `postgres` | 起一个一次性的 PostgreSQL，把 `internal/integration` 整包在它上面再跑一遍，含从 0.3 的数据库转换；跑完拆掉 | Go、Docker，本机的 55439 端口空着（或设 `WBTEST_PG_PORT`） |
| `tools` | 安装 golangci-lint、govulncheck、actionlint 的固定版本。不在 `all` 里 | 联网 |

日常改动后：

```sh
./scripts/check.sh fmt vet test
```

检查不写 `dist/`，不动 Git 索引和已有的镜像。

CI（`.github/workflows/ci.yml`）在 PR 和 `main` 上运行同样的阶段，另外加两件事：在 macOS 与 Windows 上跑测试（`native`，Windows 上还真实地登记并卸载一次系统服务，见 `TestTheServiceOfThisWindows`）；按发布流程打一遍包，再在两种架构的 Linux 上安装它（`package`、`integration`），在 Windows 上装卸 MSI（`windows-package`）。这些作业全部是门槛，打标签发布时也一样。

作业在哪里运行：拉取请求和手工触发的，全部在 GitHub 托管的机器上。由推送触发的（推送到 `main`，或版本标签），`test`、`web`、`cross-build` 三个作业改用仓库变量 `LINUX_RUNNER` 指的自托管机器；这个变量不设，就仍然全部用托管的。自托管的机器都不在线时，这三个作业一直排队，不会自己改用托管的机器，发布流水线也跟着停在那里：要让它们先跑，把变量改成 `ubuntu-latest`（或删掉），机器回来再改回去。0.7.1 发布当天（2026-12-28）就是这样做的。只搬这三个，是因为它们只要 Go、Node、C 编译器和 Python 3.11，不会在一台长期存在的机器上留下东西。其余的各有留下的原因，写在 `ci.yml` 开头的注释里；要再搬一个过去，把它的 `runs-on` 换成同一个表达式，并先确认机器上有它要的东西。`release.yml` 自己的作业一律在托管的机器上：它们拿得到机密。

## 测试

```sh
go test ./... -count=1                              # 全部，大约一分半
go test ./internal/tunnel -run TestConfig -count=1  # 只跑一个
```

- 测试分三处。引擎自己的在 `internal/tunnel`。要把命令行、设备端、门户和中继接在一起才测得了的，在 `internal/integration`，这个包里只有测试。其余各包的单元测试在各自的目录里。
- 除了标成跳过的，都不需要网络、root 或外部服务，也不需要先构建网页：门户的测试用一组小的替身页面。
- 测试进程里找不到本机的 Orca：`internal/orca` 在测试中不去 `PATH` 里找它，免得测试碰到真实的应用。
- 测试进程也出不了本机：`internal/integration` 一开始就把代理的环境变量指到本机上一个没有人应答的地址，回环地址除外。门户的下载目录里缺文件时会把请求指到 GitHub 的发布页，程序和安装脚本里的 `curl` 都会跟过去；在测试里这样的请求当场失败，而不是真的发出去。
- 断线、黑洞和恢复类的测试含真实等待，对机器负载敏感。偶发失败先在空闲时复测，**不要靠放宽断言或时限解决**。

### 测试用的门户

`internal/integration/rig_test.go` 是大多数门户测试的底座：在回环上启动真实的中继与门户，GitHub 换成替身。

| 函数 | 作用 |
|---|---|
| `hubStage(t, tune)` | 起一套门户与中继，`tune` 可以改 `hub.Config` |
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
| `internal/tunnel/strand_linux_test.go` 里需要改内核网络的 | 在有 `NET_ADMIN` 权限的独立容器里，`WB_KERNEL_TEST=1` |
| `internal/integration/system_linux_test.go` 的 `TestAdministratorActsAsTheService` 和 `TestUnsaidScopeOutlastsTheStepDown` | 以 root 运行，并且系统里有 `whalebridge` 账户，也就是在容器里跑 |
| `internal/tunnel/netopt_darwin_test.go` 里要一台会失去应答的对端的 | `WB_SILENT_PEER`、`WB_SILENT_CUT`、`WB_SILENT_HEAL` 指定对端和让它断开、恢复的命令 |

门户的测试默认用 SQLite。`./scripts/check.sh postgres` 把它们在 PostgreSQL 上再跑一遍：用仓库附带的一次性实例，数据在 tmpfs 里，停止即销毁，端口只在回环上，口令是测试专用的固定值。它做的就是下面三步，要自己留着实例反复跑某一个测试时照着做：

```sh
docker compose -p wbtest-pg -f scripts/compose.test-postgres.yaml up -d --wait
WHALEBRIDGE_TEST_POSTGRES='postgres://wbtest@127.0.0.1:55439/wbtest?sslmode=disable' \
WHALEBRIDGE_TEST_POSTGRES_PASSWORD=wbtest-only go test -count=1 ./internal/integration
docker compose -p wbtest-pg -f scripts/compose.test-postgres.yaml down
```

**测试会删掉它连到的数据库里门户的表**（名字以 `wb_` 开头的那 20 张），不要指向别的库。端口冲突时设 `WBTEST_PG_PORT`，连接串里的端口一起改。所有测试共用这一个库，一个接一个地跑，所以不要给这个包里的测试加 `t.Parallel()`。多数测试两种数据库上都跑，包括从 0.3 转换数据库的那几个。只在一种上跑的：模拟数据库写不进去的用的是 SQLite 的只读开关，查 SQLite 等不等锁的也只对它有意义，这几个在 PostgreSQL 上跳过；数据库没有回音（`TestSilentDatabaseIsGivenUp`）和升级撞上备份（`TestSaysWhatTheUpgradeWaitsFor`）只有 PostgreSQL 才会遇到，**不设上面的连接串就跳过**。

只能在 Linux 上跑的测试，先交叉编译成一个程序再放进容器：

```sh
CGO_ENABLED=0 GOOS=linux go test -c -o /tmp/whale.test ./internal/integration
docker run -d --name whale-test debian:stable-slim sleep 1800
docker exec whale-test useradd --system whalebridge
docker cp /tmp/whale.test whale-test:/whale.test
docker exec whale-test /whale.test -test.run 'TestAdministratorActsAsTheService|TestUnsaidScopeOutlastsTheStepDown' -test.v
docker rm -f whale-test
```

`GOARCH` 要与容器一致。上面的命令是示意，按你手边的镜像调整。需要改内核网络的那几个在引擎的包里，编译时把最后的 `./internal/integration` 换成 `./internal/tunnel`；给 `docker run` 加 `--cap-add NET_ADMIN`，`docker exec` 加 `-e WB_KERNEL_TEST=1`，用 `-test.run Kernel` 选中，镜像里还要有 `tc`（`iproute2` 包）。

持续集成跑在 Linux 上。推送之前想先在本机把整套测试放到 Linux 上跑一遍，可以把已提交的源码导出来，放进没有网络的容器，用普通用户运行：

```sh
mkdir -p bench/.work/linux && git archive HEAD | tar -x -C bench/.work/linux
docker run --rm --network none -v "$PWD/bench/.work/linux:/src:ro" -v "$(go env GOMODCACHE):/go/pkg/mod:ro" \
  golang:1.27 sh -c 'useradd -m tester && cp -a /src /home/tester/w && chown -R tester /home/tester/w &&
    su tester -c "cd /home/tester/w && PATH=/usr/local/go/bin:\$PATH GOPATH=/go GOPROXY=off GOFLAGS=-mod=readonly go test -count=1 ./..."'
rm -rf bench/.work/linux
```

- 依赖从本机的模块缓存只读挂进去，容器因此不需要网络。镜像里的 Go 不能比 `go.mod` 要求的旧。
- 导出的只有已提交的内容。目录放在仓库里被忽略的 `bench/.work/` 下面，是因为有的 Docker 只把主目录挂进虚拟机，`/tmp` 里的东西容器看不到。
- 这样跑会跳过几个：没有网络的容器里没有回环以外的地址，`TestReachIsHeldToItsScope` 跑不了；没有构建网页，`TestEmbeddedSite` 也跑不了；要 root 的和要改内核网络的照上面的办法另外跑。

### 拿发布过的程序对着现在的门户跑

门户升级了，别人电脑上的程序不会马上跟着升级。“老程序对新门户”这一类毛病，用今天的源码编出来的测试看不出来：0.6.0 的门户搬家之后，0.5.0 的 `whale pair` 被拒就是这样漏掉的。所以有一个测试直接运行发布过的程序，默认跳过，给了 `WHALE_RELEASED` 才跑。持续集成里的 `released` 作业每次都拿 0.4.0 起的每一个正式版本跑它，下载下来先用仓库里的发布公钥验签。在本机跑：

```sh
mkdir -p bench/.work/released/bin
for v in 0.4.0 0.5.0 0.6.0; do
  gh release download v$v -R Birditch/WhaleBridge -D bench/.work/released/$v -p whalebridge-linux-arm64 -p SHA256SUMS
  (cd bench/.work/released/$v && shasum -a 256 -c --ignore-missing SHA256SUMS)
  cp bench/.work/released/$v/whalebridge-linux-arm64 bench/.work/released/bin/whale-$v
done
chmod -R a+rX bench/.work/released && chmod 755 bench/.work/released/bin/*     # 下载下来的程序没有执行权限
CGO_ENABLED=0 GOOS=linux go test -c -o bench/.work/released/now.test ./internal/integration
docker run --rm --network none -v "$PWD/bench/.work/released:/w:ro" golang:1.27 sh -c \
  'useradd -m tester && su tester -c "cd /home/tester && WHALE_RELEASED=/w/bin /w/now.test -test.run TestReleasedPrograms -test.v"'
rm -rf bench/.work/released
```

- 程序的架构要和容器一致，上面是 arm64 的机器；x86 的换成 `whalebridge-linux-amd64`。
- 放在容器里跑，是为了不让老程序碰到这台电脑上的登录状态和后台服务。它们用 `--no-service` 登录，状态目录在容器里。
- 改门户对设备的回答（`/api/v1/device/` 下面的接口）之前和之后各跑一遍。

### 页面预览

```sh
npm --prefix web ci && npm --prefix web run build      # 先有页面，预览的是真正编进程序的那一份
WHALE_PREVIEW=1 go test ./internal/integration -run TestPreview -timeout 60m -count=1 -v
```

它起一套有内容的门户，都在回环上，每次从空的数据库开始。几个账号、设备和服务，通过与命令行、控制台相同的接口建出来。只有 `mia` 这个账号过去 20 天的历史不是：流量、设备事件、登录的记录和电脑的情况都是编出来直接写进数据库的，因为没有人等得了 20 天。所以这一段只能用来看页面，不能说明门户真的会记成这样。启动后打印地址；打开 `/as/<账号>` 选择以谁的身份登录。`Ctrl+C` 结束。它不检查任何东西，只是让人看页面。没有构建过网页时它直接报错，不拿替身页面充数。

### 改网页

网页的源码、目录约定和它自己的命令在 [web/README.md](../web/README.md)。改页面时不必每次重新编译 Go：

```sh
WHALE_DEV_HUB=http://127.0.0.1:端口 npm --prefix web run dev
```

`端口` 是上面预览打印出来的那个。开发服务器把页面以外的请求都转给它，页面看到的就是将来由门户提供时的同一个来源。有三条规矩是程序这一侧在把关的，页面必须守住，`npm run build` 的最后一步和 `internal/webui` 的测试都会查：

- 页面是纯静态文件。门户运行的地方没有 Node.js，所以不能用需要服务器的功能：服务端渲染、路由处理程序、服务器动作、图片优化。
- 不从别处加载任何东西。脚本、样式、字体都由门户自己提供，内容安全策略是 `default-src 'none'` 起步。
- 不写内联样式和事件属性。内联脚本只有框架自己生成的那几段，门户按页计算它们的哈希写进策略。

### 性能

工具在 `bench/` 和 `scripts/measure.py`，方法和记录见 [performance.md](performance.md)。要写进文档的数字须按 [CONTRIBUTING.md](../CONTRIBUTING.md#性能改动) 的要求给出条件。

## 代码在哪里

一个可执行文件担任所有角色，代码按职责分成包，都在 `internal/` 下。每个包的 `doc.go` 说明它管什么、不管什么；文件多的包（`hub`、`agent`、`cli`）在那里还有一张文件表。

| 包 | 管什么 | 引用本模块的哪些包 |
|---|---|---|
| `cmd/whale` | 入口，只调用 `cli.Main()` | `cli` |
| `internal/cli` | 命令行：每条命令的参数、输出和退出码 | 下面几乎全部 |
| `internal/agent` | 登录了的设备：登录与登记、`whale.yaml`、服务与引擎的对应、后台进程、自动更新、卸载 | `tunnel`、`templates`、`platform`、`power`、`facts`、`term`、`hubapi`、`wire`、`logs`、`exit`、`version` |
| `internal/hub` | 门户（控制平面）：账号、设备、服务、授权、证书签发、额度、网页域名、下载、网页与 API | `tunnel`、`webui`、`hubapi`、`wire`、`version`，以及根包里的安装脚本 |
| `internal/tunnel` | 数据面：引擎、三种角色（中继、设备、访问端）、证书与配置、中继的进程和本机管理端 | `wire`、`datagram`、`direct`、`logs`、`version` |
| `internal/wire` | 线协议：前言、角色、控制字节 | `version` |
| `internal/datagram` | UDP 服务用的零件：数据报在流里和在 DATAGRAM 帧里的格式、拆分与拼合、发送方的记录和它的过期 | 无 |
| `internal/direct` | 两台电脑直连：一个 UDP 套接字上的地址问询、探测和 QUIC 连接，中继一侧的地址答复，约见时两端交换的消息 | 无 |
| `internal/hubapi` | 设备端与门户之间的约定：路径、请求与回答的形状 | 无 |
| `internal/facts` | 看看这台电脑是什么样的：系统与版本、处理器、内存、时区、语言、是不是虚拟机。不运行别的程序，看不出来就留空 | `hubapi` |
| `internal/templates` | 服务模板 | `exit` |
| `internal/orca` | 对 Orca 的适配，只有命令行引用它 | `agent`、`hubapi`、`platform`、`term` |
| `internal/platform` | 系统集成：launchd、systemd、Windows 服务、锁、终端、路径 | `exit`（Windows 上另有 `logs`） |
| `internal/term` | 终端里的颜色：一个输出流要不要颜色，一段文字算哪一种（正常、等待、出错、标签、可以照着输入的命令） | `platform`、`exit` |
| `internal/power` | 什么时候请系统让电脑保持唤醒，什么时候放手：用电池并且合上盖子时一律放手。只有 macOS 上真的向系统申请 | 无 |
| `internal/webui` | 把构建好的网页编进程序并提供出去，逐页计算内容安全策略 | 无 |
| `internal/logs` | 日志与运行事件 | 无 |
| `internal/exit` | 退出码 | 无 |
| `internal/version` | 版本号与比较 | 无 |
| `internal/integration` | 只有测试：把上面这些接在一起 | 测试里引用全部 |
| 根目录的 `embed.go` | 把 `install.sh` 带进程序，门户按自己的地址改写后提供 | 无 |

网页的源码在 `web/`，不是 Go 包，见上面的[改网页](#改网页)。中继本机管理端的页面是 `internal/tunnel/console.html` 一个文件，不经过 Next.js。

## 约定

- **依赖只朝一个方向。** `tunnel` 不引用 `hub`、`agent`、`cli`、`templates`、`orca`：数据面不认识账号，也不认识任何应用。门户通过 `tunnel.Controls` 把自己登记给中继，中继只认 `tunnel.Control` 这个接口。`hub` 与 `agent` 互不引用，两边的约定只在 `hubapi`。新代码先找它该在的包；确实要加新包时，用 `doc.go` 写清楚它管什么，并更新上面的表。
- **不要为了测试导出名字到模块外面。** 所有包都在 `internal/` 下，导出的名字只有本模块用得到。`internal/integration` 靠这些名字做白盒测试。
- 平台差异用文件名后缀和构建标签区分。
- **注释用英文，说明为什么**；用户看得到的文字用简体中文，直接说清楚发生了什么、下一步做什么。
- **日志、诊断和错误里不出现**密钥、口令、网络地址、证书指纹和业务内容。新的运行事件用一个稳定的代码（`logs.Journal` 的 `Add` 的第四个参数），并写进 [operations.md](operations.md)。
- **退出码有含义**，在 `internal/exit`：0 成功、1 失败、2 用法不对、3 没有登录、4 被拒绝、5 连不上、6 找不到、7 冲突或到了上限。新的失败归进其中一类，不要随手返回 1。含义见 [cli.md](cli.md#退出码)。
- **`--json` 的字段是接口。** 可以增加，不要改名或改含义。
- **shell 脚本里，变量后面紧跟中文或中文标点时写成 `${name}`。** macOS 的 `/bin/sh` 是 bash 3.2，在 UTF-8 区域设置下会把那个字符的第一个字节读进变量名：变量变成空的，后面的字也坏了。`"版本 $version，"` 在 Mac 上显示的是乱码，在 Linux 上和 C 区域设置下却是好的，所以要靠规则把关：发布审计（`scripts/package.py audit`）拒绝这种写法，安装脚本的测试在 UTF-8 区域设置下用真实的 shell 跑。
- **测试里“等一件事发生”靠的是反复问门户，所以测试用的门户不限带签名的请求。** 正式的上限是每台机器、每个来源一分钟 240 个（`hub.SignedPerMinute`）。每 10 毫秒问一次，等上两秒多就用完了，此后问到的全是“请求过于频繁”，等的那件事发生了也看不到，五秒后按超时失败：机器快的时候一两百毫秒就等到，所以只在忙的机器上偶尔出事，`v0.7.0-rc.2` 的发布流水线就被它挡过一次。`hubStage` 里的 `unmetered` 把上限放开，上限本身由 `TestSignedRequestsAreCounted` 看着。另外，后台服务停下之后中继要过一瞬间才知道：停下之后紧接着重启、再等“在线”的测试，要先等门户说它不在线，否则等到的可能是上一次的在线。
- **测试里写下的东西不等磁盘落盘。** 正式的程序每改一次状态文件、SQLite 每提交一次，都要等系统把它真正写到盘上（`fsync`），断电也丢不了。测试写下的东西测试一结束就删，用不着这个，等它反而坏事：门户在一个空的 SQLite 库上启动要等一百多次，整个 `internal/integration` 跑一遍要等 46096 次（在 Linux 上数过）。平时一次不到 0.1 毫秒，看不出来；2026-12-27 一台自托管的流水线机器磁盘忙，这个包不带竞态检测跑了 5 分钟还没到一半，按超时失败，`v0.7.0-rc.3` 的发布流水线也是这样被挡住的，那一次是一个请求在门户里等落盘等了 30 多秒。所以 `platform.WriteFile`、门户的 SQLite（`hub.OpenStore`）和中继的 SQLite（`openManagement`）在测试里都不等：`platform.Lasting()` 在测试进程里为假，SQLite 那两处加了 `synchronous(OFF)`。改过之后同一个包只等 730 次，都来自测试里另外启动的真正的程序，它们照常等。**正式的程序没有变**，量过：`PRAGMA synchronous` 仍是 2。新写一处要落盘的代码时照这个办；想知道测试对磁盘有多敏感，在容器里用 `strace -f -e trace=fsync,fdatasync -e inject=fsync,fdatasync:delay_enter=5000` 给每次落盘加 5 毫秒再跑：改之前 5 分钟超时，改之后 179 秒通过，和不加延迟时差不多。
- **测试里的请求等了 20 秒没有回答，日志里会多出一大段堆栈，那是有意的。** `internal/integration` 里发出的每个请求都经过 `overdue`（`overdue_test.go`）：哪个请求等到 20 秒还没有回答，它就把当时所有协程在做什么、各自等了多久写出来，一次运行只写一次，开头一行是 `==== POST 127.0.0.1:端口/路径 已经等了 … 还没有回答`。来由是上一条说的那次失败：日志里只有一句“连不上门户”，分不清是门户卡住了还是机器停了，查了几个小时。再遇到时先看这段堆栈里门户处理请求的那个协程停在哪里：停在 `fsync` 里是磁盘，停在锁上是程序的毛病；开头那一行写的等待时间远多于 20 秒，是整个进程停过。平时没有一个请求要等一秒，所以正常的日志不会多出东西。
- **测试里不要拿“几百毫秒之内做到”当结论。** 要查的多半是“等不等”“走哪条路”，那就把两种情况的时间拉开到差一个数量级以上再比。`TestSilentRelayDoesNotHoldUpAMeeting` 查的是“中继不回答地址时两端不等它”，原先靠“重启后 275 毫秒内约成直连”来和“等了 1.2 秒”区分；`v0.7.0` 的发布流水线第一次就停在它上面，那台机器当时约了 292 毫秒。现在这个测试把等中继的时间调到 30 秒（`reflectWait` 为此是变量），连接等 10 秒：不等的话几十毫秒约成，等的话 30 秒也约不成。同组的 `TestFirstConnectionWaitsForTheMeeting`、`TestOnlyDirect` 一样放宽了。一个处理器、另有八个死循环抢占的容器里带竞态检测，改之前 80 次失败 22 次，改之后 45 次全过。
- **比时间先后，先看两边各精确到哪里。** 接口给出的时间只到整秒，门户又给紧挨着的事件各多记一毫秒（所以最新一条可能比时钟略微超前）。拿这样的时间去和测试里 `time.Now()` 取的一刻比“不晚于”，平时差的几百微秒在整秒上看不出来，查不出要查的错；碰上两件事落在一秒的最后一毫秒里，后一件被记到下一秒，测试反而失败，大约千分之一。`TestEventsWaitForTheDatabase` 原来就是这样，2026-12-28 在 Linux 容器里碰上一次。要查“记的是发生的时间还是写入的时间”，就让两个时间隔开两秒以上再比秒数。
- **`select` 在几个都已经就绪的分支里是随机挑的。** 两件事前后脚发生、而后面的处理要分清是哪一件的时候，不能靠“先看到哪个”：看的那一方慢一步，两件就都在那里了。`v0.7.1` 的发布流水线第一次就停在这上面，见 `directLink.keep` 里的注释和 `TestGivenUpSessionEndsForThePathWhicheverIsFoundFirst`。要验证这类问题，在一边加一小段等待把不利的顺序强制出来，比反复跑着等它出现可靠。
- **不要假定时钟的两次读数不同，也不要假定量出来的时间大于零。** Windows 的单调时钟跟着定时器中断走，Go 的 `time.Now` 和 `time.Since` 读的都是它。在 GitHub 的 Windows 机器上量到的一格是 0.3 到 2.8 毫秒，中位数 0.6 到 0.8 毫秒；没有程序要求更高的精度时，系统默认的一格是 15.6 毫秒。回环上的一问一答、一次建连，常常落在同一格里。要靠读数给事情排先后，用引擎的 `now()`，它的每次读数都比上一次大。测试里要一个这样的时钟，用 `internal/tunnel/clock_test.go` 的 `steps`。
- **状态目录里的文件，用 `platform.ReadFile`、`platform.WriteFile` 和 `platform.Remove`。** 后台服务和命令随时都可能同时用到它们。Windows 不让人替换或删除别人打开着的文件，也不让人打开正在被替换的文件；这几个函数遇到“正在使用”会稍等再试，最多半秒。直接用 `os` 里的，会在 Windows 上偶尔失败。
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

  Dependabot 每周为它们提更新，但有一个它管不了：`x509roots/fallback` 是根证书的清单，Dependabot 在它上面出错（`dependency_file_not_resolvable`，2026-12-25 的那次运行就是这样），不会为它提拉取请求，那次运行也因此显示失败。它要手工更新：`go get golang.org/x/crypto/x509roots/fallback@latest`，再照上面同步 `NOTICE`。发布之前看一眼它的日期。

### 什么不能进核心

鲸桥是通用的隧道，核心不认识任何应用。中继、引擎、门户和线协议里**不写**应用的名字、默认端口或应用自己的认证方式，只认协议（`tcp`、`http`、`ws`）和访问方式。

与某个应用有关的东西只能放在两个地方：

- `internal/templates` 里的一项：默认协议、方式、端口和一句提示。
- 单独的适配包，像 `internal/orca`：只有一个应用非要额外的步骤时才加，由命令行调用，引擎和门户不引用它。

历史原因有几处例外：`whale init` 的默认路由名、从 0.3 读入的状态和数据库迁移里的服务名是 `orca`。不要再增加。

## 添加服务模板

模板是 `whale service add` 的一组默认值，加一个只要在 `internal/templates/templates.go` 的 `All` 里加一项：

```go
{Name: "jupyter", About: "Jupyter 笔记本（端口 8888）", Proto: "http", Mode: "login", Port: 8888, Pool: 4},
```

| 字段 | 填什么 |
|---|---|
| `Name` | 命令里用的名字，小写，也是服务的默认名字 |
| `About` | 列表里的一句说明 |
| `Proto` | `tcp`、`http`、`ws` 之一 |
| `Mode` | 默认访问方式，必须是这个协议允许的，见[协议与访问方式](architecture.md#协议与访问方式) |
| `Port` | 程序在本机通常监听的端口；没有惯例就不写，用户必须自己给 |
| `Pool` | 中继上保持的空闲连接数。并发少的 2，一般的 4；它乘以服务数占用中继的容量 |
| `Next` | 可选，接出之后告诉用户怎么用。`{name}`、`{device}` 会被替换 |

规则：

- **默认方式不能是 `public`。** 公开要用户自己写出来。
- 应用自己没有认证的，默认用 `private`，或者 `http` 的 `login`。
- 应用拒绝陌生的 `Host` 或 `Origin`、需要改写内容才能用的，说明清楚，不要在核心里为它做改写。
- 应用只走 UDP 的，协议写 `udp`，访问方式只能是 `private`。`Planned` 里列着还没有实现的种类和给用户的说明，现在是空的。
- 没有用真实的应用试过，就在说明里写未验证。

加完之后：运行 `whale service templates` 看一眼；补一个测试；更新 [guide.md](guide.md#接出服务) 和 [cli.md](cli.md#whale-service-templates)。

## 提交

- 一个提交只做一件事，能独立通过编译和相关测试。
- 信息用一句简短的中文说明改了什么，不加前缀，例如「中继的运行指标：/metrics 与 /vitals」「判断有没有人在终端前，不再把 /dev/null 当成终端」。只加测试的写成「……：测试」。
- 需要解释原因时空一行再写正文。
- 新增的文件要能通过 `./scripts/check.sh package`：需要随源码包分发的新路径，在 `scripts/package.py` 的 `ALLOW` 里登记。
- 不要改版本号，不要打标签，见 [releasing.md](releasing.md)。
