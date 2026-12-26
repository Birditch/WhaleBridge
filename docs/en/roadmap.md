# Current state and roadmap

> This is a translation of [the Chinese original](../roadmap.md). Where the two differ, the Chinese text is the reference.

This document has two parts: how far things have actually got, and the conclusions of the assessment of each direction that has not been done.
The assessments give only evidence and judgment, no dates. Where something has not been measured, it says “not measured” explicitly.

## 1. Feature status

What the statuses mean:

- **Done**: there is code and there are automated tests, and the tests pass in this repository.
- **Experimental**: there is code, but it has not been verified by actually running it in the target environment, or it has only been partly verified.
- **Planned**: there is no code.

### Core networking and service model

| Feature | Status | Notes |
|---|---|---|
| Devices only connect outbound, reconnect automatically, recover after network changes | Done | Recovery times for 28 failure scenarios are in [performance.md](../performance.md) (in Chinese) |
| Account → device → service, several services per device | Done | |
| Protocols: TCP, HTTP, WebSocket | Done | gRPC works over TCP (private access); not tested separately |
| Ways of access: private / login / link / public | Done | login and public need the operator to configure `tunnel.domain` |
| Target range protection (loopback / explicitly allowed private networks) | Done | |
| Service templates: ssh, web, api, ws, nas, rdp, vnc, tcp, orca | Done | A template is only a set of defaults. Against real applications only the private access of the `ssh`, `web` and `tcp` templates has been verified (OpenSSH, nginx, PostgreSQL; [record, in Chinese](../results/v0.4.0/apps/README.md)); **the others have not been verified one by one against real applications** |
| UDP services | Done in 0.5.0 | Only one way of access, `private`. Through the relay, the datagrams are carried inside TCP, see below |
| Direct connections between two computers (not through the relay) | Experimental (0.5.0) | There are automated tests, and the combinations have been run one by one in a NAT lab environment built from containers ([record, in Chinese](../results/direct/README.md)); **it has not been verified on real home routers and carrier networks**. The official hub's relay has been upgraded to 0.5 and arranges direct connections. See below |
| Several relays under one hub | Planned | The API already has a place for “which relay the device should use”; it only ever returns one |

### Control plane

| Feature | Status | Notes |
|---|---|---|
| GitHub OAuth login, command line login, API keys | Done | |
| Issuing, renewing, revoking and replacing device certificates | Done | |
| Quotas, rate limits, limits on simultaneous connections, disabling accounts, audit log | Done | Quotas are settled about every 30 seconds |
| Migration from the 0.3 database, compatibility API for 0.3 clients | Done | Verified with a hand-built 0.3 database, on SQLite and on PostgreSQL; the official hub has been converted, but it had no computers yet, so converting computers and access ends has not been verified on real data |
| User console and operator interface | Done | See the pages themselves; they only show real data returned by the API |
| Control plane as a separate process | Planned | `directory` is the only interface between the engine and the control plane, see [architecture.md](../architecture.md) (in Chinese) |
| Adjusting limits per account | Done, not released | An administrator sets the number of devices, the traffic and four more limits for one account, gives it a plan, and gives or takes back traffic packs; see the [operations manual (in Chinese)](../operations.md#给一个账号单独调) |
| Plans and traffic packs, paid for through an epay (易支付) platform | Done, not released | What is sold and at what price is decided by the operator in `hub.yaml`; without a payment platform, administrators hand them out. **It has not been connected to a real platform**; see the [operations manual (in Chinese)](../operations.md#套餐流量包与收款) |
| Relay node registration and health-based scheduling | Planned | |
| Paging and filtering the audit log | Planned | The API only has `limit` and gives at most the latest 500 entries; older ones have to be read from the database, see [operations.md](../operations.md) (in Chinese) |
| An API that lists the templates | Planned | The templates are compiled into the command line program, and the hub has no API for them |
| The approval page telling “already dealt with” from “invalid code” | Planned | The hub answers 404 in both cases and the page says the code is invalid or has expired. Telling them apart means the hub keeping a request for a while after it was decided |

### Background service and command line

| Feature | Status | Notes |
|---|---|---|
| macOS LaunchAgent (user level) | Done | The service manager is a stand-in in the tests; real installation was verified on an earlier version |
| Linux systemd user unit | Done | Same as above |
| Linux systemd system unit (provided by the deb/rpm) | Done | The whole procedure has been run in systemd containers of AlmaLinux 9 (rpm) and Debian 12 (deb): installation, system-level login, exposing a service, private access from another machine, stop and start, starting by itself after a restart, upgrade, uninstallation. The target was a simulated service; it has not been repeated on real hardware or on amd64. The record is in [packaging/README.md](../../packaging/README.md#the-system-wide-service-end-to-end) |
| Windows service | Experimental | CI really registers, runs, restarts and removes it on GitHub's Windows Server machines each time; **it has not been used on a personal Windows computer** |
| Unified command line, `--json`, exit codes | Done | |
| `doctor`, `netcheck`, `ping` (end-to-end probes) | Done | |
| Log levels and JSON logs | Done | |
| Local API (viewing the status of a system-level service without administrator rights) | Planned | Commands for a system-level service currently need `sudo` |

### Distribution

The status of the distribution channels is recorded separately in [releasing.md](../releasing.md) (in Chinese). In one sentence: 0.5.0 has been released, and all channels are available, with those for Windows being experimental; the programs carry no platform code signature.

## 2. Directions not yet implemented: assessment

### 1. QUIC / HTTP3 / UDP-based transport

**Evidence.** A dedicated comparison experiment was done, 2696 runs in total. The method and results are in
[bench/transport/README.md](../../bench/transport/README.md) (in Chinese), with a summary in the section “传输方式的实验” (“Transport experiments”) of [performance.md](../performance.md) (in Chinese):

- Merging all streams into one TCP connection: with 2% packet loss and a download in parallel, the echo P95 got worse, from 205 milliseconds to 2980 milliseconds. The conclusion is not to merge,
  and to keep “one TCP+TLS connection per stream, with a prewarmed pool”.
- QUIC: after the network is down for 2 to 4 seconds it recovers faster (0.3 seconds against 1.4 seconds), and streams are not broken when the address changes.

**Judgment.** Do not switch the segment to the relay now. The main benefits of QUIC are recovery after network loss and connection migration, and since 0.3 the “recovery time for new requests” is already within 1 second in 27 scenarios.
The cost is that a TCP fallback must be kept (there is no evidence on whether UDP stays usable over the long term on real cross-border routes), which means maintaining two transports.

**The part that was done later.** The segment of a direct connection between two computers uses QUIC (item 3 below), so `quic-go` has become a direct dependency. The connections to the relay were not touched:
they are still one TCP plus TLS 1.3 connection per stream. They are also what is used when a direct connection does not work, so “a TCP fallback must be kept” is already satisfied. The measurement that is missing has not changed:
the reachability of UDP on real routes and how far it is rate-limited.

### 2. UDP services

**Current state.** Done, released in 0.5.0. `whale service add udp <port>` exposes one, and `whale connect` on another computer opens a local UDP port.
There is only one way of access, `private`. For how to use it see the [user guide](guide.md#udp-services).

**How it is carried.** There are two paths:

- Through the relay: each datagram is put into an ordinary TCP stream together with its length. The relay does not know that there are datagrams inside; traffic, quotas, rate limits and pausing work as they do for TCP services.
- Directly (the next item): over the DATAGRAM frames of QUIC. What is lost is lost, it is neither retransmitted nor queued, which is how UDP itself behaves. A datagram larger than what fits into one packet is split and put together again.

**Limits.** The path through the relay puts unreliable, unordered datagrams into a reliable, ordered stream: when the line loses packets, the datagrams behind them wait as well. Small traffic of one question and one answer, such as DNS, is not affected;
uses such as games and voice stutter on lines that lose packets, and need a direct connection. How big the difference is when packets are lost **has not been measured**. After how long without traffic a sender is forgotten, and
how long a datagram can be, is in the user guide.

### 3. Direct connections between two computers and NAT traversal

**Current state.** Done, released in 0.5.0, with the status experimental. When two computers in the same account can reach each other directly, the data of `whale connect` does not go through the relay,
for TCP and for UDP services. For how to use it see the [user guide](guide.md#direct-connections), for the security considerations see [security.md](security.md#513-direct-connections).

**The three things the original assessment said were missing, and what each of them is now:**

- Key agreement between the two computers: a direct connection is a QUIC connection with TLS 1.3, and both sides present the device certificate issued by the hub. When the relay arranges it, it tells each side “what the other one is called and
  what its public key is”, and this is checked during the handshake. So what is trusted is still the certificates issued by the hub. No new trust relationship was introduced, and by the same token it does not keep anything secret from the hub's operator.
- Signaling and probing: each side makes a request through the relay; after checking the permissions, the relay joins these two connections together, and the two sides exchange addresses over them. The relay's UDP port answers “this is the address
  I see you coming from”. After that both sides send authenticated probe packets to each of the other's addresses at the same time.
- A UDP-based transport: `quic-go`.

**The controls that the relay enforces.** Quotas, rate limits and limits on simultaneous connections do not reach direct connections; this is a limit that is stated openly. Cutting does reach them: the connection through the relay that was used to arrange the direct connection stays open,
and both sides send a heartbeat on it every so often. As soon as the relay closes it (the service was paused, the device was revoked, the account was disabled, the quota was used up, the device was taken off the allow list, the relay restarted),
both sides close the direct connection immediately. An operator of a relay who does not want unmetered traffic can write `direct: off` on the relay.

**What was measured in the lab environment.** “Two home routers and one relay” were built from containers and the Linux kernel's own address translation, to see, combination by combination, whether a direct connection can be established,
whether the data goes through the relay as usual when it cannot, and how long recovery takes after the path is cut midway. The method, the figures and the limits are in [results/direct/README.md](../results/direct/README.md) (in Chinese).

**What was not done.**

- No verification on real home routers, carrier networks (including carrier-grade NAT) and cross-border routes. Address translation in the lab environment has only two kinds of behaviour; real equipment comes in every variety.
- When both sides are hard to get through to (one side is behind a symmetric NAT and the other one is behind a router too), nothing further such as guessing ports is attempted; the data simply goes through the relay.
- UPnP, NAT-PMP and PCP are not used to ask the router to open a port.
- There is no TURN-like UDP relay: what is used when the two cannot reach each other directly is the TCP relay.
- The official hub's relay was upgraded to 0.5 on 2026-12-26: it arranges direct connections and its UDP port is open. It has been asked from one computer on a real network and told that computer its public address; nobody has yet tried two real computers connecting directly through it.

### 4. Relays in several regions and choosing a node

**Current state.** One hub has only one relay. Japan, Singapore, the US West Coast, Europe and so on are only **regions where deployment may be possible in the future**; this does not mean that nodes exist there.

**Assessment.** The seam between the engine and the control plane (`directory`) already asks and answers in terms of “which relay a route belongs to”, and `relay list` on the device side is also designed around a list,
so adding nodes is mainly work in the control plane: node registration and heartbeats, assigning routes to nodes, and handing over when the device and the access side land on different nodes.
The principle for choosing a node is settled first: **go by the device's own measurements (connection time, round-trip time, packet loss), and do not infer from geography which node is faster.**
`whale relay status` already does this kind of measurement for a single node.

### 5. Virtual network interface and private networks (TUN)

**Assessment.** This is a different kind of product (giving a device a private network address instead of exposing specific services). It needs administrator rights to install a network driver (Wintun on Windows,
a system extension or utun on macOS), taking over routes and DNS, and changing access control from “a list of services” to “network policy”. It runs against the security approach of “by default, only
expose explicit loopback targets”. Adding it to the existing product is not recommended; if it is done, it should be a separate mode that is explicitly enabled.

### 6. Graphical client

**Assessment.** The command line and the background service are complete, and both status and operations have `--json`. A graphical interface can be built entirely on top of them without changing the core.
Its priority is lower than that of the local API (which a graphical interface also needs in order to avoid elevation with a system-level service).

### 7. Private deployment for enterprises

**Assessment.** Self-hosting already works (see [self-hosting.md](self-hosting.md)). What is still missing for “enterprise”: identity sources other than GitHub (OIDC/SAML),
groups and policies, audit export, and high availability of the control plane. Of these, identity sources are the prerequisite and the rest depend on them.

### 8. System-level protection of the device's private key

**Assessment.** At present the private key is a `0600` file in the state directory. Putting it into the macOS Keychain / Windows DPAPI / a TPM or keyring on Linux would raise
the bar for the threat “the file is copied”. But the background service needs to read it when nobody is logged in, and how to do that differs on every platform and is easy to get wrong. It is worth doing,
and needs to be designed and verified platform by platform.

## 3. What most needs doing next

Ordered by “making what already exists really usable”, not by new features:

1. Verify the background service, the install script and the MSI on a personal Windows computer (including sleep and wake, a change of network, and the warnings of the system about an unknown publisher), and turn “experimental” into “done” or fix it until it works.
2. Decide whether the official hub provides a web domain (`tunnel.domain`).
3. Go through the [checklist for real machines](../acceptance-0.4.md) (in Chinese) on two Macs: signing in with a real GitHub account, the login item, restarting and uninstalling have not been looked at on a real machine so far.
4. Verify compatibility with real applications one by one and record it. So far only OpenSSH, nginx and PostgreSQL have been walked through over private access, in a container ([record, in Chinese](../results/v0.4.0/apps/README.md)); still missing are the `login`, `link` and `public` modes, common web applications, NAS administration pages, remote desktop and Orca, and real networks.
5. A local API, so that a system-level service does not need elevation for every command.
6. Direct connections: verify them on real networks (home broadband from two different carriers, a phone hotspot, a company network); only then can removing “experimental” be discussed.
