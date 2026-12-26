# WhaleBridge documentation in English

The Chinese documentation in [`docs/`](../) is the reference, and the documents here are translations of it.

| Document | What it covers |
|---|---|
| [README](../../README.en.md) | What WhaleBridge is, a 60-second example, ways of access, installation methods, platform support and feature status |
| [User guide](guide.md) | Installing, logging in, exposing and accessing services, the background service, updating, uninstalling |
| [Command line reference](cli.md) | Options, output, exit codes and environment variables of every command |
| [Configuration reference](configuration.md) | Every key of the configuration files |
| [Security model](security.md) | Trust relationships, threats and countermeasures, privacy |
| [Self-hosting](self-hosting.md) | Setting up your own hub and relay in the fewest steps |
| [Troubleshooting](troubleshooting.md) | Finding the cause from the symptom |
| [Migrating from older versions](migration.md) | Upgrading from 0.3 or 0.2, and how to go back |
| [Roadmap](roadmap.md) | What is done, and the assessment of directions not yet implemented |

## Only in Chinese for now

| Document | What it covers |
|---|---|
| [Operations](../operations.md) | Running a public hub and relay over the long term: ports, web domain, certificates, backup and restore, capacity and limits, upgrade and rollback, handling abuse |
| [Architecture](../architecture.md) | The components, how an access flows, how connections are established and recovered, and the interface between the control plane and the data plane |
| [Releasing](../releasing.md) | For maintainers: cutting a version, keeping the signing key, the state of each distribution channel, and rolling back |
| [Development](../development.md) | Environment, building, checks, tests, where the code is, and adding a service template |
| [Notes on the 0.4 rework](../productization.md) | For reviewers of the 0.4 branch: what there was before, what was done and what was not, the decisions taken along the way, and what the owner has to decide or provide |
| [Performance](../performance.md) | Measurements of 0.3.0, compared with 0.2.0 and an earlier baseline, and what was measured again for 0.4.0: the engine against the last 0.3 build, and portal mode against manual mode. 0.4.0 has not been measured on the real internet |
| [Optimization report](../optimization-report.md) | What the review between 0.2.0 and 0.3.0 found, what was changed, how it was verified and what was not done |
| [Acceptance record](../acceptance.md) | The acceptance checks of the 0.3.0 candidate version and what was not verified |
| [Checklist for 0.4 on real Macs](../acceptance-0.4.md) | What to do on two real Macs, from installing to uninstalling, and what should be seen at each step. A checklist: nobody has gone through it yet |
| [Orca template](../orca-integration.md) | Connecting Orca through WhaleBridge: how to set it up, what Orca itself supports, and what recovers after a disconnection |
| [SECURITY.md](../../SECURITY.md) | Supported versions, how to report a vulnerability, threat model, security boundaries and known limitations |
| [CHANGELOG.md](../../CHANGELOG.md) | The changes in each version that users can see |
| [SETUP.md](../../SETUP.md) | The full package attached to each Release: verifying it, rehearsing it in isolation, and deploying a relay without a hub |
| [SUPPORT.md](../../SUPPORT.md) | Which document answers which question, locating the failing segment, how to ask for help, and what is supported |
| [CONTRIBUTING.md](../../CONTRIBUTING.md) | Security rules a change must not weaken, setting up the environment, running the checks, and submitting changes |
| [CODE_OF_CONDUCT.md](../../CODE_OF_CONDUCT.md) | The Contributor Covenant, in its Chinese translation |
| [RELEASE.md](../../RELEASE.md) | The release notes of the version being prepared |
| [Benchmarks](../../bench/README.md) | The harness that measures latency, recovery on poor networks and long runs, version against version |
| [Transport experiment](../../bench/transport/README.md) | A connection per stream against multiplexing and QUIC, and why the transport was kept as it is |
| [Web pages of the hub](../../web/README.md) | For developers: how the pages are built with Next.js and embedded in the program |
| [Instructions for scripts and assistants](../../internal/hub/hub.md) | What a hub serves to command line users, scripts and AI assistants that set a computer up |

[packaging/README.md](../../packaging/README.md), on packages and distribution channels, was written in English.

The web console supports Chinese and English (toggle in the header or footer). The command line is currently in Chinese only.
