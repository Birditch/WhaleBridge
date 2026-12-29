# Troubleshooting

> This is a translation of [the Chinese original](../troubleshooting.md). Where the two differ, the Chinese text is the reference.

This document is arranged by symptom and corresponds to `whale` 0.5. The messages and errors in the tables are taken from the program itself; an ellipsis stands for a part that varies.

For everyday use see the [guide](guide.md), for the options of each command see the [command-line reference](cli.md), and for operating a self-hosted hub see the [operations manual](../operations.md) (in Chinese).

> The remedies that involve a real GitHub login, launchd, systemd, Windows, Homebrew and real Orca pairing come from the code; they have not been rehearsed one by one on real machines.

## Where to look first

1. **On the device you access from**, run `whale ping 设备名/服务名` (device name/service name). It probes from here all the way to the target port.
2. **On the device that provides the service**, run `whale doctor`. It checks layer by layer, and the line that does not pass comes with advice.
3. If you are not logged in yet, or suspect the network, run `whale netcheck`.
4. Read the log: `whale logs`, or `whale logs -f` to keep watching.
5. `“端到端检查”` (End-to-end check) on the service page of the console probes from the relay's side; you do not need to be near the device.

`“已连上中继”` (Connected to the relay) only says that the device is online, not that a service can be used. Look at the `“状态”` (State) of each service.

## States shown by `whale status`

### The “状态” (State) line of the device

| Shown | What to do |
|---|---|
| 这台电脑还没有登录。运行 whale login 开始 (This computer is not logged in yet. Run whale login to start) | Run `whale login`. If it was logged in before and has become like this, see [The device has disappeared from the account](#the-device-has-disappeared-from-the-account). On a Linux server you may also be looking at the wrong installation, see [You are looking at a different installation](#you-are-looking-at-a-different-installation) |
| 已经退出登录。运行 whale login 重新登录，下面这些服务的设置都还在 (Logged out. Run whale login to log in again; the settings of the services below are all still there) | Run `whale login`; services and addresses stay as they were |
| 这台设备已经从账号里移除。运行 whale login 重新登录 (This device has been removed from the account. Run whale login to log in again) | See [The device has disappeared from the account](#the-device-has-disappeared-from-the-account) |
| 这台电脑的密钥已经被吊销：在控制台里被退出登录，或被另一台电脑接替。… (This computer's key has been revoked: it was logged out in the console, or another computer took over from it. …) | See [The key was revoked](#the-key-was-revoked) |
| 账号已被停用，这台设备暂时不能使用。登记保留，恢复后自动接上 (The account has been disabled and this device cannot be used for now. The enrolment is kept, and it reconnects automatically once the account is restored) | Contact the hub's administrator. Do not uninstall; it reconnects by itself once restored |
| 门户没有认可这台电脑的请求。请确认系统时间正确、whale 是最新版本（whale update）。登记没有改动 (The hub did not accept this computer's request. Make sure that the system time is right and whale is the latest version (whale update). The enrolment has not been changed) | See [The hub does not accept requests](#the-hub-does-not-accept-requests) |
| 这台电脑的时钟和服务器相差太多，请校准系统时间。登记没有改动 (This computer's clock differs too much from the server's; please set the system time right. The enrolment has not been changed) | The difference is more than 10 minutes. See [Setting the system time right](#setting-the-system-time-right) |
| 这个版本的 whale 太旧，门户已经不再和它通信。请运行 whale update (This version of whale is too old, and the hub no longer communicates with it. Please run whale update) | Run `whale update`, or run the install command again |
| 连不上门户 …，请检查网络。后台服务会自己重试 (Cannot reach the hub …, please check the network. The background service retries by itself) | Check the network. The online state cannot be seen at this point; the tunnel may still be connected |
| 暂时无法从门户取得状态：… (The state cannot be obtained from the hub for now: …) | What follows the colon is the hub's own wording. If it says `“繁忙”` (busy) or `“过于频繁”` (too frequent), wait a minute |
| 没有连接：后台服务已经停掉。运行 whale start 恢复 (Not connected: the background service has been stopped. Run whale start to resume) | Somebody ran `whale stop`. Run `whale start` |
| 没有连接：后台服务没有在运行。运行 whale start 启动 (Not connected: the background service is not running. Run whale start to start it) | See [The background service does not start](#the-background-service-does-not-start) |
| 已登录，还没有连接：等你运行 whale daemon (Logged in, not connected yet: waiting for you to run whale daemon) | `--no-service` was used at login. Run `whale daemon`, or switch to the background service with `whale start` |
| 没有连接：这台电脑的证书已经过期，… (Not connected: this computer's certificate has expired, …) | See [Certificates](#certificates) |
| 没有连上中继 …，正在重试。whale doctor 可以看卡在哪一步 (Not connected to the relay …, retrying. whale doctor shows at which step it is stuck) | See [The relay cannot be reached](#the-relay-cannot-be-reached) |
| 已连上中继 … (Connected to the relay …) | The device is fine; look at the state of each service below |

### The “状态” (State) line of a service

| Shown | What to do |
|---|---|
| 可以访问 (Reachable) | This device's side is fine. If the other side still cannot connect, see [Other devices cannot connect](#other-devices-cannot-connect) |
| 目标没有在运行（… 连不上）。启动那个程序就会接上 (The target is not running (… cannot be reached). It connects once that program is started) | See [The target is not running](#the-target-is-not-running) |
| 已暂停（whale service enable … 恢复） (Paused (whale service enable … resumes it)) | Run the command in the parentheses, or resume it in the console |
| 账号本月的流量额度已经用完，下个月恢复 (The account's traffic quota for this month is used up; it is restored next month) | The hub's operator has set a quota. It is counted by UTC month. Where the hub sells traffic packs or plans, buying one under “Plan & Usage” (套餐与用量) in the console restores service at once, without waiting for next month |
| 这台电脑还没有说它接到哪里：whale service update … --target 主机:端口 (This computer has not said where it leads yet: whale service update … --target host:port) | This happens after changing computers or losing the state, because the hub does not know the target. Run the command given |
| 这台电脑还没有把它接上，后台服务正在处理 (This computer has not connected it yet; the background service is working on it) | Wait a minute. If it stays like this, look at `whale logs` |
| 这台设备没有连上中继 (This device is not connected to the relay) | Solve the state of the device first |
| 已连上，暂时没有空闲的连接 (Connected, no free connection at the moment) | Usually recovers soon. If it persists, check the network, or raise the number of connections kept ready with `--pool` |
| 状态未知（门户没有回答） (State unknown (the hub did not answer)) | Solve the state of the device first |

### The “后台服务” (Background service) line

| Shown | Meaning |
|---|---|
| 运行中（进程 …），登录后自动启动 (Running (process …), starts automatically after login) | Normal, user level |
| 运行中（进程 …），系统级服务，开机自动启动 (Running (process …), system-level service, starts automatically at boot) | Normal, belongs to the whole machine |
| 运行中…，但已在“系统设置 → 通用 → 登录项与扩展”里被关闭，下次登录不会自动启动。… (Running…, but turned off in "System Settings → General → Login Items & Extensions"; it will not start automatically at the next login. …) | It works now, but will not after the next login. Turn it on again there, or run `whale start` |
| 已在“系统设置…”里被关闭，所以没有运行… (Turned off in "System Settings…", so it is not running…) | Same as above |
| 手动运行中：有一个 whale daemon 在运行，… (Run by hand: a whale daemon is running, …) | You run it yourself, or another service manager started it (for example `brew services`). When it ends, the device goes offline. To switch to the background service whale installs itself, end it first, then `whale start` |
| 已安装，但没有在运行。原因见日志：whale logs (Installed, but not running. For the reason see the log: whale logs) | See [The background service does not start](#the-background-service-does-not-start) |
| 已经停掉，不会自动启动。whale start 会重新安装并启动 (Stopped, will not start automatically. whale start installs and starts it again) | Somebody ran `whale stop` |
| 已经停掉，开机不会自动启动。whale start 会重新启用并启动 (Stopped, will not start at boot. whale start enables and starts it again) | The same, said of the system-level service: it came with the package and is still installed after it was stopped |
| 没有安装（按你的要求） (Not installed (as you asked)) | Logged in with `--no-service` |
| 没有安装（whale start 会安装并启动） (Not installed (whale start installs and starts it)) | Run `whale start` |
| 没有启用（whale start 会启用并启动） (Not enabled (whale start enables and starts it)) | The system-level service is not set to start at boot. Run `sudo whale start` |

## Other devices cannot connect

Errors that `whale ping` and `whale connect` report on the device you access from:

| Message | Cause and remedy |
|---|---|
| 找不到服务“…”。whale service list --all 列出账号里的全部服务 (Service "…" not found. whale service list --all lists all services in the account) | The name is misspelt, or the two computers are not logged in to the same account. Compare the accounts with `whale status` |
| 你的账号里没有叫“…”的设备。 (There is no device called "…" in your account.) | The device was renamed. See the current names with `whale device list` |
| 有不止一台设备提供叫 … 的服务，请写明是哪一台：… (More than one device provides a service called …; please state which one: …) | Write it as `设备名/服务名` (device name/service name) |
| “…”没有把这台设备列进允许访问的名单。… ("…" has not put this device on its allow list. …) | On the device that provides the service, run `whale service update … --allow` and add this one |
| 中继没有受理：这台设备不在这个服务的允许名单里，或者服务刚被移除 (The relay did not accept it: this device is not on the allow list of this service, or the service was just removed) | Same as above |
| 连不上中继 …、和中继 … 的握手没有成功 (Cannot reach the relay …; the handshake with the relay … did not succeed) | A network problem of the accessing device itself; run `whale netcheck` on it |
| --listen 只能是这台电脑的回环地址，… (--listen can only be a loopback address of this computer, …) | Opening it on the local network is not supported. Write `127.0.0.1:端口` (port) |

When `whale connect` says `“注意：现在探测不通（…）”` (Note: the probe does not get through at the moment (…)), the port is open all the same. The reason is in the parentheses, and it works as soon as the other side has recovered.

What `whale connect` says while it runs:

| Output | Meaning and what to do |
|---|---|
| 中继未放行：隧道并发上限已满, or 中继拒绝了连接：隧道并发上限已满 (The relay did not let it through, or: the relay refused the connection: the tunnel's limit on simultaneous connections is reached) | The simultaneous connections of this service have reached the hub's limit (`limits.streams`, 32 by default), and this one was refused. Close connections that are not in use; on a hub of your own the limit can be raised |
| 未能在中继注册（隧道并发上限已满） (Could not register with the relay (the tunnel's limit on simultaneous connections is reached)) | It did not get all the connections it keeps ready: the connections kept ready for one service are, taken together, limited to the same number, and other `whale connect` processes hold them. This does not get in the way of using it; new connections are made on the spot instead. It asks again every few seconds |
| 未能在中继注册（中继连接数或等待队列已满） (Could not register with the relay (the relay's connections or its waiting queue are full)) | The relay's allowance of connections kept ready, for everybody together, is used up. As above, this does not get in the way of using it |

### No direct connection

Direct connections are available since 0.5.0. They are only a faster path: when there is no direct connection, the data goes through the relay, and both the way you use it and the result are the same. It is not a fault. If you want to know why there is none:

| What `whale connect` says | Cause and remedy |
|---|---|
| 没能直连：两端之间打不通。数据经中继转发，不影响使用。 (No direct connection: the two ends cannot reach each other directly. The data is forwarded through the relay; this does not get in the way of using it.) | The networks on the two sides do not let them reach each other directly. Run `whale netcheck` once on each of the two computers and look at the item `“直连”` (Direct connection): `中继没有回应` (the relay does not answer) means that the network on that side does not allow UDP, or that the relay has not opened its UDP port (the official hub's relay has it open). If both sides get an answer and they still cannot reach each other directly, most likely one side is behind a symmetric NAT (mobile networks, some company and campus networks), and only a different network helps |
| 没有直连：中继不安排直连。… (Not connected directly: the relay does not arrange direct connections. …) | The relay's operator has turned them off (`direct: off`), or the relay's version cannot arrange them yet (0.4 and earlier). The official hub's relay does arrange them |
| 没有直连：中继或对方的电脑不安排直连。… (Not connected directly: the relay or the other computer does not arrange direct connections. …) | Same as above, or the other computer's `whale.yaml` contains `direct: off`, or the version on the other side cannot do it yet. When more than 64 computers are using a UDP service at the same time, the ones that came later get this sentence too |
| 没有直连：被连接的电脑没有连上中继。… (Not connected directly: the computer being connected to is not connected to the relay. …) | The computer that provides the service is not online; in that case it cannot be reached through the relay either |
| 直连断开，之后的连接经中继；能直连时会自动换回来。 (The direct connection broke; connections from now on go through the relay; it changes back automatically when a direct connection is possible.) | The path between the two computers broke (the network changed, the router forgot the path), or the relay took its permission back (the service was paused, the device was revoked, the relay restarted). TCP connections that are using the direct connection at that moment are dropped, and the application reconnects itself; new connections work right away |
| Never a word about direct connections | The command was given `--stdio` (it does not write these lines to standard output), or this computer's `whale.yaml` contains `direct: off`: `whale status` then has a line `“直连 已关闭”` (Direct connections: turned off) |

- Two computers on the same local network do not connect directly: check whether the firewall on either of them blocks `whale` from receiving UDP. When the firewall of macOS is on, it may ask the first time whether to allow whale to accept incoming network connections (`“是否允许 whale 接受传入网络连接”`); click Allow. This point has not actually been verified on a Mac with the firewall on.
- After failing to get through, the program tries again after a while. The interval starts at 30 seconds and doubles each time, up to 15 minutes. After a change of network, or when you run `whale connect` again, it retries right away.
- The direct connection breaks right after it is made, and after a few times there is no direct connection any more: the log has `direct_shunned`. A direct connection that hears nothing at all within a minute of being made is noted against the address it was made to; the second time at the same address, the program stops connecting directly to that address for 30 minutes. The data goes through the relay, and this does not get in the way of using it. It happens when the service itself is a VPN (the other computer's address inside the VPN answers the probes too), and when something between the two computers passes only very small packets.
- The latency is higher with a direct connection, or it comes and goes: `whale connect --direct off` makes this one time go only through the relay; `direct: off` in `whale.yaml` makes this computer always go only through the relay.
- A UDP service stutters when it goes through the relay: datagrams through the relay are carried inside TCP, and when the line loses packets, the ones behind them wait as well. This is a limit of this path; direct connections do not have this problem.

**`whale ping` gets through but the application does not work**: the tunnel is fine, look at the application itself. Common cases:

- SSH says that the host key has changed: `~/.ssh/known_hosts` remembers another machine of the same name. Once you have made sure that it is right, clear the old record, or use a different `Host` name in the SSH configuration.
- An `ssh` run from elsewhere cannot find `whale`: write the full path of `whale` in `ProxyCommand`.
- A web page says that the host name is not allowed: the development server checks `Host`; allow it in its settings.

### Connections drop often

- The device has gone to sleep, see [Not online after a restart or sleep](#not-online-after-a-restart-or-sleep).
- The network changed. The background service reconnects within a few seconds, but TCP connections that were already established cannot be picked up again; the application has to reconnect itself.
- The path of the direct connection broke, see [No direct connection](#no-direct-connection).
- Somebody paused the service, changed its address, tightened the allow list or revoked the device, or the quota was used up: each of these drops connections in progress immediately.
- The target or the number of connections of this service was changed: dropped once.
- Updates: the background service waits until nobody is connected before it restarts, but for at most 24 hours.

Codes in the log:

| Code | Log | Meaning |
|---|---|---|
| `stream_stranded` | 数据连接的对端不再应答，发出的数据一直没有被确认，已断开 (The other end of the data connection no longer answers; the data sent was never acknowledged; disconnected) | The network was cut or changed, and the other end never responded again |
| `stream_timeout` | 数据连接对端失联，已在限期内断开 (Lost contact with the other end of the data connection; disconnected within the time limit) | Same as above, noticed first by the operating system |
| `stream_broken` | 数据连接异常中断 (The data connection was interrupted abnormally) | Other interruptions |

Seeing them now and then is normal. Frequent occurrences of the first two mean that the network at one end is unstable.

## The target is not running

WhaleBridge is connected, but the program cannot be reached on this computer.

1. Has the program been started? For SSH, "Remote Login" (`“远程登录”`) has to be turned on in the system.
2. Is the port right? See where it actually listens:

   ```sh
   lsof -nP -iTCP -sTCP:LISTEN       # macOS
   ss -ltnp                          # Linux
   ```

   If it differs, change it: `whale service update <服务> --target 端口` (`<service>`, port).
3. Does it listen only on IPv6 (`::1`) or on some local network address? Write that address as the target; a local network address also needs `--allow-lan`.
4. The target is on another machine on the local network: first make sure that this computer itself can connect to it.

WhaleBridge does not need to be restarted after the program has started.

## An address does not open

### `link` addresses (`wss://…/t/…`)

| Status code | Answer | What to do |
|---|---|---|
| 426 | 这个地址只接受 WebSocket 连接，不能在浏览器里直接打开。请把它填进要连接这个服务的应用里。 (This address only accepts WebSocket connections and cannot be opened directly in a browser. Enter it in the application that is to connect to this service.) | Not a fault. Every `/t/…` address is answered like this, so a browser cannot be used to check whether an address is right |
| 404 | 这个地址无效，或者已经被更换。 (This address is invalid, or has been replaced.) | Get the current address with `whale service address` |
| 403 | 这个地址已暂停使用。 (This address is paused.) | Resume the service. It is the same when the account has been disabled |
| 403 | 这个地址所属的账号本月的流量额度已经用完。 (The account this address belongs to has used up its traffic quota for this month.) | It is restored next month; it is restored at once when the account buys a traffic pack or a plan, or the operator raises its quota |
| 429 | 这个地址上同时进行的连接太多了。 (Too many simultaneous connections on this address.) | Close connections that are not in use |
| 429 | 请求过于频繁，请稍后再试。 (Requests are too frequent, please try again later.) | Wait a minute, and check whether some program keeps retrying a wrong address |
| 502 | 设备在线，但它上面的这个服务没有运行。 (The device is online, but this service on it is not running.) | See [The target is not running](#the-target-is-not-running) |
| 503 | 提供这个服务的设备现在不在线。 (The device that provides this service is not online now.) | Look at `whale status` on that device |
| 503 | 线路正忙，请稍后重试。 (The line is busy, please retry later.) | Retry |
| 505 | 这个地址只接受 HTTP/1.1 的请求。 (This address only accepts HTTP/1.1 requests.) | The reverse proxy of the self-hosted hub does not forward with HTTP/1.1 |

When a device has been offline for more than 30 seconds, new connections get 503 immediately; under 30 seconds, they first wait for it to come back.

### Web addresses (`login`, `public`)

403, 429, 502 and 503 have the same meaning as above. In addition there are:

| Status code | Answer | What to do |
|---|---|---|
| 404 | 这个地址没有对应的服务，或者已经被更换。 (No service corresponds to this address, or it has been replaced.) | The service was deleted or changed to `private`, or the address was copied wrongly |
| 404 | 没有这个服务，或者它不对你登录的账号开放。 (There is no such service, or it is not open to the account you are logged in to.) | The browser is not logged in to the account of the service's owner. Switch accounts at the hub |
| 401 | 这个服务只有它的主人能用，要先登录。… (Only the owner of this service can use it, after logging in. …) | Scripts cannot use a `login` address; use `whale connect` instead. If it appears in a browser, open the service's home page directly once first |
| 403 | 这个请求是别的网站的页面借这个浏览器发出的，没有转给服务。… (This request was made through this browser by a page of another website, and was not passed to the service. …) | Open the service's address directly, do not embed it in another web page |
| 403 | 登录没有完成，或者已经过期。请重新打开这个地址。 (The login was not completed, or has expired. Please open this address again.) | Do as it says. If the browser has cookies disabled, it stays like this |
| 502 | 设备上的这个服务没有给出有效的 HTTP 应答。 (This service on the device did not give a valid HTTP response.) | The target is not an HTTP service. If it is HTTPS itself, expose it with the `tcp` template instead |

## Errors when exposing a service

| Message | What to do |
|---|---|
| 请写明它在这台电脑上的端口，例如 3000 或 127.0.0.1:3000 (Please state its port on this computer, for example 3000 or 127.0.0.1:3000) | This template has no default port |
| 没有 … 这个模板。可用的模板见 whale service templates (There is no template …. For the available templates see whale service templates) | The template name is wrong |
| 这台设备已经有一个叫 … 的服务。 (This device already has a service called ….) | Choose another name with `--name`, or change the existing one with `whale service update` |
| 服务的名字需要 1–32 个字符：小写字母开头，… (A service name needs 1–32 characters: starting with a lower-case letter, …) | Choose another name |
| 目标请写 IP 地址，或 localhost。… (Write the target as an IP address, or localhost. …) | Domain names are not accepted, because what they resolve to can change |
| 这个目标不在本机上。…请加 --allow-lan (This target is not on this machine. …please add --allow-lan) | Do so if you really want to expose a device on the local network |
| 这个目标既不在本机，也不在私有网段里。… (This target is neither on this machine nor in a private range. …) | Public, link-local and broadcast addresses are not allowed; there is no switch for it |
| 这台中继没有给网页服务配置域名，所以先按私有方式接出：… (This relay has no domain configured for web services, so it is exposed as private for now: …) | Not an error; the service can already be accessed with `whale connect` |
| 这台电脑的 … 端口上现在没有程序在等连接：… 服务没有打开，或者不在这个端口上。 (Nothing is waiting for connections on port … of this computer: the … service is not switched on, or is not on this port.) | No port was written, so the template's usual port (22 for SSH) was tried first, and nothing listens there. Start that program, or type the port it is really on when asked. A script is not asked and the service is exposed as before; change it afterwards with `whale service update <service> --target <port>` |
| 这台电脑的 … 端口上有程序，但不像是 … 服务：… (A program is on port … of this computer, but it does not look like a … service: …) | Another program has that port. Type the port the service is really on; if it is the right program after all, press Enter |
| 这台中继没有配置给网页服务用的域名（hub.yaml 的 tunnel.domain），… (This relay has no domain configured for web services (tunnel.domain in hub.yaml), …) | Use `private`. The operator of a self-hosted hub can configure it, see the [configuration reference](configuration.md) |
| TCP 服务目前只能用 private 方式访问：… (TCP services can currently only be accessed the private way: …) | Do as it says |
| WebSocket 服务可以用 private 或 link 方式访问。… (WebSocket services can be accessed the private or link way. …) | To open it in a browser, use the `web` template |
| 网页服务没有 link 方式：… (Web services have no link way: …) | Use `login` or `public` |
| 公开访问：…确认要公开，请加 --yes (Public access: …to confirm making it public, add --yes) | Think it through before adding it |
| 每台设备最多 … 个服务，请先移除不用的。 (At most … services per device; please remove unused ones first.) | The limit is set by the hub's operator |
| UDP 服务还没有实现：… (UDP services are not implemented yet: …) | 0.4.0 and earlier have no UDP services; run `whale update` first |
| 服务 … 是另一台设备提供的，只有那台设备自己能改动它。… (Service … is provided by another device, and only that device itself can change it. …) | Run it on that device, or pause, rename or remove it in the console |
| 注意：后台服务没有在运行，这个服务现在还接不上。运行 whale start (Note: the background service is not running, so this service cannot be connected yet. Run whale start) | Do as it says |

### `whale pair` says the address is not this hub's

`门户给出的地址不是 … 上的鲸桥地址，没有交给 Orca` (the address the hub gave is not a WhaleBridge address on …, and was not handed to Orca): the hub has moved to another domain, this computer still remembers the old address, and the hub gave an address under the new domain. A hub of 0.6.0 does this; from 0.6.1 on the hub answers under the address the computer asked at. The official hub has moved to `https://whalebridge.dev`.

On this computer:

```sh
whale update      # 0.5.0 and earlier do not follow the hub to its new address; update first
whale restart     # the background service asks the hub when it starts, learns the new address and moves there
whale pair
```

Once `whale status` shows the service's address under the new domain, the computer has moved. You can also tell it the new address directly: `whale login --hub https://whalebridge.dev`; the enrolment and the services stay as they are.

## The background service does not start

Run `whale start` first. It installs the service if it is not installed and starts it if it is not running; on macOS it also turns a disabled login item on again.

| Error | What to do |
|---|---|
| 系统没有接受后台服务（…）：… (The system did not accept the background service (…): …) | macOS. Open "System Settings → General → Login Items & Extensions" (`“系统设置 → 通用 → 登录项与扩展”`), make sure that whale is turned on, and try again |
| 后台服务没有启动起来，或者启动后又退出了。… (The background service did not start, or exited again after starting. …) | macOS. Read the last lines of the log |
| 不能创建 ~/Library/LaunchAgents 或日志目录，请检查权限 (Cannot create ~/Library/LaunchAgents or the log directory; please check the permissions) | macOS. Both directories should belong to you |
| 后台服务没有登记成功：… (The background service was not registered successfully: …) | Linux. When it says `“systemd 读取的是 …，不是 …”` (systemd reads …, not …), move the surplus unit file of the same name away |
| 后台服务启动后没有保持运行。… (The background service did not stay running after it started. …) | Linux. Read the log with the command it gives |
| 这个系统上还不能自动安装后台服务… (The background service cannot be installed automatically on this system yet…) | There is no systemd user session, or it is an ordinary terminal on Windows. Keep the `whale daemon` command it gives running |
| 这台机器上没有系统级的后台服务（whalebridge.service）：它由 deb 或 rpm 包提供。… (There is no system-level background service (whalebridge.service) on this machine: it is provided by the deb or rpm package. …) | Leave out `--system`, or use the package instead |
| 系统级的后台服务由管理员管理，请在命令前加 sudo。… (The system-level background service is managed by the administrator; please put sudo before the command. …) | Do as it says |
| 后台服务不以 root 运行：… (The background service does not run as root: …) | Use `sudo whale start`; do not run `whale daemon` directly as root |
| 这个系统上的后台服务属于登录的用户，没有系统级的：… (The background service on this system belongs to the logged-in user; there is no system-level one: …) | macOS does not support `--system` |
| 鲸桥的 Windows 服务用 LocalService 账户运行，读不到用户目录里的程序（…）。… (The Windows service of WhaleBridge runs under the LocalService account and cannot read a program in a user's directory (…). …) | Install with the MSI (experimental), or `whale --user login` |

On Linux, a terminal switched to with `su` usually has no systemd user session; log in directly as that user.

Common lines in the log:

| Log | Meaning |
|---|---|
| WhaleBridge … 已启动：…，N 个服务 (WhaleBridge … started: …, N services) | Normal |
| 接出服务 … → … (Exposing service … → …) | Normal, this service is being exposed |
| 这台电脑的后台服务已经在另一个进程里运行，等它结束后接手 (This computer's background service is already running in another process; taking over when it ends) | Most likely there is a `whale daemon` run by hand |
| 这台电脑没有登录，后台服务自行移除。需要时运行 whale login (This computer is not logged in; the background service removes itself. Run whale login when needed) | Run `whale login` |
| 这台机器还没有登录，后台服务没有可以运行的，先停下。… (This machine is not logged in yet; the background service has nothing to run and stops for now. …) | System-level service. Run `sudo whale --system login` |
| 状态目录 … 所在的位置不存在（磁盘可能还没有挂载），稍后重试 (The location of the state directory … does not exist (the disk may not be mounted yet); retrying later) | The disk that `WHALE_HOME` points to is not mounted |
| 不能在 … 里建立运行锁，请检查这个目录的权限 (Cannot create the run lock in …; please check the permissions of this directory) | The state directory is not writable. If `sudo` was used some of the time, files may belong to root |
| 状态文件没有通过校验，保留上一份：… (The state file did not pass validation; keeping the previous one: …) | `whale.yaml` was damaged by an edit, and the service still uses the previous one. Change it back; it is fine once `“状态文件校验已恢复”` (State file validation has recovered) appears |
| whale.yaml 里有这个版本不认识的设置，原样保留、不起作用：… (whale.yaml contains settings this version does not know; they are kept as they are and have no effect: …) | A key is misspelt, or comes from a newer version |
| 已把 0.3 留下的登记换成新的格式（whale.yaml）。… (The enrolment left by 0.3 has been converted to the new format (whale.yaml). …) | Normal, appears only once |
| 门户把这台电脑交给了另一台中继：… (The hub has handed this computer to another relay: …) | Normal, it switches automatically |
| 程序文件 … 不见了。… (The program file … is gone. …) | `whale` was deleted or moved away. Install it again and run `whale start`; the login is still there |

When you need more detail, end the background service and run it in the foreground with `WHALE_LOG_LEVEL=debug whale daemon`.

### You are looking at a different installation

On Linux the user-level and the system-level one are two separate logins. On a machine with the deb or rpm installed, a command without `sudo` means your own: both `whale status` and the "not logged in yet" error are followed by the hint `“这台机器上有系统级的鲸桥服务，它由管理员管理：要查看或操作它，请在命令前加 sudo，例如 sudo whale status”` (This machine has a system-level WhaleBridge service, managed by the administrator: to view or operate it, put sudo in front of the command, for example sudo whale status), and `whale login` first says that what it logs in is your own background service. The system-level `sudo whale status`, in turn, ends with a reminder that the commands mentioned above all need `sudo`. Use `--system` and `--user` to state which one you mean.

## The relay cannot be reached

The background service keeps retrying and recovers by itself once the cause is gone. Run `whale netcheck` and see which line does not get through:

- **解析** (Resolution) fails: a DNS problem on this machine.
- **HTTPS** (hub) gets through, **TCP** (relay) does not: the network blocks the relay's port. Company, campus and public networks often allow only the web ports; try another network to verify.
- **TLS** fails: the clock is wrong, or the network takes TLS apart on the way.
- **证书** (Certificate) is not accepted: the device was revoked or removed, or the certificate has expired. Look at `whale status`.
- An HTTP proxy is set: access to the hub goes through the proxy; the tunnel to the relay does not, and must be able to connect directly.
- There is a line **换地址** (Address changed): the operator gave the relay another address and this machine still has the old one. The background service goes to the new one by itself after some 20 seconds, `whale login` does so at once. 0.8.2 and earlier do not have this line and only say that the TLS handshake was not completed or that the name cannot be resolved; when the address `whale relay list` shows is not marked as the one this device uses, this is the case: run `whale restart`, and it recovers after a little over a minute.

Right after switching networks or waking up, wait a few seconds before looking again.

### Setting the system time right

macOS: turn on automatic setting in "System Settings → General → Date & Time" (`“系统设置 → 通用 → 日期与时间”`). Linux with systemd: `sudo timedatectl set-ntp true`. When the clock is wrong, the hub refuses requests, and certificate verification fails too.

### The hub does not accept requests

That is, `“请求没有通过验证”` (The request did not pass verification) does not go away. Try in this order: set the time right; `whale update`; if it still does not work, the state directory was most likely copied or restored from elsewhere and does not match the hub's record. In that case delete the key on this machine with `whale logout --force`, then `whale login --replace`, and approve it on the page after checking it. The device and its addresses are kept, and the targets of the services are still on this machine.

## Problems when logging in

| Error in the terminal | What to do |
|---|---|
| 连不上门户 …，请检查网络 (Cannot reach the hub …, please check the network) | Check the network and the address given to `--hub` |
| 门户返回 HTTP …，请确认 … 是鲸桥门户 (The hub returned HTTP …; please make sure that … is a WhaleBridge hub) | The address is not a WhaleBridge hub, or the gateway in front of it reports an error |
| hub 必须是 https 地址 (hub must be an https address) | Write it as `https://…` |
| 这个版本的 whale 太旧，和这台服务器说不到一起。请升级到 … 或更新的版本后重试：… (This version of whale is too old to talk to this server. Please upgrade to … or newer and retry: …) | Upgrade `whale` |
| 这个门户还没有配置 GitHub 登录。 (This hub has no GitHub login configured yet.) | For a self-hosted hub see the [operations manual](../operations.md) (in Chinese) |
| 等待超时，这次登录已经过期。请重新运行 whale login (Timed out waiting; this login has expired. Please run whale login again) | The code is valid for 10 minutes |
| 你在浏览器里拒绝了这次登录 (You refused this login in the browser) | If you clicked that yourself, run it again |
| 这台电脑已经登记在 …。要换一个门户，请先运行 whale uninstall (This computer is already enrolled at …. To change to another hub, run whale uninstall first) | One installation logs in to only one hub |
| 这台电脑已经登录为“…”。改名请用 whale device rename，--name 这次没有用到。 (This computer is already logged in as "…". To rename it use whale device rename; --name was not used this time.) | Not an error |
| 环境变量 WHALE_KEY 不是有效的 API 密钥（形如 wbk_…） (The environment variable WHALE_KEY is not a valid API key (of the form wbk_…)) | Check whether you copied too much or too little, or included quotation marks |
| 目录 … 里有不属于本程序的文件（…），不会覆盖。… (The directory … contains files that do not belong to this program (…); they will not be overwritten. …) | Move them away, or specify another directory with `WHALE_HOME` |
| 本机的登记文件已经损坏。请运行 whale uninstall 清理，再运行 whale login (The enrolment file on this machine is damaged. Please run whale uninstall to clean up, then run whale login) | Do as it says |
| 本机的状态文件是更新版本的 whale 写的（schema …），… (The state file on this machine was written by a newer version of whale (schema …), …) | The program was downgraded. Install the new version again |

Those that begin with `“门户拒绝了登记：”` (The hub refused the enrolment:):

| After the colon | What to do |
|---|---|
| API 密钥无效、已过期或已被吊销。 (The API key is invalid, has expired or has been revoked.) | Create a new one in the console; its permissions must include `“登录设备”` (log in devices) |
| 这个名字已经登记了一台设备。… (A device is already enrolled under this name. …) | If it is this very one, add `--replace`; if it is another one, choose another name with `--name` |
| 每个账号最多 … 台设备，请先移除不用的。 (At most … devices per account; please remove unused ones first.) | Remove unused devices in the console |
| 登记过于频繁，请一小时后再试。 (Enrolments are too frequent, please try again in an hour.) | Wait an hour |
| 你批准时的那台设备刚刚被移除了。… (The device that was there when you approved has just been removed. …) and other messages with `“刚刚”` (just now) | The account changed during the approval; run `whale login` again |

### The approval page in the browser

| Message on the page | What to do |
|---|---|
| 这个验证码不能用了 (This code can no longer be used) | It is more than 10 minutes old, was copied wrongly, or has already been handled. Go back to the terminal and run it again |
| 你已经有一台叫“…”的设备。如果就是这一台，请在终端里运行 whale login --replace；… (You already have a device called "…". If it is this very one, run whale login --replace in the terminal; …) | Do as it says |
| 你的账号里没有叫“…”的设备可以接替。… (There is no device called "…" in your account to take over from. …) | Leave out `--replace`, or write the right name with `--name` |
| 每个账号最多 … 台设备，请先在控制台里移除不用的，再回到这里批准。 (At most … devices per account; please remove unused ones in the console first, then come back here to approve.) | After removing, click `“处理好了，重新检查”` (Done, check again) |
| 你查看期间，账号里的设备有了变化，… (While you were looking, the devices in the account changed, …) | Check again before approving |

When the page says `“这台机器取代你现有的设备”` (This machine replaces your existing device), the existing one is disconnected immediately and its services and addresses are handed to this one; this has to be confirmed with a separate tick box. `“请求来自”` (Request from) showing a network other than the one you are on now is normal when you log in on a remote machine; if you did not start the request, always refuse it.

### Logging in to the website fails

The reason is shown after you are returned to the home page. `“这个 GitHub 账号不能登录这里”` (This GitHub account cannot log in here) means that the account has been disabled, or is not on the list of the self-hosted hub: contact the administrator. `“登录没有完成”` (The login was not completed) means that the login with GitHub was interrupted or timed out: try once more. `“这个门户还没有开通登录”` (This hub has not opened login yet) means that the administrator has not configured GitHub login yet. If, after clicking log in, you directly see the sentence `“请求过于频繁，请稍后再试。”` (Requests are too frequent, please try again later.), too many logins were started from the same network within one minute: wait a minute.

## The device has disappeared from the account

After a device has been **removed** in the console, the background service disconnects and asks the hub repeatedly to confirm: only when it has got `“已移除”` (removed) three times in a row, at least 10 minutes apart from first to last, does it delete the enrolment on this machine and stop. The log shows, one after the other:

```text
门户说这台电脑的登记已被移除。再确认几次，属实就清理本机的登记
门户确认这台电脑已经从账号里移除：删除本机的登记并停止后台服务。需要时重新运行 whale login
```

(In English: "The hub says that this computer's enrolment has been removed. Confirming a few more times; if it is true, the enrolment on this machine will be cleaned up", "The hub confirms that this computer has been removed from the account: deleting the enrolment on this machine and stopping the background service. Run whale login again when needed".)

Running `whale login` again gives you a new device. The previous services and addresses cannot be recovered and have to be added again.

Uninstalling the program with Homebrew also counts as removal: about 3 minutes later the background service deregisters the device and cleans up. Deleting the program file directly does not; install it again and run `whale start`.

### The key was revoked

Revoking is different from removing: the device, its services and its addresses are all still there, and the settings on this machine are not deleted either. There are three possible causes: somebody revoked it in the console or with `whale device revoke`; `whale logout` was run on this computer; another computer took over from it with `--replace`.

In the first two cases, running `whale login` restores it. In the third, this place now belongs to the other computer. To take it back, run `whale login --replace` here, and the other one is disconnected as a result. If it was not you, check the operations on the account and its API keys.

## Not online after a restart or sleep

- **After a macOS restart** that stops at the login screen, the background service is not running; somebody has to log in once. With FileVault on, the system does not offer automatic login.
- **After logging out on Linux** it stops: `sudo loginctl enable-linger "$USER"`, or use the system service provided by the package instead.
- **Asleep**: not being able to connect is normal, and it recovers by itself after waking. On macOS the background service prevents idle sleep while on mains power; on battery it keeps the computer awake only while the lid is open and someone is connected, and with the lid closed on battery it always lets it sleep, whoever is connected. The `“睡眠”` (Sleep) line of `whale status` shows the current setting; to go back to staying awake use `whale login --allow-sleep=false`.
- **Linux, Windows**: turn automatic sleep off in the system.

## Certificates

A device certificate is valid for one year. The background service renews it automatically within the 30 days before it expires, and it can still be renewed after it has expired; the device, services and addresses do not change.

| Message | What to do |
|---|---|
| 证书续期没有成功，稍后再试：… (The certificate renewal did not succeed, trying again later: …) | The reason follows the colon. It tries again by itself |
| 这台电脑的证书已于 … 过期，向门户续期没有成功：… (This computer's certificate expired on …, and renewing it with the hub did not succeed: …) | The enrolment has not been changed. Do what the last sentence says, then run `whale login` |
| 这台电脑的证书从 … 起才有效，系统时间多半不对。… (This computer's certificate is only valid from …; the system time is probably wrong. …) | [Set the system time right](#setting-the-system-time-right) |
| 续期只能用这台设备登记时的密钥。要换密钥，请重新运行 whale login。 (Renewal only works with the key this device was enrolled with. To change the key, please run whale login again.) | The key on this machine was changed. Proceed as in [The hub does not accept requests](#the-hub-does-not-accept-requests) |

A computer that was switched off for a long time renews by itself once it is on and connected to the network; there is nothing to do.

## Problems when installing

### The install script reports “安装没有完成” (The installation was not completed)

| After the colon | What to do |
|---|---|
| 这个脚本支持 macOS 和 Linux。… (This script supports macOS and Linux. …) | For Windows see the [guide](guide.md#windows) |
| 不支持的处理器架构 … (Unsupported processor architecture …) | Only amd64 and arm64 are provided; for others [build from source](guide.md#building-from-source) |
| 需要 curl、需要 shasum 或 sha256sum (curl is required; shasum or sha256sum is required) | Install the missing tool |
| 不能创建目录 …、不能写入目录 … (Cannot create the directory …; cannot write to the directory …) | Use `WHALE_BIN` to choose a directory that can be written to |
| 没有下载到校验文件…、下载中断… (The checksum file could not be downloaded…; the download was interrupted…) | Check the network and retry |
| 文件校验不一致，下载可能不完整，请重试 (The file's checksum does not match; the download may be incomplete, please retry) | Retry. If it keeps happening, use another network; do not bypass the check |
| 发布签名无效，文件可能被替换过，没有安装。… (The release signature is invalid; the file may have been replaced; not installed. …) | Do not install it; please report it |
| 鲸桥已由包管理器安装在 …，不会覆盖它。请这样更新：… (WhaleBridge has already been installed at … by a package manager and will not be overwritten. Please update it like this: …) | Do as it says |
| … 是另一个同名的程序，不会覆盖它。… (… is another program of the same name and will not be overwritten. …) | Specify another directory with `WHALE_BIN` |
| 下载的程序不能在这台电脑上运行… (The downloaded program cannot run on this computer…) | The system is too old, or the disk that holds the install directory does not allow programs to be executed |

If the script ran and nothing happened at all, the download was cut off midway; just run it again.

### The whale command is not found

The PATH change made by the install script only applies to newly opened terminals. Open a new terminal, or use the full path `~/.local/bin/whale` for now. If your shell is not zsh or bash, or you used `WHALE_BIN` or `WHALE_NO_PATH`, you have to add it to PATH yourself.

### macOS does not let the program run

The program is not notarised by Apple. A file downloaded with a browser may be blocked the first time it is run; allow it in "System Settings → Privacy & Security" (`“系统设置 → 隐私与安全性”`), or download it with `curl` instead. This has not been verified on a real machine.

## Updating

| Message of `whale update` | What to do |
|---|---|
| 已是最新版本 …。 (Already the latest version ….) | Nothing to do |
| 这份程序由 … 包安装，更新请用系统的包管理器：… (This program was installed by the … package; to update use the system's package manager: …) | Do as it says; a program installed by a package manager does not update itself |
| 这份程序由 Homebrew 管理，更新请用：brew upgrade whalebridge (This program is managed by Homebrew; to update use: brew upgrade whalebridge) | 0.7.0 and earlier. Run `brew update` first, so that Homebrew learns of the new version, then `brew upgrade whalebridge`. In later versions `whale update` does both by itself |
| Homebrew 那里还没有 …，它能给的最新版本就是现在的 … (Homebrew does not have … yet; the newest it can give is the present …) | A new release takes a while to reach Homebrew. Run `whale update` again later |
| Homebrew 没有更新成，原因在上面它自己说的话里 (Homebrew did not manage to update; the reason is in what it said above) | Read Homebrew's output above. Commonly the formula is held back with `brew pin`, or the network is down. Run `whale update` again afterwards |
| 这份程序是 Homebrew 装的，而 Homebrew 不肯以管理员（root）的身份运行 (This program was installed with Homebrew, and Homebrew refuses to run as root) | Run `whale update` again without `sudo` |
| 这份程序是 Homebrew 装的，但在它的目录里没有找到 brew 命令 (This program was installed with Homebrew, but there is no brew command in its directory) | Run `brew update && brew upgrade whalebridge` yourself, as the message says |
| 程序所在的目录不可写，无法自动更新：… (The directory of the program is not writable, so it cannot be updated automatically: …) | Install the program in a directory you can write to |
| 版本清单没有有效的签名，不予采用 (The version manifest has no valid signature and is not used) | The download directory of the self-hosted hub does not hold a signed manifest, see the [operations manual](../operations.md) (in Chinese). If it happens at the official hub, please report it |
| 这个版本没有适用于本机系统的程序 (This version has no program for this machine's system) | Nothing was released for this system and architecture |
| 下载的程序和签名清单不一致，已丢弃 (The downloaded program does not match the signed manifest and was discarded) | The old program was not touched; retry |
| 新版本 … 没有通过预检（…），没有采用。现在的 … 没有改动 (The new version … did not pass the preflight check (…) and was not adopted. The current … has not been changed) | The reason is in the parentheses. The old version keeps working; please report it |
| 注意：新版本的预检没能完成（…）。… (Note: the preflight check of the new version could not be completed (…). …) | It has been updated. If it cannot connect, it is switched back automatically |
| 不能替换正在运行的程序 (Cannot replace a running program) | Windows. End `whale daemon` first |

After an update, the background service only switches over when nobody is connected. `whale version` shows the program on disk, so the two may differ for a while. It waits at most 24 hours; to switch over right away, `whale restart`.

`“新版本 … 启动 3 次都没有连上服务器：已换回 …，并且不再自动尝试 …”` (The new version … did not connect to the server in 3 starts: switched back to …, and … will not be tried automatically again) in the log means that it has rolled back automatically. To try once more, run `whale update`; please report it with the log attached.

## Logging out and uninstalling

| Message | What to do |
|---|---|
| 确认要继续，请加 --yes (To confirm that you want to continue, add --yes) | When not run in a terminal, every command that asks needs `--yes` |
| 没能通知门户（…），什么都没有改动。… (Could not notify the hub (…); nothing has been changed. …) | `whale logout`. Retry when the network is back; if you urgently need to delete the key on this machine, add `--force`, and use `--replace` at the next login |
| 这台设备还在线：有一个手动运行的 whale daemon，… (This device is still online: there is a whale daemon run by hand, …) | `whale stop` cannot stop it; press Ctrl-C where it is running. For one started by Homebrew use `brew services stop whalebridge` |
| 没有完成：… (Not completed: …) | Finish it by hand as the text after it says. Usually that means removing the device in the console, or deleting a file |
| 下一步：程序本身由包管理器安装，请再用它卸载：… (Next step: the program itself was installed by a package manager; please also uninstall it with that: …) | Do as it says |

## Windows

The Windows version is experimental: the program and its service have only really been run on GitHub's Windows Server machines, not on a personal Windows computer. If you run into problems, use `whale --user login` plus `whale --user daemon` first, and report what you see to us.

## Self-hosted hub

- **The login says that GitHub login is not configured**: the OAuth App has not been filled in yet.
- **`login` and `public` are refused**: `hub.yaml` has no `tunnel.domain`, or the wildcard domain's DNS, certificate and reverse proxy have not all been set up together.
- **A `link` address answers 505**: the reverse proxy must forward upgrade requests with HTTP/1.1.
- **An administrator does not see the administration page**: an entry in `admins` made up only of digits is treated only as a numeric GitHub ID.
- **`whale update` says that the manifest has no valid signature**: the program only trusts the built-in release public key.

For deployment and upgrades see the [operations manual](../operations.md) (in Chinese).

## Collecting diagnostic information

```sh
whale version
whale doctor
whale netcheck
whale status            # delete the “地址” (Address) line
whale logs -n 200
```

Also state the system and architecture, how it was installed, whether you use the official hub or a self-hosted one, and at which step you saw which exact words.

**Delete these before you post anything:**

- The addresses of `link` services; they are equivalent to passwords. They appear in `whale status`, `whale service list` and the JSON of both.
- API keys (beginning with `wbk_`).
- Orca's access links and QR codes, and the entire output of `whale pair`.
- Any file from the state directory, `identity.key` above all.

By design the log does not record addresses and keys; please still read it through before posting.

If you have already posted it: replace the address with `whale service address <服务> --renew` (`<service>`), revoke the API key in the console, and if a device's private key has leaked, revoke that device and log in again.

To ask a question see [SUPPORT.md](../../SUPPORT.md) (in Chinese). For security problems use a [private report](../../SECURITY.md) (in Chinese); do not open a public issue.
