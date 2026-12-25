# WhaleBridge

[中文](README.md)

> This is a translation of [the Chinese original](README.md). Where the two differ, the Chinese text is the reference.

WhaleBridge is a general-purpose, lightweight, cross-platform secure tunnel. You install a small program called `whale` on a computer. It connects outwards to a relay and exposes the services you name: SSH, web applications, HTTP APIs, WebSocket applications, NAS administration pages, remote desktops, or any TCP service. You do not need a public IP address and you do not open ports on your router.

You decide who can connect. By default it is only the other devices in your own account. You can open that up: a web page can be opened by you, in any browser, after logging in, and a WebSocket application by whoever has the address. It is open to everyone only if you explicitly say so.

> **Status: the final 0.4 has not been released.** To try it now, install the release candidate [v0.4.0-rc.1](https://github.com/Birditch/WhaleBridge/releases/tag/v0.4.0-rc.1) or build from source. The official hub has not been upgraded to 0.4, so logging in needs a 0.4 hub of your own for now. The version marked Latest on GitHub Releases, v0.2.0, works the old way and this document does not apply to it.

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
```

An account has devices, and a device has services. Each service has a fixed local target, a protocol and a way of access. The target is stored only on the device. Neither a visitor nor the server can make the device connect anywhere else.

## Ways of access

| Way | Who can connect | Protocols | What the relay can see |
|---|---|---|---|
| `private` | The other devices in your account, optionally limited to certain ones | tcp, http, ws | The forwarded bytes. It cannot make sense of what the application encrypts itself (SSH, HTTPS); it can see plaintext |
| `login` | Only you: open the address in any browser and log in with your GitHub account | http | Web requests and responses in plaintext; HTTPS terminates here |
| `link` | Whoever has the address; the address is equivalent to a password | ws | The WebSocket content, except what the application encrypts itself |
| `public` | Anyone; requires explicit confirmation | http | Same as `login` |

`login` and `public` require the hub's operator to have configured a web domain; otherwise they are refused. Whether the official hub will provide one has not been decided; do not assume it is available. UDP is not implemented.

## Security model

- **Deny by default.** Only the services you name are exposed, and by default the target can only be the local machine. Public access is off by default and must be explicitly confirmed on the device.
- **Every segment is TLS 1.3, and the device and the relay verify each other's certificates.** The device only makes outbound connections. Its private key is generated locally and does not leave the device.
- **This is not end-to-end encryption.** The relay forwards bytes and is technically able to read them. When the relay must not see the content either, use a protocol that does its own encryption, such as SSH or HTTPS.
- **Access can only be widened on the device.** The console and API keys can only view, rename, pause, tighten, change addresses and delete.
- **You need to trust the relay's operator.** If you do not want to trust someone else, [run your own](docs/en/self-hosting.md).

The full threat model and privacy notes are in [Security model](docs/en/security.md). How to report a vulnerability is in [SECURITY.md](SECURITY.md) (in Chinese).

## Installation

| Method | Command | Status |
|---|---|---|
| Build from source | `go build -o whale ./cmd/whale` | Implemented, usable now |
| From a hub running 0.4 | `curl -fsSL https://<hub>/install.sh \| sh` | Implemented, awaiting release: that hub must be upgraded to 0.4 first |
| Install script from GitHub | `curl -fsSL https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.sh \| sh` | Implemented, awaiting release: it cannot install 0.4 at present |
| GitHub Release v0.2.0 | See [Releases](https://github.com/Birditch/WhaleBridge/releases) | Released, but an old version; this document does not apply to it |
| Windows install script (PowerShell) | `irm https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.ps1 \| iex` | Experimental, awaiting release |
| Debian, Ubuntu package | `sudo apt-get install ./whalebridge_0.4.0_amd64.deb` | Implemented, awaiting release |
| Fedora, RHEL family package | `sudo dnf install ./whalebridge-0.4.0-1.x86_64.rpm` | Implemented, awaiting release |
| APT, YUM repositories | — | Configured, awaiting the first stable package |
| Homebrew | `brew install birditch/tap/whalebridge` | Tap created, awaiting stable release |
| Windows MSI | `whalebridge-0.4.0-x64.msi`, `-arm64.msi` | Experimental, awaiting release: unsigned; installing and removing it has only been run on GitHub's Windows machine |
| WinGet | `winget install Birditch.WhaleBridge` | Manifest written, awaiting release, not submitted |
| Scoop | [Add the bucket and install](docs/en/guide.md#homebrew-winget-scoop) | Bucket created, awaiting stable release |

Building from source needs Go; see `go.mod` for the version. Check out source that contains 0.4:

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
| Windows amd64 | Compiles | System service, **experimental** | CI runs the tests without gating on them, and some still fail; **the Windows service has never been run** |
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
| UDP services | Planned |
| Direct peer-to-peer connections, NAT traversal | Planned |
| Several relays per hub | Planned |
| QUIC transport | Planned |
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
