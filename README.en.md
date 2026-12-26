# WhaleBridge

[中文](README.md)

> This is a translation of [the Chinese original](README.md). Where the two differ, the Chinese text is the reference.

WhaleBridge is a general-purpose, lightweight, cross-platform secure tunnel. You install a small program called `whale` on a computer. It connects outwards to a relay and exposes the services you name: SSH, web applications, HTTP APIs, WebSocket applications, NAS administration pages, remote desktops, or any TCP or UDP service. You do not need a public IP address and you do not open ports on your router. When two of your own computers can reach each other directly, the data goes straight between them and does not go through the relay.

You decide who can connect. By default it is only the other devices in your own account. You can open that up: a web page can be opened by you, in any browser, after logging in, and a WebSocket application by whoever has the address. It is open to everyone only if you explicitly say so.

> **The current version is 0.4.0.** UDP services and direct connections are on `main` and not released yet; to use them you have to [build from source](#installation). Wherever they come up below, this is stated. Once installed it works with the official hub at [bridge.birditch.net](https://bridge.birditch.net), where you log in with a GitHub account; you can also [run your own](docs/en/self-hosting.md). What has not been verified in a real environment yet is listed in the [release notes](RELEASE.md#已知限制与尚未验证) (in Chinese). 0.2.0 works in a completely different way; if you come from an old version, read [Migration](docs/en/migration.md) first.

## A 60-second example: SSH to your home computer from elsewhere

**The home computer** (called mini here), after [installing `whale`](#installation):

```console
$ whale login
已为你打开浏览器，请用 GitHub 登录并确认这台电脑。没有弹出的话，手动打开：

  https://bridge.example.com/link?code=ABCD-EFGH

验证码  ABCD-EFGH
等待确认…（Ctrl-C 取消）
已确认，账号 alice。

$ whale service add ssh
已接出服务 ssh（tcp，私有（同账号设备用 whale connect））→ 127.0.0.1:22
在另一台登录了同一账号的设备上：
  ssh -o ProxyCommand='whale connect mini/ssh --stdio' 用户名@mini
```

(The output of `whale login` says: “A browser has been opened for you. Log in with GitHub and confirm this computer. If it did not open, open this address yourself: … Code ABCD-EFGH. Waiting for confirmation… (Ctrl-C to cancel). Confirmed, account alice.” The output of `whale service add ssh` says: “Exposed service ssh (tcp, private (devices in the same account use whale connect)) → 127.0.0.1:22. On another device logged in to the same account: …”; `用户名` stands for the user name.)

**The other computer**, also with `whale` installed and logged in to the same account:

```console
$ whale login
$ ssh -o ProxyCommand='whale connect mini/ssh --stdio' alice@mini
```

For a service that is not SSH, open a port on the local machine:

```console
$ whale connect mini/db --listen 127.0.0.1:15432
已接上 mini/db（tcp）。连接本机的 127.0.0.1:15432 就是连接它。Ctrl-C 结束。
端到端探测通过，21 ms。
```

(“Connected to mini/db (tcp). Connecting to 127.0.0.1:15432 on this machine connects to it. Ctrl-C to end. End-to-end probe passed, 21 ms.”)

More uses:

```sh
whale service add web 3000                 # a web application
whale service add tcp 5432 --name db       # any TCP
whale service add udp 27015 --name game    # any UDP (not released yet)
whale service add nas 192.168.1.20:5000 --allow-lan
whale service templates                    # all templates
whale status                               # how things are now
whale doctor                               # where it is broken
```

(The addresses and device names in the examples are fictitious. At login the terminal also shows the status and the next steps, which are omitted here.)

## How it works

```mermaid
flowchart LR
  subgraph A[Device providing the services]
    S[SSH · web pages · databases …] --- W[whale background service]
  end
  subgraph R[WhaleBridge server]
    H[Hub: accounts and authorization] --- M[Relay: forwarding]
  end
  V1[Device in the same account<br/>whale connect] -->|TLS 1.3, certificates on both sides| M
  V2[Browser or application] -->|HTTPS / WSS| M
  W -->|Outbound only · TLS 1.3, certificates on both sides| M
  V1 <-.->|Direct when reachable · QUIC| W
```

An account has devices, and a device has services. Each service has a fixed local target, a protocol and a way of access. The target is stored only on the device. Neither a visitor nor the server can make the device connect anywhere else.

**Direct connections** (not released yet). The two ends of `whale connect` are two computers of your own. The relay first checks the identity of both and then tells each one the other's addresses. Both sides send packets to each other at the same time, which opens a path through their routers. Once that has worked, the data of this service no longer goes through the relay: the latency is only the distance between the two computers, and none of the relay's traffic is used. When it does not work, or when the relay takes the path back (the service was paused, the device was revoked), the data goes through the relay as before, and you do not have to do anything. In which cases it works is in the [user guide](docs/en/guide.md#direct-connections).

## Ways of access

| Way | Who can connect | Protocols | What the relay can see |
|---|---|---|---|
| `private` | The other devices in your account, optionally limited to certain ones | tcp, http, ws, and the unreleased udp | The forwarded bytes. It cannot make sense of what the application encrypts itself (SSH, HTTPS); it can see plaintext. With a direct connection (not released yet), nothing goes through it |
| `login` | Only you: open the address in any browser and log in with your GitHub account | http | Web requests and responses in plaintext; HTTPS terminates here |
| `link` | Whoever has the address; the address is equivalent to a password | ws | The WebSocket content, except what the application encrypts itself |
| `public` | Anyone; requires explicit confirmation | http | Same as `login` |

`login` and `public` require the hub's operator to have configured a web domain; otherwise they are refused. Whether the official hub will provide one has not been decided; do not assume it is available. UDP services (not released yet) have only one way, `private`.

## Security model

- **Deny by default.** Only the services you name are exposed, and by default the target can only be the local machine. Public access is off by default and must be explicitly confirmed on the device.
- **Every segment is TLS 1.3, and the device and the relay verify each other's certificates.** The device only makes outbound connections. Its private key is generated locally and does not leave the device.
- **This is not end-to-end encryption.** The relay forwards bytes and is technically able to read them. When the relay must not see the content either, use a protocol that does its own encryption, such as SSH or HTTPS. With a direct connection (not released yet) the data does not go through the relay, but the two computers recognise each other by certificates that the hub issued, so it is not a way to guard against the hub's operator either.
- **Access can only be widened on the device.** The console and API keys can only view, rename, pause, tighten, change addresses and delete.
- **You need to trust the relay's operator.** If you do not want to trust someone else, [run your own](docs/en/self-hosting.md).

The full threat model and privacy notes are in [Security model](docs/en/security.md). How to report a vulnerability is in [SECURITY.md](SECURITY.md) (in Chinese).

## Installation

| Method | Command | Status |
|---|---|---|
| Install script, macOS and Linux | `curl -fsSL https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.sh \| sh` | Available, checks the release signature |
| From the hub, macOS and Linux | `curl -fsSL https://bridge.birditch.net/install.sh \| sh` | Available. For a hub of your own, use its address |
| Homebrew | `brew install birditch/tap/whalebridge` | Available |
| Debian, Ubuntu package | Download from [Releases](https://github.com/Birditch/WhaleBridge/releases), `sudo apt-get install ./whalebridge_0.4.0_amd64.deb` | Available |
| Fedora, RHEL family package | Download from Releases, `sudo dnf install ./whalebridge-0.4.0-1.x86_64.rpm` | Available |
| APT, YUM repositories | [Add the repository and install](docs/en/guide.md#apt-and-yum-repositories) | Available |
| Windows install script (PowerShell) | `irm https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.ps1 \| iex` | Experimental |
| Windows MSI | Download `whalebridge-0.4.0-x64.msi` or `-arm64.msi` from Releases | Experimental: unsigned; only installed on GitHub's Windows machines so far |
| Scoop | [Add the bucket and install](docs/en/guide.md#homebrew-scoop) | Experimental |
| Build from source | `go build -o whale ./cmd/whale` | Available |

Building from source needs Go; see `go.mod` for the version:

```sh
go build -o whale ./cmd/whale && ./whale version
```

The program you get this way has the complete command line and is enough for everyday use. The hub's web pages are built separately (Next.js, needs Node.js). You only need them if you run a hub yourself; in that case use `./scripts/build.sh` instead, see the [development documentation](docs/development.md#构建) (in Chinese).

Details of each method are in the [user guide](docs/en/guide.md#installation).

## Platform support

| Platform | Program | Background service | Verification |
|---|---|---|---|
| macOS arm64 | Compiles | Login item (user level) | The automated tests have been run on this platform; launchd is replaced by a stand-in in the tests |
| macOS amd64 | Compiles | Same as above | Cross-compiled only |
| Linux amd64 | Compiles | systemd user service; the deb and rpm also have a system service | CI runs all tests on this platform, as a gate; the system service's privilege switch has been tested in a Debian 12 container |
| Linux arm64 | Compiles | Same as above | CI rehearses the packages on this platform; the full tests have only been run in a container on the development computer, not in CI |
| Windows amd64 | Compiles | System service, **experimental** | CI runs all tests on Windows Server, and registers, runs and removes the real service each time; not yet used on a personal Windows computer |
| Windows arm64 | Compiles | Same as above | Cross-compiled only |

Whoever visits a `login`, `link` or `public` service does not need to install anything.

## Feature status

| Feature | Status |
|---|---|
| Several devices per account, several services per device | Done |
| TCP, HTTP and WebSocket services; `private` and `link` access | Done |
| `login` and `public` web access | Done, requires the hub to have a domain configured |
| Limiting access by device, pausing, changing addresses, revoking | Done |
| Automatic reconnection, recovery after network changes | Done |
| End-to-end probes, layer-by-layer diagnosis, JSON output and logs | Done |
| Automatic updates with signature verification, automatic rollback on failure | Done, not yet run against a real official release |
| Monthly traffic quota, rate limits, audit log | Done |
| Self-hosted hub and relay | Done |
| Migration from the 0.3 database and local state | Done, verified with constructed data |
| Windows background service and MSI | Experimental |
| Real pairing with Orca | Experimental, not verified |
| UDP services, `private` access | Done, not released yet |
| Direct connections between two computers (NAT traversal), through the relay when they cannot reach each other directly | Experimental, not released yet: only verified in a lab environment built from containers, not tested on real home networks |
| Several relays per hub | Planned |
| QUIC for the connections to the relay | Planned (direct connections already use QUIC) |
| Virtual network interface | Planned |
| Graphical client | Planned |

“Done” means there is code and there are automated tests. The tests use simulated services; of real applications only OpenSSH, nginx and PostgreSQL have been verified, over private access ([record, in Chinese](docs/results/v0.4.0/apps/README.md)), and the others have not been verified one by one. The reasoning behind the choices is in the [roadmap](docs/en/roadmap.md).

## Documentation

| Document | Content |
|---|---|
| [User guide](docs/en/guide.md) | Installing, logging in, exposing and accessing services, the background service, updating, uninstalling |
| [Command line reference](docs/en/cli.md) | Options, output, exit codes and environment variables of every command |
| [Troubleshooting](docs/en/troubleshooting.md) | Finding the cause from the symptom |
| [Migrating from older versions](docs/en/migration.md) | Upgrading from 0.3 or 0.2, and how to go back |
| [Orca template](docs/orca-integration.md) (in Chinese) | What to know when connecting Orca through WhaleBridge |
| [Security model](docs/en/security.md) | Trust relationships, threats and countermeasures, privacy |
| [Architecture](docs/architecture.md) (in Chinese) | Components and data paths |
| [Configuration reference](docs/en/configuration.md) | Every key of the configuration files |
| [Self-hosting](docs/en/self-hosting.md) · [Operations](docs/operations.md) (in Chinese) | Deploying, backing up and upgrading your own hub |
| [Performance](docs/performance.md) (in Chinese) | Measurements of latency, throughput and recovery on poor networks |
| [Roadmap](docs/en/roadmap.md) | What is done and the directions not yet implemented |
| [Development](docs/development.md) (in Chinese) · [Releasing](docs/releasing.md) (in Chinese) | Building, testing, packaging and the distribution channels |
| [Notes on the 0.4 rework](docs/productization.md) (in Chinese) | For reviewers: what this round changed, what it left out, and the decisions that await the owner |
| [Checklist for 0.4 on real Macs](docs/acceptance-0.4.md) (in Chinese) | Step by step on two Macs, from installing to uninstalling. A checklist: nobody has gone through it yet |
| [Changelog](CHANGELOG.md) (in Chinese) | Changes in each version |
| [Offline package](SETUP.md) (in Chinese) | Verifying and rehearsing the full package, and deploying without a hub |

For help see [SUPPORT.md](SUPPORT.md) (in Chinese); to contribute see [CONTRIBUTING.md](CONTRIBUTING.md) (in Chinese).

The license is in [LICENSE](LICENSE), third-party components are in [NOTICE](NOTICE).
