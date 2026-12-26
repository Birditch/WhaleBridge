# 贡献指南

感谢参与 WhaleBridge 鲸桥。本文说明如何搭建环境、运行检查和提交改动。参与项目即表示同意遵守[行为准则](CODE_OF_CONDUCT.md)。

- 缺陷和功能建议请使用 [Issue 表单](https://github.com/Birditch/WhaleBridge/issues/new/choose)。
- 安装或连接问题先看 [SUPPORT.md](SUPPORT.md)。
- 安全漏洞只走[私密报告](SECURITY.md)，不要公开提交 Issue 或 PR。
- 较大的改动，尤其是涉及线协议、配置格式、授权或新依赖的，请先开 Issue 讨论再动手。

## 安全红线

以下约束是项目的前提。削弱其中任何一条的 PR 不会合并，无论其他收益如何。

1. **只转发到固定目标。** 目标地址只来自被连接的电脑自己的配置（`routes[].target`）。线协议不携带目标地址，连接的一方、接入端和中继都不能指定，不做任何形式的任意目标代理。
2. **双向认证与逐台授权。** 被连接的设备和接入端到中继的连接，都使用 TLS 1.3 双向证书。中继对每个身份核对证书、角色和路由授权：配置文件里的路由认 `pins` 中的指纹，门户登记的设备认登记时的密钥。每台设备使用独立身份，独立授权和撤销。不提供跳过校验的选项。`link` 模式凭随机密钥访问，只接受 WebSocket 握手，密钥不写日志也不透传给后端；`login` 和 `public` 模式仅通过独立 `tunnel.domain` 子域提供，与门户同源隔离，门户 Cookie 不透传给后端服务。
3. **管理端不公开。** 中继管理端只监听回环地址，所有路径都需要口令，不增加匿名接口。`-container` 只用于专用的 Docker bridge 网络，宿主机端口仍只映射到 `127.0.0.1`。
4. **绝不自动重放。** 业务数据一旦开始转发，失败只断开该连接，由客户端自行重建。只有在尚未发出任何业务字节时，才可以换用另一条通道。
5. **不放宽既有测试。** 不得为了让测试通过而删除、跳过或放宽已有断言，包括延长时限。确实需要修改时，在 PR 中单独说明原断言为什么不正确。

日志、诊断和错误信息不得包含密钥、口令、网络地址、证书指纹或业务内容。

## 开发环境

| 工具 | 用途 |
|---|---|
| Go，最低版本见 `go.mod`（目前为 1.26.0） | 构建与测试。CI 使用的确切版本见 `.github/workflows/ci.yml` 中的 `GO_VERSION` |
| Node.js 22.18 或更高版本，带 npm | 构建门户的网页（`web/`）和 `web` 检查阶段。只改 Go 时可以没有 |
| Python 3.11 或更高版本 | 安装、演示与打包脚本 |
| Docker 与 Compose 插件 | `deploy`、`docker` 检查阶段 |
| shellcheck | `scripts` 检查阶段 |
| golangci-lint、govulncheck、actionlint | 运行 `./scripts/check.sh tools` 安装 CI 使用的固定版本 |

开发和测试只使用临时证书、模拟服务和回环端口。不要连接真实中继、真实设备或真实 Orca。

## 构建与测试

```sh
go build -o whale ./cmd/whale      # 只构建当前平台，产物已被 .gitignore 忽略
./scripts/build.sh             # 交叉编译六个平台到 dist/；有 npm 时先构建门户的网页
python3 scripts/demo.py        # 用 dist/ 中的程序在本机启动临时三端，Ctrl+C 后销毁
```

`scripts/check.sh` 是本地和 CI 共用的检查入口，可以指定一个或多个阶段：

```sh
./scripts/check.sh fmt vet test    # 日常修改后的快速检查
./scripts/check.sh                 # 全部阶段，提交 PR 前建议运行
./scripts/check.sh --help          # 查看所有阶段
```

| 阶段 | 说明 |
|---|---|
| `fmt` `mod` `vet` `lint` `vuln` | 格式、依赖、静态检查与已知漏洞。后三项对 macOS、Linux、Windows 各跑一遍 |
| `scripts` `deploy` `package` `bench` | 脚本与工作流、部署清单、发布文件白名单与 `NOTICE` 的版本、`bench/` 子模块 |
| `web` | 门户的网页：lint、类型检查、测试、构建、依赖漏洞，以及程序能否带上构建结果。需要 Node.js |
| `test` `race` `postgres` | 单元与集成测试、竞态测试、PostgreSQL 门户集成测试。含真实等待的断线和黑洞场景 |
| `build` `integration` `docker` | 六平台编译、从源码隔离安装演示、镜像内容核对。首次运行较慢 |

只跑一个测试时用 `go test -run TestConfig -count=1 ./internal/tunnel`。代码按职责分在 `internal/` 下的各个包里，哪个包管什么、测试写在哪里，见 [docs/development.md](docs/development.md#代码在哪里)。恢复类测试对时间敏感，机器负载高时可能波动，请在空闲时复测，不要靠放宽断言解决。

新增文件须通过 `package` 阶段。确实需要随源码包分发的新路径，在 `scripts/package.py` 的 `ALLOW` 中登记，并在 PR 中说明。

## 编写改动

- 新行为必须带测试，缺陷修复应包含修复前会失败的测试。涉及授权、撤销和断线的改动，要同时覆盖被拒绝和失败的路径。
- 沿用现有代码的风格和错误信息写法，用户可见的文字使用简体中文，不超出改动目的做重构。
- 新增依赖需要充分理由，并说明许可证。依赖的增删和版本变化要同步更新 `NOTICE`，`package` 阶段会核对两边的版本。网页的依赖（`web/package.json`）同样如此：其中的代码会随页面编进程序。
- 保持与上一个发布版本的线协议和配置文件兼容，允许三端分别升级和回滚。做不到时先开 Issue 讨论。

### 性能改动

性能结论需要能被他人复现。PR 中请给出：

- 改动前后的程序版本或提交、机器、操作系统和 Go 版本
- 完整命令和参数。工具见 [bench/README.md](bench/README.md) 和 `scripts/measure.py`
- 前后两组使用相同场景，至少三轮，给出分位数和失败数，不只给最好的一次
- 对 CPU、内存和文件描述符的影响，以及没有覆盖的场景

写入 `docs/results/` 的数据必须脱敏，`package` 阶段会检查。

### 文档

| 改动内容 | 需要同步 |
|---|---|
| 配置项、状态字段、协议、高级命令 | `docs/configuration.md`、`examples/` |
| 安装步骤，`whale login`、`whale service`、`whale connect` 等日常命令的选项和输出 | `docs/guide.md`、`docs/cli.md`、`README.md`，以及门户提供给 AI 助手的 `internal/hub/hub.md` |
| 状态文案、报错信息、公开地址返回的状态码 | `docs/troubleshooting.md` |
| 与 Orca 对接的事实 | `docs/orca-integration.md` |
| 自建门户与中继的部署、升级、回滚 | `docs/operations.md` |
| 用户可见的变化 | `CHANGELOG.md`、`RELEASE.md` |

没有验证过的内容要写明未验证。

## 提交与 PR

1. Fork 仓库，从 `main` 新建分支。
2. 每个提交只做一件事，并能独立通过编译和相关测试。
3. 提交信息用一句中文摘要，直接说明做了什么，例如 `校验 Windows 架构与 UTF-8 输出，覆盖六端安装选择及安全重试`。需要解释原因时，空一行后写正文。
4. 向 `main` 提交 PR，按模板填写验证命令、结果和安全自查。未完成时请标为草稿。
5. CI 必须通过，包括 macOS 和 Windows 上的 `native`。
6. 审阅期间追加提交即可，不必反复改写历史。

项目由个人利用业余时间维护，审阅时间不固定。版本号和发布标签由维护者处理，请不要在 PR 中修改。

## 绝不能提交的内容

- 签发产物：整个 `kit/` 目录、`offline/`，以及任何 `*.key`、`*.crt`、`*.pem`
- 口令与令牌：`admin.token`、`.env`、GitHub 令牌、API 密钥（`wbk_` 开头）、任何一台电脑的公开地址（`wss://…/t/…`，整段都是密钥）、Orca 配对链接
- 真实配置与数据：`bridge.yaml`、`*.local.yaml`、`management.db`、未脱敏的日志和诊断输出
- 真实的公网 IP、域名、主机名和用户目录。示例使用 `relay.example.invalid` 或保留地址段 `203.0.113.0/24`
- 构建产物：`dist/`、`.release/`

`.gitignore` 和 `package` 阶段会拦截其中一部分，但不能代替提交前自己查看 `git diff --staged`。如果密钥已经推送，仅删除提交是不够的，应立即撤销并重新签发，步骤见[配置参考](docs/configuration.md)。

## 许可证

项目使用 [Apache License 2.0](LICENSE)。除非另行明确声明，你有意提交给本项目的贡献按该许可证第 5 条以相同条款授权。请只提交你有权授权的内容。
