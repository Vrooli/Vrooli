<div align="center">

[<img alt="Vrooli logo with motto" src="./assets/readme-display.png" width="500px"/>][website]

<h1>

[Website][website] | [Docs][docs] | [Vision][vision]

</h1>

# Your Personal AGI Server

Vrooli is a local, cross-platform, self-improving software foundry. It gives you a Go-native control plane for orchestrating local resources, running coordinated agent workflows, and turning scenarios into permanent business and platform capabilities.

**Your code. Your data. Your hardware. Your control.**

> **Motto:** *Software that builds itself.*

</div>

> ### For readers and AI assistants — quick orientation
>
> If you're trying to understand what Vrooli is or how to describe it, start here:
>
> - **One-paragraph description, audience-tailored leads, elevator pitches at multiple lengths** — [`docs/narrative/PITCH.md`](docs/narrative/PITCH.md)
> - **The full project story (1-line, 1-paragraph, 1-page)** — [`docs/narrative/NARRATIVE.md`](docs/narrative/NARRATIVE.md)
> - **Common questions answered (what is it, how does it make money, how is it different from OpenClaw / Hermes / OpenHands / Cline, what's its status)** — [`docs/narrative/FAQ.md`](docs/narrative/FAQ.md)
> - **Long-term philosophical thesis** — [`VISION.md`](VISION.md)
> - **How the system improves its own ability to improve** — [`docs/concepts/RECURSIVE_SELF_IMPROVEMENT.md`](docs/concepts/RECURSIVE_SELF_IMPROVEMENT.md)
> - **Technical architecture** — [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md)
>
> The rest of this README focuses on **using and contributing to the project**.

## Quick Start

The signed installer needs only a POSIX shell and `curl`; setup owns the selected host posture. Platform evidence tiers are in the [platform support matrix](docs/reference/platform-support.md), and platform-specific setup paths (macOS and native Windows) are in [Setup And First Run](#setup-and-first-run) and [docs/QUICKSTART.md](docs/QUICKSTART.md).

```bash
# Install the signed CLI + matching source tree
curl -fsSL https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/install.sh | sh
export PATH="$HOME/.vrooli/bin:$PATH"

# Inspect canonical setup profiles (development | production | minimal)
vrooli setup profiles

# Setup installs the selected host posture (default: development)
vrooli setup

# Or install + run setup in one command, e.g. a low-resource connected node:
# curl -fsSL https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/install.sh | sh -s -- --run-setup --profile minimal

# Start the development stack
vrooli develop
```

<div align="center">

[![Website](https://img.shields.io/badge/Vrooli.com-072c6a?style=for-the-badge&logo=googlechrome&logoColor=white)][website]
[![GitHub](https://img.shields.io/badge/Star%20Our%20Repo-333333?style=for-the-badge&logo=github&logoColor=white)][github]
[![X](https://img.shields.io/badge/Follow%20%40VrooliOfficial-111111?style=for-the-badge&logo=x&logoColor=white)][x]
[![YouTube](https://img.shields.io/badge/Subscribe%20%40Vrooli-FF0000?style=for-the-badge&logo=youtube&logoColor=white)][youtube]
[![License](https://img.shields.io/badge/License-AGPLv3-2a9d8f?style=for-the-badge&logo=gnu&logoColor=white)][license]

</div>

## Table of Contents

- [What Vrooli Is](#what-vrooli-is)
- [Why It Is Different](#why-it-is-different)
- [How Vrooli Works](#how-vrooli-works)
- [What You Can Do Today](#what-you-can-do-today)
- [Current State](#current-state)
- [Core Concepts](#core-concepts)
- [Setup And First Run](#setup-and-first-run)
- [Development Workflow](#development-workflow)
- [Repository Guide](#repository-guide)
- [Roadmap Direction](#roadmap-direction)
- [Contributing](#contributing)
- [Privacy and Deployment](#privacy-and-deployment)
- [License](#license)

## What Vrooli Is

Vrooli is not just an automation toolkit and not just an app generator. It is a local intelligence system built around a simple compounding loop:

1. Agents use resources to solve a problem.
2. The solution becomes a scenario, workflow, package, or pattern.
3. That artifact becomes a permanent capability the system can reuse.
4. Future agents start from a stronger base and solve harder problems.

The result is software that improves by building more software.

Today, that looks like:

- A Go-native `vrooli` control plane for setup, lifecycle, resources, scenarios, packages, diagnostics, and repo-contract validation
- A large scenario library spanning product generation, testing, deployment, agent coordination, browser automation, onboarding, observability, and governance
- A local resource layer for AI, storage, automation, search, execution, and infrastructure services
- A development model where scenarios are both usable applications and reusable intelligence assets

## Why It Is Different

### Local Sovereignty

Vrooli is built for people and organizations that want real control. Models, databases, queues, indexes, automation services, and apps can run on infrastructure you own and operate.

That matters for:

- private business logic
- sensitive internal workflows
- regulated environments
- offline-capable development
- long-term independence from third-party platform constraints

### Scenarios Become Capabilities

In Vrooli, a scenario is more than a demo and more than a template.

A scenario can simultaneously be:

- a product or internal tool
- an integration and validation surface
- a reusable business capability
- a building block for future scenarios

This is the core mechanism behind Vrooli's compounding behavior.

### Steering Instead of Micromanaging

Recent Vrooli releases shifted the operator loop away from manually prompting one agent at a time and toward higher-level orchestration:

- phone-friendly Web Console workflows
- speech-to-text and text-to-speech interaction
- Swarm Manager for initiative and backlog execution
- Prompt Manager for reusable skills, teams, and organizational memory
- richer review and governance layers around scenario quality and execution

## How Vrooli Works

At a high level:

1. Define the outcome you want.
2. Select or generate the scenario stack that fits the job.
3. Orchestrate the local resources that scenario depends on.
4. Run, test, review, and improve the resulting application or workflow.
5. Keep the outcome as a permanent capability the system can build on later.

The important design choice is that Vrooli is built around **resources** and **scenarios**, not around one monolithic app.

- Resources provide capabilities such as databases, inference, automation, search, secret storage, and execution environments.
- Scenarios compose those capabilities into usable products, internal tools, operator surfaces, and meta-systems that improve the platform itself.

## What You Can Do Today

Vrooli is already useful as a local development and orchestration environment, not just as a future vision.

You can use it today to:

- bootstrap and manage a local, Go-native control plane with `vrooli`
- run and test scenarios from source with scenario lifecycle tooling
- orchestrate local resources such as PostgreSQL, Redis, Qdrant, Ollama, SearXNG, Vault, and more
- build and validate business applications through scenario templates and supporting scenarios
- operate the stack remotely through the Web Console and the Tier 1 secure remote-access model
- coordinate agent work through scenarios such as Swarm Manager, Prompt Manager, Git Control Tower, Test Genie, and deployment-focused tooling

## Current State

> Last updated: 2026-04-14

### What Is True Now

- The project should be understood as a **Go-native, cross-platform control plane** with scenarios and resources as first-class concepts.
- The root CLI is `vrooli`, with commands for setup, development, status, scenario management, resource management, package governance, and diagnostics.
- The current production-ready deployment path is the **Tier 1 local/developer stack**, with remote access patterns documented in the Deployment Hub.
- The platform already includes serious operator tooling around testing, requirement validation, review, monitoring, backlog orchestration, and deployment planning.

### What Is Still Evolving

- deployment portability beyond Tier 1
- tier-aware packaging and dependency swapping
- broader scenario-to-desktop/mobile/cloud automation
- increasingly autonomous team and backlog governance

## Core Concepts

### Resources

Resources are the local or connected services that provide raw capability.

Examples include:

- AI and inference services
- relational, cache, vector, and object storage
- browser and workflow automation
- secret management and supporting infrastructure

See [docs/resources/README.md](docs/resources/README.md).

### Scenarios

Scenarios are complete applications or focused services that orchestrate resources and other scenarios.

A scenario may provide:

- a UI
- an API
- a CLI
- tests
- deployment metadata
- reusable business logic

See [docs/scenarios/README.md](docs/scenarios/README.md).

### Meta-Scenarios

Some scenarios primarily improve Vrooli itself. These are the recursive layer of the system.

Examples include scenarios concerned with:

- testing and validation
- dependency analysis
- deployment planning
- issue tracking
- observability
- agent coordination and review

### Deployment Tiers

Vrooli no longer assumes there is one packaging story for everything. Deployment is tiered.

- Tier 1: Full local or dev-server stack with remote access support
- Tier 2+: Desktop, mobile, SaaS, and appliance-style targets in varying stages of maturity

See [docs/deployment/README.md](docs/deployment/README.md).

## Setup And First Run

### 1. Set Up The Project

Setup availability is tiered; see the [platform support matrix](docs/reference/platform-support.md) for the evidence behind each claim. Today:

- Linux is supported.
- macOS (Intel and Apple Silicon) is build-verified; real-hardware qualification is in progress.
- Windows native node setup is implemented through PowerShell; WSL2 follows the Linux path for full development.

Native Windows full-lifecycle qualification is still pending, but the signed PowerShell installer now installs the CLI, matching source tree, and Bridge node bundle, and `-RunSetup -Profile` runs native setup.

The fresh-machine path needs only a POSIX shell and `curl`. If OpenSSL is
absent, the installer obtains it through the native package manager before
authenticating the release. It does **not** require Go, git, tar, Node, pnpm,
Docker, or Homebrew up front. On an interactive terminal, setup uses your
normal sudo prompt when lightweight bootstrap tools or required safeguards need
privilege; unattended onboarding uses passwordless sudo/provisioning instead.
Set `VROOLI_NONINTERACTIVE=1` to force the unattended posture even inside a
terminal. Run the install command from [Quick Start](#quick-start).

The authenticated installer places the CLI in `~/.vrooli/bin` and a matching
source archive under `~/.vrooli/src`; setup owns the selected host posture.
Profiles are named contracts rather than flag bundles: `development` installs
the full toolchain and generated packages, `production` selects the production
environment, and `minimal` is the low-resource connected-node posture (no
resources or scenarios, no generated-package or scenario-CLI builds, no
onboarding UI, and no Go requirement). The release installer honors that
footprint too: `minimal` skips managed-service resource artifacts (or pass
`--no-resources` to the `bridge-node` wrappers or
`install.sh`/`vrooli node install-release`).
`vrooli setup profiles --json` is the
machine-readable query surface. Docker is demanded only when an enabled resource
uses the Docker service/Compose runtime.

For an existing contributor checkout, `make setup` remains the convenience
entrypoint. It uses an installed `vrooli` when available and retains the
Go-present source fallback:

```bash
git clone https://github.com/Vrooli/Vrooli.git
cd Vrooli
make setup
```

After setup, Vrooli opens `vrooli-onboarding` when it can, and prints its address when it cannot. Say there what you want from this computer. It shows the whole plan before it does anything, and later it is where you add and remove apps, bring keys, and change how Vrooli runs.

### macOS

Native macOS setup is build-verified for Apple Silicon and Intel. The prebuilt
installer needs no preinstalled Homebrew, git, or Go: setup can bootstrap
Homebrew when absent, then uses it for git, Go, and the remaining selected host
tools. Docker Desktop is needed only for container-backed resources you enable;
it is not a bootstrap gate. This is not yet a supported-platform claim: the
required real-Mac qualification remains outstanding.

Known platform limits and evidence tiers are in the [platform support matrix](docs/reference/platform-support.md). X11 desktop automation remains Linux-only; macOS Workspace Sandbox protection uses partial Seatbelt containment and still needs real-hardware evidence. See [docs/QUICKSTART.md](docs/QUICKSTART.md) for setup details.

### Windows

For an attended trial of an inventory-only worker without a checkout, see
[Managed Windows connection](docs/deployment/reference/windows-managed-connection.md).
That qualification path covers fixed releases, task removal and recovery.

From a normal (non-WSL) PowerShell window, the signed installer supplies the
native CLI, matching source tree, Bridge CLI, and node agent, and adds the
install directory to your user PATH:

```powershell
$tmp = Join-Path $env:TEMP 'install-vrooli.ps1'
Invoke-WebRequest -UseBasicParsing https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/install.ps1 -OutFile $tmp
& $tmp -Profile minimal
```

Or install and run setup in one command from an **Administrator** PowerShell
(native setup installs host packages and must run elevated; the Bridge node
entrypoint below self-elevates through UAC for you):

```powershell
$tmp = Join-Path $env:TEMP 'install-vrooli.ps1'
Invoke-WebRequest -UseBasicParsing https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/install.ps1 -OutFile $tmp
& $tmp -RunSetup -Profile minimal
```

To join this machine to a Vrooli Bridge control plane with no pre-shared pairing
code (it prints confirmation words and waits for owner approval):

```powershell
irm https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/bridge-node.ps1 -OutFile "$env:TEMP\vrooli-bridge-node.ps1"
& "$env:TEMP\vrooli-bridge-node.ps1" -ControlPlaneUrl http://swarminator:18767 -NodeName my-windows-node
```

The join command installs the signed `edge` node bundle with the low-resource
`minimal` profile (which skips managed-service resource artifacts) and waits for
owner approval on the control plane. No inbound ports are required; Windows
may show one UAC prompt. Re-running converges or upgrades in place while
preserving pairing; `vrooli.exe node plan --json` previews the resolved steps
without executing them, and `vrooli.exe node status --check` reports local
health, the last join outcome, the installed release revision/receipt, and next
commands. Linux/macOS use the matching `install/bridge-node.sh`. Start with the
[Add a Machine guide](scenarios/vrooli-bridge/docs/guides/add-a-machine.md) for
exact commands and pairing approval; the
[node bootstrap reference](scenarios/vrooli-bridge/bootstrap/README.md) carries
flags, firewall admission, and recovery. WSL2 remains the fallback for the full
development stack while native Windows qualification is completed.

### 2. Start The Development Environment

```bash
vrooli develop
```

### 3. Inspect The System

```bash
vrooli help
vrooli status
vrooli scenario list
vrooli resource list
```

### 4. Run Scenario Tests

```bash
vrooli scenario test <name>
```

### 5. Use Scenario Lifecycle Commands

The preferred operational path for individual scenarios is their local Makefile:

```bash
cd scenarios/<scenario-name>
make start
make test
make logs
make stop
```

### Remote And Phone Access

Using Vrooli from a phone or from outside your local network is part of the Tier 1 operating model, but it is not automatic just because the stack is running locally.

- On the same local network, local URLs may be enough depending on your setup.
- Off-network access typically requires secure tunnel configuration as part of the Tier 1 remote-access path.
- You can tunnel directly to any scenario, or use `app-monitor` as the default aggregation surface when you want a single subdomain and central access point.
- The README does not walk through tunnel setup step by step; use onboarding and the deployment docs for the current supported path.

## Development Workflow

### Common Commands

```bash
# Project lifecycle
vrooli setup
vrooli develop
vrooli status
vrooli stop

# Scenario management
vrooli scenario list
vrooli scenario start <name>
vrooli scenario test <name>

# Resource management
vrooli resource list
vrooli resource status
vrooli resource start-all

# Governance and diagnostics
vrooli package --help
vrooli contract --help
vrooli doctor
```

### Testing

Use scenario-aware testing instead of ad hoc execution:

```bash
vrooli scenario test <name>
```

For project-level validation, start with:

```bash
make test
```

See [docs/TESTING.md](docs/TESTING.md).

### Repo Contract and Package Governance

Vrooli is actively standardizing around a repo contract and governed shared packages. If you are changing repo-aware path logic or shared-package behavior, use the documented validation flows.

- [docs/repo-contract.md](docs/repo-contract.md)
- [docs/package-governance.md](docs/package-governance.md)

## Repository Guide

This repository is organized around the platform control plane and the scenario/resource ecosystem.

- [`cmd/`](cmd) contains the main Go entrypoints, including `vrooli`
- [`internal/`](internal) contains the control plane, lifecycle, setup, orchestration, repo-contract, and supporting platform internals
- [`packages/`](packages) contains governed shared packages
- [`resources/`](resources) contains resource definitions and resource-local tooling
- [`scenarios/`](scenarios) contains the scenario ecosystem
- [`templates/`](templates) contains reusable starting points for scenarios and resources
- [`docs/`](docs) is the canonical documentation hub

Start here:

- [docs/README.md](docs/README.md) — full documentation hub
- [docs/narrative/](docs/narrative/) — what Vrooli is, in canonical multi-depth form (pitch, story, FAQ, press kit, pitch-deck outline)
- [docs/QUICKSTART.md](docs/QUICKSTART.md) — first-touch setup
- [docs/concepts/ARCHITECTURE.md](docs/concepts/ARCHITECTURE.md) — current platform mental model
- [VISION.md](VISION.md) — long-term philosophical thesis

## Roadmap Direction

Vrooli's direction is clear even when every layer is not equally mature yet.

The platform is moving toward:

- richer multi-agent governance and execution loops
- more portable deployment bundles and tier-aware packaging
- stronger scenario composition and dependency analysis
- broader domain-specific capability stacks
- a future where every completed scenario expands what the system can do next

The goal is not just to automate tasks. The goal is to build a system that accumulates problem-solving ability.

## Contributing

Contributions should raise the platform's long-term capability, not just add isolated code.

High-leverage areas include:

- scenario quality and completeness
- resource integrations
- deployment intelligence
- testing and validation infrastructure
- documentation and operator workflows
- core control plane improvements

Start with:

- [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md)
- [docs/README.md](docs/README.md)

## Privacy and Deployment

Vrooli is designed around local sovereignty, but deployment strategy depends on target environment.

- If you want the most complete and current experience, use the Tier 1 local/developer stack.
- If you are evaluating desktop, mobile, SaaS, or appliance deployment paths, use the Deployment Hub to understand the current maturity and gaps before committing.
- If you are on Windows today, native node setup and Bridge join are available, while WSL2 remains the fallback for the full development stack until real-host qualification is complete.
- If you want reliable off-network access from a phone or other remote device, plan on secure tunnel configuration as part of your Tier 1 setup rather than assuming local services are exposed automatically.

See:

- [docs/deployment/README.md](docs/deployment/README.md)
- [docs/strategy/business-solutions.md](docs/strategy/business-solutions.md)

## License

Vrooli is released under the [GNU Affero General Public License v3.0][license].

The AGPL matches the platform's direction:

- improvements stay visible
- networked deployments remain accountable
- community capability cannot be silently enclosed

[website]: https://vrooli.com
[docs]: https://docs.vrooli.com
[vision]: ./VISION.md
[x]: https://x.com/intent/follow?original_referer=https%3A%2F%2Fgithub.com%2FVrooliOfficial&screen_name=VrooliOfficial
[youtube]: https://www.youtube.com/@vrooli
[github]: https://github.com/Vrooli/Vrooli
[license]: https://choosealicense.com/licenses/agpl-3.0/
