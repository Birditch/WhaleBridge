# 0.4 的真机验收清单

这是一份清单，**不是记录**：下面每一步都还没有人做过。做完之后把结果写进末尾的[记录](#记录)。0.3.0 当时的记录在 [acceptance.md](acceptance.md)，那里的十步是按 0.3 的界面写的，不适用于 0.4。

自动化测试和容器覆盖不到下面这些，只能在真机上看：

- 用真实的 GitHub 账号登录和批准；
- macOS 的登录项和 launchd：登录后自动启动、重启、睡眠；
- 两台真实的电脑经过真实的公网互连；
- 卸载之后电脑上还剩什么。

“应该看到”一栏里带引号的文字取自写这份清单时的程序源码（2026-12-25），没有在真机上对照过。措辞略有出入而意思相同，记一笔就行；意思不同才算不符。没有引号的是按设计应当出现的现象，同样没有验证过。

全部做完大约 40 分钟，不含可选的 Orca 一节。

## 开始之前

| 要准备的 | 说明 |
|---|---|
| 两台 Mac | 下面把提供服务的那台叫 **A**，访问的那台叫 **B**。两台最好不在同一个网络里，例如 B 用手机热点 |
| 一个 GitHub 账号 | 两台都用它登录 |
| 一个运行 0.4 的门户 | **官方门户 `bridge.birditch.net` 在写这份清单时运行的还是 0.3，0.4 的程序不能用它**（见[迁移说明](migration.md)）。要么等它升级，升级的步骤在[运维手册](operations.md#升级与回滚)；要么用一个[自建](self-hosting.md)的 0.4 门户，这时第 2 步写成 `WHALE_HUB=https://<你的门户> whale netcheck`，第 3 步和第 11 步的 `whale login` 后面加 `--hub https://<你的门户>`，登录之后的命令不用再写 |
| A 上打开远程登录 | “系统设置 → 通用 → 共享 → 远程登录”。鲸桥只连接 SSH，不替你打开它 |
| 两台都没有装过 `whale` | `command -v whale` 没有输出。装着 0.2 或 0.3 的，先照[迁移说明](migration.md)处理 |

要装的版本：写这份清单时只发布过候选版本 `v0.4.0-rc.1`，下面的命令都写它。正式版发布以后换成 `v0.4.0`。**现在不写 `--version`，装到的是旧的 0.2.0。**

下面的命令里，`mac-a`、`mac-b` 是登录时给两台电脑起的名字，`<用户>` 是 A 上的 macOS 用户名。

## 一、安装和登录（在 A 上）

| 步骤 | 做什么 | 应该看到 | 不符时 |
|---:|---|---|---|
| 1 | `curl -fsSL https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.sh \| sh -s -- --version v0.4.0-rc.1` | 依次是“正在下载鲸桥 0.4.0-rc.1（whalebridge-darwin-arm64）…”“签名：有效，SHA256SUMS 由鲸桥的发布密钥签署。”“SHA-256：一致。”“已安装 …/.local/bin/whale”，下一行是程序自报的 `WhaleBridge 0.4.0-rc.1 (…) darwin arm64 …`。`~/.local/bin` 原来不在 `PATH` 里时，还有一行“已把 … 加入 PATH（写在 …/.zshrc 里，卸载时会去掉）”。最后两行是“卸载：… uninstall”和“下一步，登录并启动：… login”。Intel 的 Mac 上文件名是 `whalebridge-darwin-amd64` | 写着“签名：没有核对。v0.4.0-rc.1 发布时还没有签名”：拿到的是修复之前的旧脚本，过几分钟重试，仍然如此请反馈。写着“签名：没有核对，因为这台电脑上没有 ssh-keygen”：属实的话可以继续，记一笔 |
| 2 | 新开一个终端，执行 `whale netcheck` | “门户 …”下面有“HTTPS 通，… ms（含连接建立）”和“时钟 和门户一致”；“中继”下面写着“这台电脑还没有登录，登录后才知道它用哪台中继、才有证书可以握手。” | 有 `✗` 的行会写原因，先解决它 |
| 3 | `whale login --name mac-a` | 终端显示“已为你打开浏览器，请用 GitHub 登录并确认这台电脑。没有弹出的话，手动打开：”，下面是一个地址和“验证码 XXXX-XXXX”，再下面是“等待确认…（Ctrl-C 取消）” | 浏览器没有打开：手动打开终端里的地址 |
| 4 | 浏览器里用 GitHub 登录。核对页面上的验证码和终端里的一致，点“批准，新增这台设备” | 页面标题“要让这台设备登录你的账号吗？”，验证码下面写着“必须和你终端里显示的完全一致”，方框里是“批准后，账号里新增一台设备“mac-a””。批准后页面变成“已批准，请回到终端”。终端接着显示“已确认，账号 <你的 GitHub 用户名>。”“已登录：mac-a”，然后是状态：`鲸桥 0.4.0-rc.1`、“这台设备 mac-a（账号 …）”“状态 已连上中继 …”“后台服务 运行中（进程 …），登录后自动启动”“日志 …/Library/Logs/WhaleBridge/whale.log”“服务 还没有。…”，最后是“下一步：把这台电脑上的一个服务接出去” | 页面写着“现在不能批准”：下面有原因。终端停在“等待确认”超过 10 分钟会过期，重新运行 `whale login` |
| 5 | 打开“系统设置 → 通用 → 登录项与扩展” | “允许在后台”的列表里有 whale。程序没有 Apple 的签名，显示的应当是可执行文件的名字，可能注明开发者身份不明。实际显示成什么样，记下来 | 没有：执行 `launchctl print gui/$(id -u)/net.birditch.whalebridge \| head`，看它是否已经加载 |
| 6 | `whale status` | 和第 4 步末尾的状态相同 | “状态”一行不是“已连上中继”：照那一行说的做，或运行 `whale doctor` |

## 二、接出服务（在 A 上）

| 步骤 | 做什么 | 应该看到 | 不符时 |
|---:|---|---|---|
| 7 | `whale service add ssh` | “已接出服务 ssh（tcp，私有（同账号设备用 whale connect））→ 127.0.0.1:22”，下面是“在另一台登录了同一账号的设备上：”和一条 `ssh -o ProxyCommand=…` 的命令 | 多出一行“注意：目标 127.0.0.1:22 现在连不上”：远程登录没有打开 |
| 8 | `whale status` | 多了“服务 ssh（tcp，私有（同账号设备用 whale connect））”，下面是“状态 可以访问”和“目标 127.0.0.1:22” | “状态”是“目标没有在运行（127.0.0.1:22 连不上）”：同上 |
| 9 | `whale doctor` | 每一行一项检查，末尾是“全部通过。” | 末尾是“有 N 项没有通过。”：没通过的行下面有“→”开头的建议 |
| 10 | 浏览器打开 `<门户>/app` | 控制台里有 mac-a，在线，下面有 ssh 这个服务，访问方式是私有 | 记下页面上实际显示的内容 |

## 三、从另一台访问（在 B 上）

| 步骤 | 做什么 | 应该看到 | 不符时 |
|---:|---|---|---|
| 11 | 重复第 1 步，然后 `whale login --name mac-b`，在浏览器里批准 | 和第 3、4 步相同，方框里是“批准后，账号里新增一台设备“mac-b”” | — |
| 12 | `whale service list --all` | 两台设备各一行：“mac-a 在线 whale 0.4.0-rc.1 darwin/arm64”，下面缩进着“ssh tcp 私有，可以访问”；“mac-b（这一台） 在线 …”，下面是“（没有服务）” | mac-a 写着“离线”：回到 A 上看 `whale status` |
| 13 | `whale ping mac-a/ssh` | 三行“mac-a/ssh：通，… ms”，最后是“（探测从这台电脑发起：这里 → 中继 → 对方设备 → 目标端口，包含 TCP 和 TLS 建立）”。把三个毫秒数记下来 | “不通，…”后面是原因。再到 A 上运行 `whale doctor` |
| 14 | `ssh -o ProxyCommand='whale connect mac-a/ssh --stdio' <用户>@mac-a` | 第一次会问是否信任主机密钥。在 A 上执行 `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`，两边的指纹一致再回答 yes。登录之后是 A 上的 shell，`hostname` 显示 A 的名字，输入有回显 | `ssh` 说找不到 `whale`：把命令里的 `whale` 换成 `~/.local/bin/whale` 的完整路径 |
| 15 | 退出上一步。执行 `whale connect mac-a/ssh --listen 127.0.0.1:2222`，另开一个终端执行 `ssh -p 2222 <用户>@127.0.0.1` | 第一个终端显示“已接上 mac-a/ssh（tcp）。连接本机的 127.0.0.1:2222 就是连接它。Ctrl-C 结束。”和“端到端探测通过，… ms。”；第二个终端登录到 A。试完在第一个终端按 Ctrl-C | “监听失败：端口可能已被占用”：换一个端口 |
| 16 | 传一个 50 MB 的文件再核对：<br>`dd if=/dev/urandom of=/tmp/wb.bin bs=1m count=50`<br>`shasum -a 256 /tmp/wb.bin`<br>`scp -o ProxyCommand='whale connect mac-a/ssh --stdio' /tmp/wb.bin <用户>@mac-a:/tmp/`<br>`ssh -o ProxyCommand='whale connect mac-a/ssh --stdio' <用户>@mac-a 'shasum -a 256 /tmp/wb.bin; rm /tmp/wb.bin'`<br>`rm /tmp/wb.bin` | 两次 `shasum` 的结果相同。把 `scp` 报告的速度记下来 | 不同，或者中途断开：记下 `scp` 的输出，并在 A 上保存 `whale logs` 的最后一百行 |

## 四、断线、睡眠、重启

这一节看的是 A 自己恢复，不要求断线期间的会话保住：鲸桥不在断线时保留连接，线路回来以后重新连。

| 步骤 | 做什么 | 应该看到 | 不符时 |
|---:|---|---|---|
| 17 | B 上照第 14 步再开一个 SSH 会话，开着不动。把 A 的 Wi-Fi 关掉 10 秒再打开 | B 上的会话断开。Wi-Fi 关着的时候，A 上 `whale status` 的“状态”是“连不上门户 …，请检查网络。后台服务会自己重试”。Wi-Fi 回来后几秒内回到“已连上中继”，B 上 `whale ping mac-a/ssh` 重新是“通” | 超过 30 秒没有恢复：保存 A 上 `whale logs` 的最后一百行 |
| 18 | 让 A 睡眠一分钟（苹果菜单 → 睡眠），再唤醒 | 唤醒后几秒内 `whale status` 回到“已连上中继”，B 上 `whale ping mac-a/ssh` 是“通” | 同上 |
| 19 | 重启 A。登录 macOS 之后什么都不做，等 30 秒 | B 上 `whale ping mac-a/ssh` 是“通”，不需要在 A 上执行任何命令 | A 上 `whale status` 的“后台服务”一行会写明原因 |

停在登录窗口的 Mac 连不上：后台服务是用户级的登录项，有人登录之后才运行。无人值守的 Mac 要在“系统设置 → 用户与群组”里设置自动登录；开了 FileVault 的不能自动登录，断电重启后要有人输入一次密码。合上盖子的笔记本会睡眠，这不归鲸桥管。

## 五、停止、关闭登录项、退出登录（在 A 上）

| 步骤 | 做什么 | 应该看到 | 不符时 |
|---:|---|---|---|
| 20 | `whale stop`，再 `whale status` | “已停止后台服务，登录系统时也不再自动启动。登录还在，whale start 随时恢复。”状态变成“没有连接：后台服务已经停掉。运行 whale start 恢复”，“后台服务”一行是“已经停掉，不会自动启动。whale start 会重新安装并启动”。登录项列表里的 whale 消失。B 上 `whale ping mac-a/ssh` 是“不通” | `stop` 说没有完全停止：照它打印的做，并保存输出 |
| 21 | `whale start`，再 `whale status` | “后台服务已经在运行，登录系统时自动启动。”不用再登录，几秒内回到“已连上中继”，ssh 这个服务还在，B 上 `whale ping` 恢复 | — |
| 22 | 在“登录项与扩展”里把 whale 的开关关掉，执行 `whale status`；再把开关打开，或执行 `whale start` | 关掉时“后台服务”一行指出它“已在“系统设置 → 通用 → 登录项与扩展”里被关闭”：还在运行的，说下次登录不会自动启动；已经不在运行的，说所以没有运行。重新打开之后恢复成“运行中（进程 …），登录后自动启动” | 关掉以后 `whale status` 没有指出来：这是要反馈的 |
| 23 | `whale logout`，再 `whale status` | 三行：“门户已经吊销这台电脑的密钥。设备“mac-a”和它的服务留在账号里，等这台电脑（或接替它的电脑）再次登录。”“已停止后台服务。”“已删除本机的密钥。服务的设置（各自接到哪里）还留着，whale login 之后接着用；要连这些也删掉，运行 whale uninstall。”状态是“已经退出登录。运行 whale login 重新登录，下面这些服务的设置都还在”，ssh 仍然列在下面。B 上 `whale device list` 里 mac-a 写着“已退出登录，等待重新登录” | “没能通知门户”：网络恢复后再试，不要加 `--force` |
| 24 | `whale login`，在浏览器里核对验证码，勾选“我确认这台机器接替“mac-a””，点“批准，接替这个位置” | 页面的方框里是“批准后，这台机器成为你现有的设备“mac-a””，写着它会接手 1 个服务，列出 ssh。终端显示“已重新登录：mac-a，原来的 1 个服务接着用。”B 上 `whale ping mac-a/ssh` 恢复，不用重新添加服务 | 方框里写的是“新增一台设备”：请拒绝，并反馈 |

## 六、Orca 模板（可选）

**先读 [Orca 模板](orca-integration.md)的“[开始前先看监听范围](orca-integration.md#开始前先看监听范围)”。** `whale pair` 会改变 Orca 的状态：留下一条配对记录，还可能扩大 Orca 的监听范围。鲸桥的地址接上真实的 Orca 这件事从来没有完整走通过，这一节做了，就是第一次。

| 步骤 | 做什么 | 应该看到 | 不符时 |
|---:|---|---|---|
| 25 | A 上 Orca 在运行。执行 `whale service add orca` | “已接出服务 orca（ws，凭地址访问（地址等同于密码））→ 127.0.0.1:6768”，下面一行是“地址 wss://…”，再下面提醒地址等同于密码，并提示用 `whale pair` | “注意：目标 127.0.0.1:6768 现在连不上”：Orca 没有运行，或者用的不是这个端口，见 [Orca 模板](orca-integration.md#这个模板做什么) |
| 26 | `whale pair` | Orca 打印一条访问链接，链接里通告的是上一步的地址 | 找不到 Orca 的命令行：照提示处理，见 [Orca 模板](orca-integration.md#步骤) |
| 27 | B 的 Orca 里添加这条链接 | 连上，能打开 A 上的终端，输入有回显。把 A 的 Wi-Fi 关 10 秒再打开，Orca 自己重连 | 连不上：先看 A 上的 `whale status`；再在 B 的浏览器里打开那个地址（把 `wss` 换成 `https`），应当得到 426 |
| 28 | 试完收回：A 上 `orca pair devices` 找到刚才那一台，`orca pair revoke <id>`；再 `whale service remove orca`，回答确认 | “已移除服务 orca。”服务从 `whale status` 里消失，原来的地址失效 | — |

## 七、卸载（两台都做）

| 步骤 | 做什么 | 应该看到 | 不符时 |
|---:|---|---|---|
| 29 | `whale uninstall`，回答确认 | 先问“这会把这台设备从账号里移除（它提供的服务和地址全部作废），并删除本程序的全部文件。继续吗？”。确认后逐行列出：“已从账号里注销这台设备“…”，它提供的服务和地址随之失效”“已停止后台服务并删除 …/Library/LaunchAgents/net.birditch.whalebridge.plist”“已删除登记和密钥 …/Library/Application Support/WhaleBridge”“已删除日志 …/Library/Logs/WhaleBridge”“已从 …/.zshrc 里去掉安装时加的 PATH 设置”（安装时加过才有）“已删除程序 …/.local/bin/whale”“已删除安装时用的空目录 …”（里面没有别的东西才有） | 有“没有完成：”开头的行：它写明了剩下什么，命令以非 0 结束。照它说的处理，并保存输出 |
| 30 | 检查残留：<br>`ls ~/Library/LaunchAgents/net.birditch.whalebridge.plist ~/Library/Application\ Support/WhaleBridge ~/Library/Logs/WhaleBridge ~/.local/bin/whale`<br>`launchctl print gui/$(id -u)/net.birditch.whalebridge`<br>`grep -n whale ~/.zshrc ~/.zprofile ~/.bash_profile ~/.profile 2>/dev/null`<br>`pgrep -fl 'bin/whale'` | `ls` 对四个路径都说不存在；`launchctl` 说找不到这个服务；`grep` 和 `pgrep` 没有输出。登录项列表里没有 whale。门户的控制台里这台设备消失 | 登录项列表里还有 whale：重启后再看一次，仍然在请反馈。其余任何一项还在，都是要反馈的缺陷 |

安装脚本建的 `~/.local/bin` 和它上面的 `~/.local`，空了就一起删掉；里面还有别的程序的东西就留着。除此之外不应当留下任何东西。

SSH 那边留下的不属于鲸桥：B 的 `~/.ssh/known_hosts` 里有第 14、15 步记下的主机密钥，不需要的话用 `ssh-keygen -R mac-a` 和 `ssh-keygen -R '[127.0.0.1]:2222'` 去掉。

## 这份清单不包括的

- **自动更新。** 要有两个先后发布的正式版本才能验证，候选版本之间不会互相更新。
- **`login` 和 `public` 两种访问方式。** 它们要门户配置了网页域名，官方门户还没有决定是否提供。
- **Windows 和 Linux。** Windows 上的服务由 CI 在 GitHub 的机器上真实地走一遍（`TestTheServiceOfThisWindows`）。Linux 上系统级服务在容器里走过的那一遍，记录和重做的办法在 [packaging/README.md](../packaging/README.md#the-system-wide-service-end-to-end)。
- **性能。** 第 13、16 步顺手记下的数字只能说明这一条线路当时的情况。成体系的测量方法见[性能对照](performance.md#官方门户上的实测)。
- **长时间运行。** 想顺便看的话，第四节做完之后让两台电脑连着过一夜，第二天在 A 上看 `whale logs` 里有没有反复的断开和重连。

## 不符时要记下的

- 哪一步，实际看到的文字，最好是整段复制；
- 两台电脑上的 `whale version`，以及出问题那台的 `whale status --json`，贴出来之前删掉 `address` 一项；
- 出问题那台的 `whale logs` 的最后一百行，A 和 B 各自的网络（家里的宽带、公司网络、手机热点）。

反馈到 [Issues](https://github.com/Birditch/WhaleBridge/issues)。涉及安全的不要公开提，见 [SECURITY.md](../SECURITY.md)。

## 记录

还没有人做过。做完之后在这里写：日期，两台 Mac 的型号和系统版本，各自的网络，程序和门户的版本，每一步是否相符，不符的那几步实际看到了什么。
