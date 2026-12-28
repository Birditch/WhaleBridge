# 鲸桥门户的网页

门户的五个页面：首页 `/`、使用方法 `/guide`、控制台 `/app`、批准设备登录 `/link`、中继管理 `/admin`。用 Next.js 写，构建成**静态文件**，由门户（Go 程序）内嵌并直接提供。运行门户的机器上没有 Node.js，自建门户仍然只部署一个程序。

页面里的数字和状态全部来自门户的 `/api/v1`。

## 开发

需要 Node.js 22.18 或更新：测试直接运行 TypeScript 文件。

```sh
npm ci
WHALE_DEV_HUB=http://127.0.0.1:端口 npm run dev
```

然后打开 `http://127.0.0.1:3000`。请用 `127.0.0.1`，不要用 `localhost`：登录状态由本机门户设置在 `127.0.0.1` 上。不是页面的地址（`/api`、`/auth`、`/dl` 等）会转给 `WHALE_DEV_HUB`。

门户只接受来自自己网址的改动。`npm run dev` 转发时不改 `Origin`，所以门户配置的网址不是 `http://127.0.0.1:3000` 时，读取正常，改名、暂停这类操作会得到 403 `csrf`。要试这些操作，用下面的 `npm run preview`。

## 检查和构建

| 命令 | 作用 |
|---|---|
| `npm run lint`、`npm run typecheck`、`npm test` | 静态检查和纯逻辑的测试 |
| `npm run build` | 导出到 `out/`，检查导出的文件，再复制到 `../internal/webui/dist/` 供 Go 内嵌 |
| `npm run check:export` | 只做导出检查 |
| `npm run preview` | 在 `127.0.0.1:3000` 上按门户的安全策略提供 `out/`，其余转给 `WHALE_DEV_HUB`。只用于本机查看 |

构建之后，页面就在 Go 程序里了。要看门户真正提供出来的样子（带数据、带登录），在仓库根目录运行：

```sh
WHALE_PREVIEW=1 go test ./internal/integration -run TestPreview -timeout 60m -count=1 -v
```

它在本机起一个装好示例数据的门户并打印地址。Go 一侧怎样提供这些文件见 `internal/webui`。

## 代码在哪里

- `src/app/`：每个网址一个目录，只放标题、样式和入口。
- `src/home/`、`src/guide/`、`src/approve/`、`src/account/`、`src/operator/`：五个页面各自的内容。首页的安装步骤、使用场景（Orca、SSH、HTTP/HTTPS 等）和平台表在 `src/home/content.tsx` 与 `src/i18n/scenarios.ts`。
- **“使用方法”页说什么全在 `src/i18n/guide.ts`**，`src/guide/guide.tsx` 只管排版。改它要守三条，`test/guide.test.ts` 都会查：中英文的章节、表格和命令一一对应，只有说明的话可以不同；写到的每条 `whale` 命令都要在 `docs/cli.md` 里有；文字里只用 `` `代码` ``、`**加粗**` 和 `[链接](地址)` 三种写法（`src/lib/rich.ts`），链接只能指向本门户的地址和源代码仓库。它是 `docs/guide.md` 的简写版，程序的行为变了，两处一起改。
- `src/i18n/`：中英双语词典与使用场景说明。
- `src/hub/`：控制台和中继管理共用的部分：登录状态、每 10 秒读取、对话框、提示。两个后台的外壳是 `frame.tsx`（宽屏左侧导航，窄屏顶部一排）；页面上反复出现的东西在 `pieces.tsx`：顶上的汇总数字（`Stats`）、页签（`Tabs`）、表格、状态标记。
- **两个后台的页面怎么排**：一页先说要紧的，细节分到页签里。页签的名字写在 `src/lib/routes.ts`（`DEVICE_TABS`、`USER_TABS`、`SEEN_TABS`），每个页签有自己的地址 `#/d/<设备>/<页>`，第一页不带后缀。“哪些事需要注意”不写在界面里，在 `src/lib/attention.ts`，有测试。列表行里的按钮用小号（`sm`）。
- `src/lib/`：不依赖界面的逻辑，测试在 `test/`。

## 必须遵守的约束

门户给每个页面发送严格的内容安全策略（CSP），违反的内容浏览器不会执行。

- **不写内联样式。** 不用 `style` 属性，也不生成 `<style>`。样式写在 CSS 文件里；运行时才知道的数值用 `<meter>`，或者一种状态一个类名。原因：策略是 `style-src 'self'`。
- **内联脚本只能在构建时产生。** 门户启动时给导出文件里的每段内联脚本计算哈希并放行。运行时加入的脚本必须来自 `/_next/`。不用 `eval`，不用 worker。
- **不连接别的主机。** 没有外部字体、统计和图片服务。唯一的例外是 `avatars.githubusercontent.com` 的头像。
- **接口返回的内容只当文本。** 设备名、服务名和 GitHub 账号都由别人决定。不要把它们交给 `dangerouslySetInnerHTML`；做成链接、头像或命令之前，先经过 `src/lib/safe.ts`。
- **改动类请求带 `X-Whale-Hub: 1`**，读取不带。统一走 `src/lib/api.ts`。
- **页面之间用普通的 `<a href>`。** 每个页面单独加载，前一个账号看到的内容随页面一起消失。页面内部用 `#` 后面的地址。
- **严格的权限与构建产物隔离。** 服务端对 `/admin` 强制鉴权（非管理员返回 403 且不下发管理员页面）；同时各路由使用独立的词典模块，`check-export.mjs` 会在构建时校验 `/app`、`/`、`/guide`、`/link` 等非管理员页面的 JS 产物不包含 `/api/v1/admin` 或运营管理台词典。
- **不暴露机器内部信息。** 首页不公开在线设备/连接计数或服务端版本；`/admin` 概览仅展示业务与容量运行状态，不暴露宿主机 OS、Go 版本、内存或文件描述符上限。
- **密钥和地址不落盘。** 新建的 API 密钥只在对话框里，关闭就没有了。`localStorage` 只记外观与语言选择（`wb-theme`、`wb-lang`）。
- **只用不需要服务器的 Next.js 功能。** 重写、响应头、图片优化、Server Actions 都不行，因为导出的是文件。
