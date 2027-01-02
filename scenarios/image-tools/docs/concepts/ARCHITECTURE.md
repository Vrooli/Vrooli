# Architecture

Tarazed helps people find and change photos. Image Tools owns the work, whether it starts in Tarazed, another application, a program or a terminal.

## System boundaries

| Owner | Responsibilities | Other components consume |
|---|---|---|
| [Capability](../../api/internal/capability) | Inputs, settings, output and makers | Generated UI, commands and agent views |
| [Library](../../api/internal/library) | Sources, assets, search, names and groups | Asset IDs and authorized reads |
| [Steps](../../api/internal/steps) | Revisions, dependencies, selection and replay | A versioned picture, tool or draft |
| [Safety](../../api/internal/safety) | Rules, owner answers and result obligations | A decision with reasons, duties and a receipt |
| [Jobs](../../api/internal/jobs) | Admission, progress and recovery | A durable ID, status and timing |
| [Models](../../api/internal/models) and [provisioning](../../api/internal/provision) | Catalogue, weights, rights, execution fit and installation | Eligible choices and reasons for exclusions |
| [Evidence](../../api/internal/evidence) | Trials and estimates | Ranking within eligible choices |

## Contracts and data flow

The UI establishes access, loads the owner's library and requests a page of assets. Place and query live in the URL. The browser holds temporary selection and interaction state. A write updates the server and invalidates cached queries. Entering guest view clears the owner UI and cache. The service checks the restriction again on protected reads.

A step describes a proposed operation. The server resolves sources, parameters and dependencies. A recipe identifies a computation. The same recipe can reuse a retained render. A revision identifies choices even if a later edit returns to those pixels. The queue preserves attempts across restarts. [Playback and recovery](../reference/steps.md) explain changes to dependants.

Use [Send out](../reference/permissions.md) for delivery. An earlier decision to compute a result cannot establish a new audience, consent or a right to sell.

## Extension rules

Decide whether a proposal is a tool, a preset or a provider. Change the owning declaration and runner. Regenerate with `make capability-gen`. Test a valid input, a refusal and a useful failure. Run `make capability-check` and [caller checks](../internal/TESTING.md). Keep tool IDs stable while revisions or clients refer to them. Migrate stored facts before removing an old representation.
