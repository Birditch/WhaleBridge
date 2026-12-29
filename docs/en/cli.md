# Command-line reference

> This is a translation of [the Chinese original](../cli.md). Where the two differ, the Chinese text is the reference.

This document lists every command of `whale` 0.5. The options, output and exit codes are taken from the program itself; the device names, addresses and IDs in the examples are made up.

- If this is your first time, read the [guide](guide.md). If something went wrong, read [troubleshooting](troubleshooting.md).
- If you come from 0.3 and find that a command is gone, read [upgrading from 0.3 to 0.4](migration.md#upgrading-from-03-to-04).

## General rules

- The usage is `whale [--system|--user] [--color=…] <命令> [参数]` (`<command> [arguments]`). Running `whale` without a command lists all commands.
- `whale <命令> -h`, `--help` and `whale help <命令>` show the same text.
- Options can be written with one hyphen or two (`-json` is the same as `--json`), and can come before or after the arguments. Anything after `--` is no longer treated as an option.
- Results go to standard output, errors go to standard error.
- **How to write a service**: a service on this device is written by its name (`ssh`); one on another device is written `设备名/服务名` (device name/service name), as in `mini/ssh`; the service's ID (`s-…`) also works. If you write only the name and more than one other device provides a service with that name, the command fails and lists the forms you can use.
- **How to write a device**: its name, or its ID (`d-…`). When the name contains spaces or other special characters, the ID is easier.

### Who an installation belongs to: `--system` and `--user`

These two options can only be written **before** the command, for example `sudo whale --system status`. They decide which login state and which background service the command works on.

| Platform | The current user's (`--user`) | The whole machine's (`--system`) | When neither is written |
|---|---|---|---|
| macOS | Login item (LaunchAgent) | None; writing it exits with 2 | The user's |
| Linux | systemd user service | systemd system service, provided by the deb or rpm package | The machine's when running as root with the system unit installed, otherwise the user's |
| Windows (experimental) | No automatic background service; run `whale daemon` yourself | Windows service | The machine's in an administrator terminal, otherwise the user's |

The environment variable `WHALE_SCOPE=system` or `user` does the same; what is written in the command takes precedence.

### Colour

Seen in a terminal, the output has colour: green is in order, yellow is waiting, stopped or worth a look, red is broken, cyan is a command you can type or an address you can open, names and headings are bold, and labels are faint. Colour only makes it quicker to read; the words and marks (such as `✓` and `✗`) are the same with and without it. The colours are the terminal's own basic ones and read well on a dark and on a light background.

What goes to a file, a pipe or a log has no colour. Standard output and standard error are judged separately: with `whale status > file` the file has no colour, while an error shown on the screen at the same time still does.

To decide for yourself, write `--color` **before** the command, like `--system`, for example `whale --color=never status`:

| Value | Effect |
|---|---|
| `auto` | Default: colour for what goes to a terminal, none for the rest |
| `always` | Colour wherever it goes, for example `whale --color=always status \| less -R` |
| `never` | None |

Environment variables can decide as well. When several are set, the first in this list applies:

1. `--color` in the command.
2. `WHALE_COLOR`, with the same values as `--color`. A wrong value is mentioned once and treated as `auto`.
3. `FORCE_COLOR` or `CLICOLOR_FORCE`: the same as `always`. Empty, `0` and `false` do not count.
4. `NO_COLOR`: no colour when it is not empty. `TERM=dumb` does the same.

What programs read is not affected by any of this and never has colour: the output of `--json`, the address printed by `whale service address`, logs, and what the background service says. When `whale version` goes to a pipe it has colour only if `--color=always` is written out; the environment variables do not count, because other programs read this line during installation and updates.

Where a Windows console is too old to show colour, there is none, and no stray characters appear either.

### Exit codes

| Exit code | Meaning |
|---|---|
| 0 | Success |
| 1 | Failure for a reason that is not one of those below. It is also 1 when a check of `whale doctor` does not pass, or when `whale uninstall` leaves something unfinished |
| 2 | Wrong usage: an option, argument or value is wrong, or a required `--yes` is missing in a script |
| 3 | This computer is not logged in, or has been logged out |
| 4 | No permission: the hub refused, or administrator rights are needed |
| 5 | The hub or relay cannot be reached, or it is temporarily unavailable, or requests are too frequent |
| 6 | The given service or device was not found |
| 7 | Conflict or limit reached: a duplicate name, a number limit exceeded, an ambiguous name, or a target given to `whale up` that differs from the existing service |
| 78 | Appears only with the system-level background service: the machine is not logged in yet, so there is nothing to run. The systemd unit uses this to stop starting it again and again |

`whale status` returns 0 whenever it could run at all. Read its output to see whether the device is online.

### `--json`

Commands with `--json` write one JSON object to standard output. Most fields without a value are omitted, so scripts must not assume that they are always present. The `address` of a `link` service is equivalent to a password; do not write it to logs.

### Which permissions are needed

Apart from `login`, `up`, `setup`, `status`, `doctor`, `netcheck`, `facts`, `logs`, `stop`, `update`, `uninstall`, `version` and `service templates`, all everyday commands require this computer to be logged in, and otherwise exit with 3. "Permissions" below states only additional requirements. When you work on a system-level installation, every command needs administrator rights (on Linux, add `sudo`).

## Logging in and out

### whale login

```text
whale login [选项]
```

(`[选项]`: options.)

Logs this computer in to the hub, and installs and starts the background service. Running it again when already logged in has no side effects: it checks the background service, renews the certificate if needed, and then shows the status.

Only one command logs this computer in at a time. While another `whale login` or `whale up` has not finished, a later one says that it is waiting, and then carries on from what it finds: a computer that is logged in by then is not enrolled a second time.

Logging in tells the hub the basic facts about this computer (its system, versions, time zone and so on), so that the cause can be found when something goes wrong. A line says so before anything is sent. What is sent is exactly what [`whale facts`](#whale-facts) shows.

| Option | Effect |
|---|---|
| `--name 名字` (name) | What this device is called in the account; the default is the computer's name. 1–48 characters, no `/` |
| `--hub 地址` (address) | The hub's address, by default `https://whalebridge.dev`. It must be `https://`; only loopback addresses can use `http://` |
| `--replace` | Take over from the device of the same name in the account: its old key stops working immediately, its services and addresses do not change |
| `--no-service` | Only log in, do not install the background service; run `whale daemon` yourself afterwards |
| `--allow-sleep` | macOS: allow idle sleep even while on mains power. To change it back use `--allow-sleep=false`; it can be changed at any time after login. On battery with the lid closed the program does not keep the computer from sleeping, whatever this option says |
| `--json` | Print the result as JSON, with the same fields as [`whale status --json`](#whale-status); progress messages go to standard error |

Without an API key, the terminal shows an address and a code:

```text
请在浏览器里打开下面的地址（用哪台设备都行），用 GitHub 登录并确认这台电脑：

  https://bridge.example.com/link?code=ABCD-EFGH

验证码  ABCD-EFGH
等待确认…（Ctrl-C 取消）
```

(In English: "Open the address below in a browser (on any device), log in with GitHub and confirm this computer:", "Code ABCD-EFGH", "Waiting for confirmation… (Ctrl-C to cancel)".)

When `WHALE_KEY` is set, no browser is opened and this API key is used to log in. The key needs the `enroll` permission and is not saved after use.

### whale up

```text
whale up [模板] [端口|主机:端口] [选项]
```

(`[模板]`: template; `[端口|主机:端口]`: port or host:port; `[选项]`: options.)

Without a template it is exactly the same as `whale login`, with the same options. With a template, it also exposes that service after logging in, for example `whale up web 3000`.

When a service exposed with this template already exists, no second one is added:

- No target was given, or the target given is the same as that of the existing service: nothing is changed, the status is shown as usual, and it exits with 0.
- The target given differs from that of the existing service: **the existing service is not changed**. The command states where it leads now and which command to use, and exits with 7. For example, if port 3000 is already exposed with the `web` template, running `whale up web 8080` neither changes the port nor adds a second service. To change it use `whale service update web --target 8080`; to expose another one use `whale service add web 8080 --name <另一个名字>` (`<another name>`).

With a template, no port, and no service of that template exposed yet, the template's usual port is tried first to see whether a service of that kind answers there, exactly as `whale service add` does; see [there](#whale-service-add). If you answer `q` when asked for the port, the login has already happened and stays; only the service is not exposed, and the command exits with 1.

When the target is wrong (a port outside 1 to 65535, a domain name, a public address), it exits with 2 before logging in and does nothing. `whale up` only exposes services on this machine; when you need options such as `--allow-lan` or `--mode`, use `whale service add`.

### whale setup

```text
whale setup
```

Questions and answers in the terminal: log in, choose a template, enter a port. It cannot be used in scripts; without a terminal it exits with 2.

### whale logout

```text
whale logout [--force]
```

Revokes this computer's key, stops the background service, and deletes the private key and certificate on this machine. The device's place in the account, its services and its addresses are all kept; running `whale login` again restores it.

When the hub cannot be reached, nothing is changed. With `--force` the key on this machine is still deleted, but the enrolment at the hub stays valid, and the next login needs `--replace`.

## Services

### whale service add

```text
whale service add <模板> [端口|主机:端口] [选项]
```

(`<模板>`: template; `[端口|主机:端口]`: port or host:port; `[选项]`: options.)

Exposes a service. It can only be run on the computer that provides the service; neither the console nor an API key can do it.

When the background service is running, the command waits for it to connect the new service before it returns, at most 8 seconds: once it has returned, the service can be used, with no further waiting. When the target cannot be reached, or the wait runs out, the output says so; when no background service is running it does not wait, and points to `whale start`.

| Option | Effect |
|---|---|
| `--name 名字` (name) | Service name, by default the template's name. 1–32 characters, starting with a lower-case letter, only lower-case letters, digits and hyphens, not ending with a hyphen |
| `--mode 方式` (way) | `private`, `login`, `link` or `public`; the default is decided by the [template](#whale-service-templates) |
| `--allow-lan` | Allow the target to be another machine on the local network |
| `--pool 数量` (number) | Number of connections kept ready at the relay, 1–64; the default is decided by the template |
| `--yes` | Confirm public access. Only relevant to `--mode public` |
| `--json` | Print JSON |

How protocols and ways of access can be combined:

| Protocol | `private` | `login` | `link` | `public` |
|---|---|---|---|---|
| tcp | Yes | — | — | — |
| udp (since 0.5.0) | Yes | — | — | — |
| http | Yes | Needs a domain configured at the hub | — | Needs a domain configured at the hub |
| ws | Yes | — | Yes | — |

When the hub has no domain configured for web services (`tunnel.domain`): a service whose template defaults to `login` is exposed as `private` instead, and the reason is stated; if `--mode login` or `public` was written explicitly, it is refused and exits with 2.

The target can only be an IP address or `localhost`, not any other domain name. By default only this machine's loopback addresses are accepted; `--allow-lan` additionally allows the private ranges (10/8, 172.16/12, 192.168/16, IPv6 ULA) and `100.64.0.0/10`. Public, link-local, multicast and broadcast addresses are never accepted.

```console
$ whale service add ssh
已接出服务 ssh（tcp，私有（同账号设备用 whale connect））→ 127.0.0.1:22
在另一台登录了同一账号的设备上：
  ssh -o ProxyCommand='whale connect mini/ssh --stdio' 用户名@mini
```

(In English: "Exposed service ssh (tcp, private (devices of the same account use whale connect)) → 127.0.0.1:22", "On another device logged in to the same account:". `用户名` is the user name.)

Without a port the template's usual one is used: `ssh` 22, `rdp` 3389, `vnc` 5900, `orca` 6768. Since 0.7.0 that port is tried before the service is exposed, and `whale up <template>` and `whale setup` do the same:

- **A service of that kind answers there**: it is exposed and nothing is asked. `ssh` and `vnc` say what they are as soon as a connection opens (a line starting with `SSH-` or `RFB `), so they can be recognised; `rdp` and `orca` wait to be spoken to, so being able to connect counts.
- **Nothing listens there, or it is a different program**: the command says what it found, for SSH also how to switch it on on this system, and then asks which port the service is on. A port you type is checked the same way; pressing Enter exposes the port named in the question; `q` cancels and exposes nothing.
- **Nobody to ask** (a script, a pipe, or `--json`): nothing is asked, the usual port is exposed and the command exits with 0, as before. What was found is printed as a note at the end of the output, or put in `note` with `--json`.

A port that is written out (`whale service add ssh 2222`) is exposed as written and is not checked: the program behind it may be started later. To change the port afterwards use `whale service update ssh --target 2222`. The check connects to this one port only; no other ports are scanned.

```console
$ whale service add ssh
这台电脑的 22 端口上现在没有程序在等连接：ssh 服务没有打开，或者不在这个端口上。
打开它：系统设置 → 通用 → 共享 → 远程登录。
它在别的端口上吗？输入端口后回车；直接回车就按 22 接出；输入 q 取消： 2222
已接出服务 ssh（tcp，私有（同账号设备用 whale connect））→ 127.0.0.1:2222
在另一台登录了同一账号的设备上：
  ssh -o ProxyCommand='whale connect mini/ssh --stdio' 用户名@mini
```

(In English: "Nothing is waiting for connections on port 22 of this computer: the ssh service is not switched on, or is not on this port.", "Switch it on: System Settings → General → Sharing → Remote Login.", "Is it on another port? Type the port and press Enter; press Enter alone to expose port 22; type q to cancel:".)

```console
$ whale service add tcp 5432 --name db --json
{"address":"","allowLan":false,"id":"s-bn3vgh4k5ezb","mode":"private","name":"db","note":"","proto":"tcp","state":"ready","target":"127.0.0.1:5432","template":"tcp"}
```

`state` is the state of this service when the command returns; for the values see the table under [whale status](#whale-status). It is usually `ready` (reachable), `target_down` (the target cannot be reached) or `not_served` (the background service has not connected it yet). It is empty when no background service is running.

### whale service list

```text
whale service list [--all] [--json]
```

Lists the services this device provides. `--all` lists those of the whole account, by device.

```console
$ whale service list --all
mini（这一台）  在线  whale 0.7.1 darwin/arm64
    ssh            tcp   私有，可以访问
    db             tcp   私有，目标没有在运行
studio  在线  whale 0.7.1 linux/amd64
    web            http  登录后访问，可以访问
```

(In English: `这一台`: this one; `在线`: online; `私有，可以访问`: private, reachable; `私有，目标没有在运行`: private, the target is not running; `登录后访问，可以访问`: after login, reachable.)

The `link`, `login` and `public` addresses of other devices are not shown here; look them up in the console.

JSON: without `--all` it is `{"device":{"id":…,"name":…},"services":[…]}`, with `--all` it is `{"devices":[…]}`.

### whale service info

```text
whale service info <服务> [--json]
```

(`<服务>`: service.)

The state, target and address of one service. For a service provided by another device the target and address are not visible; the command to connect to it is given instead.

```console
$ whale service info ssh --json
{"id":"s-dy7ajdgy2n42","name":"ssh","proto":"tcp","mode":"private","state":"ready","paused":false,"target":"127.0.0.1:22","template":"ssh","local":"reachable","up":0,"down":0,"streams":0}
```

For the values of `state` see [`whale status`](#whale-status).

### whale service update

```text
whale service update <服务> [选项]
```

(`<服务>`: service; `[选项]`: options.)

| Option | Effect |
|---|---|
| `--name 名字` (name) | Rename. The outward address does not change; `whale connect` has to use the new name |
| `--mode 方式` (way) | Change the way of access. Changing to `public` needs confirmation or `--yes` |
| `--allow 名单` (list) | Allow only these devices to access it with `whale connect`, separated by commas, at most 64; `all` means every device in the account |
| `--target 目标` (target) | Change the port, or `主机:端口` (host:port) |
| `--allow-lan` | Allow the target to be on the local network. `--allow-lan=false` takes it back |
| `--pool 数量` (number) | Change the number of connections kept ready, 1–64 |
| `--yes` | Confirm public access |
| `--json` | Print JSON |

Only services of this device can be changed; otherwise it exits with 4. After a change to the target, the local network switch or the number of connections, the background service switches to the new settings within a few seconds. Connections in progress on this service are dropped once; other services are not affected.

In the output of `service update`, `service info` and `service list` the allow list is shown by device name; in `--json` it holds device IDs (`d-…`), which do not change when a device is renamed. The device that provides the service can always access it and is not in its own list; a list that names only that device means that no other device has access.

### whale service disable, enable

```text
whale service disable <服务>
whale service enable <服务>
```

(`<服务>`: service.)

`disable` pauses: connections in progress are dropped immediately, the address and settings are kept. `enable` resumes, and the background service connects it again within one minute. They only work on services of this device; for those of other devices, use the console.

### whale service remove

```text
whale service remove <服务> [--yes]
```

(`<服务>`: service.)

Removes the service; its address becomes invalid permanently. It asks first; without a terminal, `--yes` is required.

### whale service address

```text
whale service address <服务> [--renew] [--yes] [--json]
```

(`<服务>`: service.)

Prints only the address, which is convenient for scripts. A `private` service has no address; the command to connect to it is shown instead. `--renew` switches to a new address: the old one becomes invalid immediately and all connections made through it are dropped. It asks first; without a terminal, `--yes` is required.

JSON: `{"address":…,"id":…,"mode":…,"name":…}`.

### whale service templates

```text
whale service templates [--json]
```

A template is only a set of defaults: protocol, port and way of access.

| Template | Use | Protocol | Default way of access | Default port | Connections kept ready |
|---|---|---|---|---|---|
| `ssh` | SSH login | tcp | `private` | 22 | 2 |
| `web` | Web applications, development servers | http | `login` | Must be given | 4 |
| `api` | HTTP interfaces called by programs | http | `private` | Must be given | 4 |
| `ws` | WebSocket services | ws | `private` | Must be given | 4 |
| `nas` | Administration pages of devices such as NAS units and routers | http | `login` | Must be given | 4 |
| `rdp` | Windows Remote Desktop | tcp | `private` | 3389 | 2 |
| `vnc` | VNC, macOS Screen Sharing | tcp | `private` | 5900 | 2 |
| `tcp` | Any other TCP service | tcp | `private` | Must be given | 4 |
| `udp` | Any UDP service: game servers, DNS, WireGuard, programs you wrote yourself | udp | `private` | Must be given | 2 |
| `orca` | Remote access for Orca | ws | `link` | 6768 | 8 |

The `udp` template is available since 0.5.0. 0.4.0 and earlier do not have it: `whale service add udp` exits with 2, so run `whale update` first. UDP services have only one way of access, `private`; for how to use them see the [guide](guide.md#udp-services).

## Access

### whale connect

```text
whale connect <服务> [--listen 地址 [--pool 数量] | --stdio] [--direct auto|off|only]
```

(`<服务>`: service; `地址`: address; `数量`: number.)

Connects to a service of another device in the account. The command keeps running; press Ctrl-C to end it.

| Option | Effect |
|---|---|
| `--listen 127.0.0.1:端口` (port) | Listening address on this machine; it can only be a loopback address. When omitted, the system picks a free port. For a UDP service it listens on a UDP port |
| `--pool 数量` (number) | Number of connections kept ready at the relay, 1–16, 4 by default. Cannot be combined with `--stdio`, and is of no use for a UDP service |
| `--stdio` | Do not listen on a port, but connect one connection to standard input and output, for the `ProxyCommand` of `ssh`. Cannot be used with a UDP service |
| `--direct 方式` (way) | Since 0.5.0. Which path the data between this command and the other computer takes, this time: `auto` [connects directly](guide.md#direct-connections) when the two can reach each other and goes through the relay when they cannot (the default); `off` only goes through the relay; `only` only goes directly, and connections to the local port are simply closed until the direct connection has been established |

```console
$ whale connect mini/db --listen 127.0.0.1:15432
已接上 mini/db（tcp）。连接本机的 127.0.0.1:15432 就是连接它。Ctrl-C 结束。
端到端探测通过，3 ms。
```

(In English: "Connected to mini/db (tcp). Connecting to 127.0.0.1:15432 on this machine is connecting to it. Ctrl-C ends it.", "End-to-end probe passed, 3 ms.")

When the probe fails the port is open all the same, and works as soon as the other side has recovered.

Since 0.5.0 the command also says which path the data takes, one line for every change:

```console
$ whale connect mini/game --listen 127.0.0.1:27015
已接上 mini/game（udp）。发到本机 127.0.0.1:27015 的 UDP 数据报就是发给它的。Ctrl-C 结束。
已直连（跨公网），往返 12 ms。之后的连接不经过中继。
```

(In English: "Connected to mini/game (udp). UDP datagrams sent to 127.0.0.1:27015 on this machine are sent to it. Ctrl-C ends it.", "Connected directly (across the public internet), round trip 12 ms. Connections from now on do not go through the relay.")

| Line | Meaning |
|---|---|
| `已直连（同一个网络内）`, `已直连（跨公网）` (Connected directly (within the same network), connected directly (across the public internet)) | Connections made from now on go straight to the other computer and do not go through the relay |
| `直连断开，之后的连接经中继；能直连时会自动换回来。` (The direct connection broke; connections from now on go through the relay; it changes back automatically when a direct connection is possible.) | The path between the two computers broke, or the relay took its permission back (the service was paused, the device was revoked, the relay restarted) |
| `没能直连：两端之间打不通。数据经中继转发，不影响使用。` (No direct connection: the two ends cannot reach each other directly. The data is forwarded through the relay; this does not get in the way of using it.) | It was tried, and the networks on the two sides do not let them reach each other directly. It is tried again after a while, at longer and longer intervals, at most 15 minutes |
| `没有直连：<原因>。数据经中继转发。` (Not connected directly: <reason>. The data is forwarded through the relay.) | This side, the other side or the relay has turned direct connections off, or the relay's version cannot arrange them yet |

`--stdio` does not write these lines to standard output, so that they do not get mixed into the data. It opens only one connection each time and waits for a direct connection for at most 0.8 seconds. If it waited last time and did not get one, it does not wait again for the next half hour, or until a direct connection has succeeded once.

`--pool` decides how long a **new** connection waits; connections that are already established are not affected by it. Every new connection to the local port either takes one of the connections kept ready, or has one made for it on the spot (a TCP and a TLS handshake with the relay); the one that was taken is replaced at once. As long as no more connections are opened at the same moment than `--pool`, none of them waits. With 20 ms to the relay and back, making one on the spot costs a little over 30 ms; the figures are in the [performance record](../performance.md#whale-connect-预先保持几条连接) (in Chinese). Two things to know:

- The other end has a number of its own: how many connections the other device keeps ready for this service is decided there, by `whale service add --pool` (4 by default for the `tcp`, `api` and `ws` templates, 2 for `ssh`, `rdp` and `vnc`). Connections opened at the same moment beyond that number wait for the other device to make one, and no number on this end saves that.
- Every connection kept ready is one the relay holds open for you with nothing on it, out of an allowance it has for everybody. Do not raise the number without that much concurrency; a use that opens a single connection (one SSH session, say) needs no more than `--pool 1`.

Permissions: this device must be in the service's allow list; by default the list is all devices in the account. The relay checks this for every connection.

### whale ping

```text
whale ping <服务> [-c 次数] [--json]
```

(`<服务>`: service; `次数`: number of times.)

An end-to-end probe: it really connects to the target port once, through the relay and the other device, but transfers no application data. `-c` is 1 to 100, by default 3.

- A service of another device: started from this computer, taking the same path as `whale connect`.
- A service this device provides: started by the relay; the time does not include the way from the visitor to the relay.

```console
$ whale ping mini/ssh
mini/ssh：通，21.0 ms
mini/ssh：通，20.4 ms
mini/ssh：通，20.9 ms
（探测从这台电脑发起：这里 → 中继 → 对方设备 → 目标端口，包含 TCP 和 TLS 建立）
```

(In English: `通`: reachable; "(The probe starts from this computer: here → relay → other device → target port, including TCP and TLS setup)".)

```console
$ whale ping ssh --json -c 1
{"device":"mini","failed":0,"path":"from_relay","sent":1,"service":"ssh","tries":[{"ok":true,"ms":0.149}]}
```

`path` is `from_this_device` or `from_relay`. It only proves that the target port accepted the connection, not that the program behind it works properly.

### whale pair

```text
whale pair [--mobile] [-- 传给 orca 的选项]
```

(`传给 orca 的选项`: options passed to orca.)

A helper command for the Orca template, see [the Orca template](../orca-integration.md) (in Chinese). It runs the real `orca pair` on this computer and leaves a pairing record in Orca.

## Devices

### whale device list

```text
whale device list [--json]
```

Lists the devices in the account, whether they are online, and how many services they have. The JSON is `{"devices":[…]}`.

### whale device info

```text
whale device info [设备] [--json]
```

(`[设备]`: device.)

Details of one device, by default this one.

```console
$ whale device info
mini（这一台）  在线  whale 0.7.1 darwin/arm64
  ID    d-k4q3p8zexfd5
  登记  2026-12-24
  证书  2027-12-24 到期，到期前自动续期
  延迟  到中继往返 18 ms
  服务  ssh（tcp，私有）可以访问
```

(In English, line by line: "mini (this one) online"; "ID"; "Enrolled 2026-12-24"; "Certificate expires 2027-12-24, renewed automatically before that"; "Latency round trip to the relay 18 ms"; "Services ssh (tcp, private) reachable".)

### whale device rename

```text
whale device rename <新名字>
```

(`<新名字>`: new name.)

Renames **this** device. Other devices are renamed in the console. After a rename, any `whale connect 旧名字/…` (old name) written in scripts with the old name stops working.

### whale device revoke

```text
whale device revoke [设备] [--yes]
```

(`[设备]`: device.)

Revokes a device's key. It is disconnected immediately; the device and its services stay in the account, waiting for it to log in again. Without a device it is the same as `whale logout`.

Permissions: revoking another device needs the credentials of the account itself. Put an API key with the `manage` permission into `WHALE_KEY`, or do it in the console; otherwise it exits with 4. Devices cannot revoke each other.

## Background service and logs

### whale start, stop, restart

```text
whale start
whale stop
whale restart
```

- `start` starts the background service, installing it first if it is not installed, and makes it start automatically. The user-level one starts at login, the system-level one at boot.
- `stop` stops it and turns off the automatic start; the login is kept. `whale down` is an alias for it. It cannot stop a `whale daemon` that you run yourself; in that case it says that the device is still online, and exits with 1.
- `restart` starts it again; connections in progress are dropped once.

### whale logs

```text
whale logs [-n 行数] [-f]
```

(`行数`: number of lines.)

Shows the last lines of the background service's log, 80 by default. `-f` keeps showing new content. On macOS it reads the log file, on Linux the systemd journal. When the background service has never been started, it exits with 1.

### whale daemon

```text
whale daemon [--wait]
```

Runs the body of the background service in the foreground, with the log going to the terminal. Use it after logging in with `--no-service`, or when you hand it to a service manager of your own. When it switches to a new version it exits by itself and has to be started again by the service manager. For one login only one of them works at a time; any further one waits until the previous one has ended. On Linux, the system-level one is not allowed to be run directly as root.

When this computer is not logged in, `whale daemon` has nothing to run and ends (the user's own background service also cancels the registration that `whale login` installed). Some service managers start it whether or not there is a login, and start it again when it ends, so it all repeats every few seconds. For this case use `--wait`:

- Without a login it does not end; it says so once in the log and then waits. After `whale login --no-service` it connects by itself, without being restarted.
- It does not cancel any registration: it was started by another service manager, and that registration is not its own to manage.
- Once it is working it behaves as without `--wait`: it ends when it switches to a new version, or when this computer logs out or logs in again, and is started again by the service manager.

`brew services start whalebridge` of Homebrew uses exactly `whale daemon --wait`. The background service that `whale login` installs itself does not need it.

## Status and diagnosis

### whale status

```text
whale status [--json]
```

How this device and its services are doing now. Whether they are online comes from the hub, that is, from what the relay actually sees.

```console
$ whale status
鲸桥 0.7.1
  这台设备  mini（账号 alice）
  状态      已连上中继 relay.example.com:24443
  后台服务  运行中（进程 4242），登录后自动启动
  日志      /Users/alice/Library/Logs/WhaleBridge/whale.log
  服务      ssh（tcp，私有（同账号设备用 whale connect））
            状态  可以访问
            目标  127.0.0.1:22
  睡眠      接着电源时不闲置睡眠；用电池时只在开着盖子、有人连接的时候保持唤醒。用电池并且合上盖子，或者电量不到 20% 时，这个程序不拦着电脑睡眠。接着电源时也允许睡眠：whale login --allow-sleep
  证书      2027-12-24 到期，到期前自动续期
```

(In English, line by line: "WhaleBridge 0.7.1"; "This device: mini (account alice)"; "State: connected to relay relay.example.com:24443"; "Background service: running (process 4242), starts automatically after login"; "Log"; "Services: ssh (tcp, private (devices of the same account use whale connect))"; "State: reachable"; "Target: 127.0.0.1:22"; "Sleep: no idle sleep while on mains power; on battery kept awake only while the lid is open and someone is connected. On battery with the lid closed, or with the battery below 20%, this program does not keep the computer from sleeping. To allow sleep on mains power too: whale login --allow-sleep"; "Certificate: expires 2027-12-24, renewed automatically before that".)

The main JSON fields:

| Field | Meaning |
|---|---|
| `version` | Version of the program on this machine |
| `enrolled`, `signedOut` | Whether it has ever been logged in; whether it has been logged out |
| `id`, `name`, `account`, `hub`, `relay` | Device ID, name, account, hub, relay |
| `online` | Whether the relay has a connection from this device |
| `services[]` | One entry per service, see the table below |
| `agent` | Background service: `installed`, `running`, `pid`, `scope` (`user` or `system`); `disabled` when it was turned off in the system settings, `byHand` when it is run by hand |
| `certificate`, `certificateExpired` | Expiry date of the certificate; whether it has expired |
| `offered`, `skipped`, `autoUpdate`, `managed` | The new version offered by the hub, the version that was skipped, whether updates are automatic, which package manager manages it |
| `awake` | macOS: `mains` or `never` (idle sleep is allowed) |
| `tunnel` | The domain the hub uses for web services; absent when not configured |
| `usage` | Traffic this month: `period`, `bytes`, `quota` (this account's own monthly quota; 0 means no limit); `spare` when the account holds traffic packs (the bytes left in them); `plan` (the plan's name) and `planUntil` (when it ends; absent for a plan with no end date) when it holds a plan |
| `problem`, `reason` | Why the hub could not be asked, and the code for it |

Values of `reason`: `unreachable`, `device_removed`, `device_revoked`, `account_disabled`, `unverified`, `clock`, `rate_limited`, `busy`, `unavailable`, `upgrade_required`, `state`, `error`.

Fields of a service: `id`, `name`, `proto`, `mode`, `state`, `paused`, `address`, `allow` (IDs of the allowed devices), `target`, `allowLan`, `template`, `local` (whether this machine can connect to the target: `reachable` or `unreachable`), `up`, `down`, `streams`, `trouble`.

Since 0.5.0 a service has one more field, `direct`: how many computers are [connected directly](guide.md#direct-connections) to it at the moment. When it is not 0, the text output has one more line below this service:

```text
            直连  有 1 台电脑正和它直连，它们之间的数据不经过中继，也不计入上面的流量和额度
```

(In English: "Direct connections: 1 computer is connected directly to it; the data between them does not go through the relay, and does not count towards the traffic and quota above".)

`up`, `down`, `streams` and `usage` only count the part that goes through the relay. When `whale.yaml` contains `direct: off`, the top level has `"direct":"off"`, and the text output has one more line, `“直连 已关闭”` ("Direct connections: turned off").

| `state` | Meaning |
|---|---|
| `ready` | Reachable |
| `paused` | Paused |
| `quota` | The account's traffic quota for this month is used up |
| `device_offline` | The device is not connected to the relay |
| `not_served` | The device is online but has not connected this service |
| `new` | Just registered, has never been connected yet |
| `target_down` | The target program cannot be reached |
| `no_slots` | No free connection at the moment |

When not logged in:

```json
{"version":"0.7.1","enrolled":false,"online":false,"services":[],"agent":{"installed":false,"running":false,"scope":"user"},"autoUpdate":false}
```

### whale facts

```text
whale facts [--json]
```

What this computer tells the hub about itself. It is sent when you log in, and again by the background service when something has changed. You and the hub's administrators can see it. This command only shows it: it sends nothing, and it works without being logged in.

```console
$ whale facts
这台电脑会告诉门户的全部情况：
  系统        macOS 27.2.1
  系统类型    darwin
  内核        27.2.0
  处理器      arm64，12 个
  内存        32 GiB
  虚拟环境    没有发现虚拟机或容器
  时区        Asia/Shanghai
  时差        UTC+08:00
  语言        zh_CN.UTF-8
  鲸桥版本    0.7.1
  安装方式    Homebrew
  服务归谁    你自己的后台服务
  服务由谁管  launchd
  直连        允许
  自动更新    开着
```

(In English, line by line: "Everything this computer tells the hub"; "System"; "Kind of system"; "Kernel"; "Processor: arm64, 12 of them"; "Memory"; "Virtual environment: no virtual machine or container found"; "Time zone"; "Offset from UTC"; "Language"; "WhaleBridge version"; "Installed with"; "Whose service: your own background service"; "Service kept running by"; "Direct connections: allowed"; "Automatic updates: on". A few lines of explanation follow and are left out here.)

What cannot be determined is shown as `看不出来` ("cannot tell"). `--json` prints exactly what the hub is sent:

| Field | Meaning |
|---|---|
| `system`, `release`, `kernel` | `darwin`, `linux` or `windows`; the name and version of the system as people know it; the kernel version |
| `arch`, `cpus`, `memoryGiB` | Architecture and number of processors; memory, rounded to whole GiB |
| `version`, `package` | The version of WhaleBridge; how it was installed: `homebrew`, `scoop`, `deb`, `rpm`, `msi`, `script` (the install script), or `file` (any other way) |
| `scope`, `manager` | Whether the background service is a `user` or a `system` one; what keeps it running: `launchd`, `systemd`, `windows` or `none` |
| `virtual` | `container`, `wsl`, `vm` or `none` |
| `zone`, `offset`, `locale` | Time zone, offset from UTC, language of the interface |
| `direct`, `update` | Direct connections and automatic updates: `on` or `off` |

An empty string or 0 means that it cannot be determined. What is deliberately not sent is listed in the [security model](security.md#facts-about-this-computer).

### whale doctor

```text
whale doctor [--json]
whale doctor -config <文件>
```

(`<文件>`: file.)

Checks layer by layer: the program, login, state file, certificate, background service, hub, relay, whether the device is online, and for each service its target and the end-to-end path. Items that do not pass come with advice. It returns 0 when everything passes, otherwise 1.

```console
$ whale doctor
✓ 程序：WhaleBridge 0.7.1 darwin arm64 go1.27.5
✓ 登录：已登录为 mini，门户 https://bridge.example.com
✓ 中继：relay.example.com:24443 可达，接受这台电脑的证书（TCP 18 ms，TLS 41 ms）
✓ 服务 ssh：端到端探测通过（中继 → 这台设备 → 127.0.0.1:22，19 ms），私有
✗ 服务 db：目标 127.0.0.1:5432 连不上：那个程序没有在运行，或者不在这个端口上
    → 启动它，或 whale service update db --target 改到对的端口

有 1 项没有通过。
```

(In English, line by line: "Program: …"; "Login: logged in as mini, hub https://bridge.example.com"; "Relay: relay.example.com:24443 reachable, accepts this computer's certificate (TCP 18 ms, TLS 41 ms)"; "Service ssh: end-to-end probe passed (relay → this device → 127.0.0.1:22, 19 ms), private"; "Service db: target 127.0.0.1:5432 cannot be reached: the program is not running, or is not on this port"; "→ start it, or change to the right port with whale service update db --target"; "1 item did not pass.")

(Some items in the middle are left out.) JSON: `{"ok":false,"checks":[{"check":"服务 db","ok":false,"detail":"…","fix":"…"}]}`.

`-config` is for the access side of a [manual configuration](#commands-for-manual-configuration).

### whale netcheck

```text
whale netcheck [--json]
```

Checks the network to the hub and the relay. It does not need a login; when logged in, it also does one handshake with the relay using this machine's certificate. When it does not pass, it exits with 5.

```console
$ whale netcheck
门户 https://bridge.example.com
  解析    203.0.113.10
  HTTPS   通，62 ms（含连接建立）
  时钟    和门户一致
中继 relay.example.com:24443
  解析    203.0.113.10
  TCP     18.2 ms（约等于一次往返）
  TLS 1.3 40.9 ms（含 TCP），协议 wb2
  证书    中继接受这台电脑的证书
本机网络
  IPv4 有可用地址，IPv6 没有可用地址
```

(In English, line by line: "Hub"; "Resolution"; "HTTPS: reachable, 62 ms (including connection setup)"; "Clock: agrees with the hub"; "Relay"; "Resolution"; "TCP: 18.2 ms (about one round trip)"; "TLS 1.3: 40.9 ms (including TCP), protocol wb2"; "Certificate: the relay accepts this computer's certificate"; "Local network"; "IPv4 has a usable address, IPv6 has no usable address".)

When an HTTP proxy is set, it points out that access to the hub goes through the proxy and the tunnel to the relay does not. The JSON has five fields: `hub`, `relay`, `ipv4`, `ipv6`, `proxy`.

Since 0.5.0 there is one more item, `“直连”` ("Direct connection"); in the JSON it is `direct`:

```console
直连（两台电脑之间的数据不经过中继）
  UDP     中继有回应，它看到这台电脑的地址是 198.51.100.7:51820
          这台电脑在路由器后面。和另一台电脑能不能直连还要看对方的网络；连不成时数据经中继，不影响使用
```

(In English, line by line: "Direct connection (the data between two computers does not go through the relay)"; "UDP: the relay answers; the address it sees this computer at is 198.51.100.7:51820"; "This computer is behind a router. Whether it can connect directly to another computer also depends on the other side's network; when it cannot, the data goes through the relay, and this does not get in the way of using it".)

| Field of `direct` | Meaning |
|---|---|
| `ok` | The relay answers over UDP. No answer does not count as a failed check: this network does not allow UDP, or the relay has not opened its UDP port, and in that case only computers on the same local network can connect directly |
| `seen` | The addresses from which the relay sees this computer's datagrams come |
| `public` | That is this computer's own address, with no address translation in between |
| `same` | The relay is on this very computer |
| `off` | `whale.yaml` contains `direct: off`; nothing was checked |

This item can only speak for this end. Whether two computers can connect directly in the end also depends on the network at the other end.

When the relay has been given another address and the one this machine has written down does not work, `whale netcheck`, `whale relay status` and `whale doctor` learn the new address from the hub, check that one instead, and print one more line; in JSON, `relay.formerly` is the old address this machine still has. They only look and change nothing: the background service goes to the new address by itself after some 20 seconds, and `whale login` does so at once. Only versions after 0.8.2 have this.

```console
中继 relay.example.net:24443
  换地址  门户已经把这台电脑换到这里，本机记的还是 relay.example.com:24443。后台服务会自己换过去，也可以运行 whale login 马上换
```

(Address changed: the hub has already moved this computer here, this machine still has relay.example.com:24443 written down. The background service will go there by itself; you can also run whale login to change at once.)

### whale relay list, status

```text
whale relay list [--json]
whale relay status [--json]
```

`list` lists the relays the hub gives to this device; at present every hub has only one. `status` measures the TCP and TLS setup times to it, and whether the relay accepts this computer's certificate.

```console
$ whale relay status --json
{"address":"relay.example.com:24443","connectMs":18.1,"secureMs":40.5,"protocol":"wb2","accepted":true,"ok":true}
```

## Maintenance

### whale update

```text
whale update [--check] [--auto on|off]
```

Downloads the new version from the hub, verifies the signature and SHA-256, and replaces the program after a preflight check. `--check` only checks. `--auto` turns automatic updates on or off and needs a login first. A program installed by a package manager is not updated by the background service. For one installed with Homebrew, `whale update` itself runs `brew update` and `brew upgrade <formula>` (with the Homebrew that installed this program) and then looks at which version the installed program is: it exits with 0 when that is newer; when Homebrew does not have the new version yet, when Homebrew fails, when the command is run as root (which Homebrew refuses) or when its `brew` command cannot be found, it says why and exits with 1. This is there from 0.7.1 on; 0.7.0 and earlier only show the command. For one installed by another package manager such as deb, rpm or MSI, it only shows the corresponding update command. `--check` only checks, whichever it is. On Windows, where it is not run by the system service, it does not update by itself: run `whale update`, then run `whale daemon` again.

### whale uninstall

```text
whale uninstall [--yes]
```

Removes this device from the account (its services and addresses become invalid permanently), stops the background service, and deletes the state, the logs, the PATH setting added by the install script, the program itself, and the directory the install script made if nothing else is in it. It asks first; without a terminal, `--yes` is required. Anything it could not do is listed under `“没有完成：”` ("Not completed:"), and it exits with 1.

### whale version

```text
whale version [--json]
```

`-v` and `--version` do the same.

```json
{"arch":"arm64","go":"go1.27.5","os":"darwin","revision":"","version":"0.7.1"}
```

## Environment variables

| Variable | Effect |
|---|---|
| `WHALE_KEY` | API key (`wbk_…`). `login` and `up` use it to log in (needs `enroll`); `device revoke` uses it to revoke other devices (needs `manage`) |
| `WHALE_HUB` | Hub address, for the first login, and for `update` and `netcheck` when not logged in. `--hub` takes precedence; after login, the hub that was logged in to applies |
| `WHALE_HOME` | Location of the state directory. It is written into the user-level background service |
| `WHALE_SCOPE` | `system` or `user`, see [above](#who-an-installation-belongs-to---system-and---user) |
| `WHALE_COLOR` | `auto` (default), `always` or `never`, see [above](#colour). `NO_COLOR`, `FORCE_COLOR` and `CLICOLOR_FORCE` are honoured too |
| `WHALE_NO_BROWSER` | When not empty, no browser is opened automatically |
| `WHALE_LOG_LEVEL` | `debug`, `info` (default), `warn`, `error` |
| `WHALE_LOG_FORMAT` | `text` (default) or `json`. JSON is one object per line, with `time`, `level`, `msg`; connection events also have `code`, `route`, `peer` |
| `WHALE_ORCA` | Full path of the Orca command line, used only by `whale pair` |

The two log variables only take effect for a process that is run directly; `whale` does not write them into the user-level background service when it installs it. The install script has variables of its own, see [installation](guide.md#installation).

## Commands for manual configuration

The commands below do not use a login; they read and write configuration files directly. They are for running a relay of your own, and for deployments without a hub where you issue the certificates yourself. They are not needed for everyday use. For the configuration keys see the [configuration reference](configuration.md), for the steps see the [operations manual](../operations.md) (in Chinese).

| Command | Effect |
|---|---|
| `whale init` | Generate a new set of configuration and certificates. With `-hub`, generate a relay with a hub |
| `whale issue` | Issue a new identity with the offline CA, and print the `pins` to register at the relay |
| `whale run` | Run one role according to a configuration file (relay, device side or access side) |
| `whale check` | Validate the configuration and certificates without starting. On success, print the role, the number of tunnels and the expiry date of the certificate |
| `whale health` | Ask a running relay for its health once, for use by a container's health check |
| `whale diagnose` | Print diagnostic information of a running relay |
| `whale probe` | Device side: check whether the fixed targets can be reached |
| `whale doctor -config` | Access side: check the complete path through the relay to the target |

`run`, `check`, `health`, `diagnose` and `probe` have the same options: `-config 文件` (file; default `bridge.yaml`); `-container` is only for a relay that runs in a dedicated Docker network.

Options of `init`:

| Option | Default | Effect |
|---|---|---|
| `-dir` | `kit` | New directory |
| `-server` | `127.0.0.1:24443` | Domain name or IP of the relay, plus port |
| `-listen` | `127.0.0.1:24443` | Listening address of the relay |
| `-admin` | `127.0.0.1:19441` | Loopback address of the admin endpoint |
| `-alt` | None | Additional domain names or IPs in the relay's certificate, separated by commas |
| `-route` | `orca` | Tunnel ID |
| `-target` | None | Fixed target `host:port` on the computer being connected to |
| `-local` | `127.0.0.1:17681` | Listening address of the access side |
| `-hub` | None | With a hub: the address at which the hub is visited |
| `-web` | `127.0.0.1:19480` | With a hub: the loopback address the hub listens on |

Options of `issue`: `-ca` (directory of the offline CA), `-role` (`device`, `access` or `relay`), `-id` (ID of the new identity), and `-dir`, `-server`, `-alt`, `-route`, `-target`, `-local` with the same meaning as above.
