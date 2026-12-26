# Security model, threat model and privacy

> This is a translation of [the Chinese original](../security.md). Where the two differ, the Chinese text is the reference.

This document says what WhaleBridge protects, what it relies on to do so, what it cannot protect, and which data it collects and does not collect.
It describes the 0.5 implementation. Where something is not implemented, it says "there is none"; it is not written as a promise for the future.

For how to report a vulnerability, see [SECURITY.md (in Chinese)](../../SECURITY.md) in the repository root.

## 1. The one-paragraph version

- Devices only connect outwards to the relay. They do not listen on any public port.
- Every hop is TLS 1.3 with certificates on both sides. **The relay is one of those hops, and it can read what it forwards. WhaleBridge itself does not provide end-to-end encryption.**
  When the relay must not be able to read the content either, let the application encrypt it (SSH, HTTPS to the target, and so on); that layer of encryption is end-to-end.
- Deny by default: a newly added service can by default be reached only by other devices of the same account. Opening it to everyone must be stated explicitly on the device and confirmed.
- Only the device itself can add services or widen access. The web console and API keys can only view, rename, pause, narrow, delete and change the address.
- Where a service points (the target address) is stored only on the device. Neither the hub nor the relay knows it, and neither can make the device connect somewhere else.
- When two computers of the same account can reach each other directly, the data does not go through the relay (a direct connection). The relay cannot read that data and does not meter it either;
  whether the two may connect, and when they are cut off, is still up to the relay. See [5.13](#513-direct-connections).

## 2. Components and trust

| Party | What it holds | What you need to trust it for |
|---|---|---|
| Device (agent) | The device private key (Ed25519), its certificate, `whale.yaml` (services and targets) | The device itself is not compromised; whoever can read the state directory is this device |
| Relay (data plane) | Its own server certificate; the plaintext of all traffic passes through it while forwarding | **It does not look at or tamper with the content it forwards**; availability |
| Hub (control plane) | Accounts, the enrolment of devices and services, the CA private key that signs device certificates, digests of sessions and API keys | **It does not issue certificates to anyone who should not have one, and does not widen access on your behalf**; its database and CA private key do not leak |
| GitHub | Account identity (OAuth) | The security of your GitHub account is the security of your WhaleBridge account |
| Browser | The hub session cookie, the pass cookies of web services | The browser and its extensions are not compromised |
| Release channel | The release signing private key (kept offline by the project owner; the copy used by the release workflow is a secret on GitHub, so GitHub can also get at it) | The program you received really comes from this repository (see 5.9) |

Today the hub and the relay run in the same process, operated by the same operator, so "trusting the relay" and "trusting the hub" are the same thing:
**the operator is technically able to read the traffic that passes through, and to issue a certificate for any device.** If you cannot accept that, host it yourself (see
[self-hosting.md](self-hosting.md)); then you are the operator.

## 3. Three kinds of "encryption" that are not the same thing

| Term | What WhaleBridge actually does |
|---|---|
| **Transport encryption** | Yes. Device↔relay and access side↔relay are both TLS 1.3, both sides present certificates (mTLS), and the ALPN is `wb2`. An observer on the wire cannot read the content and cannot impersonate either side. |
| **TLS ends at the relay** | Yes. Every TLS segment ends at the relay, and the relay writes the bytes that come out of one segment into the other. For the web domains of `login` and `public`, it is the relay (and the reverse proxy in front of it) that answers the browser over HTTPS, and it can see the plaintext of both requests and responses. |
| **End-to-end encryption** | **There is none.** WhaleBridge does not wrap the traffic between the device and the access side in another layer that the relay cannot decrypt. The encryption of protocols such as SSH, the target's own HTTPS, or a database's built-in TLS is end-to-end; that is a capability of the application, not of WhaleBridge. |

Therefore: when plaintext protocols (HTTP, unencrypted database protocols, VNC and so on) are forwarded through WhaleBridge, the relay operator is able to see the content.
The documentation and the interface do not use "end-to-end encryption" to describe WhaleBridge. The data of a direct connection (see 5.13) does not go through the relay, and the encryption of that segment is between the two computers,
but it is still not called end-to-end encryption: the two computers recognise each other by certificates that the hub issued, and whoever issues the certificates is able to impersonate one of them.

## 4. Ways of access and the boundary of each

| Way | Who can reach it | On what basis | Protocol | Main risk |
|---|---|---|---|---|
| `private` | Other devices of the same account; an allow list can narrow this further to specific devices | The access side's own device certificate | tcp, http, ws, udp | Any device in the account being compromised |
| `login` | Only the owner of the service, after logging in to the hub in a browser with their own account | A pass obtained with the hub session, valid only for that one domain name | http | TLS ends at the relay; sibling domains on the same site (see 5.6) |
| `link` | Anyone who knows the address | The 26-character random string in the address | ws | Once the address leaks, the protection is gone; the address appears in the URL path |
| `public` | Anyone | Nothing; the service does its own authentication | http | The service is directly exposed to the public internet |

- `tcp` and `udp` can only be `private`: services such as terminals, databases, remote desktops and game servers have no "public" option.
- `login` and `public` require the operator to have configured `tunnel.domain` for the hub; otherwise they are refused.
- When `public` is chosen, the command line prints a description of the risk and requires interactive confirmation or `--yes`; the hub records this in the audit log (`service.public`).

## 5. Threats and countermeasures

### 5.1 An unauthorised person connects to a private service

- The relay only accepts connections that present a certificate issued by this hub's CA. The certificate CN is the device id, and each time the relay asks the control plane "may this device, at this moment, use this route in this role".
- When another account asks about your service, the answer is the same as for "does not exist", and the connection is dropped after the handshake without any reply.
- After registration, the identity and the service state are checked once more, so there is no gap between a revocation, a pause or an exhausted quota and a connection that is just coming in.
- A device's check-in route (`d-…`) carries only the device's own monitoring connection; data channels cannot be opened on it.

Residual risk: if any device in the account that is not excluded by an allow list is compromised, access has been obtained. For sensitive services, use `--allow` to narrow the allow list to specific devices.

### 5.2 A device's key is stolen (lost computer, copied state directory)

- The private key exists only on the device, with file permissions `0600` and directory permissions `0700`. For a system-level service it belongs to the unprivileged account `whalebridge` (Linux) or is open only to LocalService and administrators (Windows).
- Revoking it from another device or on the web (`whale device revoke`, the console) takes effect immediately: existing connections are cut and renewal is refused.
- Certificates are valid for one year and the background service renews them automatically. A renewal request is signed by the device private key and carries a timestamp and a one-time random number; a deviation of more than 10 minutes, or a replay, is refused.

Residual risk: the private key is not protected by a passphrase, and it is not kept in the system keychain or a TPM. Until it is revoked, whoever can read the state directory is this device.

### 5.3 An API key leaks

- A key is shown only once, when it is created, and the hub stores only a digest. It has a scope (such as `enroll`, `manage`) and an expiry.
- No key of any scope can add services or widen access. The worst that `manage` can do is pause, narrow, delete, change addresses and revoke devices: it can damage availability, but it cannot enlarge the exposure.
- `read` returns the lists of devices and services, and these include `link` addresses; it also returns the facts about each computer, the device events and the traffic. Source IP addresses, logins and the email are not given to any API key.

Residual risk: `enroll` can enrol the machine holding the key as a device in your account. Once enrolled it is a device and no longer bound by the limits of the key: it can reach the private services in the account that have no allow list,
and it can offer its own services and decide who may access them. When it enrols with `replace`, it takes the place of the device with the same name, and that device's services, addresses and its places in the allow lists of other services all go to the new machine.
Create this kind of key only when needed, set an expiry, and delete it after use.

### 5.4 The hub's web pages: sessions, CSRF, XSS

- Login is by GitHub OAuth only (with PKCE and state). The hub names its callback address in the request; while it is moving to another domain (`aliases` is set in `hub.yaml`) it names none, and where a person comes back to is decided by the one address registered in the OAuth App. State and PKCE apply as before: only the browser that began a sign-in can finish it. The session cookie has the `__Host-` prefix, `HttpOnly`, `Secure` and `SameSite=Lax`, and is valid for 30 days.
- Requests that change state must carry the `X-Whale-Hub: 1` header, and `Origin` must be the hub itself; cross-site requests are refused.
- The pages do not insert data returned by the API as HTML; device names, service names and so on are all handled as text.

Residual risk: if your GitHub account is taken over, your WhaleBridge account is taken over. WhaleBridge has no second factor of its own.

### 5.5 A `link` address leaks

- The secret in the address is a 26-character random string. Guessing is rate-limited by source (60 misses per minute and the source is limited).
- `whale service address --renew` invalidates the old address immediately.

Residual risk: the address is in the URL path and may appear in the logs of intermediate proxies or clients. It is a credential of the "knowing it is enough" kind; treat it like a password.

### 5.6 Between web domains: the same-site problem

The services under `<label>.<tunnel.domain>` are different origins, but to a browser they are **the same site**. Therefore:

- A page of one service can set a cookie on the parent domain, and that cookie is sent to the other services under the same domain. All of the hub's own cookies use the
  `__Host-` prefix, so other domains can neither set nor overwrite them.
- The browser's `SameSite` rules do not stop requests with credentials that come from a sibling domain. So for `login`, **the hub itself blocks them**: form submissions, script reads, embedded frames and WebSockets that another origin
  sends through the browser are never forwarded to the service. Opening a page by clicking a link elsewhere is allowed.
- The pass cookie is not forwarded to the service; the service's own cookies are forwarded unchanged.

Residual risk and advice: `public` has no pass that could protect it, and the service's own sessions may still be affected by sibling domains. For a relay that is open to public registration,
`tunnel.domain` should be a **dedicated registrable domain**, with an application to have it listed in the Public Suffix List. This is an operational decision; see
[operations.md (in Chinese)](../operations.md).

### 5.7 Using a device as a stepping stone: arbitrary dialling, open proxy, SSRF

- A target may only be an IP literal or `localhost`, and by default must be a loopback address. `--allow-lan` only opens up the private ranges and `100.64.0.0/10`.
- Link-local addresses (including the cloud metadata address `169.254.169.254`), public, broadcast and unspecified addresses are always refused.
- The decision is made **when the connection is actually dialled**, on the resolved IP, so it cannot be bypassed the way an earlier check could; a state file edited by hand is restricted in the same way.
- The target is stored locally by the device, and a connection request carries no destination: neither the access side, nor the hub, nor the relay can specify where the device connects.
- The program does not scan the local machine or the LAN, and does not expose any service automatically.

### 5.8 Abuse and resource exhaustion

What exists: request rate limits by source (login, API, address guessing and downloads each have a limit), limits on the number of devices per account, services per device and keys,
a limit on simultaneous connections per service (the idle connections that access sides keep ready for one service are, taken together, limited to the same number, so that one account cannot fill what the relay has for everybody with connections that cost it nothing), a rate limit per stream (`limits.rate`), a monthly traffic quota per account (`limits.quota`, settled about every 30 seconds,
so it may be exceeded by at most about 30 seconds of traffic), administrators disabling accounts, and handshake and idle timeouts.

These numbers can differ from account to account: the plan an account holds, and what an administrator set for it alone, take precedence over what `hub.yaml` gives everybody; see the [operations manual (in Chinese)](../operations.md#每个账号设备和服务).

What does not exist: block or allow lists by IP or country, automatic banning, DDoS scrubbing. Against high-volume attacks you have to rely on the hosting provider or upstream protection.

**Payment.** A hub can be connected to an epay (易支付) platform to sell plans and traffic packs. Without one, this part does not exist. With one:

- The hub does not handle payment details. People are sent to the platform's page to pay; the hub knows only the order number, the amount, the payment method and the platform's transaction number.
- Whether something is handed over depends on one thing: the platform says, under its signature (RSA, SHA-256), that the money for this order has arrived, the merchant ID matches, the time in the notice is within 5 minutes of the server's, and **the amount equals that of the order the hub recorded**. What the browser carries when it comes back after paying goes through the same checks; whichever arrives first, the goods are given once.
- A notice whose signature does not verify gets only `fail`, with nothing about what was wrong. The notice endpoint is rate-limited by source.
- The merchant private key and the platform public key are in `epay.key` and `epay.pub` beside `hub.yaml`. They are not in the YAML, and their contents do not appear in errors or logs. If the private key leaks, others can start collecting money in your merchant's name; they cannot make the hub give things away, which would take the platform's private key.
- The boundary of trust is the platform: when it says the money arrived, the hub hands over. If the platform is compromised or lies, the hub cannot tell.
- This part has only been verified in tests, in which the tests themselves play the platform. It has not been connected to a real platform; see [not yet verified (in Chinese)](../operations.md#尚未验证).

### 5.9 Supply chain: installation and updates

- Automatic updates only accept a release manifest that verifies against the built-in public key (Ed25519). The manifest contains the SHA-256 of the program for each platform. A new version is first tried on the local machine;
  if it cannot connect to the relay, the previous version is put back automatically.
- Programs installed by a package manager (Homebrew, deb, rpm, MSI) do not update themselves; that is left to the package manager.
- When the installation scripts (`install.sh`, `install.ps1`) install from GitHub, they first check the release signature of `SHA256SUMS`, then the SHA-256 of the program and the version it reports about itself.
  From 0.4.0 on, a version that should have a signature but does not is not installed. If the machine has no `ssh-keygen` that supports `-Y verify`, the script says explicitly that only the SHA-256 was checked.
  The copy of the script served by a hub does not check the signature: what it installs is the program that hub provides.

The limits need to be stated clearly: **a hash downloaded from the same place as the program can only prove that the transfer had no errors. It cannot prove who made the program.** The public key built into the installation script and
the script itself come from the same place (the repository's `main` branch), so anyone able to tamper with the script can replace the public key as well. The truly independent sources of trust are: the signed repositories of the operating system's
package manager (the repository keys of APT/YUM), GitHub's build provenance (attestation), and platform code signing. Of these, repository signing
and code signing **are both not configured yet**, and the programs for Windows and macOS are unsigned. For details see [releasing.md (in Chinese)](../releasing.md).

### 5.10 Losing contact because of incompatible versions

- The wire protocol has not changed since 0.3, and the hub keeps the APIs used by 0.3 clients.
- For programs that are too old, the hub returns 426 at login and enrolment and states the minimum version required; devices that are already enrolled are not disconnected because of this.
- State files carry a version number: a file written by a newer version is not treated as damaged, and the program asks for an upgrade instead; settings it does not recognise are kept as they are and reported.

### 5.11 Other users on the same computer

`whale connect` listens on a loopback address, and **any local user on this computer can connect to that port**. On machines shared by several people, use
`whale connect --stdio` instead (for example as the `ProxyCommand` of SSH); it does not open a listening port.

### 5.12 Management interfaces

- The relay's management console listens only on a loopback address and does not accept connections from other addresses. There is no anonymous management interface.
- The hub's operator pages are open only to the accounts listed under `admins` in `hub.yaml`. If an entry is a username rather than a numeric ID, the program warns: GitHub
  usernames can be changed, and anyone can register a name that has become free.

### 5.13 Direct connections

When two computers of the same account can reach each other directly, the data of `whale connect` goes straight between them.

**Who can connect directly to whom.** Only a pair for which the relay is willing to forward: the side that accesses has to be on the service's allow list, the service must not be paused, the account must not be disabled, and the quota must not be used up.
Each side makes its request through the relay. Only after checking all of this does the relay join them together and tell each side the name and the public key of the other. A device does not accept a direct connection that was not arranged by the relay.

**How the two computers recognise each other.** A direct connection is a QUIC connection (TLS 1.3), and both sides present their device certificate. Each side checks four things: the certificate was issued by the hub's CA,
the name is the one the relay gave, the public key is the one the relay gave, and the certificate is meant for this use. If any one of them does not match, it does not connect. After connecting there is one more confirmation at the application layer,
so that another QUIC connection is not mistaken for this one.

**What the relay still controls.** The connection through the relay that was used to arrange the direct connection stays open, and both sides send heartbeats on it. When the relay closes it, both sides close the direct connection immediately:

| What happened | The direct connection |
|---|---|
| The service is paused or removed, or the device is taken off the allow list | Cut immediately |
| The device is revoked or removed, or the account is disabled | Cut immediately |
| The quota is used up | Cut immediately. Note that the quota only counts the traffic through the relay, see below |
| The relay restarts, or contact with the relay is lost | Cut; once the relay is back, the two sides establish it again by themselves |
| The operator writes `direct: off` on the relay | None are arranged any more; there are no direct connections on this relay |

**What the relay does not control.** The data on a direct connection does not pass through its hands, so:

- **It is not counted as usage, does not count towards the quota, is not rate-limited, and does not take up any of the limit on simultaneous connections.** The relay sees how many direct connections there are (in the console, and as
  `whalebridge_direct_connections` in `/metrics`). It does not see how many bytes went through them; the computer that provides the service tells the hub:
  only the number of bytes up and down for each service, not the content, and not who was on the other side. The hub cannot check that number, so it is listed separately, for information, and is not used for the quota.
- One route has at most 16 pairs connected directly at the same time.
- The relay's operator cannot read the content on a direct connection. This is not a guarantee of secrecy from the operator: the operator also holds the CA that issues the certificates, and can issue a certificate to themselves,
  arrange a direct connection and stand in the middle. It is the same level of trust as "the operator can read plaintext that goes through the relay"; direct connections make it neither stronger nor weaker.

**The additional exposure.**

| What | Situation |
|---|---|
| The relay's UDP port | It does only one thing: when it receives a query, it answers "this is the address I see you coming from". The answer is not longer than the query, so it cannot be used to amplify traffic aimed at others; the number of answers per second is limited, for each source address separately (20 a second with up to 100 saved up, a /64 for IPv6; 2000 a second in all), so one source cannot use up what the others get however much it asks; datagrams it does not recognise are simply dropped. Anyone can ask without a certificate, and all they learn is their own address. Someone who can send packets under another computer's address can use up that address's share; the result is that this computer does not learn its public address this time, and its data goes through the relay |
| The UDP port on each of the two computers | Open only for the duration of one direct connection. The port number is picked at random by the system, and the port is closed when the direct connection ends. Probe packets carry a check value computed with the key of this one meeting; those with a wrong value are ignored and not answered. A right value only means "the handshake may begin", and the handshake still has to pass the certificate checks above |
| Addresses | When a direct connection is set up, each side tells the other the addresses on its own network interfaces and the public address the relay sees, passed on through the relay. The other side can only be a device of the same account that is allowed to access this service; the relay's operator can see these addresses too. If you do not want other devices in the account to know this computer's local network addresses, write `direct: off` in its `whale.yaml` |
| Being led to probe others | One side can make the other send probe packets to the addresses it gives. There are at most 16 addresses per meeting; loopback, multicast, broadcast and link-local addresses are not used; probing lasts 12 seconds at most, and each packet is 27 bytes. Only an allowed device of the same account can do this |
| The sockets a UDP service opens on the computer that provides it | One for each sender. A service keeps them for at most 64 computers that are using it: 16 of its own for each, and 1024 more that they share, never more than 2048 in all. When those are used up, a new one takes the place of the one on the same computer that has been quiet the longest, and cannot take anybody else's share; others can fill what is shared, and cannot push out its own 16. Datagrams from a sender whose socket is not open yet wait in a queue of at most 1 MiB per computer, and what does not fit is dropped |
| The connection used to arrange the direct connection | The relay only lets the two sides exchange addresses and heartbeats on it: both the total and the rate are limited (512 bytes per second), and it is closed when they are exceeded, so it cannot be used as an unmetered channel |

**Not verified.** There are automated tests for each of the points above. Nobody has been asked to do a security audit of direct connections, and they have not been run on a real network for a long time.

## 6. Credentials at a glance

| Credential | Where it is kept | Validity | How it is invalidated |
|---|---|---|---|
| Device private key + certificate | The device's state directory, `0600` | Certificate 1 year, renewed automatically | `whale logout`, `whale device revoke`, revoking in the console, removing the device |
| Hub session | Browser cookie; the hub stores a digest | 30 days | Logging out (the passes of web services become invalid with it) |
| Web service pass | Browser cookie (for one domain name only); the hub's memory | 12 hours; invalid once the hub restarts | Logging out of the hub |
| Command-line login ticket | The hub's memory | 10 minutes, single use | Expiry |
| API key | Kept by the user; the hub stores a digest | Set at creation | Deleting it in the console or through the API |
| `link` address | The address itself | Until it is changed | `whale service address --renew`, deleting the service |
| Hub CA | The operator's server, `0600` | 10 years | There is currently no rotation procedure (see section 9) |
| Release signing private key | Kept offline by the project owner; the copy used by the release workflow is in GitHub's secrets | No expiry | Changing the key requires releasing a version with the new public key built in; there is no revocation mechanism |

## 7. List of defaults

- The way of access of a new service is the default of its template. Except for `orca` (by link) and `web` and `nas` (after login), that is `private`.
- Public access is off by default and exists only for HTTP.
- By default a target can only be a loopback address of the local machine.
- The background service runs as the current user or as an unprivileged service account; it does not stay resident as root / Administrator.
- The installers and packages do not modify the firewall, and do not turn off Gatekeeper, antivirus software or PowerShell's security mechanisms.
- There are no usage statistics, and nothing is sent to third parties. A device tells the hub it logs in to the basic facts about the computer; there is no switch for this, see [section 8](#facts-about-this-computer).

## 8. Privacy: what is collected and what is not

**Not collected, not analysed, not written to disk:** the application content that passes through the tunnel. The relay only moves bytes in memory.

**What the hub stores in order to run:**

| Data | Purpose | Retention |
|---|---|---|
| GitHub numeric ID, username, display name, avatar address | Identifying the account | As long as the account exists |
| Devices: name, system and architecture, program version, public key fingerprint, time of creation and time last online | Device management | As long as the device exists |
| Services: name, protocol, way of access, allow list, whether paused | Authorisation | As long as the service exists |
| Usage: total bytes and number of connections per route, monthly total per account | Quota and statistics | The totals of a route are merged into the site-wide total after it is deleted; monthly totals for 13 months |
| Traffic over time: bytes and number of connections of each service in each hour and on each day, and the bytes on direct connections that the device reports | Seeing where and when traffic is used | By the hour for 35 days, by the day for 400 days. Not deleted earlier when the service or device is removed |
| Facts about the computer: see below | Finding the cause when something goes wrong | As long as the device exists |
| Device events: when it logged in, came online, went offline and why, changed version, changed source IP, renewed its certificate, was revoked or removed; when the account used up its traffic for the month | The same | 90 days. Not deleted earlier when the device is removed |
| Logins: time, source IP and browser (at most 200 characters) of the first and the latest login on the web page, and how many there were; when the GitHub account was created, its public email and its home page | Telling whether it is really you, and being able to reach you | As long as the account exists |
| Plan, traffic packs and orders; limits the operator set for the account alone, and the operator's note | Deciding how much may be used, and what was sold | As long as the account exists |
| Audit log: who did what to what and when, what that was called at the time, source IP | Auditing | 180 days. Not deleted earlier when the device, service or key is removed |

**Not stored:** the target addresses of services (only on the device), who the visitors are and which paths they accessed, the content of requests and responses, DNS queries.

### Facts about this computer

`whale login` tells the hub the basic facts about this computer, and a line says so before they are sent. When one of them changes later, the background service says it again when it reconciles with the hub.
**There is no way to log in without sending them.** To see exactly what is sent, run `whale facts`: what it shows is the very thing that is sent, and it works without being logged in. This is all of it:

| What is said | Example |
|---|---|
| System, version of the system, version of the kernel | macOS 27.2.1; Debian GNU/Linux 13 (trixie) |
| Architecture and number of processors, memory in GiB (rounded) | arm64, 12, 32 GiB |
| Whether it is a container, WSL or a virtual machine | Only files and settings in which the system says so itself are looked at; when they do not tell, it is said that none was found |
| Time zone, offset from UTC, language of the interface | Asia/Shanghai, +08:00, zh_CN.UTF-8 |
| Version of WhaleBridge, what it was installed with, whose the background service is and what keeps it running | 0.6.1, homebrew, the current user, launchd |
| Whether direct connections and automatic updates are on | |

**Deliberately not collected:** hardware serial numbers and hardware identifiers, addresses of network cards, user names of the system, the home directory or any other path, names of Wi-Fi networks, which programs are installed or running, the precise location.
Two things to keep in mind: the name of the device in the account is by default the name of the computer; if you do not want that, add `--name` when you log in. And a source IP address gives away the rough region: the hub records the address at enrolment, the one of the latest status query, the one from which the device last connected to the relay, and changes of the address.

What was said first is kept beside what is true now, so that "what was it like in the beginning" can be answered. When another machine takes over the device, the current facts are replaced by what the new machine says.

**Who can see it.** You: the account, this month's usage and the logins are at `/api/v1/me`; devices, services and the facts about the computers at `/api/v1/devices`; device events and when the traffic ran out at `/api/v1/events` (also those of devices you have removed); traffic over time at `/api/v1/traffic`; plan, traffic packs and the latest 20 orders at `/api/v1/billing`. Source IP addresses (of logins, of devices and in events) and the email are shown only after you have logged in on the web page yourself, not to a program that holds an API key.
**Some things you cannot see yourself, only the hub's operator can:** the audit log, the note the operator may have written about your account, and the monthly totals of earlier months. To learn what they say, ask the operator.
The hub's operator: can see this for all accounts, and can export what is still kept about one account to a file; the export is recorded in the audit log. The file contains no `link` addresses, keys or sessions, and does not say which administrator did something to the account, or from which address.
When somebody complains about an address, the operator can use that address to find which service of which account it belongs to. It does not work the other way round: the account does not show its `link` addresses.
Other accounts cannot see it. Another device of the same account sees only the name of the device, its system, whether it is online, and its services, and none of the above.

No additional permission is asked for at GitHub: the email is there only if you have made it public on GitHub. The latest login counts: once you have made it private, it is gone here too after your next login.

**Logs:** only the ids of routes and devices appear. Source addresses, keys, fingerprints and transferred content do not appear (the source IP in the audit log is in the database, not in
the runtime log).

**Requests a device sends to the hub:** login and enrolment, querying state, renewal, reconciliation, checking for updates. The request headers carry the program version (`User-Agent: whale/<version>`).
The facts about the computer and the number of bytes on direct connections travel with two of these, enrolment and querying state; there is no request of their own. They go only to the hub you logged in to, not through any third party, and there are no usage statistics.

The statistics on the public home page are site-wide totals only and contain no figures for any individual account.

## 9. Known limits

The meaning of each item and the advice for it are in the table in [SECURITY.md (in Chinese)](../../SECURITY.md#已知限制); only the main points are listed here.

- There is no end-to-end encryption (section 3).
- The operator is a trusted party: it can read traffic and can issue certificates.
- Device private keys are not protected by a passphrase, a keychain or hardware.
- There is no rotation procedure for the hub CA. If the CA private key leaks, the CA has to be rebuilt and all devices have to log in again.
- There is no second factor independent of GitHub, no device compliance check, and no access control by IP.
- The background service on Windows has only been run by the automated tests on GitHub's Windows Server machines, which also read back and check the access control of the state directory and the private key; **it has not been verified on a personal Windows computer**.
- The Windows and macOS programs have no code signature.
- Data on direct connections is not metered and not rate-limited; they are not a way to keep anything secret from the operator; when one is set up, the two computers learn each other's local network and public addresses (5.13).
- Multiple relays are not implemented, so there is no security design for them either.
