# Device Control

Record a release check, run it again and see which step broke. Use a browser you can throw away, share one signed-in tab or work on a phone, TV or desktop you control. An agent and a person can work in the same session and hand control back and forth.

## Start here

| If you want to… | Start with |
| --- | --- |
| See a demonstration without sharing a device | Open **Explore an example** on the welcome screen. The example stays local. |
| Work on this machine | Open Device Control in your browser after [setup](docs/QUICKSTART.md). No sign-in or terminal step is needed. |
| Give an agent a browser | [Open a managed browser](skills/browser-agent-access/SKILL.md) from an ordinary signed Agent Manager run. |
| Check a web build from CI | Run the [isolated verification example](verification/README.md) and keep its structured result. |
| Use a phone, emulator or television | [Connect an authorized device](docs/guides/connecting-a-device.md). |
| Control a remote display | Check [desktop permissions and readiness](docs/guides/portal-desktop-owner.md) for the selected user session. |

## What You Get

**Devices** separates a machine from its individual screens and controls. The browser in an agent's fresh workspace has no access to your existing Chrome profile. Sharing one tab grants no access to the rest of your desktop. Private discovery starts with your explicit action.

**Live** shows the selected surface, who controls it and what you can do. Take control for sign-in, consent or another private decision. A remote-only TV can accept directional input with no picture. A disconnected viewer can return to a retained session while its authorization remains valid.

**Library** brings together demonstrations, editable programs and references to tests kept in their own repositories. Review the exact steps, target and inputs before running a draft. A change requires a fresh review.

**Runs** separates a failing check from a missing result. Inspect a step and its evidence before you retry an action that may already have taken effect.

**Schedules** shows upcoming work, limits and pause controls. A schedule grants no new rights to a device or account.

## Documentation Map

- [Quickstart](docs/QUICKSTART.md) · [Operator and agent guide](docs/START-HERE.md) · [Troubleshooting](docs/guides/troubleshooting.md)
- [Product requirements](PRD.md) · [Interaction design](DESIGN.md) · [Architecture](docs/concepts/ARCHITECTURE.md)
- [CLI commands](docs/reference/cli-commands.md) · [Configuration](docs/reference/configuration.md) · [Device access](docs/agent-skill.md)
- [Verification client](verification/INSTALL.md) · [Dedicated worker](verification/DEDICATED.md) · [Qualification](verification/RELEASE.md)
- [Desktop packaging](bundle/README.md) · [Operations](docs/operations/RUNBOOK.md) · [Open qualification work](docs/internal/PROBLEMS.md)

## Customize Safely

Keep new capabilities behind provider probes and exercise them against a controlled fixture. Bind actions to the selected session and verify an outcome independently of input delivery. The [architecture guide](docs/concepts/ARCHITECTURE.md) identifies the owner for each decision.

Store credentials in the credential authority. Keep secrets, private screenshots and approval links out of source control, examples and test reports. Use an isolated application fixture for development. Checkout and hosted workers require separate qualification before commercial use.
