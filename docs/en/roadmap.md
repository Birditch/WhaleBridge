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
| UDP services | Planned | See below |
| Direct peer-to-peer connections | Planned | See below |
| Several relays under one hub | Planned | The API already has a place for “which relay the device should use”; it only ever returns one |

### Control plane

| Feature | Status | Notes |
|---|---|---|
| GitHub OAuth login, command line login, API keys | Done | |
| Issuing, renewing, revoking and replacing device certificates | Done | |
| Quotas, rate limits, limits on simultaneous connections, disabling accounts, audit log | Done | Quotas are settled about every 30 seconds |
| Migration from the 0.3 database, compatibility API for 0.3 clients | Done | Verified with a hand-built 0.3 database, on SQLite and on PostgreSQL; converting the structure and going back was rehearsed on a copy of the official hub's database, converting rows of data has not been verified on real data |
| User console and operator interface | Done | See the pages themselves; they only show real data returned by the API |
| Control plane as a separate process | Planned | `directory` is the only interface between the engine and the control plane, see [architecture.md](../architecture.md) (in Chinese) |
| Adjusting quotas per account, relay node registration and health-based scheduling | Planned | |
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

The status of the distribution channels is recorded separately in [releasing.md](../releasing.md) (in Chinese). In one sentence: **0.4 has not been released, and no channel is live.**

## 2. Directions not yet implemented: assessment

### 1. QUIC / HTTP3 / UDP-based transport

**Evidence.** A dedicated comparison experiment was done, 2696 runs in total. The method and results are in
[bench/transport/README.md](../../bench/transport/README.md) (in Chinese), with a summary in the section “传输方式的实验” (“Transport experiments”) of [performance.md](../performance.md) (in Chinese):

- Merging all streams into one TCP connection: with 2% packet loss and a download in parallel, the echo P95 got worse, from 205 milliseconds to 2980 milliseconds. The conclusion is not to merge,
  and to keep “one TCP+TLS connection per stream, with a prewarmed pool”.
- QUIC: after the network is down for 2 to 4 seconds it recovers faster (0.3 seconds against 1.4 seconds), and streams are not broken when the address changes.

**Judgment.** Do not switch now. The main benefits of QUIC are recovery after network loss and connection migration, and since 0.3 the “recovery time for new requests” is already within 1 second in 27 scenarios.
The cost is that a TCP fallback must be kept (there is no evidence on whether UDP stays usable over the long term on real cross-border routes), which means maintaining two transports, plus one large dependency
(at present there are only 5 direct dependencies in all). For two things it is a necessary condition and not an optimization: UDP services and direct peer-to-peer connections. So QUIC should be done together with those two. The measurement
that will have to be added then is the reachability of UDP on real routes and how far it is rate-limited.

### 2. UDP services

**Current state.** Not implemented. Running `whale service add udp` or `whale up udp` answers explicitly “还没有实现” (“not implemented yet”) and exits with 2, logged in or not; it does not pretend to succeed.

**Assessment.** Forwarding UDP datagrams over the existing TCP channels is technically feasible (adding framing is enough). But putting unreliable, unordered datagrams into a reliable, ordered
stream multiplies the latency when packets are lost, which is exactly the worst case for the applications that really need UDP, such as games, audio and video. For small request-response traffic such as DNS
it is acceptable. Conclusion: either wait for a UDP-based transport (the previous item), or offer it only for “request-response, latency-insensitive” uses and state the limits.
Nothing has been measured.

### 3. Direct peer-to-peer connections and NAT traversal

**Assessment.** It needs three things that do not exist now: end-to-end key agreement between devices (the present chain of trust is “each side trusts the relay”), signaling for hole punching together with
STUN-like probing, and a UDP-based transport. It would also change the security model. With a direct connection the relay no longer sees the traffic, which is good, but the controls now enforced by the relay, such as quotas, rate limits and
cutting connections, would also need a different implementation. This is a separate phase, not a switch added to the existing structure.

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
2. Complete the final release of 0.4. The candidate `v0.4.0-rc.1` has been through the release pipeline with its signatures; what is left is the final version, and the first real publication on each channel. The channels are set up as described in [releasing.md](../releasing.md) (in Chinese).
3. Upgrade the production hub from 0.3 to 0.4, and decide whether to provide a web domain (`tunnel.domain`). After the upgrade, go through the [checklist for real machines](../acceptance-0.4.md) (in Chinese) on two Macs: signing in with a real GitHub account, the login item, restarting and uninstalling have not been looked at on a real machine so far.
4. Verify compatibility with real applications one by one and record it. So far only OpenSSH, nginx and PostgreSQL have been walked through over private access, in a container ([record, in Chinese](../results/v0.4.0/apps/README.md)); still missing are the `login`, `link` and `public` modes, common web applications, NAS administration pages, remote desktop and Orca, and real networks.
5. A local API, so that a system-level service does not need elevation for every command.
