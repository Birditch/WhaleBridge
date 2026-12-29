# Advanced configuration

> This is a translation of [the Chinese original](../configuration.md). Where the two differ, the Chinese text is the reference.

This document lists every configuration key, file and environment variable that WhaleBridge 0.7.1 reads. Defaults and ranges are taken from `internal/tunnel/config.go`, `internal/hub/config.go` and `internal/agent/state.go`; the source code is authoritative.

You do not need to read it for everyday use: `whale login` and `whale service …` write everything for you; see [guide.md](guide.md) and [cli.md](cli.md).
For the structure see [architecture.md (in Chinese)](../architecture.md), for running a public relay see [operations.md (in Chinese)](../operations.md), and for self-hosting see [self-hosting.md](self-hosting.md).

| Situation | Process | Reads |
|---|---|---|
| A device (after `whale login`) | `whale daemon` | `whale.yaml` and the certificates in the state directory |
| A server with a hub | `whale run`, role `relay` | `bridge.yaml`, `hub.yaml` and the side files in the configuration directory |
| Relay, device side and access side in manual mode | `whale run` | `bridge.yaml` and the certificates in each one's own directory |

## Devices: whale.yaml

### State directory

| System | User-level service | System-level service |
|---|---|---|
| macOS | `~/Library/Application Support/WhaleBridge` | There is no system-level service |
| Linux | `$XDG_DATA_HOME/whalebridge`, or `~/.local/share/whalebridge` when it is not set | `/var/lib/whalebridge` |
| Windows | `%LocalAppData%\WhaleBridge` | `%ProgramData%\WhaleBridge` |

The environment variable `WHALE_HOME` takes precedence over all of the above.

| File | Content |
|---|---|
| `whale.yaml` | This device's enrolment and the services it provides |
| `identity.key`, `identity.crt` | The device private key (permissions 0600, no passphrase) and the certificate. `whale logout` deletes both |
| `ca.crt`, `issuer.crt` | The CA used to verify the relay; the hub's enrolment CA certificate |
| `update.json` | The record of automatic updates: the version on trial, the versions skipped |
| `no-service` | The background service is deliberately not running: `manual` (`--no-service` was used) or `stopped` (`whale stop`) |
| `daemon.lock`, `state.lock`, `login.lock` | Only one background service works at a time; the lock for changing the state file; only one command signs this computer in at a time |
| `bridge.yaml`, `join.json` | Left over from 0.3. The background service writes `whale.yaml` from them on its first run; the old files are kept for rollback |

**Whoever can read this directory is this device.** Do not copy it to another computer: the two would keep displacing each other.

### Keys

The file is maintained by the program and normally changed with commands. When it has to be changed by hand, the background service notices within 3 seconds.

```yaml
schema: 2
hub: https://bridge.example.com
relay: bridge.example.com:30643
device:
  id: d-xxxxxxxxxxxx
  name: office-mac
account: octocat
pool: 8
at: 2026-12-24T08:00:00Z
update: "off"
allow_sleep: true
services:
  - id: s-xxxxxxxxxxxx
    name: db
    proto: tcp
    target: 127.0.0.1:5432
    template: tcp
    pool: 4
  - id: s-yyyyyyyyyyyy
    name: nas
    proto: http
    target: 192.168.1.10:5000
    template: nas
    allow_lan: true
```

| Key | Who decides | Meaning |
|---|---|---|
| `schema` | The program | File format, currently `2`. When it meets a higher number, the program refuses to read the file, asks for an upgrade and does not change the file |
| `hub` | Fixed at login | The hub address. To change hubs, run `whale uninstall` first and then log in |
| `relay` | The hub | The relay address, updated at reconciliation |
| `device.id`, `device.name` | The hub | Id and name; the name is updated at reconciliation |
| `account` | The hub | The account's GitHub login name, for display only |
| `pool` | The hub | The number of idle channels the relay keeps for each service; it is the upper limit of `services[].pool` below |
| `at` | The program | Time of enrolment |
| `update` | This machine | `off` turns automatic updates off (`whale update --auto off`). Without this key they are on. On Windows, where the program is not run by the system service, there are no automatic updates whatever this says |
| `allow_sleep` | This machine | macOS: allow idle sleep even when connected to power. Without it, a computer on battery with its lid closed, or with its battery below 20%, is still free to sleep |
| `direct` | This machine | Since 0.5.0. With `off`, all data between this computer and other computers goes through the relay and there are no [direct connections](guide.md#direct-connections), whether this computer is the side that provides a service or the side that accesses one. Without this key, it connects directly whenever that is possible. After changing it, run `whale restart` |
| `services[].id` | The hub | The service id, which is also the route name |
| `services[].name`, `proto` | The hub | Updated at reconciliation. `proto` is `tcp`, `http`, `ws`, or, since 0.5.0, `udp` |
| `services[].target` | **Only on this machine** | Where it connects to, `host:port`. Never sent to the hub |
| `services[].template` | This machine | Which template it came from; decides the default number of connections and the hints |
| `services[].pool` | This machine | The number of connections kept ready at the relay, 0 to 64; with 0 or when absent, the template's value is used |
| `services[].allow_lan` | This machine | The target may be in a private range |

- **Unknown keys are kept as they are** and are not lost when the file is written back; the log and `whale doctor` mention them. This way settings written by a newer version are not lost after going back.
- Changing only one service's target, number of connections or `allow_lan` restarts only that service's engine. Its connections are dropped once, and other services are not affected.
- Adding an entry to `services` by hand has no effect: the id must be one the hub has registered, and entries it does not know are deleted at reconciliation.

### What the background service reconciles

The background service normally asks the hub every 15 minutes (every 1 minute when a service is paused or not connected, once the relay has been out of reach for 10 to 20 seconds, then every minute for the first 5 minutes and every 5 minutes after that; and immediately when a local setting changes). The hub is authoritative for: whether a service still exists, its name, its protocol, whether it is paused or out of quota, the account name, the device name, `pool` and the relay address. This machine is authoritative for: targets, templates, numbers of connections, `allow_lan`, and the update and sleep settings.

**A service that does not exist on the hub is deleted from this machine's `whale.yaml`, together with its target.** Operators must pay particular attention to this when restoring the database from an old backup; see [operations.md (in Chinese)](../operations.md#恢复).

### Range of targets

`services[].target` is checked once when it is written, and **checked again on the resolved IP when the connection is actually dialled**; editing the file by hand does not get around it.

| Target | Default | `--allow-lan` |
|---|---|---|
| Loopback addresses, `localhost` | Yes | Yes |
| Private ranges: `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7` | No | Yes |
| `100.64.0.0/10` | No | Yes |
| Public addresses, link-local (including `169.254.169.254` of cloud hosts), multicast, broadcast, `0.0.0.0` | No | No |
| Domain names other than `localhost` | No | No |

`routes[].target` in manual mode is not subject to this restriction.

### Templates

A template is only a set of defaults: protocol, usual port, way of access and number of connections. A service added from one is no different from any other service.

| Template | Protocol | Default way of access | Default port | Connections |
|---|---|---|---|---|
| `ssh` | tcp | private | 22 | 2 |
| `web` | http | login | Must be given | 4 |
| `api` | http | private | Must be given | 4 |
| `ws` | ws | private | Must be given | 4 |
| `nas` | http | login | Must be given | 4 |
| `rdp` | tcp | private | 3389 | 2 |
| `vnc` | tcp | private | 5900 | 2 |
| `tcp` | tcp | private | Must be given | 4 |
| `orca` | ws | link | 6768 | 8 |

When the default needs a web domain (`login`) and the hub has no `tunnel.domain` configured, `private` is used instead automatically, and the program says so. For adding a template see [development.md (in Chinese)](../development.md#添加服务模板).

### Background service and logs

| | User level | System level |
|---|---|---|
| macOS | LaunchAgent, `~/Library/LaunchAgents/net.birditch.whalebridge.plist` | None |
| Linux | systemd user unit, `~/.config/systemd/user/whalebridge.service` (or under `$XDG_CONFIG_HOME`) | systemd unit `whalebridge.service`, provided by the deb or rpm package, running as the account `whalebridge` |
| Windows | Not installed automatically; run `whale --user daemon` yourself | Service `WhaleBridge`, running as `LocalService`, registered by `whale login` in an administrator terminal |

**Which service a command refers to** is decided in this order: `--system` or `--user` at the very front of the command (such as `sudo whale --system login`), the environment variable `WHALE_SCOPE` (`system` or `user`), and the default when neither is present. The default is user level, with two exceptions: on Linux, running as root with that unit installed; on Windows, running in an administrator terminal.

- The state directory of the system-level service is open only to the service account and administrators, so every command that manages it needs administrator rights. On Linux, a command started as root switches to the identity of `whalebridge` immediately and goes back to root only to call `systemctl`.
- When not logged in, the system-level background service exits with status 78, and because of that the systemd unit does not start it again. After login, `whale login` enables it.
- The Windows service cannot read programs in a user's directory, so the program has to be installed under, for example, Program Files. This service is experimental: it has only really been run on GitHub's Windows Server machines.
- On Linux, to keep the user-level service running after logout, run `sudo loginctl enable-linger <username>` once.

| Where the log is | |
|---|---|
| macOS | `~/Library/Logs/WhaleBridge/whale.log`; when `WHALE_HOME` is not the default location, `<state directory>/logs/whale.log` |
| Linux | `journalctl --user -u whalebridge.service`; for the system level `sudo journalctl -u whalebridge.service` |
| Windows | `<state directory>\logs\whale.log` |

When a log written to a file exceeds 4 MiB, its last 512 KiB are saved as `whale.log.1` and the original file is emptied. `whale logs` shows the log on every system.

## Environment variables

### Program

| Variable | Effect |
|---|---|
| `WHALE_KEY` | API key `wbk_…`. `login` and `up` use it to skip the browser (needs `enroll`); `device revoke` uses it when revoking another device (needs `manage`). Do not write it in command-line arguments |
| `WHALE_HUB` | Hub address. Lower priority than `--hub`, higher than the built-in `https://whalebridge.dev` |
| `WHALE_HOME` | State directory |
| `WHALE_SCOPE` | `system` or `user`, see the previous section |
| `WHALE_LOG_LEVEL` | `debug`, `info` (default), `warn`, `error`. Also applies to `whale run` |
| `WHALE_LOG_FORMAT` | `text` (default) or `json`. json writes one object per line with the fields `time`, `level`, `msg`; connection events also have `code`, `route`, `peer` |
| `WHALE_COLOR` | `auto` (default), `always` or `never`: whether output has colour, see the [command-line reference](cli.md#colour) |
| `WHALE_NO_BROWSER` | When not empty, the browser is not opened and only the address is printed |
| `WHALE_ORCA` | Path of the Orca command-line program used by `whale pair` |
| `WHALE_POLL_MS` | Interval of login polling, for tests only |

When either of the two log variables has an invalid value, the default is used and the log says so once. The background service does not inherit the terminal's environment variables: to change its log level, write it into the service manager's configuration, for example `systemctl --user edit whalebridge.service`. The plist on macOS is generated by the program, and anything added by hand is changed back at the next `whale start`.

The program also reads these system variables: `XDG_DATA_HOME`, `XDG_CONFIG_HOME`, `LocalAppData`, `ProgramData`; to decide whether a browser can be opened it reads `SSH_CONNECTION`, `DISPLAY`, `WAYLAND_DISPLAY`. The tunnel does not go through an HTTP proxy; requests to the hub follow the system convention.

### Installation scripts

| Variable | Script | Effect |
|---|---|---|
| `WHALE_BIN` | `install.sh` | Installation directory, `~/.local/bin` by default |
| `WHALE_NO_PATH` | Both scripts | When not empty, PATH is not changed |
| `WHALE_VERSION` | Both scripts, only when installing from GitHub | Selects a version |
| `WHALE_RELEASES` | Same as above | Mirror address of the releases page; the signature is checked all the same |

### Deployment and tests

| Variable | Where it is used | Effect |
|---|---|---|
| `WB_HOME` | `scripts/deploy-hub.sh` | Deployment directory, `/opt/whalebridge` by default |
| `WB_IMAGE` | The Compose files | Image tag |
| `WB_RELAY_DIR` | `compose.yaml`, `deploy/compose.hub.yaml` | Relay configuration directory |
| `WB_BIND`, `WB_PORT`, `WB_ADMIN_PORT` | `compose.yaml` | Published address and ports, by default `127.0.0.1`, `24443`, `19441` |
| `WB_DEVICE_DIR` | `deploy/compose.device.yaml` | Configuration directory of the device side in manual mode |
| `WB_SUBNET` | `deploy/compose.subnet.yaml` | The private range to use when Docker's default ranges are exhausted |

For the variables used in builds and tests see [development.md (in Chinese)](../development.md); for those used in releasing see [releasing.md (in Chinese)](../releasing.md).

## Hub: hub.yaml

It sits next to the relay's `bridge.yaml`. **If the file exists, the hub is enabled.** Adding or removing it requires a restart. `whale init -hub` generates a template to fill in. The rules are the same as for `bridge.yaml`: smaller than 1 MiB, one YAML document, and an unknown key means the file is refused.

```yaml
url: https://bridge.example.com
listen: 127.0.0.1:19480
relay: bridge.example.com:30643
database: postgres://whalebridge@127.0.0.1:5432/whalebridge?sslmode=disable
proxies: [127.0.0.1]
proxy_header: X-Real-IP
github:
  client_id: <Client ID of the GitHub OAuth App>
admins: [<your numeric GitHub ID>]
limits:
  devices: 5
  services: 8
  keys: 10
  streams: 32
  quota: 107374182400      # 100 GiB per account per month, an example value
  rate: 0
tunnel:
  domain: t.example.net
```

### Keys

| Key | Default | Values | Description |
|---|---|---|---|
| `url` | Required | `https://domain`, without a path | The hub's address, also the prefix for access by link. Only loopback addresses may use `http` |
| `aliases` | Empty | A list of addresses, at most 8, written the way `url` is | Since 0.6.0. Addresses this hub had before, for when it moves to another domain. At these addresses computers that logged in earlier are still recognized and are told the address the hub has now; pages people open are sent on to `url`; the API, access by link, downloads and the install script answer where they are. The steps are in [operations.md (in Chinese)](../operations.md#更换门户的域名) |
| `listen` | Required | Loopback IP and port | The hub's HTTP listener; public HTTPS is left to the reverse proxy |
| `relay` | Required | `host:port` | The relay address devices dial. The host part must be in the relay certificate |
| `database` | Empty | `postgres://user@host:port/database` | Empty means the built-in SQLite (`data/hub.db`). **Writing a password here is refused**; the password goes in `database.secret`. Query parameters are allowed; `connect_timeout=5` and `application_name=whalebridge` are added automatically when absent |
| `proxies` | Empty | A list of IPs or CIDRs | The sources whose `proxy_header` is trusted |
| `proxy_header` | Empty | Header name | The request header in which the reverse proxy writes the real source IP |
| `github.client_id` | Empty | 8 to 80 characters | Client ID of the GitHub OAuth App. If it is filled in, `github.secret` must exist; if not, login is impossible |
| `admins` | Empty | Numeric GitHub IDs, or usernames | Administrators |
| `allow` | Empty | Same as above | Empty means any GitHub account can use the hub; when not empty, only the accounts listed and the administrators |
| `block` | Empty | Same as above | Forbidden accounts; takes precedence over `allow` and `admins` |
| `limits.devices` | 5 | 1 to 1000 | Devices per account |
| `limits.services` | 8 | 1 to 64 | Services per device |
| `limits.keys` | 10 | 1 to 100 | API keys per account |
| `limits.streams` | 32 | 1 to 4096 | Simultaneous streams per service, including those waiting in the queue. The connections that access sides keep ready at the relay for one service (the `--pool` of `whale connect`) are, taken together, limited to the same number |
| `limits.quota` | 0 | Not less than 0, bytes | Bytes each account may move per calendar month (UTC), both directions added together. 0 means no limit |
| `limits.rate` | 0 | 0, or not less than 4096, bytes per second | Rate of each stream in each direction. 0 means the `rate` in `bridge.yaml` is used |
| `limits.bridges` | — | — | A key from 0.3. Treated as `devices` when `devices` is not written |
| `limits.access` | — | — | A key from 0.3. It may still be written, has no effect, and one `limit_unused` is logged |
| `region` | Empty | At most 32 characters | Region description, for display |
| `repo` | `https://github.com/Birditch/WhaleBridge` | An `https` address | When the hub does not have a download file, requests go to the releases page here |
| `tunnel.domain` | Empty | Lower-case domain name, at most 190 characters | The domain for web services, `https://<name>-<random>.<domain>`. When empty, there is no `login` and no `public`. It cannot be the hub's domain or a parent domain of it. For its requirements on DNS, certificates and the reverse proxy see [operations.md (in Chinese)](../operations.md#网页域名tunneldomain) |

How the lists are matched: an entry of digits only is treated only as a numeric ID, and any other entry only as a username, ignoring case. **For administrators, write the numeric ID**: usernames can be changed, and anyone can register a name that has been given up. To look it up, open `https://api.github.com/users/<username>` and take the `id` in the response.

`allow` and `block` decide whether an account can use this hub at all. The moment an account is shut out, the connections of its devices are dropped immediately. The effect is the same as an administrator disabling it: the enrolments are kept, and everything recovers automatically once the account is let in again.

### Plans, traffic packs and payment: billing

Available since 0.6.0; an earlier hub refuses to start when it sees this key. The whole section can be left out. The hub then sells nothing and every account is counted by `limits`. How to decide on plans, how to connect a payment platform, and how money and goods are matched are in [operations.md (in Chinese)](../operations.md#套餐流量包与收款).

```yaml
billing:
  plans:
    - id: plus
      name: 进阶版
      note: 10 台设备，每月 200 GiB
      price: 9.90
      limits:
        devices: 10
        quota: 214748364800
  packs:
    - id: p50
      name: 50 GiB 流量包
      price: 5.00
      bytes: 53687091200
      days: 90
  epay:
    url: https://pay.example.com/
    pid: "1001"
    channels: [alipay, wxpay]
```

| Key | Default | Values | Description |
|---|---|---|---|
| `billing.plans[].id`, `billing.packs[].id` | Required | Lower-case letters, digits and hyphens, starting with a letter or digit, at most 24 | Plans and packs together must not share an id. It is what orders and accounts record, so do not change it after something was sold |
| `….name` | Required | At most 40 characters | The name shown on the pages |
| `….note` | Empty | At most 120 characters | One line of explanation under the name |
| `….price` | Required | 0.01 to 99999.99, at most two decimals | Chinese yuan. For a plan it is the price per month, for a pack the price once |
| `billing.plans[].limits` | Required, at least one entry | As in `limits` above: `devices`, `services`, `keys`, `streams`, `quota`, `rate` | While an account holds the plan, these numbers replace those of `limits`; what is not written follows `limits`. `quota: 0` means unlimited traffic |
| `billing.packs[].bytes` | Required | At least 1048576 (1 MiB), in bytes | How much traffic the pack holds |
| `billing.packs[].days` | Required | 1 to 3650 | For how many days it is valid after it was bought |
| `billing.epay.url` | Empty | An `https://` address | The address of the epay (易支付) platform. Only a stand-in for debugging on the local machine may be `http` on a loopback address. `url` and `pid` are either both written or both left out |
| `billing.epay.pid` | Empty | The merchant ID the platform gave you | When written, the two files `epay.key` and `epay.pub` are required; see [Side files](#side-files) |
| `billing.epay.channels` | `[alipay, wxpay]` | Letters and digits starting with a lower-case letter, 2 to 16 characters, no repeats | The payment methods people can choose from. Write the ones the platform has opened for you |

With `plans` and `packs` but without `epay`, the pages show what there is, but nothing can be bought: administrators give them to accounts.

### Unsafe settings and warnings

Refused at load (startup fails; when already running, the old configuration stays in use):

| Case | Error |
|---|---|
| `url` is neither https nor loopback | `hub.yaml url 必须是 https 地址，只有本机调试才可以用 http` (hub.yaml url must be an https address; http is allowed only for debugging on the local machine) |
| An entry of `aliases` is not a valid hub address, or there are more than 8 | `hub.yaml aliases 请填写这个门户以前用过的地址，最多 8 个，写法和 url 一样，例如 https://old.example.com` (list the addresses this hub had before, at most 8, written the way url is) |
| An entry of `aliases` equals `url`, or appears twice | `hub.yaml aliases 里的地址不能和 url 相同，也不能重复` (an address in aliases must differ from url and must not repeat) |
| The management interface is not on loopback | `admin 请使用 127.0.0.1:端口` (for admin, use 127.0.0.1:port) (`bridge.yaml`) |
| `listen` is not loopback | `hub.yaml listen 请使用 127.0.0.1:端口，公网的 HTTPS 交给反向代理` (for hub.yaml listen, use 127.0.0.1:port and leave public HTTPS to the reverse proxy) |
| There is a password in `database` | `hub.yaml database 不要写口令，口令请放进同目录的 database.secret` (do not write a password in hub.yaml database; put it in database.secret in the same directory) |
| `limits` out of range | `hub.yaml limits 需要 devices 1..1000、services 1..64、keys 1..100、streams 1..4096` (hub.yaml limits needs devices 1..1000, services 1..64, keys 1..100, streams 1..4096) |
| `quota` or `rate` is wrong | `hub.yaml limits 的 quota 是每个账号每月可以经过的字节数，rate 是每条连接每秒的字节数（至少 4096），0 表示不限` (in hub.yaml limits, quota is the number of bytes each account may move per month and rate is the bytes per second of each connection (at least 4096); 0 means no limit) |
| `tunnel.domain` overlaps with the hub | `hub.yaml tunnel.domain 不能是门户自己的域名，也不能是它的上级域名：服务的页面要和门户分开` (hub.yaml tunnel.domain can be neither the hub's own domain nor a parent domain of it: the pages of services must be separate from the hub) |
| The `id` of a plan or pack is wrong or repeated | `hub.yaml billing 里每个套餐和流量包要有一个不重复的 id：小写字母、数字和连字符，最多 24 个` (every plan and pack in hub.yaml billing needs an id of its own: lower-case letters, digits and hyphens, at most 24) |
| `name` is missing, or `name` or `note` is too long | `hub.yaml billing 的 <id> 请填写 name（最多 40 个字），note 最多 120 个字` (for <id> in hub.yaml billing, fill in name, at most 40 characters; note is at most 120) |
| `price` is wrong | `hub.yaml billing 的 <id> 请填写 price：以元为单位，最多两位小数，例如 9.90` (for <id> in hub.yaml billing, fill in price in yuan with at most two decimals, for example 9.90) |
| The `limits` of a plan are empty or out of range | `hub.yaml billing 的套餐 <id> 请在 limits 里写它改变的额度：…` (for the plan <id> in hub.yaml billing, write the limits it changes) |
| The `bytes` or `days` of a pack are wrong | `hub.yaml billing 的流量包 <id> 请填写 bytes（字节数，至少 1 MiB）和 days（有效天数，1..3650）` (for the pack <id> in hub.yaml billing, fill in bytes, at least 1 MiB, and days, 1..3650) |
| `channels` is malformed or repeats an entry | `hub.yaml billing.epay.channels 请填写支付平台开通的支付方式，例如 alipay、wxpay` (in hub.yaml billing.epay.channels, write the payment methods the platform has opened, for example alipay, wxpay) |
| `epay.url` is not https | `hub.yaml billing.epay.url 请填写支付平台的 https 地址，例如 https://pay.example.com/` (in hub.yaml billing.epay.url, write the https address of the payment platform) |
| `epay` is written and a key file is missing | `epay.key 请检查文件和读权限` (check the file epay.key and its read permission), or the same for `epay.pub` |
| A key file does not hold a key, or `pid` is missing | `hub.yaml billing.epay：…（商户私钥放在同目录的 epay.key，平台公钥放在 epay.pub）` (the merchant private key goes in epay.key in the same directory, the platform public key in epay.pub). The error does not contain what is in the file |

Runs as usual but logs an event, once at startup and once whenever the content changes:

| Event | Level | Meaning |
|---|---|---|
| `admin_by_name` | warn | `admins` contains entries written as usernames |
| `no_quota` | warn | `quota` is not set, and any GitHub account can log in: `hub.yaml 没有设置 limits.quota，而任何 GitHub 账号都可以登录：每个账号能经过这台服务器的流量没有上限。按流量计费的主机请设一个每月额度` (limits.quota is not set in hub.yaml, and any GitHub account can log in: there is no upper limit on the traffic each account can move through this server. On hosts billed by traffic, set a monthly quota) |
| `limit_unused` | info | `limits.access` is present |
| `accounts_barred` | warn | After a change to the lists, some accounts are shut out; states how many lines were disconnected |
| `file_limit` | warn | The number of files the process can open is below `2 × limit + queue + 256`; checked only at startup |

### Side files

Passwords and keys do not go into the YAML. Each goes in its own file, with permissions 0600. A password file contains a single line.

| File | When it is needed | Requirements |
|---|---|---|
| `github.secret` | `github.client_id` is filled in | Client secret, 16 to 256 characters, no whitespace |
| `database.secret` | The database needs a password | Missing or empty means no password |
| `epay.key` | `billing.epay` is written | The **merchant private key** (RSA) of the epay platform. A PEM file, or the long base64 string from the platform's back office page; either works. It may span several lines |
| `epay.pub` | `billing.epay` is written | The **platform public key** of the epay platform. As above |

The callback URL of the OAuth App is `<url>/auth/github/callback`. While the hub is moving to another domain (an old address is listed in `aliases`), signing in works whether the App names the old address or the new one; see [operations.md (in Chinese)](../operations.md#更换门户的域名). The database driver is `lib/pq`. This project has only connected to a database on the same machine with `sslmode=disable`; connections across hosts and other values have not been verified, so follow the driver's documentation.

### Downloads directory

`<configuration directory>/downloads/` holds the program files the hub offers. When this directory does not exist, download requests are redirected to the releases page of `repo`.

| File | Purpose |
|---|---|
| `whalebridge-<system>-<architecture>` | Six program files: the combinations of `darwin`, `linux`, `windows` with `amd64`, `arm64`; the Windows ones end in `.exe` |
| `SHA256SUMS` | The installation script served by the hub checks downloads with it |
| `SHA256SUMS.sig` | Optional. The release signature of `SHA256SUMS`, for people who check by hand; for how to do so see [releasing.md (in Chinese)](../releasing.md#一个-release-里有什么). The installation script served by the hub does not check it |
| `RELEASE.json` | The version manifest: the version number, and the SHA-256 and size of each program file |
| `RELEASE.json.sig` | The Ed25519 signature of the manifest, which must come from the release public key built into the program. **A device that cannot get a valid signature matching the manifest does not update automatically**: when it is not in the directory, the request is redirected by the rules below to the signature of the same version on the releases page, and that one is valid only for the manifest exactly as released |

- The hub looks at `RELEASE.json` every 5 seconds and treats the version in it as the version it offers.
- When a request carries `?v=version` and that differs from the version offered, the answer is a 302 to `<repo>/releases/download/v<version>/<file>`.
- When a file is missing from the directory, the answer is a 302 to the file of the same name on the releases page in **the version the hub is currently offering**, not the latest version: the latest may be a different version whose files do not match the `SHA256SUMS` and the manifest given here.
- When the directory is empty (no `RELEASE.json`), requests without a version go to `<repo>/releases/latest/download/<file>`. A version on the releases page that has a signed manifest therefore reaches this hub's devices directly, at a pace the hub does not control. This path has not been verified.
- The files must be readable by the container user (UID 65532). [scripts/deploy-hub.sh](../../scripts/deploy-hub.sh) replaces this directory as a whole and keeps the previous set.

### Data directory

The relay's data directory is `<configuration directory>/data`. When run with `-container` it is `/data`. It must be writable by the process.

| File | Content | Consequence of losing it |
|---|---|---|
| `management.db` | Rules of the management interface (SQLite) | The pause and concurrency limit rules are lost |
| `hub-ca.crt`, `hub-ca.key` | The enrolment CA; generated automatically when neither file exists | **The certificates of all devices become invalid**, and every one has to log in again; see [operations.md (in Chinese)](../operations.md#登记-ca) |
| `hub.db` | The hub database (SQLite) when `database` is not configured | All accounts, devices and services are lost |

### Source address: proxies and proxy_header

The hub uses the source IP for rate limiting and auditing. This is how it determines the source:

1. The peer address of the connection is in `proxies`, and `proxy_header` is set: take the **rightmost** value of that request header.
2. Otherwise: use the peer address of the connection.

This leads to two possible misconfigurations with opposite consequences:

| Mistake | Consequence |
|---|---|
| The hub is behind nginx, but `proxies` and `proxy_header` are not configured | The source of every request is `127.0.0.1`. The whole site shares one set of rate limits and users soon crowd each other out; the source in the audit log is meaningless too |
| `proxies` is too wide (for example the whole internal range or `0.0.0.0/0`) and those addresses can connect to the hub directly | A client can write this header itself to forge its source, get around the per-IP rate limits and pollute the audit log |

The settings that go with [deploy/nginx-hub.conf](../../deploy/nginx-hub.conf) are `proxies: [127.0.0.1]` and `proxy_header: X-Real-IP`. In the template nginx overwrites this header with `$remote_addr`, so a value sent by the client does not get through. When there is another proxy or a CDN in front of the hub, let nginx work out the real source correctly first (for example with its realip module), and then pass it to the hub unchanged.

### Which changes need no restart

The hub looks at the files every 3 seconds.

| Change | How it takes effect |
|---|---|
| `admins`, `allow`, `block`, `limits`, `billing`, `region`, `repo`, `proxies`, `proxy_header`, `relay`, `aliases`, `tunnel.domain`, `github.client_id`, `github.secret`, `epay.key`, `epay.pub` | Within 3 seconds, without touching the data plane. Only accounts newly shut out by the lists are disconnected |
| `url`, `listen`, `database`, `database.secret` | Requires a restart. Until then the error `hub.yaml 的 url、listen 或 database 变化，请重新启动` (url, listen or database in hub.yaml changed, please restart) is logged and the old configuration stays in use |
| Adding or removing `hub.yaml` | Requires a restart |

A new `relay` is delivered at the device's next reconciliation. A device whose old address no longer works asks within some 20 seconds instead of waiting for the 15 minutes to pass. Changing `tunnel.domain` changes all web addresses with it.

## Relay and manual mode: bridge.yaml

The relay always needs it. The device side and the access side in manual mode use it too; devices logged in with `whale login` do not.

- Durations are written the Go way, for example `500ms`, `15s`, `12h`.
- Defaults are filled in before the file is read, so every key except identities, addresses and routes can be omitted.
- The private key is PKCS#8 PEM without a passphrase, protected by file permissions (0600) and disk encryption.
- Before a change, run `whale check -config <file>` on a copy first, then replace the file atomically.

### Identity and addresses

| Key | Default | Values | Description |
|---|---|---|---|
| `role` | Required | `relay`, `device`, `access` | What this process does |
| `server` | Required on the device side and access side | Domain name or IP, plus port | The relay to dial. The host part must appear in the relay certificate; there is no option to skip verification. Must not be set on the relay |
| `listen` | Required on the relay | IP plus port, domain names not accepted | The relay's listening address. Must not be set on the device side or access side |
| `admin` | Required on the relay | Loopback IP plus port | Address of the management interface. Loopback only |
| `pins` | None | Identity name → list of fingerprints | Relay only. The key is the certificate's name (CN) and the value is one or more certificate fingerprints: the SHA-256 of the certificate DER, 64 lower-case hexadecimal digits. The list must not be empty |

### Routes

`routes` is a list of 1 to 64 entries. A relay with `hub.yaml` may have none at all. Services registered through the hub are not written here.

| Key | Used by | Description |
|---|---|---|
| `routes[].name` | All | Route name, unique within the process. Format `^[a-z][a-z0-9_-]{0,39}$`. Must be the same on all three ends |
| `routes[].device` | Relay | The device identity that provides the service; must already be in `pins` |
| `routes[].access` | Relay | 1 to 128 access identities that may use this route; all must be in `pins`, and `device` itself cannot be included |
| `routes[].target` | Device side | **The only, fixed target**, `host:port`. Prefer a loopback IP; with a domain name, this device's own resolution applies. **The range is not restricted here**: it connects to whatever you write |
| `routes[].local` | Access side | Local listening address, loopback IP plus port, unique within the process |
| `routes[].proto` | Device side, access side | Since 0.5.0. `tcp` (default) or `udp`. With `udp`, the `target` on the device side is a UDP port, and the `local` on the access side listens on UDP as well. Both ends must have the same value. The relay does not accept this key; it does not distinguish what is carried in a route |

Each role may only write its own keys. For example, `local` or `device` in a route on the device side is refused.

### Capacity

| Key | Default | Range | Description |
|---|---|---|---|
| `pool` | 8 | 1 to `limit` | Base number of idle channels per route. Relay: the maximum number of base channels accepted per route. Device side: the number of base channels kept. Access side: the number of prewarmed connections, actually `min(pool, limit ÷ number of routes)` |
| `burst_pool` | 0 | 0 to 128 | Number of channels that can be added temporarily per route; 0 turns this off. The actual maximum is `min(burst_pool, max(0, (limit ÷ number of routes − pool) ÷ 2))`. `init` and `issue` write 16 for the relay and the device side; the background service also uses 16 |
| `burst_hold` | 45s | 1s to 10m | How long a temporary channel is kept after its last use |
| `limit` | 256 | 1 to 32768 | Relay: the total number of all device channels (idle plus carrying traffic). Device side: the total number of channels of this process. Access side: the number of connections handled at the same time on this machine. The relay and the device side must satisfy `number of routes × pool ≤ limit` |
| `queue` | 32 | 1 to 8192 | Relay: the number of requests waiting for an idle channel at the same time, globally. Once a device has been disconnected for more than 30 seconds, requests for it no longer queue and get "不在线" ("not online") immediately |
| `rate` | 536870912 | 4096 to 1099511627776 | Upper limit in bytes per second for each stream in each direction (512 MiB/s by default). Each segment limits separately, and the whole path is bound by the lowest one. Bursts do not exceed 100 milliseconds' worth, nor 256 KiB |

Other limits derived from these keys (relay):

| Limit | Value |
|---|---|
| Handshakes not yet authenticated | `min(limit + 2 × queue + number of routes, 8192)` |
| Authenticated visitors (including queued) | `limit + queue` |
| Prewarmed connections of access sides | `limit` |
| Handshakes not yet authenticated from the same source | 256. The source is counted by IPv4 address or IPv6 /64; loopback, private and link-local addresses are not counted |
| Number of **services** that can be registered with a hub | `limit ÷ (2 × pool) − number of routes in the configuration`: each service reserves `pool` idle channels and the same number of channels in use. See [Capacity and limits (in Chinese)](../operations.md#容量与限额) |

`limit` is not the process's total number of file descriptors. Monitoring connections, target connections, the management interface and the database use descriptors in addition. At startup the relay checks how many files the process can open, and if that is below `2 × limit + queue + 256` it logs a `file_limit` warning event: raise `nofile` (`ulimits` in Compose, `LimitNOFILE` in systemd), or lower `limit`.

### Timing

| Key | Default | Range | Description |
|---|---|---|---|
| `dial` | 5s | 50ms to 168h | Timeout for dialling the relay and dialling the fixed target. The relay waits at most `dial + pong` for the device to confirm that a channel is taken |
| `handshake` | 8s | Same as above | Deadline for the TLS handshake plus the first message |
| `wait` | 12s | Same as above | Relay: the total budget for a request to get a usable channel. Access side: the total budget from the local connection coming in to the relay letting it through |
| `heartbeat` | 15s | Same as above | The relay's heartbeat period for idle channels and monitoring connections. A 0.3 relay tells the peer about it, and the device side and access side follow the relay's value; their own value matters only when connecting to a 0.2 relay |
| `pong` | 6s | Same as above | Final deadline for a heartbeat reply |
| `idle` | 12h | Same as above | When a stream with no data in either direction is reclaimed. Each segment keeps its own time, and the shortest one takes effect |
| `drain` | 20s | Same as above | The longest time to wait at process exit for existing streams to end by themselves. The background service uses 3s |
| `retry_min` | 500ms | 100ms to `retry_max` | Device side, access side: the base of the reconnection rhythm. When the relay does not answer at all (TCP was not established, or the connection was cut before the handshake got an answer), each pause during the first 30 seconds of the disconnection is a quarter to a half of it, and during the following 5 minutes each pause is `retry_min` to `2 × retry_min`, without backoff (for attempts that did not even leave this machine, the pause stays at a quarter to a half throughout these 5 minutes); when a probing dial gets no response, another one is started every four fifths of `retry_min` (not less than 200ms). When the relay answered but the connection did not succeed, the first pause is half of it to all of it |
| `retry_max` | 5s | `retry_min` to 168h | The longest pause. When the relay answered but did not accept, or the disconnection has lasted 5 minutes, there is exponential backoff from `2 × retry_min` up to it. It is also the upper limit for the frequent probing above. The default in 0.2.0 was 30s |

For the full description of the rhythm see [architecture.md (in Chinese)](../architecture.md#重连的节奏).

Keys that a role does not use must also pass the range check.

### Keys added in 0.3

| Key | Default | Range | Used by | Description |
|---|---|---|---|---|
| `keepalive` | 30s | 0, or 3s to 10m | All | How long a peer can be out of contact before the connection counts as broken. Idle connections: the first probe after half the time, 3 probes in total, at intervals of one sixth of the budget. Streams with data in flight: on Linux they are inspected every `max(keepalive ÷ 6, 1 second)`, and are cut (`stream_stranded`) when data has been retransmitted repeatedly without acknowledgement and the silence has lasted this long; on macOS the system cuts them with the same time limit; Windows keeps the system's retransmission limit. The device side's monitoring connection and the access side's presence connection are probed more densely: starting after `keepalive ÷ 15` of silence, every `keepalive ÷ 30` (not less than 1 second), and rebuilt after 5 probes in a row without a response, 7 seconds in total by default. 0 means the system defaults are used, and the inspection, the re-check and this denser probing are turned off as well. See [architecture.md (in Chinese)](../architecture.md#失联的流怎样发现) |
| `selftest` | 1m | 0, or 5s to 24h | Relay | Interval at which the device is made to dial the fixed target without using it; no application data is sent. Skipped when there was a successful stream recently. 0 turns it off |
| `allow_sleep` | false | Boolean | Device side | macOS: allow the computer to go to idle sleep as usual. Without it the program prevents idle sleep, except on battery with the lid closed or with the battery below 20%. Logged-in devices have a key of the same name in `whale.yaml`. Refused when written for another role |

### Keys added in 0.5.0

They are available since 0.5.0. 0.4.0 and earlier programs refuse unknown keys and cannot read a file that contains them.

| Key | Default | Values | Used by | Description |
|---|---|---|---|---|
| `direct` | `auto` | `auto`, `off`; on the access side also `only` | All | Whether the data between the two ends may bypass the relay. `auto`: directly when the two ends can reach each other, through the relay when they cannot. `off`: only through the relay. On the relay it means that this relay does not arrange direct connections, and it no longer opens the UDP port either; **changing this key on the relay needs a restart**, it is not hot-reloaded. On the device side or the access side it only concerns that end. `only`: the access side only goes directly, and local connections are simply closed until the direct connection has been established |
| `routes[].proto` | `tcp` | `tcp`, `udp` | Device side, access side | See [Routes](#routes) |

**The relay's UDP port.** A relay without `direct: off` opens a UDP port in addition, on the same port number as `listen`. Each of the two ends sends it a very small datagram, and it answers "this is the address I see you coming from"; this is how the two ends learn their own addresses on the public internet. It does not forward any data on this port, its answers are never longer than what it received, and the number of answers per second is limited. When this port cannot be opened (it is in use, or there is no permission), the relay starts as usual and the log has a line `reflect_unavailable`: in that case only two ends on the same network can connect directly.

**A note on rollback.** 0.2.0 also refuses unknown keys and cannot read a file containing the three keys from 0.3. When the program generates a configuration itself, it does not write `keepalive` and `selftest` if their values equal the defaults, precisely so that the old program can still read the file after a rollback. Before adding these keys by hand, make sure that you no longer need to roll back to 0.2.0.

### Keys used by each role

| Key | Relay | Device side | Access side |
|---|---|---|---|
| `role` | Required | Required | Required |
| `server` | Forbidden | Required | Required |
| `listen`, `admin` | Required | Forbidden | Forbidden |
| `pins` | Needed when there are configured routes | Forbidden | Forbidden |
| `routes[].device`, `routes[].access` | Used | Forbidden | Forbidden |
| `routes[].target` | Forbidden | Required | Forbidden |
| `routes[].local` | Forbidden | Forbidden | Required |
| `pool` | Used | Used | Used |
| `burst_pool`, `burst_hold` | Used | Used | Not used |
| `limit` | Used | Used | Used |
| `queue` | Used | Not used | Not used |
| `rate`, `idle`, `drain`, `handshake`, `keepalive` | Used | Used | Used |
| `dial`, `pong` | Used | Used | Used |
| `wait` | Used | Not used | Used |
| `heartbeat` | Used, and announced to the peer | The relay's announced value applies. Its own value is used when connecting to a 0.2 relay, and to decide whether to skip a target probe | The relay's announced value applies. The heartbeat of prewarmed connections is the shorter of its own and the relay's |
| `retry_min`, `retry_max` | Not used | Used | Used |
| `selftest` | Used | Not used | Not used |
| `allow_sleep` | Forbidden | Used | Forbidden |
| `direct` | Used | Used | Used, `only` is allowed |
| `routes[].proto` | Forbidden | Used | Used |

### Other files in the same directory

The process reads only the directory that contains `bridge.yaml`.

| File | Role | Content |
|---|---|---|
| `ca.crt` | All | The root of trust. The device side and access side verify the relay with it; the relay verifies both ends of manual mode with it |
| `identity.crt` | All | This machine's certificate. Its validity period, usage and chain of trust are checked at load; **if it has expired, loading fails** |
| `identity.key` | All | This machine's private key; must match the certificate |
| `issuer.crt` | Device side and access side, optional | When this machine's certificate was issued by a different CA, the certificate of that CA. Used only to account for this machine's certificate, not to trust the relay |
| `admin.token` | Relay | Password of the management interface. A single line, 32 to 256 characters |
| `hub.yaml` | Relay | If it exists, the hub is enabled; see [the section above](#hub-hubyaml) |
| `data/` | Relay | A writable data directory; see [Data directory](#data-directory) |

The certificate names of the device side and access side must follow the format of route names. The relay's certificate must be usable for server authentication, the others for client authentication.

### Examples

[examples/](../../examples) in the repository has three examples that serve only for comparing fields. The fingerprints are placeholders and the files cannot be used directly. Real configurations are generated by `whale init` and `whale issue`.

```yaml
# relay in manual mode
role: relay
listen: 0.0.0.0:24443
admin: 127.0.0.1:19441
pins:
  desk: ["<device certificate fingerprint, 64 lower-case hexadecimal digits>"]
  laptop: ["<access side certificate fingerprint>"]
routes:
  - name: orca
    device: desk
    access: [laptop]
burst_pool: 16
```

```yaml
# device side in manual mode
role: device
server: relay.example.com:24443
routes:
  - name: orca
    target: 127.0.0.1:6768
burst_pool: 16
```

```yaml
# access side in manual mode
role: access
server: relay.example.com:24443
routes:
  - name: orca
    local: 127.0.0.1:17681
```

## Commands of manual mode

<a id="运维命令"></a>

These commands all accept `-config <file>`; the default is `bridge.yaml` in the current directory.

| Command | Role | Effect |
|---|---|---|
| `whale check` | All | Checks structure, addresses, durations, certificate chain and usage, without making any connection. With a hub it also prints the hub address, the listener, whether GitHub login is configured, and the database type |
| `whale run` | All | Runs in the foreground. `-container` is only for a relay in a dedicated Docker network: it makes the management interface and the hub listen on all addresses, and requires the process to really be in a container |
| `whale health` | Relay | Requests `/health` of the management interface with `admin.token`; prints `ok` on success |
| `whale diagnose` | Relay | Prints `/diagnose` of the management interface (JSON). Does not dial on its own and does not change any state |
| `whale probe` | Device side | Makes one TCP connection to the fixed target for each route |
| `whale doctor` | Access side | Finds in four steps which segment of the path to the relay is broken. In the last step it makes the device dial the fixed target once without using it; no application data is sent |

The output of `whale diagnose`:

| Field | Meaning |
|---|---|
| `Version` | Relay version |
| `ReloadFailed` | Whether the most recent hot reload failed. True means the configuration on disk has an error and the process is using the previous one |
| `Expires` | When the relay's own certificate expires |
| `Limit` | The value of `limit` |
| `Rules` | The rules of the management interface |
| `Routes` | **Contains only the routes configured in `bridge.yaml`**, not the services in the hub. See the latter in the console |

The main fields of each entry in `Routes`:

| Field | Meaning |
|---|---|
| `Online`, `Since` | Whether the device's monitoring connection is there, and when that last changed |
| `Target`, `Checked` | Whether the fixed target is reachable (`可达` (reachable), `不可达` (unreachable), `未知` (unknown)), and the time of the sample |
| `Ready` | Online, with usable idle channels and a reachable target, and neither paused nor at the concurrency limit |
| `Spare`, `Extra`, `Unverified` | Idle channels that can be assigned, how many of them are temporary, and channels waiting for a re-check |
| `Active`, `Waiting`, `Warm` | Streams in progress, requests in the queue, prewarmed connections of access sides |
| `Up`, `Down`, `Bytes`, `Streams` | Bytes up, down and in total, and the number of confirmed streams. Counted for the process's current configuration; reset to zero after a restart or reload |
| `RTTms`, `RTTminMs`, `Beat` | Heartbeat round trip from relay to device, its minimum, and the time of the most recent reply |
| `Handshakes`, `Resumed` | Number of authenticated connections, and how many of them resumed a TLS session |
| `Failovers`, `Evictions`, `QueueTimeouts` | How often a channel was changed before confirmation, how often an old channel was displaced, and the number of requests that did not get a channel in time |
| `Reconnects`, `ReconnectReason`, `ReconnectAt` | How often the monitoring connection was rebuilt, and the reason and time of the most recent one |
| `LastOK`, `LastError`, `ErrorCode`, `ErrorAt` | When application bytes were last forwarded successfully; the most recent fault |
| `Probe` | Result, time and duration of the most recent end-to-end self-check |
| `Version`, `Platform` | Version and system of the device side. Empty for a 0.2 peer |
| `Expires` | When the certificate each identity used for its most recent connection expires |

### Issuing commands

| Command | Effect |
|---|---|
| `whale init` | Generates a full set of material: an offline CA, a relay, a device side and an access side. With `-hub <hub address>` it generates a relay with a hub instead: the offline CA, the relay directory and a `hub.yaml` to fill in |
| `whale issue` | Issues a certificate for one identity with the offline CA and generates its directory; prints one line `pins.<identity> = <fingerprint>` |

`whale join` from 0.3 has been removed; running it only prints an explanation.

Arguments and defaults of `whale init`:

| Argument | Default | Meaning |
|---|---|---|
| `-dir` | `kit` | Output directory; must be a new directory |
| `-server` | `127.0.0.1:24443` | The relay address both ends dial; also written into the relay certificate |
| `-listen` | `127.0.0.1:24443` | The relay's listening address |
| `-admin` | `127.0.0.1:19441` | Address of the management interface |
| `-route` | `orca` | Route name |
| `-target` | None | Fixed target of the device side. Required without `-hub` |
| `-local` | `127.0.0.1:17681` | Local listening address of the access side |
| `-alt` | None | Additional domain names or IPs in the relay certificate, separated by commas |
| `-hub` | None | The hub's address. When given, a relay with a hub is generated |
| `-web` | `127.0.0.1:19480` | Loopback address the hub listens on, used with `-hub` |

The output of `whale init`:

| Directory | Content |
|---|---|
| `offline/` | `ca.crt`, `ca.key`. The CA is valid for ten years. **Keep the private key offline and do not put it on any online machine** |
| `relay/` | The relay's `bridge.yaml`, certificate, private key and `admin.token`. With `-hub` there is also `hub.yaml`, and `limit` is 16384, `queue` is 2048 and `routes` is empty (room for about 1024 services) |
| `device/`, `access/` | The directories of the device side and the access side. Not present with `-hub` |

The identity names generated by `init` are fixed: device side `japan`, access side `home`, relay `relay`. They are only identifiers; if you want other names, issue them separately with `issue`.

`whale issue` also has `-ca <offline CA directory>`, `-id <identity name>` and `-role device|access|relay`. The certificates it issues are valid for one year. `-role relay` generates only the certificate and private key and does not write `bridge.yaml`.

## Hot reload

Every long-running process reads its configuration directory again every 3 seconds.

| Case | Result |
|---|---|
| The content has not changed | Nothing is done |
| The new content does not pass validation | The previous one stays in use, and the log says so once. The relay's `ReloadFailed` is true |
| `role`, `admin`, `listen` or the access side's `local` changed | Treated as an error; a restart is needed |
| `hub.yaml` was added or removed | Treated as an error; a restart is needed |
| Any other change, including certificates, private keys, `admin.token`, even just a comment | A new engine is put in place, and **all connections and all streams in progress are cut immediately** |
| Only `hub.yaml` and its side files changed | The hub's policy takes effect immediately, without touching the data plane |

Cutting all connections is deliberate: only this way does revoking a fingerprint or a route take effect at once. Schedule configuration changes on the relay for off-peak hours.

## Management interface and management database

Besides `/health` and `/diagnose`, the relay's management interface (`admin`) has `/metrics`, `/vitals`, a web page, and the write endpoint of that page, `/rule`. For the metrics see [operations.md (in Chinese)](../operations.md#指标).

- All paths require HTTP Basic authentication: the user is `admin` and the password is the content of `admin.token`.
- Write operations additionally require `POST`, `Content-Type: application/json` and the request header `X-Whale-Admin: edit`, and must not be cross-site requests.
- The rules are stored in `<data directory>/management.db`. There are only three: alias, pause, concurrency limit.
- A rule can only apply to an identity (`peer/<identity>`) or a route (`route/<route>`) in `bridge.yaml`. A concurrency limit can only be set on a route, and cannot exceed `limit`.
- **Rules can only tighten, never loosen.** They cannot add targets, issue keys or go beyond what the certificates authorise.
- Pausing closes the related connections immediately. After resuming, the peers reconnect by themselves.
- Edits carry a version number; when someone else has saved first, 409 is returned, and you refresh before changing it.
- The rules of an identity or route removed from `bridge.yaml` are no longer shown; when the same name is added back, the old rules take effect again. Do not reuse names that have been retired.
- Services in the hub are not managed here; pause them with `whale service disable` or in the hub's console.

<a id="私有模式签发撤销与轮换"></a>

## Manual mode: issuing, revoking and rotating

The following applies only to routes configured by hand in `bridge.yaml`. Devices logged in with `whale login` are managed by the hub, and their certificates are renewed automatically. Only the two sections "Relay certificate" and "Management password" also apply to a relay with a hub.

### Adding a device and an access side

On the machine that keeps the offline CA, issue each identity into a new directory:

```sh
whale issue -ca kit/offline -dir desk-device -id desk -role device \
  -server relay.example.com:24443 -route lab -target 127.0.0.1:18081
whale issue -ca kit/offline -dir desk-access -id laptop -role access \
  -server relay.example.com:24443 -route lab -local 127.0.0.1:17682
```

1. Add the fingerprints from the two outputs to `pins.desk` and `pins.laptop` on the relay.
2. Add `{name: lab, device: desk, access: [laptop]}` to the relay's `routes`.
3. Run `whale check` on a copy, and replace the relay's `bridge.yaml` once it passes. Note that this cuts the existing streams on the relay.
4. Deliver the two new directories to the two computers.

When one device has to provide several routes, keep using its one identity: write one more fixed target in the device-side configuration, one more local address on the access side, and authorise each of them on the relay.

### Emergency revocation

1. Pause the identity in the management interface and confirm that its connections have been cut.
2. Remove it from `pins` and `routes`; also remove routes that are no longer used.
3. Do not leave an empty list of fingerprints, because such a configuration does not pass validation. When this is the only route left, keep it paused, issue a replacement identity, and then change the configuration.

Pausing is only an emergency measure. A lasting revocation must be made in `bridge.yaml`.

### Normal rotation

1. Issue into a new directory with the same identity name, role and target.
2. Keep both the old and the new fingerprint in the relay's `pins`.
3. Deliver the new certificate and private key to that computer, and confirm that it has connected with the new certificate.
4. Delete the old fingerprint from `pins`.

The management interface shows when the certificate of each identity's most recent connection expires. For identities that are not connected, check with `whale check` on their own machine.

### Relay certificate

```sh
whale issue -ca kit/offline -dir relay-new -id relay -role relay \
  -server relay.example.com:24443
```

- Reissue with the original CA and the same domain name and port, and replace only `identity.crt` and `identity.key`; leave the other files as they are.
- Both ends verify the relay by the CA and the name in the certificate and do not pin the relay's fingerprint separately, so changing the certificate needs no change on either end.
- The certificate is valid for one year. **After it expires the relay accepts no handshakes at all**, so renew it in advance; see [operations.md (in Chinese)](../operations.md#证书).
- If the CA private key or the relay private key leaks: stop the service, run `init` again for a full new set, and switch over one end at a time.

### Management password

Generate a random single-line string of 32 to 256 characters and replace `admin.token` with it (permissions 0600). It takes effect within 3 seconds and also cuts the existing connections on the relay; the old password saved in browsers stops working.

## What to do after a credential leaks

| What leaked | What the other party can do | What to do |
|---|---|---|
| A `link` address, or an Orca link that contains it | Connect to that service; after that the service's own authentication still applies | `whale service address <service> --renew`, or change the address in the console: the old address is invalidated immediately and the streams that came in through it are cut |
| A web domain name | `login`: of no use, the owner's account is still needed. `public`: it is public anyway | It can be changed in the same way when needed |
| A device's `identity.key` or the whole state directory | Impersonate that device: receive the streams that connect to it, access the private services in the account that allow it, and also add services in its name | `whale device revoke <device>` (needs `WHALE_KEY`) or revoke it in the console; takes effect immediately. Then run `whale login` on that computer |
| An API key `wbk_…` | `enroll`: enrol devices into your account, and an enrolled device can access the private services in the account that have no allow list. `read`: read devices, services and `link` addresses, and also the device events and the traffic, but no source IP addresses. `manage`: rename, pause, narrow, remove, change addresses, revoke devices. None of them can widen access | Delete the key in the console; it stops working immediately. Check the device list for any you do not recognise and remove them. If the key had `read` or `manage`, change all `link` addresses |
| The hub session cookie | Operate the console as you for up to 30 days, and open your `login` web services | Log out in the console, which ends this one session and invalidates the passes obtained with it. To end all sessions, an administrator disables the account and then restores it |
| `wbt_…`, `wbd_…` used for login | Within 10 minutes, enrol one device in place of that one approval | Check the device list and remove any you do not recognise |
| `admin.token` | Anyone who can connect to the loopback management interface can see diagnostics and tighten rules | Change it; see [Management password](#management-password) |
| The relay's `identity.key` | Together with hijacking the line, impersonate the relay | Reissue with the offline CA and replace it. The old certificate is still trusted by devices until it expires, and there is no revocation mechanism; when the consequences are serious, run `init` again and have all devices log in again |
| The offline CA private key | Issue relay certificates that are trusted, and identities for manual mode | Run `init` again for a full new set |
| The enrolment CA private key `hub-ca.key` | Issue device certificates. The relay and the hub also require the public key to be the one that was enrolled, so with this key alone no service can be reached | The impact is limited. Replacing it means all devices log in again; see [operations.md (in Chinese)](../operations.md#登记-ca) |
| `github.secret` | Together with a user's authorisation code, impersonate your hub to obtain a token from GitHub | Reset the Client secret on GitHub and update the file; takes effect within 3 seconds |
| `database.secret` | Read and write all of the hub's data | Change the database password, update the file, restart |
| The release signing private key | Together with control of the download source, push any program to installed devices | Rotate it as described in [releasing.md (in Chinese)](../releasing.md#轮换), and tell users to upgrade |

When you are done, go through the audit log; see [operations.md (in Chinese)](../operations.md#审计日志). Records are kept for 180 days.
