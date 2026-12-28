# User guide

> This is a translation of [the Chinese original](../guide.md). Where the two differ, the Chinese text is the reference.

This document goes from installing to uninstalling and applies to `whale` 0.7. All options of every command are in the [command line reference](cli.md). If something goes wrong, see [Troubleshooting](troubleshooting.md).

> 0.2.0 is used in a completely different way, and this document does not apply to it. If you come from an old version, read [Migration](migration.md) first.

A few words:

- **Device**: a computer on which `whale` is logged in.
- **Service**: an entry point to a program on a device, for example SSH on port 22. Others can only connect to the ones you name and expose.
- **Hub**: the website that manages accounts, devices and services. It also provides the console. The official hub is at `https://whalebridge.dev`; you can also [run your own](self-hosting.md).
- **Relay**: the server that forwards traffic. At present it is on the same machine as the hub.

Contents: [Installation](#installation) · [Logging in](#logging-in) · [Exposing services](#exposing-services) · [Choosing a way of access](#choosing-a-way-of-access) · [Accessing services](#accessing-services) · [Managing devices and services](#managing-devices-and-services) · [Background service](#background-service) · [Checking the status](#checking-the-status) · [Updating](#updating) · [Logging out and uninstalling](#logging-out-and-uninstalling) · [File locations](#file-locations) · [Privacy](#privacy)

## Installation

| Method | Platform | Status |
|---|---|---|
| [Install from a hub](#installing-from-a-hub) | macOS, Linux | Available |
| [Install script from GitHub, or download from a Release](#installing-from-github) | macOS, Linux | Available |
| [Homebrew](#homebrew-scoop) | macOS, Linux | Available |
| [deb and rpm packages](#deb-and-rpm-packages) | Linux | Available |
| [APT and YUM repositories](#apt-and-yum-repositories) | Linux | Available |
| [PowerShell install script](#windows) | Windows | Experimental |
| [MSI package](#windows) | Windows | Experimental: no code signature; only installed on GitHub's Windows machines so far |
| [Scoop](#homebrew-scoop) | Windows | Experimental |
| [Build from source](#building-from-source) | All | Available |

How far each channel has been verified is in the [release documentation](../releasing.md#分发渠道) (in Chinese).

### Building from source

You need Go; the minimum version is in `go.mod`. After checking out the source:

```sh
go build -o whale ./cmd/whale
./whale version          # should show WhaleBridge 0.7.0
mkdir -p ~/.local/bin && mv whale ~/.local/bin/whale
```

Add `~/.local/bin` to `PATH` yourself.

A program built this way does not include the hub's web pages. Logging in, exposing services and accessing other devices are not affected. Only the machine that runs a hub needs the web pages. Building them also requires Node.js, see [development.md](../development.md#构建) (in Chinese).

### Installing from a hub

```sh
curl -fsSL https://whalebridge.dev/install.sh | sh                 # install only
curl -fsSL https://whalebridge.dev/install.sh | sh -s -- login     # install, then log in
```

For a hub of your own, use its address. The script downloads the program for your system, checks its SHA-256 and installs it to `~/.local/bin/whale`. It does not need administrator rights. If that directory is not in `PATH`, the script adds a small marked section to your shell's configuration file. It takes effect in newly opened terminals and is removed when you uninstall.

`login` (or `up`) can be followed by its options. When you install from a self-hosted hub, the script automatically makes `whale` log in to that hub.

The SHA-256 file and the program come from the same hub. It can only show that the download is complete, not who made the program.

### Installing from GitHub

```sh
curl -fsSL https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.sh | sh
```

Add `-s -- --version v0.7.0` to choose a version. From 0.4.0 on, the script also checks the release signature with `ssh-keygen`. If the signature is wrong it does not install. If the machine has no suitable `ssh-keygen`, it says explicitly that only the SHA-256 was checked.

Environment variables the install script reads:

| Variable | Effect |
|---|---|
| `WHALE_BIN` | Installation directory, `~/.local/bin` by default. Write it before `sh`: `curl … \| WHALE_BIN=directory sh` |
| `WHALE_NO_PATH` | When not empty, the shell configuration file is not changed |
| `WHALE_VERSION`, `WHALE_RELEASES` | Only effective when installing from GitHub: choose a version; download from a mirror of the releases page |

### deb and rpm packages

Download the package for your architecture from [Releases](https://github.com/Birditch/WhaleBridge/releases). Suited to servers: the background service belongs to the whole machine, runs from boot, and runs as the unprivileged `whalebridge` account.

```sh
sudo apt-get install ./whalebridge_0.7.0_amd64.deb        # Debian, Ubuntu
sudo dnf install ./whalebridge-0.7.0-1.x86_64.rpm         # Fedora, RHEL family
sudo whale --system login
```

Installing does not enable the service by itself; it is enabled when you log in. Once installed, a `whale` command with `sudo` means this machine's service, and `--system` can be left out; without `sudo` it means your own, and the two have nothing to do with each other. This kind of installation is updated by the package manager, and `whale` does not replace the program itself: after a new package is installed, the background service switches to the new version by itself when it is idle.

### APT and YUM repositories

The same packages as above, updated together with your system from then on.

```sh
# Debian, Ubuntu
sudo install -d -m 0755 /etc/apt/keyrings
sudo curl -fsSL -o /etc/apt/keyrings/whalebridge.asc https://whalebridge.dev/packages/whalebridge/whalebridge.asc
sudo curl -fsSL -o /etc/apt/sources.list.d/whalebridge.list https://whalebridge.dev/packages/whalebridge/whalebridge.list
sudo apt-get update && sudo apt-get install whalebridge

# Fedora, RHEL family
sudo curl -fsSL -o /etc/pki/rpm-gpg/RPM-GPG-KEY-whalebridge https://whalebridge.dev/packages/whalebridge/whalebridge.asc
sudo curl -fsSL -o /etc/yum.repos.d/whalebridge.repo https://whalebridge.dev/packages/whalebridge/whalebridge.repo
sudo dnf install whalebridge
```

The fingerprint of the repository key is `3693 89D3 D580 0B02 A34D 4267 0244 8534 EA84 5C7C`. `gpg --show-keys` shows the one you downloaded, and `dnf` shows it at the first installation. Afterwards run `sudo whale --system login` as above.

### Homebrew, Scoop

```sh
brew install birditch/tap/whalebridge                                      # macOS, Linux
```

```powershell
scoop bucket add birditch https://github.com/Birditch/scoop-bucket         # Windows
scoop install birditch/whalebridge
```

### Windows

**Experimental.** Everything below has really been run on GitHub's Windows Server machines, and is run again on every change. It has not been used on a personal Windows computer. The arm64 version has only been cross-compiled.

- The install script installs it into your user directory: `irm https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.ps1 | iex`.
- You can also download `whalebridge-windows-amd64.exe` (or `arm64`) directly, compare `Get-FileHash -Algorithm SHA256` against `SHA256SUMS`, and rename it to `whale.exe`.
- **Ordinary terminal**: `whale login` can log in, but there is no automatic background service. You have to keep `whale daemon` running yourself. It does not update by itself either, because nothing would start it again after the swap: run `whale update`, then run `whale daemon` again.
- **Administrator terminal**: `whale login` registers a Windows service (experimental). The program must be somewhere the service account can read, which means installed into Program Files with the MSI. A program the install script put in the user directory will not work. If you do not want to install the service, use `whale --user login`, then run `whale --user daemon`.

## Logging in

```sh
whale login
```

The terminal opens a browser or shows an address, which you can open on any device. Log in with GitHub on the page, **check that the code matches the one in the terminal**, then approve. The code is valid for 10 minutes. Only approve a login you have just started yourself. Refuse every link and code sent to you by someone else.

After approval, `whale` installs and starts the background service, and shows the status and the next steps.

Common options:

```sh
whale login --name study-pc                       # set the device name; the default is the computer's name
whale login --hub https://bridge.example.com      # use a self-hosted hub
```

The device name appears in commands (`whale connect device/service`), so a short name without spaces is the most convenient.

### Machines without a browser

No special option is needed. When you are on a Mac over SSH, or on Linux without a graphical interface, `whale login` only shows the address and the code. Open the address on a phone or another computer. You can also set `WHALE_NO_BROWSER=1`.

### Unattended machines

1. On the console's “API 密钥” (“API keys”) page, create a key. Select only the “登录设备” (“Log in devices”) permission (`enroll`) and choose a short validity period.
2. On that machine:

   ```sh
   WHALE_KEY='wbk_…' whale login --name build-box
   ```

3. Once the login has succeeded you can revoke this key. The device is not affected.

The key is not saved on the device. Inject it from your secret management tool; do not write it into script files or command line arguments. In containers you would usually add `--no-service` and make `whale daemon` the main process.

### Reinstalling or changing computers

When the hub already has a device with the same name:

- It is this same machine (reinstalled or restored): `whale login --replace`. The old key stops working immediately; the device, services and addresses are all kept.
- It is a different machine: choose another name with `--name`.

When you move to a new computer, the targets of the services do not come along, because the hub does not know where the targets are. Fill them in one by one: `whale service update <service> --target port`.

## Exposing services

```sh
whale service add <template> [port|host:port] [options]
```

A template is only a set of defaults. Get the program running on the local machine first, then expose it:

```sh
whale service add ssh                       # SSH on local port 22; asks for the port when that is not SSH
whale service add ssh 2222                  # SSH on another port
whale service add web 3000                  # web applications, development servers
whale service add api 8080                  # an HTTP API called by programs
whale service add ws 9000 --name events     # a WebSocket service
whale service add nas 192.168.1.20:5000 --allow-lan   # the administration page of a NAS on the local network
whale service add rdp                       # Windows Remote Desktop, 3389
whale service add vnc                       # VNC, macOS Screen Sharing, 5900
whale service add tcp 5432 --name db        # any other TCP, for example a database
whale service add udp 27015 --name game     # any UDP: game servers, DNS, WireGuard
whale service add orca                      # Orca, see the Orca template
```

Notes:

- WhaleBridge only connects to the target. It does not start or configure it. SSH must first be turned on in the system; on macOS this is “System Settings → General → Sharing → Remote Login”.
- The name defaults to the template's name. Names cannot repeat on one device; use `--name` to add another one.
- By default the target can only be this computer itself. To expose another machine on the local network, add `--allow-lan` and write its IP address. Public addresses are never allowed.
- Use `tcp` for services such as databases and Redis, and keep their own passwords.
- gRPC can be exposed with `tcp`; it has not been tested separately.
- For programs that only use UDP, use `udp`. It has only one way of access, `private`; see [UDP services](#udp-services). This template is available since 0.5.0.
- The automated tests use simulated TCP, HTTP and WebSocket services. Of real applications, OpenSSH, nginx and PostgreSQL have been verified over private access ([record, in Chinese](../results/v0.4.0/apps/README.md)); the others have not been verified one by one.

The [Orca template](../orca-integration.md) (in Chinese) has its own document.

## Choosing a way of access

| Way | Who can use it | Protocols | Has an address |
|---|---|---|---|
| `private` | The other devices in your account, with `whale connect` | tcp, udp, http, ws | No |
| `login` | Only **you**: open the address in any browser and log in with your GitHub account | http | `https://…` |
| `link` | Anyone who has the address | ws | `wss://…`, equivalent to a password |
| `public` | Anyone | http | `https://…` |

How to choose:

| Situation | Use |
|---|---|
| Connecting your own computers to each other | `private` |
| Terminals, databases, remote desktops | `private`. They are tcp, and this is the only way they have |
| UDP services such as game servers, DNS and WireGuard | `private`, which is also the only way they have |
| A web page only for yourself, opened on another computer or a phone with nothing installed there | `login` |
| An application that supports WebSocket and can only be given an address | `link` |
| A website that is meant for everyone | `public` |

**`login` and `public` need the hub's operator to have configured a web domain.** Without one, the `web` and `nas` templates automatically change to `private` and explain why; an explicit `--mode login` or `public` is refused. The official hub has provided a web domain since 2026-12-27; addresses look like `https://<name>-<random>.t.whalebridge.dev`. For a self-hosted hub, see whether `whale status --json` contains `tunnel`.

About `public`:

- It has no barrier at all. The service itself must have reliable login or authentication.
- **Do not make administration interfaces, web terminals, database administration pages or development servers public.** They often trust visitors by default, and someone opening them is the same as handing over this computer.
- The command first warns and asks for confirmation; in scripts add `--yes`.
- To take it back: `whale service update <service> --mode private`.

Widening access (adding a service, changing to a more open way, adding more devices) can only be done on the device that provides the service. The console and API keys can only view, rename, pause, tighten and delete, so if they leak your services do not become more exposed.

### Allowing only certain devices

By default `private` is open to all devices in the account. To narrow it:

```sh
whale service update db --allow laptop,office-mac
whale service update db --allow all                # restore
```

## Accessing services

The device you access from must also have `whale` installed and be logged in to the same account, unless the service is `login`, `link` or `public`.

### Opening a local port

```sh
whale connect mini/db --listen 127.0.0.1:15432
```

While the command runs, connecting to `127.0.0.1:15432` on this computer connects to the database on mini. Without `--listen` the system picks a port. It can only listen on loopback addresses. Other users on the same computer can also connect to this port; on machines shared by several people use `--stdio`.

Private web pages are used the same way. Once the port is open, open `http://127.0.0.1:port` in a browser.

When the two computers can reach each other directly, these connections do not go through the relay; see [Direct connections](#direct-connections).

### UDP services

> What this section and the next one describe is available since 0.5.0. 0.4.0 and earlier do not have it; run `whale update` first.

**Who can use it**: the other devices in your account, the same as for private TCP services.

On the computer that provides the service:

```sh
whale service add udp 27015 --name game
```

On the computer that wants to use it:

```sh
whale connect mini/game --listen 127.0.0.1:27015
```

While the command runs, a UDP datagram sent to `127.0.0.1:27015` on this computer is sent to that service on mini, and the replies come back from the same port to the program that sent it. Several programs can use this port at the same time, and each one receives its own replies.

- There is only one way of access, `private`, and there is no address. `--stdio` and `--pool` are of no use here.
- A datagram can be at most 65507 bytes long.
- One service keeps room for 16 senders for each computer that is using it, and for 1024 more that all of them share. When both are used up, a new sender on a computer takes the place of the one on that same computer that has been quiet the longest; other computers can fill what is shared, and cannot take its own 16.
- A sender is forgotten when nothing has gone back and forth for a while: 30 seconds at the beginning, 2 minutes once there have been a few exchanges in both directions. If it sends again after that, it counts as a new sender. Uses such as DNS queries and games do not notice this.
- Through the relay, the datagrams are carried inside a TCP connection. When the line loses packets, the datagrams behind them wait as well, unlike UDP itself, where what is lost is simply lost. For uses that are sensitive to latency (games, voice), only a direct connection behaves the way UDP itself does.

### Direct connections

**Who can use it**: the two ends of `whale connect`, that is, two computers in the same account. It covers private services over both TCP and UDP. There is nothing to set up; it is on by default.

When the two computers can reach each other directly, the data of `whale connect` goes straight between them and does not go through the relay: the latency is lower, and none of the relay's bandwidth is used. When they cannot reach each other directly, it goes through the relay as before, and you use it in exactly the same way. The command says which path is being used:

```text
已直连（跨公网），往返 12 ms。之后的连接不经过中继。
```

(“Connected directly (across the public internet), round trip 12 ms. Connections from now on do not go through the relay.”)

| The networks of the two computers | Result |
|---|---|
| On the same local network | Direct, over the local network. Whether or not the relay has opened its UDP port makes no difference |
| Each behind an ordinary home router | Direct |
| One has a public address and its firewall allows UDP | Direct, whatever kind of router the other one is behind |
| One is behind a “symmetric NAT” (common on mobile networks and on some company and campus networks), and the other one is behind a router too | They cannot reach each other directly; through the relay |
| The network on one side does not allow UDP | They cannot reach each other directly; through the relay |
| The relay has not opened its UDP port, and the two computers are not on the same local network | They cannot reach each other directly; through the relay |

This table comes from a [lab environment](../results/direct/README.md) (in Chinese): networks built from containers and the Linux kernel's own address translation. **It has not been verified case by case on real home routers and carrier networks.** The official hub's relay was upgraded to 0.5 on 2026-12-26: it arranges direct connections and its UDP port is open. It has been asked from one computer on a real network and told that computer its public address; nobody has yet tried two real computers connecting directly through it.

What you need to know:

- Whether a direct connection is possible depends on the networks on both sides. The “直连” (“Direct connection”) item of `whale netcheck` says whether the relay answers over UDP, and at which address it sees this computer.
- In the first second or two after the command has started, the program is trying to connect directly. The first connection waits for that for at most 1.2 seconds, so that it does not have to change paths just after it has connected through the relay.
- A TCP connection stays on the path it started on. UDP datagrams change to the better path at any time, and the program does not notice.
- After a direct connection has broken (the network changed, the router forgot the path), new connections go through the relay automatically, and a direct connection is tried again after a while. TCP connections that are using the direct connection at that moment are dropped, and the application has to reconnect itself; UDP carries on through the relay within about two seconds.
- Some addresses answer the probes, and then nothing sent over the connection arrives. The most common case is a service that is itself a VPN: the other computer's address inside the VPN answers too, and a direct connection made to it would run inside itself. When the program has met this twice at the same address, it stops connecting directly to that address for 30 minutes and uses another address, or the relay; after a change of network it tries again.
- Data on a direct connection **does not count towards the traffic or the quota, and is not rate-limited**. The traffic in `whale status` is only the part that goes through the relay.
- Your computer itself reports to the hub how much went over direct connections, and the traffic details list it separately. When the computer was updated before the hub, the first report the hub takes is everything that has added up until then, and all of it is recorded in that one hour. It looks like a spike, and it happens only once.
- When a service is paused, a device is revoked, a device is taken off the allow list or the quota is used up, direct connections are cut immediately, just like the connections through the relay.
- When a direct connection is set up, the two computers tell each other their local network addresses and public addresses. The other side can only be a device in your account that is allowed to access this service.
- The data is still encrypted, and the two computers confirm each other's identity with their device certificates; see [Security model](security.md#513-direct-connections).

If you do not want direct connections:

```sh
whale connect mini/db --direct off      # this time, only through the relay
whale connect mini/db --direct only     # this time, only directly; if that is not possible, do not connect
```

With a line `direct: off` in `whale.yaml`, this computer always goes through the relay only, whether it is the side that provides a service or the side that accesses one. After the change, `whale restart` makes it take effect.

### SSH

```sh
ssh -o ProxyCommand='whale connect mini/ssh --stdio' alice@mini
```

If you use it often, write it into `~/.ssh/config`:

```text
Host mini
    User alice
    ProxyCommand whale connect mini/ssh --stdio
```

After that, plain `ssh mini` works, and so do `scp`, `rsync` and the remote features of editors. If `ssh` cannot find `whale`, write the full path to `whale`. SSH's own encryption and host key checking work as usual, and the relay cannot see the content.

### Connecting by address (WebSocket)

```sh
whale service add ws 9000 --name events --mode link
whale service address events
```

Enter the `wss://…` address in an application that supports WebSocket. The other side does not need to install WhaleBridge.

- The address is equivalent to a password. Do not post it anywhere public.
- It only accepts WebSocket handshakes. Opening it in a browser gives a 426, which is normal.
- If it leaks, change it: `whale service address events --renew`. The old address stops working immediately.

### Accessing with a browser (web pages)

```sh
whale service add web 3000                       # login
whale service update web --mode public           # or make it public
```

The address looks like `https://web-<random string>.<web domain>`. A `login` address first makes the visitor log in to the hub. Only the account of the service's owner gets in, and passing once lasts 12 hours. Scripts and command line tools cannot open a `login` address and get a 401; use `whale connect` instead. WebSocket upgrades are forwarded as well.

The requests the application receives carry `X-Forwarded-For`, `X-Forwarded-Proto` and `X-Forwarded-Host`. Paths starting with `/_whale/` are reserved by the hub. Some development servers check `Host`; you need to allow this domain in their settings.

## Managing devices and services

| What you want to do | Command |
|---|---|
| See this device's services | `whale service list` |
| See all devices and services in the account | `whale service list --all` |
| Change the name or the port | `whale service update web --name site --target 8080` |
| Pause, resume | `whale service disable web`, `whale service enable web` |
| Remove | `whale service remove web` |
| See devices | `whale device list`, `whale device info mini` |
| Rename this device | `whale device rename new-name` |

Services of other devices are paused, renamed, tightened or deleted in the console (`<hub>/app`).

**If a computer is lost**: revoke its key in the console immediately. It is disconnected at once and the key it holds can no longer be used. You can also run `whale device revoke device-name` with an API key that has the `manage` permission. When you are sure it will not be found, remove the device in the console as well; its services and addresses become void with it.

## Background service

`whale login` installs it. Normally you do not need to think about it.

| | The user's | The whole machine's |
|---|---|---|
| Platform | macOS, Linux | Linux (installed from deb or rpm), Windows (experimental) |
| When it runs | After you log in to the system | After boot, without anyone logging in |
| Needs administrator rights | No | Yes, commands are written `sudo whale …` |
| Suited to | Your own computer | Servers |

```sh
whale stop       # stop, and cancel automatic start; the login is kept
whale start      # start, and restore automatic start
whale restart
whale logs -f    # follow the log
```

**macOS.** It is a login item. You can see it in “System Settings → General → Login Items & Extensions”, and turn it off there. If it is turned off, `whale status` points that out; turn it on again or run `whale start`. After a Mac restarts and is waiting at the login screen, it is not running.

**Linux.** By default a user service stops after you log out. To keep it running:

```sh
sudo loginctl enable-linger "$USER"
```

In environments without a systemd user session (most containers, for example) the background service cannot be installed. Keep `whale daemon` running yourself.

**Sleep.** A sleeping computer cannot be reached; it recovers by itself after waking. On macOS, while on mains power, the background service prevents idle sleep. On battery it only keeps the computer awake while its lid is open and someone is connected. **On battery with the lid closed it holds nothing back, whoever is connected, and the computer sleeps as usual**: a closed laptop is most likely in a bag and must not keep running. The same goes for a battery below 20%. If you do not want it to hold back sleep on mains power either: `whale login --allow-sleep`; to change it back, add `=false`. On Linux and Windows it does not interfere with sleep; what happens when the lid is closed is up to the system's own settings.

## Checking the status

**“Connected to the relay” does not mean “the service works”.** A connection passes through four places: the visitor, the relay, the device and the target program. Each command looks at a different range:

| Command | What it shows | What it does not show |
|---|---|---|
| `whale status` | Whether the device is connected to the relay, and whether each service's target is reachable | The segment from the visitor to the relay |
| `whale ping device/service` | Run on the **device you access from**: everything from here through the relay to the target port is reachable | Whether the target program works properly |
| `whale doctor` | Checks this device layer by layer, probes each service back from the relay, and points out which layer is broken | The segment from the visitor to the relay |
| `whale netcheck` | DNS, TCP, TLS to the hub and the relay, and the clock. Can be used before logging in | Services and targets |

When a service cannot be reached, first run `whale ping` on the device you access from. If that fails, run `whale doctor` on the device that provides the service, and act on the line that did not pass.

In `whale status`, a service is only ready when its “状态” (“Status”) line says “可以访问” (“Accessible”). “目标没有在运行” (“The target is not running”) means that WhaleBridge is fine, and that the program has not been started or the port is wrong.

## Quotas, plans and traffic packs

The hub's operator decides how much each account may use: how many devices, how many services per device, how much traffic may pass through the relay each month. The numbers differ from hub to hub, and the operator can set them for one account alone.

| What you want to know | Where to look |
|---|---|
| How much was used this month and how much is left | The “额度” (quota) line of `whale status`, or the “Plan & Usage” page of the console. Traffic is counted by UTC month, up and down together |
| Which plan you have and until when | The “套餐” (plan) line of `whale status`, and the same page |
| What this hub sells | The “Plan & Usage” page. If nothing is listed, this hub sells nothing |

- **Once the month's traffic is used up**, connections are closed, direct ones too, and new ones are refused until the next month (UTC). Devices and services stay registered. Only data that passes through the relay counts as traffic; data on direct connections does not, see [Direct connections](#direct-connections).
- **A traffic pack** is used after the month's quota is used up. What is left of it carries over to the next month, until it expires.
- **A plan** is counted by the month and replaces the limits with a larger set while you hold it. Nothing is charged automatically when it ends; after that the account is back to the limits everybody has, and the devices that are logged in stay.
- **How to buy**: where the hub is connected to a payment platform, choose on the “Plan & Usage” page and pay; it takes effect as soon as the payment is confirmed. On a hub without one, the operator gives them to accounts.

## Updating

Programs installed by the install script, placed by hand or compiled by yourself update automatically by default (except in an ordinary terminal on Windows, see [Windows](#windows)). The background service asks the hub about every 6 to 7 hours, checks the release signature and the SHA-256, first has the new program run a preflight check on the local machine, and then swaps it in when nobody is connected. If it is started 3 times after the swap and cannot connect to the relay in any of them, it automatically changes back to the old version and skips that version.

```sh
whale update               # update now
whale update --check       # only see whether there is one
whale update --auto off    # turn automatic updates off; on turns them on
```

Programs installed by a package manager are updated by that package manager; the background service does not replace them by itself:

- **Installed with Homebrew**: run `whale update` all the same. When it finds a new version it runs `brew update` and `brew upgrade whalebridge` itself and shows what Homebrew says as it is; once the new program is installed, the background service takes it up when nobody is connected. A new release takes a while to reach Homebrew. Until then the command says “Homebrew 那里还没有 …” (Homebrew does not have … yet): run it again later. This is only in the next version, which has not been released; `whale update` of 0.7.0 and earlier only shows the line “更新请用：brew upgrade whalebridge”, so run `brew update` first and then do as it says.
- **Installed with deb, rpm, MSI or Scoop**: `whale update` tells you which command to use; do as it says.

Automatic updates and automatic rollback have automated tests. They have not yet been run against a real official release.

## Logging out and uninstalling

| | `whale stop` | `whale logout` | `whale uninstall` |
|---|---|---|---|
| Background service | Stopped | Stopped | Deleted |
| Local key | Kept | Deleted, and revoked at the hub | Deleted |
| Device, services and addresses in the account | Kept | Kept | **Permanently deleted** |
| Local service settings | Kept | Kept | Deleted |
| Program | Kept | Kept | Deleted (if installed by a package manager, the package manager deletes it) |
| To restore | `whale start` | `whale login` | Reinstall, log in, add the services; the addresses change |

The directory the install script made (`~/.local/bin`, on Windows `%LocalAppData%\Programs\WhaleBridge`) is deleted too when nothing else is in it, and left alone otherwise.

Do not delete the program file directly instead of uninstalling: the device would stay in the account. If you have already deleted it, reinstall and run `whale uninstall`, or remove the device in the console.

If you installed with a package manager, run `whale uninstall` first (`sudo whale uninstall` for the system-level service of the deb and rpm), then uninstall with the package manager. If you only uninstall with the package manager, the background service stops, but the device stays in the account, and so does the state directory `/var/lib/whalebridge`. For the deb, `apt-get purge` deletes this directory together with the `whalebridge` account; the rpm has no such step, so the account stays, and the directory, if it is still there, also has to be deleted by hand (`sudo rm -rf /var/lib/whalebridge`, `sudo userdel whalebridge`).

## File locations

| | macOS | Linux, the user's | Linux, the machine's | Windows (experimental) |
|---|---|---|---|---|
| Program | `~/.local/bin/whale` | `~/.local/bin/whale` | `/usr/bin/whale` | The install script uses `%LocalAppData%\Programs\WhaleBridge`; the MSI installs into Program Files |
| State directory | `~/Library/Application Support/WhaleBridge` | `$XDG_DATA_HOME/whalebridge`, `~/.local/share/whalebridge` by default | `/var/lib/whalebridge` | `%LocalAppData%\WhaleBridge`; system level `%ProgramData%\WhaleBridge` |
| Log | `~/Library/Logs/WhaleBridge/whale.log` | `journalctl --user -u whalebridge.service` | `sudo journalctl -u whalebridge.service` | View with `whale logs` |
| Background service | `~/Library/LaunchAgents/net.birditch.whalebridge.plist` | `~/.config/systemd/user/whalebridge.service` | `/usr/lib/systemd/system/whalebridge.service` | Service `WhaleBridge` |

In the state directory, `whale.yaml` holds the settings of the login and the services, `identity.key` is this device's private key, and `identity.crt`, `ca.crt` and `issuer.crt` are certificates. Anyone who can read this directory can impersonate this device. Do not copy, sync or back it up to a place you do not trust. The environment variable `WHALE_HOME` can change the location; on macOS, after changing the location, the log is at `<WHALE_HOME>/logs/whale.log`.

Normally you change settings with commands and do not need to edit `whale.yaml` by hand. Its format is in the [configuration reference](configuration.md).

## Privacy

WhaleBridge does not analyze or store the content that passes through the tunnel, and sends nothing to third parties. The hub stores the records it needs to run: your GitHub numeric ID, user name and avatar address; the names, versions and last online times of devices and services; how much each service carried in each hour and on each day; and an audit log with source IP addresses (180 days). Which port a service points to is stored only on the device; the hub does not know it.

So that the cause can be found when something goes wrong, the hub also records: the basic facts about each computer (system, versions, processor and memory, time zone, language, how WhaleBridge was installed); when it came online, when it went offline and why (90 days); and the time, source IP address and browser of your first and your latest login on the web page. You and the hub's operator can see this; other accounts cannot. The audit log is visible to the operator only. Run `whale facts` to see exactly what this computer says; it works without being logged in. What is deliberately not collected, and the complete list, is in the [security model](security.md#8-privacy-what-is-collected-and-what-is-not).

But **WhaleBridge does not provide end-to-end encryption**. Every segment is encrypted with TLS 1.3; the relay decrypts in the middle and then forwards, so the relay's operator is technically able to read the content that passes through. Protocols that do their own encryption, such as SSH and HTTPS, are not affected. For plaintext HTTP, VNC and databases without TLS, have the application encrypt by itself, or [run your own relay](self-hosting.md). The full explanation is in [Security model](security.md).
