# Integrations

An isolated browser and the local owner workspace operate without a fleet, an inference account or a payment service. Each additional capability has its own authority and prerequisites. A missing dependency must be visible at the point where its result is needed.

## Service boundaries

| Owner | What Device Control requests | If unavailable |
| --- | --- | --- |
| Agent Manager | Signed run identity, permitted target, goal and user-approved handoff | An agent cannot assume a human identity. Keep local owner work independent. |
| Web Console | Embedded browser and device panes, approval requests and settings links | Open local Studio. A remembered tab still needs current permission. |
| Vrooli Bridge and Scenario Authenticator | Trusted node routing, principal and capability scope | Deny remote control with the missing prerequisite. |
| Compute Manager | Its address, for the link in **Settings → Compute**. The dedicated website check worker also takes what a check needs from `scenarios/compute-manager/workloads` | The page says so. Nothing is rented from here. |
| Integration Hub and Scenario to Extension | Browserbase connection reference and Chrome installation proof respectively | Offer new isolated browsing when suitable. Preserve the exact target for work requiring existing authentication. |
| Scenario to Android | Identity of an Android build to install | Require a valid artifact reference or a separately authorized local input. |
| Workflow Health | Reference and execute a reviewed selection of eligible scenario tests | Keep external sources read-only. A missing result cannot count as a pass. |
| Experience Manager | Authored readiness and experience declarations | Distinguish bounded default readiness from a verified experience contract. |
| UI Health | Compare an explicitly reviewed pair of images on the private local transport | Disclose unavailable evidence. Do not forward images to another service. |
| Performance Health | Run an approved performance audit against the reviewed target | Retain the environment and report what was skipped or blocked. |
| AI Gateway | Resolve approved inference roles within the requested cost boundary | Keep deterministic evidence accessible. Escalation needs a separate decision. |
| Landing Page Business Suite | Authorize and reconcile purchased services and metered use | No paid execution or inference without authority. Local control remains available. |
| Prompt Manager, Search Hub and Vrooli Memory | Discover skills, locate flows and recall retained experience | Work with known local sources and record any evidence gap. |
| Audio Tools | Supported voice input and audio operations | Preserve direct operation through other supported controls. |

The [service manifest](../../.vrooli/service.json) records startup and bundle policies. The owner of a private socket validates the calling workspace. Do not pass a browser token through the UI to impersonate a service.

## External providers

- [Connect Browserbase and limit paid sessions](../guides/browserbase.md). Test the project before provisioning, retain the selected account and require a specific allocation decision.
- [Use a personal Chrome tab](../../skills/browser-agent-access/SKILL.md). A grant to one tab confers no access to other tabs. Keep authentication, consent and private input with the operator.
- [Use Android or a TV](../guides/connecting-a-device.md). A USB or network transport must belong to the selected device. Check installed SDK tools, permissions and emulator acceleration when applicable.
- [Use a remote desktop](../guides/portal-desktop-owner.md). Check active user session, display, capture permission and input permission separately.

## Commercial delivery

[Verification](../../verification/README.md) offers a narrow anonymous check. The dedicated worker accepts an authorized, bounded request over its own channel. Treasury and Money Ledger are payment and accounting owners behind commerce. The worker has no need for a wallet key, a personal browser profile or an operator device lease. See [worker isolation](../../verification/DEDICATED.md) and [release gates](../../verification/RELEASE.md).

Review [connection settings and defaults](../reference/configuration.md) before enabling a provider. Confirm the operator selected the intended machine and data boundary.