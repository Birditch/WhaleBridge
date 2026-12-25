# Packaging and distribution

How WhaleBridge gets from `dist/` to a user's computer. Nothing here publishes by itself; only
`.github/workflows/release.yml` does, on a version tag.

## Files

| Path | What it is |
|---|---|
| `../install.sh` | Installer for macOS and Linux. Served by a hub it installs what the hub offers; fetched from GitHub it installs a release |
| `../install.ps1` | Installer for Windows PowerShell 5.1 and PowerShell 7. For one user, without a background service |
| `allowed_signers` | The release key, for `ssh-keygen -Y verify` |
| `nfpm.yaml`, `scripts/`, `systemd/`, `copyright` | The deb and rpm |
| `windows/whalebridge.wxs` | The MSI |
| `scoop/` | Manifest template, filled by `scripts/channels.py` |
| `tools.Dockerfile` | msitools, createrepo_c, apt-ftparchive, rpmsign, for computers without them |
| `../scripts/{packages,msi,repo}.sh`, `../scripts/channels.py` | The builders, below |
| `../scripts/package.py formula` | The Homebrew formula |
| `../scripts/sign-release.go` | Signs `RELEASE.json` (for the updater) and `SHA256SUMS` (for people) |

## Building locally

Needs Go, Python 3.11 and Docker. Bash 3.2 is enough.

```sh
./scripts/build.sh                               # the programs, into dist/
./scripts/packages.sh 0.4.0 out                  # deb and rpm, amd64 and arm64
./scripts/msi.sh 0.4.0 out                       # msi, x64 and arm64
./scripts/release.sh v0.4.0                      # all assets, checked, into .release/
python3 scripts/channels.py scoop v0.4.0 .release    # into dist/channels/
REPO_GPG_KEY_FILE=repo-private.asc REPO_BASE_URL=https://bridge.birditch.net/packages/whalebridge \
    ./scripts/repo.sh out repo                   # APT and YUM/DNF repositories; use an RSA key
```

deb and rpm are reproducible for a given `SOURCE_DATE_EPOCH`. The MSI is not: every build has a new
package code. `REPO_BASE_URL` is the only place that decides where the repositories live.

## Checking a download

```sh
ssh-keygen -Y verify -f allowed_signers -I whalebridge-release -n whalebridge-release \
    -s SHA256SUMS.sig < SHA256SUMS
```

then `sha256sum -c --ignore-missing SHA256SUMS`. Needs OpenSSH 8.1 or later. The signature does not cover the
version; look at what `whale version` says as well, as both installers do. Releases before 0.4.0 have none.

## Using the Linux repositories

The public key is available. Wait for the first stable repository before installing.
Verify the downloaded key with `gpg --show-keys --fingerprint` before trusting it. The fingerprint is
`3693 89D3 D580 0B02 A34D 4267 0244 8534 EA84 5C7C`.

```sh
# Debian, Ubuntu
sudo install -d -m 0755 /etc/apt/keyrings
sudo curl -fsSL https://bridge.birditch.net/packages/whalebridge/whalebridge.asc -o /etc/apt/keyrings/whalebridge.asc
echo 'deb [signed-by=/etc/apt/keyrings/whalebridge.asc] https://bridge.birditch.net/packages/whalebridge/apt stable main' |
    sudo tee /etc/apt/sources.list.d/whalebridge.list
sudo apt-get update && sudo apt-get install whalebridge

# Fedora, Rocky Linux, AlmaLinux
sudo curl -fsSL https://bridge.birditch.net/packages/whalebridge/whalebridge.asc -o /etc/pki/rpm-gpg/RPM-GPG-KEY-whalebridge
sudo curl -fsSL https://bridge.birditch.net/packages/whalebridge/whalebridge.repo -o /etc/yum.repos.d/whalebridge.repo
sudo dnf install whalebridge
```

The `.repo` has `gpgcheck=1` and `repo_gpgcheck=1`, and names the key as a local file on purpose: with an
address on the repository's own host, `dnf -y` accepted a repository signed with a different key.

The packages create the user `whalebridge` and neither enable nor start the service;
`sudo whale --system login` does, and makes `/var/lib/whalebridge` for that user. `sudo whale uninstall` takes
the computer off the account, stops and disables the service and deletes that directory.

Removing a package stops and disables the service and deregisters nothing: the device stays on the account, and
`/var/lib/whalebridge` stays where `whale uninstall` was not run first. `apt-get purge` deletes the directory, the
user and the group. rpm has no such step: after `dnf remove` the user stays, and so does the directory if it was
still there (`sudo rm -rf /var/lib/whalebridge; sudo userdel whalebridge`).

## Release channels

A channel that is not set up is skipped with a notice naming what is missing, and the release goes on.
Release candidates (`vX.Y.Z-rc.N`) become GitHub pre-releases and go to no channel. Put the secrets into the
environment `channels`, restricted to `v*` tags; the signing key stays in the environment `release`.

| Channel | Secrets | Variables | Least permission |
|---|---|---|---|
| GitHub Release | `RELEASE_SIGNING_KEY` (required) | | PEM of the release key, in environment `release` |
| Homebrew | `HOMEBREW_TAP_DEPLOY_KEY` | `HOMEBREW_TAP`, default `Birditch/homebrew-tap` | Write deploy key for this tap only |
| Scoop | `SCOOP_BUCKET_DEPLOY_KEY` | `SCOOP_BUCKET`, default `Birditch/scoop-bucket` | Write deploy key for this bucket only |
| Homebrew (alternative) | `HOMEBREW_TAP_TOKEN` | `HOMEBREW_TAP`, default `Birditch/homebrew-tap` | Fine-grained token, that repository only, Contents read and write |
| APT, YUM/DNF | `LINUX_REPO_GPG_KEY`, `LINUX_REPO_SSH_KEY`, optional `LINUX_REPO_GPG_PASSPHRASE` | `LINUX_REPO_BASE_URL`, `LINUX_REPO_TARGET` (`user@host:/dir`), `LINUX_REPO_KNOWN_HOSTS` | An SSH account that can only rsync into that directory; a GPG key used for nothing else |
| Scoop (alternative) | `SCOOP_BUCKET_TOKEN` | `SCOOP_BUCKET`, default `Birditch/scoop-bucket` | Fine-grained token, that repository only, Contents read and write |

GitHub Actions updates Homebrew, Scoop and the Linux repositories on stable releases.
The tap and bucket use separate deploy keys. A configured token takes precedence over
the deploy key for its channel. The Linux repositories list the newest version only.

There are **no code signing certificates**. The Windows program and MSI have no Authenticode signature, so
SmartScreen may warn about an unknown publisher and administrator prompts name none. The macOS programs are neither
signed with a Developer ID nor notarized; Gatekeeper blocks a copy downloaded with a browser. Users should check the
signature above and leave these protections on. The remedy is an Authenticode certificate and an Apple
Developer ID, not a change on the user's computer.

## What was verified (2026-12-24)

Containers were arm64 unless noted. Keys were throwaway ones.

| What | How |
|---|---|
| `install.sh` from GitHub | `python3 scripts/test_install.py` on macOS, Debian 12 (dash) and Alpine (busybox); against the real v0.2.0 release on macOS. On AlmaLinux 8 only that its ssh-keygen 8.0 is recognised as too old |
| `install.sh` from a hub | `go test -run 'TestInstallScript\|TestHubDownloads' ./...` on macOS |
| `install.ps1` | `python3 scripts/test_install_ps1.py`, PowerShell 7.7.1 on Linux with registry, architecture and execution bit replaced; parser; PSScriptAnalyzer 1.25.0 including the 5.1 syntax and command profiles |
| deb | Install, modes, user, not enabled, `systemd-analyze verify`, upgrade 0.4.0 → 0.4.1~rc.1 → 0.4.1, remove, purge: Debian 12, Ubuntu 24.04; amd64 emulated on Ubuntu 22.04 |
| rpm | The same, with erase: Fedora 45, Rocky Linux 9.8, AlmaLinux 9.8 |
| Unit | Booted systemd in Debian 12: the real program ends with 78 and stays stopped, 1 and 0 are restarted, sandbox with outbound TCP, package upgrade leaves the process alone, removal stops it |
| System-wide service, end to end | See [below](#the-system-wide-service-end-to-end) |
| Repositories | `apt-get install` and `dnf install` with signature checks on those five; altered lists, altered packages, a foreign key and (rpm) an unsigned package were refused |
| MSI x64 | Tables with `msiinfo`; Wine on emulated amd64: silent install, PATH, upgrade keeps the service registered, removal deletes program, PATH entry and service |
| MSI arm64 | Tables only. wixl has no arm64, `msi.sh` sets the platform afterwards |
| Scoop | Validated against the Scoop JSON schema |
| Signatures | Output of `sign-release.go` and of the workflow step is byte for byte that of `ssh-keygen -Y sign`; changed file and other namespace refused |
| Formula | `ruby -c`; `brew style` 4.6.20: only comments wanted at the top of files outside a tap |
| Release | `release.sh v0.4.0-rc.1` and `v0.4.0` in a scratch copy; `actionlint` 1.7.12; the signing, gate, upload and publishing steps run against stand-ins |

lintian and rpmlint findings left as they are: statically linked Go program, no manual pages, no changelog in the
package, no signature on the rpm (`repo.sh` signs its copies), and a symlink stored with mode 0.

**Not verified:** anything on real Windows (both installers, the service, replacing a running program, Windows
PowerShell 5.1, arm64); starting the service after an MSI upgrade; refusal of a downgrade by MSI after an earlier
upgrade (refused in Wine after a fresh install; Wine loses the registration on upgrade); the system-wide service on
real hardware, on amd64 and across suspend and resume; `brew install`, `brew services` and `brew audit`; Scoop's
`autoupdate`; rsync over SSH; and every workflow on GitHub, including the real tokens.

**Since then (2026-12-25):** the workflows have run on GitHub. CI passed on a pull request and on `main`, which
includes installing and removing the deb and the rpm in the five distribution containers. The x64 MSI was installed
and removed on a GitHub-hosted Windows runner: `whale.exe version` ran, the directory was on the machine's `PATH`,
and removing the package took the program, the `PATH` entry and a service registered by hand for the test with it,
and left the state directory. The release workflow ran from the tag to the release for `v0.4.0-rc.1`.

On GitHub's Windows Server 2025 machines CI also runs `scripts/test_install_ps1.py` with the real Windows PowerShell
5.1 and PowerShell 7, the tests that replace and remove a running program, and `TestTheServiceOfThisWindows`, which
signs in, lets Windows run the service as LocalService, reaches a service through it, restarts and stops it, and
checks that `whale uninstall` leaves nothing. `install.ps1` was also run there by hand against the published
`v0.4.0-rc.1`, in both PowerShells.

**After v0.4.0 was released (2026-12-25):** the channel jobs ran for the first time with their real credentials and
passed, rsync over SSH included. 0.4.0 was then installed from every channel on GitHub's machines: `brew install`,
`brew test` and `brew uninstall` on macOS arm64 and Ubuntu amd64; the APT and YUM repositories in the five
distributions, with signature checks on; Scoop and `install.ps1` on Windows Server 2025. `brew audit --strict` has one
remark, that the `version` line repeats what the address says. Still not verified: any of this on a personal computer,
Windows on arm64, `brew services`, and Scoop's `autoupdate`.

### The system-wide service, end to end

Run on 2026-12-24 with the packages built from commit `fdefc6c` (0.4.0, and the same source as 0.4.1 for the
upgrade), arm64. Two privileged containers with systemd 252 as PID 1, AlmaLinux 9.8 with the rpm and Debian 12.15
with the deb, on an internal Docker network with no route out. A third container held the hub and relay behind
nginx 1.29 with `deploy/nginx-hub.conf` as it is and a certificate from a throwaway CA. The hub had no GitHub
sign-in configured: a synthetic account and an API key were written into its database, and both machines signed
in with `WHALE_KEY`. The target was a loopback HTTP server written for the purpose. This is a test against a
stand-in service, not against a real application. The commands were run as root inside the containers, which have
no `sudo`: where the table says `sudo whale`, that is what was typed without it.

| Step | Result |
|---|---|
| Install | Service disabled and inactive, user created, `systemd-analyze verify` clean, no state directory yet |
| Before signing in | `sudo whale status` asks for `sudo whale login`; a user without sudo is told the machine has a service of its own |
| `sudo whale --system login` | Enrolled into `/var/lib/whalebridge` (0700, files 0600, all owned by `whalebridge`); service enabled and running as that user with no capabilities and `NoNewPrivs`; device online at the relay |
| `service add web 8080 --mode private`, then `ping` at once | Reachable when the command returns. A target nobody listens on is reported by the command itself |
| The other machine | `connect` to the first machine's service; a GET and a 1 MiB POST through it were both answered with 200 |
| A user-level login beside the system-wide one | A separate device with its own directory; the note about the machine's service is printed first |
| Allow-list | Narrowed to one device: the others are refused with exit 4 and an open connection is reset. Widened again: reachable |
| `stop`, `start`, `restart`, `logs`, written without `--system` | Disabled and stopped, enabled and started, restarted; the journal is shown |
| `logout`, then `login` | Key deleted and service stopped; signed in again as the same device with its service |
| Restart of the container | systemd starts the service by itself; the service is reachable from the other machine again |
| `rpm -U` to 0.4.1 under the running service | The program notices its file changed and restarts when idle, here after about a minute; still enrolled and serving, the hub shows the new version |
| `whale uninstall`, then `rpm -e` | Exit 0, device off the account, state directory gone; the package's files gone, the user stays |
| `dpkg -r` while signed in, then `dpkg -P` | Service stopped, state and user kept; then directory, user and group gone. The other user's own enrolment is untouched |

Four defects were found by this run and fixed before the pass recorded above: the enrolment could not be saved
(`edfc785`), `sudo whale status` without `--system` reported on the wrong service (`fdefc6c`), `uninstall` ended
with 1 and left the directory (`df1480d`), and a probe straight after `service add` failed (`0187b4f`).
