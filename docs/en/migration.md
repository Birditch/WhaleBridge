# Migrating from older versions

> This is a translation of [the Chinese original](../migration.md). Where the two differ, the Chinese text is the reference.

This document has three parts, depending on the version you use now:

- You use a 0.3 development version, or host a 0.3 hub yourself: read [Upgrading from 0.3 to 0.4](#upgrading-from-03-to-04).
- You use a private 0.2.0 deployment, or an even older line: read [Migrating from 0.2 or an old line](#migrating-from-02-or-an-old-line).
- You are using it for the first time: you do not need this document; read the [guide](guide.md).

> 0.3.0 was never formally released. The steps below come from the code and the automated tests; they have not been rehearsed on a real 0.3 deployment. Back up first, then start.

## Upgrading from 0.3 to 0.4

### What changed

In 0.3 one computer had exactly one address, dedicated to exposing Orca. 0.4 changes this to **account → device → service**: one device can expose several services, each with its own protocol and way of access, and Orca is only one of the templates.

| 0.3 command | 0.4 | Notes |
|---|---|---|
| `whale up` (enrol and expose Orca) | `whale up orca`, or `whale login` plus `whale service add orca` | **`whale up` without a template only logs in and no longer exposes anything** |
| `whale up --target <address>` | `whale service update orca --target <address>` | The target belongs to the service, not to the computer |
| `whale up --allow-sleep` | `whale login --allow-sleep` | `up` still accepts it |
| `whale down` | `whale stop` | `down` is kept as an alias |
| `whale up` (resume the background service) | `whale start` | |
| `whale join` | Removed | Both computers use `whale login`; the one that provides uses `whale service add`, the one that accesses uses `whale connect` |
| `whale pair` | Kept | Serves only the `orca` template, and no longer logs in along the way |
| `whale status --json` | Fields have changed | The top-level `address`, `state`, `orca` and `target` moved into each entry of `services[]`, and `service` was renamed `agent`. Scripts have to be changed |

Target addresses are also stricter than before: only this machine, or private ranges that are explicitly allowed. A target that pointed to a public address in 0.3 no longer works after the upgrade.

### Order: the hub first, then the computers

A 0.4 hub looks after 0.3 clients that are already enrolled: they connect and renew as usual and do not drop offline. The other way round, a 0.4 client needs a 0.4 hub. Therefore:

1. **Back up the hub's database and configuration directory.** For how to do so see the [operations manual (in Chinese)](../operations.md#备份与恢复).
2. **Upgrade the hub.** The new program converts the database when it first starts, in a single transaction; if that fails, no change is left behind.
3. **Check.** Open the console: the devices and services are all there, Orca's address has not changed, and the 0.3 computers are shown as online.
4. **Upgrade the computers one by one.** Put the 0.4 program in place and restart the background service.
5. **Change your scripts.** Replace commands and JSON fields according to the table above.

After the hub is upgraded, the 0.3 program can no longer make a **new** login and is told that its version is too old; computers that are already enrolled are not affected.

### How the hub's data is converted

| 0.3 | 0.4 |
|---|---|
| The computer being connected to on a tunnel | A device, plus a service named `orca`: protocol `ws`, way of access `link`, **address unchanged**, paused state kept |
| A computer that initiates access in private mode | A device, which is put on that service's allow list |
| A tunnel without an access side | The allow list contains only the device itself, which means that no other device in the account can connect to it with `whale connect` |

The last row is deliberate: the upgrade does not give anyone access they did not have. When you need it, open it up on the device that provides the service:

```sh
whale service update orca --allow all
```

When names conflict, the computer providing the service keeps its name and the access-side computer gets a suffix such as `-2`; a `/` in a name becomes `-`. The old tables are left as they are and are not deleted. `limits.bridges` in `hub.yaml` is read as `devices` and `limits.access` no longer has any effect; neither causes startup to fail.

The conversion was tested with constructed 0.3 databases on SQLite and on PostgreSQL 18. The official hub was converted on 2026-12-25, after the upgrade and the way back had been rehearsed on a copy of it. Accounts and records were kept as they were, but it had no computers yet, so **converting computers and access ends has not been verified on real data.**

### How the state on the computers is converted

0.4 reads 0.3's `bridge.yaml` and `join.json` directly. When the background service first starts, or when a setting is first changed, the new `whale.yaml` is written. The two original files are not modified. The private key, certificate, device identity and address all stay the same; there is no need to log in again, nor to pair Orca again. The log contains one line:

```text
已把 0.3 留下的登记换成新的格式（whale.yaml）。原来的 join.json 和 bridge.yaml 没有改动
```

(The enrolment left by 0.3 has been converted to the new format (whale.yaml). The original join.json and bridge.yaml have not been changed.)

- If the target is on the LAN, `allow_lan` is added automatically.
- If the target is a public address, the service is still there but has no target. Set it again with `whale service update <service> --target …`.
- Configuration directories generated with `whale join` are not covered by the conversion. On that computer, run `whale login`, then use `whale service add` or `whale connect`.

### Going back to 0.3

**Computer**: put the 0.3 program back. It reads the two original files and works as usual, but does not see services added after the upgrade.

**Hub**:

1. Stop the hub.
2. Restore the database backup from before the upgrade and put the 0.3 program back. This is the safest way.

Without a backup, you can change the value of `schema` in the database table `wb_meta` back to `1` and then run the 0.3 program: the old tables are still there. The price is that changes made after the upgrade (new devices, new services, renames, changed addresses) are not visible in 0.3. If you upgrade again later, the conversion starts again from the old tables, the devices and services that exist only in 0.4 are lost, and those computers have to log in again.

Take the computers back first and the hub afterwards, because a 0.4 client cannot use a 0.3 hub.

## Migrating from 0.2 or an old line

> This part was written during the development of 0.3 and is kept as a reference for private 0.2.0 deployments. The "0.3.0" in the text was never released. To migrate now, go straight to 0.4: in route A, `whale up` becomes `whale up orca`, `whale down` becomes `whale stop`, and `whale start` is used to resume; `whale status` shows `“已连上中继 …”` ("connected to relay …") and, for the service, `“可以访问”` ("accessible"); the panel is now called the console. The figures for interoperability and recovery time come from 0.2.0 and the 0.3.0 of that time. Interoperability between mixed versions has not been measured again with 0.4; recovery times were compared round by round between the engine of 0.4 and the last 0.3 build and showed no difference, see [the performance comparison (in Chinese)](../performance.md#040-的复测).

- The default usage of 0.3.0 is: **the computer being connected to installs `whale` and logs in with GitHub; the connecting device installs nothing** and connects directly to the public address.
- Private mode, with the program on both ends, your own certificates and a relay you manage yourself, is still kept and counts as advanced usage.
- For the structure see [architecture.md (in Chinese)](../architecture.md), for deployment and routine maintenance see [operations.md (in Chinese)](../operations.md), and for configuration keys see [configuration.md](configuration.md).
- This document contains no server addresses, port numbers, passwords or private paths. The old line's access port and device port, and the old program, are always referred to by those descriptions.

## Read this section first

| Item | Status |
|---|---|
| Whether 0.3.0 has been released | **No.** It has never been tagged or released. Its commits went to GitHub on 2026-12-25 as part of the `whalebridge-0.4` branch; its changes are all in 0.4, and whether it is released separately is the owner's decision |
| The official hub `https://bridge.birditch.net` | Deployed (status as of the 0.3 period) |
| Real Orca pairing, and actual Orca connections through the public address | **Not verified** |
| Automatic updates to a formally released version, and switching back automatically after a failed update | **Not verified**; 0.3.0 is the first version with these features |
| Behaviour of launchd and systemd user services on real machines (start at boot, waking from sleep) | **Not verified** |
| Running 0.2.0 and 0.3.0 mixed | Tested in an isolated test bench: all six mixed combinations under normal load, and four of them under faults, can interoperate and recover. Only 2 rounds each, with no long-duration run; see [Compatibility](#compatibility-known-and-unknown) |
| Upgrading, rolling back and retiring the old relay | **Only a plan, not carried out**; see [Plan for the old relay](#plan-for-the-old-relay) |
| Windows | Upgrading from 0.3 is not verified. 0.3 has no installation script and no background service; 0.4 has `install.ps1` and an experimental Windows service, which have only been run on GitHub's Windows machines |

So: when migrating, first run both side by side without affecting the existing line, switch over only after acceptance, and touch the old line only at the very end.

## Which route to choose

```mermaid
flowchart TD
    start["What do you use now"] --> legacy["Old line<br/>old program plus old relay"]
    start --> kit["Private 0.2.0 deployment<br/>kit on both ends plus your own relay"]
    legacy --> a["Route A<br/>change to the 0.3.0 default usage"]
    kit --> q{"Must you manage the relay yourself<br/>or are unable to log in with GitHub"}
    q -- "No" --> a
    q -- "Yes" --> b["Route B<br/>upgrade the private deployment in place to 0.3.0"]
    a --> v["Verification checklist"]
    b --> v
    v --> r["After the owner's authorisation<br/>deal with the old relay"]
```

| | Route A: change to the default usage | Route B: upgrade the private deployment in place |
|---|---|---|
| Suitable when | You only want to use the Orca on this computer from other devices | You must control the relay yourself, or do not want to depend on GitHub login and a public hub |
| The computer being connected to | Install `whale`, run `whale up orca` | Replace the program file, leave the configuration alone |
| The connecting device | Installs no program | Keeps running the access side; replace the program file |
| Relay | Use the official hub, or [host your own hub (in Chinese)](../operations.md#自建门户) | Keep using your own; replace the image or program file |
| Who can connect | Whoever has the public address; after that, Orca's own authentication | Access sides whose certificates are in the relay's `pins` |
| Does Orca have to be paired again | Yes, the address has changed | No, the access side's listening address does not change |

## Route A: from the old line to the default usage

### Principles

- **Side by side, not a replacement.** WhaleBridge's background service only dials outwards and connects only to the Orca on this machine (`127.0.0.1:6768` by default). It listens on no port and does not touch the old program. The old line keeps running throughout the migration.
- **Reuse nothing from the old line.** Do not reuse ports, certificates or passwords. Do not copy old pairing links, production configuration or private keys into the project directory, tickets or chats.
- **Leave Orca's business to Orca.** WhaleBridge only hands the address to `orca pair`; the key in the pairing link is generated and kept by Orca. For behaviour on the Orca side, [orca-integration.md (in Chinese)](../orca-integration.md) applies.

### Steps

1. **Record the current state.** Confirm that the old line works at this moment. Write down what would trigger falling back (see [Falling back](#falling-back)), and how to generate a pairing link that points to the old line again on the computer being connected to.

2. **Install and log in on the computer being connected to.**

   ```sh
   curl -fsSL https://<hub>/install.sh | sh -s -- up orca
   ```

   Log in with GitHub in the browser, check that the code matches the one in the terminal, and then approve. The approval page should say `「账号里新增一台设备…」` ("a new device is added to the account…"). This hub must be running 0.4.

3. **Confirm that the new line itself works.** This step does not touch Orca yet, nor the old line.

   ```sh
   whale status
   ```

   The line `“状态”` ("Status") should read `“已连上中继 …”`, and the status of the `orca` service should be `“可以访问”`. The console shows this device as online.

4. **Generate a new pairing link.**

   ```sh
   whale pair            # for another computer
   whale pair --mobile   # for a phone
   ```

   It runs Orca's own `orca pair --address <public address>` and does not change WhaleBridge's background service. The link is equivalent to a password. Give it only to your own devices over a trusted channel, and do not paste it into tickets, chat groups or the browser's address bar.

5. **Add it on the connecting device.** Add the link to Orca as described in [orca-integration.md (in Chinese)](../orca-integration.md). Note: Orca identifies the same computer by the server's public key, so adding it again **overwrites in place** the existing entry that points to the old line. This is exactly why step 1 is needed.

6. **Accept.** Go through the [Verification checklist](#verification-checklist) item by item.

7. **Observe.** Use the new line day to day for a while; the old line keeps running but is no longer used. During this time, pay attention to recovery after disconnections, whether it reconnects automatically after the computer restarts, and how it behaves after waking from sleep.

8. **Deal with the old line.** This needs the owner's authorisation; see [Plan for the old relay](#plan-for-the-old-relay).

### Falling back

Stop using the new entry point as soon as any of the following occurs: a pairing conflict, a scope of access that differs from what you expected, frequent disconnections, inconsistent task states.

1. On the computer being connected to, generate a pairing link that points to the old line again, by Orca's own means, and add it again on the connecting device. The old line has not been modified, so only the entry in Orca has to be changed back.
2. Confirm that the old line works and that the original sessions and task states are normal. Do not resend tasks whose state is unclear.
3. Stop WhaleBridge:

   | Command | Effect |
   |---|---|
   | `whale stop` | Stops the background service and cancels automatic start. The enrolment and the address are kept, and `whale start` resumes later. It cannot stop a `whale daemon` that was started by hand; it says so and ends with a non-zero exit code |
   | `whale uninstall` | Deregisters this device from the hub (its services and addresses are invalidated with it), and removes the service, the enrolment, the logs, the PATH setting and the program. Parts that could not be completed are listed one by one, and the exit code is non-zero |

   Do not delete the program file directly instead of uninstalling: that only stops the background service, while the enrolment and the address both remain.

4. If you are worried that the new address has already spread, change it with `whale service address orca --renew`, or simply run `whale uninstall`.

Falling back does not require touching the old relay, nor any firewall rule.

## Route B: upgrading a private 0.2.0 deployment to 0.3.0

This applies to deployments that generated a kit with 0.2.0's `init` and `issue` and run the relay, the device side and the access side themselves.

### What changed between the two versions

| Area | 0.2.0 | 0.3.0 | Impact |
|---|---|---|---|
| Commands | `init`, `issue`, `check`, `probe`, `doctor`, `run`, `health`, `diagnose`, `version` | All kept, plus `up`, `pair`, `status`, `down`, `update`, `uninstall`, `daemon`, `join` | Existing service files and scripts need no change of commands |
| Names of released program files | `whalebridge-<system>-<architecture>` | Unchanged | Just replace the file of the same name |
| Program path in the image | `/whalebridge` | `/whale` | **In Compose files you wrote yourself, every place that contains the program path (for example the health check) has to be changed.** Switching directly to the templates in the 0.3.0 repository is recommended |
| Keys in `bridge.yaml` | — | Added `keepalive`, `selftest`, `allow_sleep`, all with defaults | A 0.2.0 configuration file can be read by 0.3.0 without changes |
| Upper limits of `limit` and `queue` | 4096 each | 32768, 8192 | Matters only for rollback, see below |
| Default of `retry_max` | 30 seconds | 5 seconds | If the key is written explicitly in the configuration file, the file applies; for the new behaviour change it to `5s` |
| Unknown keys | Refuses to load | Refuses to load | **Keys that exist only in 0.3.0 must be deleted before a rollback** |
| Management database `management.db` | Schema version 1 | Schema version 1 | Neither upgrade nor rollback needs any handling |
| Certificates, `pins`, routes | — | Unchanged | No need to reissue, no need to pair Orca again |

### Compatibility: known and unknown

Known:

- The preamble after the handshake and the control bytes are the same in both versions.
- 0.3.0 has one more negotiation marker. The part of the exchange added in 0.3.0 is enabled only when both ends of the connection support it; when either end is 0.2.0, the original procedure is used. Either side can be upgraded first.
- **Under normal load, all six mixed combinations were tested**: the three with only one of the three ends on 0.3.0, and the three with only one end on 0.2.0. 2 rounds each, no failed requests, and latency no different from the two pure versions.
- **Under faults, four of them were tested**: only the relay on 0.3.0, only the relay on 0.2.0, only the access side on 0.2.0, only the device side on 0.2.0. 7 fault scenarios with 2 rounds each, 56 rounds in total; all recovered, with no duplicate delivery.
- **An improvement comes with the end that implements it**, so halfway through the upgrade you get only part of them:

  | Improvement | Which end has to be 0.3.0 |
  |---|---|
  | Recovery about 0.1 seconds after the device side crashes and restarts (about 1 second in 0.2.0) | Relay |
  | Reconnection about 0.4 seconds after the relay restarts (about 0.9 seconds in 0.2.0) | Device side |
  | After the access side changes networks or the router forgets its mapping, new requests no longer hang for 3 seconds and existing sessions no longer hang forever | Access side. How long it takes until a session is cut also depends on the relay: about 11 seconds with 0.3.0, about 34 seconds with 0.2.0 |
  | After the device side changes networks or the router forgets its mapping, recovery within seconds, and sessions no longer hang forever | Both the relay and the device side. With only the relay on 0.3.0, 8 to 15 seconds; with only the two ends on 0.3.0, 3.4 seconds after a network change, and no improvement when the router forgets its mapping |

- **The step where only the relay has been upgraded has one small cost.** With the relay on 0.3.0 and both ends still on 0.2.0, after the line on the side of the computer being connected to has silently been dead for 12 seconds, the median for the first new request is 0.56 seconds, against 0.38 seconds with all three ends on 0.2.0 (8 rounds each, p = 0.038); 2 of the 8 rounds exceeded 1 second, the slowest being 2.2 seconds. The 0.3.0 relay notices earlier and stops assigning channels that do not respond, but the 0.2.0 device side does not reconnect on its own and has to wait until the heartbeat retransmitted by the kernel gets through. Existing sessions are not affected, and the number of requests that fail during the fault is in fact a third lower. After a 2-second network outage there is no difference (p = 0.72). Once the device side is upgraded too, this scenario takes 0.13 seconds.

For the figures and the method see [the performance comparison (in Chinese)](../performance.md#混合版本互通).

Unknown:

- The two combinations with only the access side on 0.3.0 and only the device side on 0.3.0 were tested only under normal load, not under faults.
- Apart from the one case above that was repeated for 8 rounds, each combination had only 2 rounds, which cannot resolve differences of a few tenths of a second.
- Long-term stability of mixed operation has not been tested.
- The behaviour of the real Orca with mixed versions has not been tested.

Therefore: treat mixed operation as a short transition during the upgrade and do not stay in an intermediate state for long. Before upgrading, rehearse once with your own combination in an isolated environment.

### Upgrade order

The recommended order is: rehearse → back up → relay → observe → device side → access side. Every step can be taken back on its own. Both orders work in the test bench. The relay goes first because restarting it once cuts all connections; with that at the very front, the later upgrades of the two ends no longer interrupt anyone else, and recovery after a device-side crash improves right away. The step where only the relay has been upgraded has the small cost described above, which disappears once the device side is upgraded as well, so do not leave too much time between the two steps.

1. **Rehearse.** In an isolated environment, set up a 0.2.0 identical to your current state with a simulated target, and go through the order below once, including the rollback. Do not use the certificates and the relay that are in use.

2. **Back up.** The relay's configuration directory, the data volume (including `management.db`), and the configuration directories of both ends. The backup contains private keys and has to be encrypted. For how to do so see [operations.md (in Chinese)](../operations.md#备份与恢复). Also keep the 0.2.0 program files, the image and the Compose files you used at the time.

3. **Upgrade the relay.** First check a copy of the configuration directory with the 0.3.0 program:

   ```sh
   whalebridge check -config <copy>/bridge.yaml
   ```

   Once it passes, put the 0.3.0 image or program file in place, and change the Compose file to the 0.3.0 template along with it. Restarting the relay cuts all connections; both ends reconnect automatically within seconds, and Orca reconnects by itself.

4. **Observe.** Look at the relay with the 0.3.0 commands:

   ```sh
   whalebridge health -config <directory>/bridge.yaml
   whalebridge diagnose -config <directory>/bridge.yaml
   ```

   Every route should be `Online` and `Ready`, and `Reconnects` should no longer grow. Run `doctor` on the access side; all four steps pass. At this point both ends are still 0.2.0.

5. **Upgrade the device side.** Replace the program file and restart the service. Run `check` and `probe`, then look at the relay's `diagnose`.

6. **Upgrade the access side.** Replace the program file and restart the service. Run `check` and `doctor`.

7. **Accept.** Do the private mode part of the [Verification checklist](#verification-checklist).

### Rollback

The rollback of every step is to put the 0.2.0 program file or image back on that end and leave the rest alone.

| What to confirm before a rollback | Reason |
|---|---|
| `bridge.yaml` contains no `keepalive`, `selftest` or `allow_sleep` | 0.2.0 does not know these keys and refuses to load |
| `limit` and `queue` are both no more than 4096 | More than that exceeds the upper limits of 0.2.0 |
| The Compose file is changed back to the 0.2.0 one | The program path in the image differs, and the health check would fail |
| The configuration directory has not been written by `whale up`, `whale login` or 0.3's `whale join` | That is a different kind of enrolment, which 0.2.0 cannot use |

The certificates, `pins`, routes and `management.db` need no handling. Rolling back the relay likewise cuts all connections once.

### What can be done afterwards

Once the upgrade is complete and running stably, consider these optional items, changing only one thing at a time:

- Change `retry_max` to `5s`, so that both ends come back faster after the relay restarts.
- Set `keepalive` and `selftest` as needed; see [configuration.md](configuration.md#keys-added-in-03). Once these keys are written, a direct rollback to 0.2.0 is no longer possible.
- Change from private mode to the default usage, following route A. Both can exist side by side on the same computer: the enrolment of `whale login` is in its own state directory and has nothing to do with the kit's configuration directory. Do not let the two use the same configuration or the same enrolment.

## Plan for the old relay

**Status: not carried out.** This section is a plan for the owner; nothing has been done to any old relay. Every step below needs the owner's explicit authorisation at the time, and must not affect the other services on that machine, including the existing VPN.

### Check before carrying it out

This document has no way of knowing these facts; the owner has to confirm them on the machine before deciding:

| What to check | Why |
|---|---|
| Whether anyone still uses the old line now, and who | Decides whether and when it can be touched |
| How the old program is run (container or system service), and where its configuration and data are | Decides the commands for stopping and restoring |
| Which other services are on the same machine, and which ports and network ranges they use | No operation may touch them |
| Which rules in the firewall and the cloud provider's security group were opened only for the old line | Only these are closed at retirement |
| Whether the old line's credentials are shared with any other use | Must be confirmed before revoking them |
| Whether there is a usable backup, and whether restoring it has been rehearsed | The precondition for a rollback |

### Three options

| Option | What is done | When to choose it |
|---|---|---|
| 1. Leave it alone | Nothing | **The default.** Always choose this until acceptance and the observation period of the new line are over |
| 2. Upgrade it to a private 0.3.0 relay | Replace the image or program file following the relay step of route B | Private mode still has to be kept, and that machine is suitable to go on serving as the relay |
| 3. Retire it | Stop the old line, observe, then clean up | All devices have changed to the new line, the observation period has passed, and the owner confirms that it is no longer needed |

### Option 2: upgrade

1. Complete the rehearsal and the backup following route B.
2. Confirm that the ports and Docker network ranges used by the new image or program do not conflict with the existing services on the machine. If the network ranges conflict, use [deploy/compose.subnet.yaml](../../deploy/compose.subnet.yaml) to specify a small private range that does not overlap; do not clean up other projects' networks.
3. Put 0.3.0 in place at an off-peak time and observe as in step 4 of route B.
4. **Rollback**: put back the original image or program file, and the original Compose file. For what to confirm before a rollback, see [Rollback](#rollback) in route B.

### Option 3: retire

This is divided into two phases, "stop" and "delete", with an observation period in between. At any time before "delete" it can be restored.

1. **Confirm that nobody is using it.** The diagnostics on the relay side show no active streams, and the connecting devices have all changed to the new line.
2. **Stop, do not delete.** Stop in this order: the old access program on the connecting side, the old program on the computer being connected to, the old service on the old relay. Only stop them; do not delete configuration, data or images.
3. **Observe.** Confirm that nobody reports being affected. If there is a problem, start what was stopped in step 2 in the reverse order, and the old line is restored.
4. **Close the entrances.** In the firewall and the security group, close the rules that were opened only for the old line. Do not touch other rules.
5. **Revoke the credentials.** Revoke the old line's certificates and passwords only after confirming that they are not shared with anything else.
6. **Archive, then delete.** Make an encrypted offline archive of the configuration and data, then delete them from the machine. The archive contains private keys; keep it to the standard for private keys and destroy it when its time is up.
7. **Update the documentation.** Clean up instructions, bookmarks and monitoring items that still point to the old line.

**Rollback points**: before step 4, restarting the services is enough to restore. After step 4, the ports also have to be opened again. After the deletion in step 6, restoring is possible only from the archive.

## Verification checklist

### Default usage

On the computer being connected to:

- [ ] `whale version` shows the expected version and revision.
- [ ] `whale status` shows `“已连上中继 …”`, the service `“可以访问”`, the background service `“运行中”` ("running"), and a certificate expiry date one year away.
- [ ] The console shows this device as online, with the correct name and account.
- [ ] `whale pair` can generate a link.

On the connecting device:

- [ ] After adding the new link it connects, and you see the projects, the terminal working directory and the existing sessions of the computer being connected to.
- [ ] Typing, scrolling, opening large files and long idle periods all work normally.

Recovery:

- [ ] Pausing this service in the console cuts the connection immediately; after resuming, it can connect again.
- [ ] After the computer being connected to loses its network and gets it back, it returns to online without manual intervention.
- [ ] After the computer being connected to restarts, or wakes from sleep, the background service reconnects automatically. **This item depends on the real behaviour of launchd or systemd and has not been verified on a real machine yet; please actually try it once.**
- [ ] When the computer being connected to changes networks while in use, the connection recovers by itself and does not stay stuck without a response.
- [ ] Linux: the service is still running after logout. If it is not, enable linger as the hint at login says.

Security:

- [ ] Opening the public address directly in a browser gives a 426 and not any page.
- [ ] The public address does not appear in tickets, chat records, screenshots or logs.
- [ ] On the computer being connected to, Orca still listens only on its original address, and pairing has not widened the range it listens on.

The old line:

- [ ] During the migration the old line still works and has not been modified.
- [ ] Falling back has been rehearsed once: a link that points to the old line can be generated again and connects.

### Private mode

- [ ] `version` is 0.3.0 on all three ends.
- [ ] `check` passes on each of the three ends, and the certificate expiry dates are as expected.
- [ ] `probe` on the device side shows that the fixed target is reachable.
- [ ] All four steps of `doctor` on the access side pass.
- [ ] `diagnose` on the relay: every route is `Online` and `Ready`, `Reconnects` is stable, `ReloadFailed` is false.
- [ ] The management interface is only on loopback, the password works, and it is not exposed by a reverse proxy.
- [ ] Pausing a test route in the local console cuts the connection immediately; after resuming, it can connect again.
- [ ] Orca works normally through the access side's listening address, without pairing again.
- [ ] The rollback has been rehearsed once.

### The old relay

- [ ] The owner has explicitly chosen one of the three options, and the time and the authorisation have been recorded.
- [ ] Option 2 or 3: the table of checks before carrying it out has been filled in item by item.
- [ ] The other services on that machine were normal both before and after the operation.

## Not yet verified

| Item | Status |
|---|---|
| Real Orca pairing and connection, including how "adding again overwrites the existing entry" behaves on the current Orca version | Not verified; comes from the scope checked in [orca-integration.md (in Chinese)](../orca-integration.md) |
| Real behaviour of launchd and systemd user services | Not verified |
| Going through login and approval with a real GitHub account | Not verified |
| Automatic updates to a formally released version, the pre-check and switching back | Not verified |
| The full interoperability matrix of 0.2.0 and 0.3.0 | Partly done, only in the test bench: six combinations were tested under normal load, four of them in 7 fault scenarios, 2 rounds each. The two with only the access side or only the device side on 0.3.0 were not tested under faults |
| Long-term stability of mixed operation | Not verified |
| The upgrade and rollback steps of route B | Compiled from the differences in code and configuration; not rehearsed on a real 0.2.0 deployment |
| Upgrading, rolling back and retiring the old relay | Only a plan, not carried out; needs the owner's authorisation |
| Windows | Not verified |
