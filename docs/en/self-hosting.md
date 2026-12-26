# Hosting your own relay

> This is a translation of [the Chinese original](../self-hosting.md). Where the two differ, the Chinese text is the reference.

This document gives the shortest steps for setting up the relay on your own server, for version 0.5.0. For a hub that serves other people over the long term, read the complete [operations.md (in Chinese)](../operations.md).

The commands were compiled from the code and the templates. **They have not been walked through one by one on a fresh server.** Replace `bridge.example.com` and `relay.example.com` in the examples with your own.

## Should you host it yourself

| | Using a hub run by someone else | Self-hosting, with a hub | Self-hosting, manual mode |
|---|---|---|---|
| What you need | A GitHub account | A server, a domain, an HTTPS certificate, a GitHub OAuth App | A machine that both ends can connect to |
| Who can see the traffic at the relay | The operator of the hub | You | You |
| Adding a device | `whale login` | `whale login --hub …` | Issue a certificate for each identity and change the relay configuration |
| Ways of access | Depends on which ones the operator offers | Private and `link`; with `tunnel.domain` configured, also `login` and `public` | Only private access with the program installed on both ends |
| Certificate renewal | Automatic | Automatic for devices; **the relay certificate is renewed by hand once a year** | All by hand, once a year |
| Program updates | Automatic | You put the new version in place, then devices update automatically (this needs your own signing key, or the official Release) | By hand |
| Depends on GitHub | At login | At login | No |
| Who to turn to when something goes wrong | The operator | Yourself | Yourself |

What you gain by self-hosting: the machine that forwards your traffic is in your hands, you set the limits, and the latency depends on the location you choose. What it costs: the server, backups, certificate renewal, upgrades and security updates are all your job.

Two things that self-hosting does not change:

- **The relay can still read what it forwards**; there is no end-to-end encryption. Self-hosting only means that the person who "can read it" is now you. Keep the forwarded services' own encryption and authentication. See [security.md](security.md).
- A hub has exactly one relay. Relays in several regions are planned; see [roadmap.md](roadmap.md).

Choosing a location: from the devices you will actually use, measure the round trip to each candidate machine for a while, and choose by the measured latency and packet loss. The one that is closer on the map is not necessarily faster.

Choosing a mode:

- Devices will come and go, browsers or clients without the program need access, or you want automatic renewal: **with a hub**.
- Only two or three fixed machines, no wish to depend on GitHub, no domain: **manual mode**.
- One relay can have a hub and manually configured routes at the same time.

## Preparing the program

Use the `whalebridge-<system>-<architecture>` files of the [Release](https://github.com/Birditch/WhaleBridge/releases); the hub's web pages are compiled into them. How to check them is in the [release notes](../../RELEASE.md#资产) (in Chinese). You can also build it yourself. You need Git and Go. With a hub you also need Node.js, to build the hub's web pages (for versions see [development.md (in Chinese)](../development.md#环境)):

```sh
git clone https://github.com/Birditch/WhaleBridge.git
cd WhaleBridge
WHALE_WEB=build ./scripts/build.sh      # for manual mode only, without a hub: WHALE_WEB=skip
```

`dist/` will contain the programs for six platforms and `SHA256SUMS`. The server that runs the hub does not need Node.js; the web pages are already compiled into the program. The resulting `whalebridge-<system>-<architecture>` is `whale`; the same program plays every role. Below, `whale` means the one on your own computer.

<a id="带门户"></a>

## With a hub: six steps

Goal: one Linux server, with systemd running the relay and the hub, nginx providing HTTPS, and the built-in SQLite as the database. Docker and PostgreSQL are not needed.

### 1. Generate the configuration

On your own computer:

```sh
whale init -dir kit -hub https://bridge.example.com \
  -server bridge.example.com:30643 -listen 0.0.0.0:30643
```

`kit/offline/` contains the private key of the offline CA. **Keep it on your side, store it encrypted, and do not upload it.** `kit/relay/` is what goes on the server.

### 2. GitHub OAuth App

In GitHub's Developer settings, create a new OAuth App with the callback URL `https://bridge.example.com/auth/github/callback`. Then edit `kit/relay/hub.yaml`:

```yaml
github:
  client_id: <Client ID>
admins: [<your numeric GitHub ID>]
allow: [<numeric GitHub IDs that may use it>]   # fill this in when it is only for your own people; empty means any GitHub account can use it
```

Leave the other keys as they were generated. The numeric ID is the `id` returned by `https://api.github.com/users/<username>`. Write the Client secret into `kit/relay/github.secret` (a single line, permissions 0600), then validate:

```sh
chmod 600 kit/relay/github.secret
whale check -config kit/relay/bridge.yaml
```

### 3. Put it on the server

Upload `dist/`, `kit/relay/` and `deploy/whalebridge@.service`. On the server:

```sh
sudo groupadd --system whalebridge 2>/dev/null || true
sudo useradd --system --gid whalebridge --home-dir /etc/whalebridge --shell /usr/sbin/nologin whalebridge
sudo install -m 0755 dist/whalebridge-linux-amd64 /usr/local/bin/whalebridge
sudo mkdir -p /etc/whalebridge
sudo cp -R kit/relay /etc/whalebridge/relay
sudo mkdir -p /etc/whalebridge/relay/data /etc/whalebridge/relay/downloads
sudo cp dist/whalebridge-* dist/SHA256SUMS /etc/whalebridge/relay/downloads/
sudo chown -R whalebridge:whalebridge /etc/whalebridge
sudo chmod 700 /etc/whalebridge/relay
sudo install -m 0644 deploy/whalebridge@.service /etc/systemd/system/whalebridge@.service
sudo systemctl daemon-reload
sudo systemctl enable --now whalebridge@relay
sudo journalctl -u whalebridge@relay -n 20
curl -fsS http://127.0.0.1:19480/healthz      # ok
```

`downloads/` lets other devices install the program from your hub. Without these files, downloads are redirected to the Release on GitHub: the latest one unless a version was asked for.

### 4. HTTPS

Replace the domain and the certificate paths in [deploy/nginx-hub.conf](../../deploy/nginx-hub.conf) with yours, put it into nginx's `http` block, obtain the website certificate, and reload once `nginx -t` passes. For step-by-step instructions see [operations.md (in Chinese)](../operations.md#五nginx-与网站证书).

In the firewall and the cloud provider's security group, allow 80, 443 and the relay port (30643 in the example). The relay port is raw TCP and cannot go through a CDN. **Do not** allow 19480 and 19441.

### 5. Point the devices at it

On each device:

```sh
curl -fsSL https://bridge.example.com/install.sh | sh
whale login --hub https://bridge.example.com
```

- The installation script downloaded from your hub only checks `SHA256SUMS`, not the signature: the trust comes from your HTTPS.
- You can also set the environment variable `WHALE_HUB=https://bridge.example.com`; after that, `whale login` does not need `--hub`. After login the hub address is stored in the device's configuration, so the variable does not have to stay set.
- A device that is already logged in to another hub cannot be switched directly. First run `whale uninstall` (it removes the device from the original account and deletes the program on this machine), then install and log in again with the two commands above. The accounts, devices, services and addresses of two hubs are not shared; services have to be exposed again.
- Usage after login is exactly the same as with the official hub; see [guide.md](guide.md).

### 6. Before you start using it

- [ ] Back up `/etc/whalebridge/relay/` (except `downloads/`). For `data/hub.db`, stop the service before copying. If `data/hub-ca.*` is lost, all devices have to log in again. See [Backup and restore (in Chinese)](../operations.md#备份与恢复).
- [ ] Note in your calendar that **the relay certificate expires after one year**, and renew it a month ahead; see [Relay certificate (in Chinese)](../operations.md#中继证书).
- [ ] If it is open to any GitHub account, set `limits.quota`; see [Traffic (in Chinese)](../operations.md#流量).
- [ ] If you need the two web ways of access, `login` and `public`, configure `tunnel.domain` and add [deploy/nginx-tunnel.conf](../../deploy/nginx-tunnel.conf) to nginx; see [Web domain (in Chinese)](../operations.md#网页域名tunneldomain).

Upgrading: build the new version, stop the service and back up first, replace `/usr/local/bin/whalebridge` and the files in `downloads/`, then start it again. A directory filled this way has no signed manifest, so devices do not update automatically; the installation script has to be run again on the devices. If you want devices to update automatically, see the three sources in [Preparing the program files (in Chinese)](../operations.md#六准备程序文件).

## Manual mode

Goal: one relay, one device side that provides a service, and one access side that uses it. There is no hub, there are no accounts and there are no web pages; who can connect to what is written entirely in the relay's configuration.

### 1. Generate a full set

On your own computer; `-target` is the service to expose on the device-side machine:

```sh
whale init -dir kit -server relay.example.com:24443 -listen 0.0.0.0:24443 \
  -route web -target 127.0.0.1:3000 -local 127.0.0.1:17681
```

`-server` may be an IP. You get four directories:

| Directory | Where it goes |
|---|---|
| `kit/offline/` | Stays with you, stored encrypted. It is needed later for adding identities and for renewal |
| `kit/relay/` | The relay |
| `kit/device/` | The machine that provides the service |
| `kit/access/` | The machine that accesses it |

Every directory contains a private key. Transfer them by an encrypted method such as `scp`, and afterwards confirm that the permissions are 0600. `-target` is **not restricted in range** here: it connects to whatever you write.

### 2. Start the three ends

```sh
whale run -config kit/relay/bridge.yaml     # relay
whale run -config kit/device/bridge.yaml    # device side
whale run -config kit/access/bridge.yaml    # access side
```

Allow port 24443 on the relay; the other two ends need no inbound port. Two ends that are not on the same network only [connect directly](guide.md#direct-connections) if you also allow UDP on the same port number; if you do not, all data goes through the relay. Then open `http://127.0.0.1:17681` on the access-side machine, and what you see is the service on port 3000 of the device side.

If it does not work, check in this order:

```sh
whale probe  -config kit/device/bridge.yaml    # can the device side connect to the target
whale doctor -config kit/access/bridge.yaml    # seen from the access side, which segment is broken
```

### 3. Running it long term

For templates that turn it into a system service or a container (systemd, launchd, Docker, Windows Task Scheduler), see [Installing manual mode (in Chinese)](../operations.md#手工模式的安装).

### 4. What has to be done later

- Adding a device side or an access side, revoking an identity, rotating certificates every year: [configuration.md](configuration.md#manual-mode-issuing-revoking-and-rotating).
- **All certificates expire after one year**, including the relay's. There is no automatic renewal.
- To change to a hub: add `hub.yaml` to the relay directory and restart; the existing routes can stay. For the keys see [configuration.md](configuration.md#hub-hubyaml). The relay's `limit` is only 256 by default and has to be raised when there is a hub.

## Switching back

When you no longer want your own hub: run `whale uninstall` on every device, then install and log in from another hub and expose the services again. Both `link` addresses and web addresses change, so clients that used the old addresses have to be updated. Then stop the service on the server, destroy `kit/` and the private keys on the server, and delete the OAuth App on GitHub.
