# Product Requirements Document (PRD)

> **Template Version**: 2.0
> **Canonical Reference**: `/scenarios/business-health/docs/reference/canonical-prd-template.md`
> **Validation**: Enforced by `business-health` (the test-genie `business` phase)
> **Policy**: Generated once and treated as read-only (checkboxes may auto-update)

## 🎯 Overview

Purpose: Compute Manager shows every computer you use, owned or rented, and what it costs. It answers three questions: will it fit, what will the whole job cost, and is it really gone. It owns computers, renting and cost. System Monitor owns tasks and planning.

Primary users/verticals: A person with one or more computers who sometimes needs a bigger one. Vrooli apps that need a server, such as Deployment Manager and Scenario to Cloud. Agents, inside limits a person sets. Using your own provider account is free.

Deployment surfaces: A Go API with Connect-RPC contracts; a web app for computer and phone; a command line with everything the screens can do; a small watcher program that runs on another computer and ends rentals on time when this one is off.

## 🎯 Operational Targets

> Checkboxes auto-update from requirements sync; do not hand-edit them.

### 🔴 P0 – Must ship for viability

- [ ] OT-P0-001 | One provider interface | The scenario shall create, describe, list and delete a server through one interface, with every further ability an optional part, and no code outside a provider's folder shall name a provider
- [ ] OT-P0-002 | Record before the provider is asked | When a change to a rental is applied, the scenario shall store it with its idempotency key before it calls the provider, so that a lost answer is matched and never bought twice
- [ ] OT-P0-003 | Compared with the provider on a schedule | The scenario shall compare each connected account with its own records on a schedule, in both directions, and shall show a server it did not rent instead of deleting it
- [ ] OT-P0-004 | Rentals end while this computer is off | When a rental's end time passes while this computer is off, the chosen watcher shall delete it at the provider, also after the watcher restarts
- [ ] OT-P0-005 | Nothing keeps watch is said out loud | While no watcher is watching, the scenario shall say that rentals only end while this computer is on, before a person rents and for as long as it is true
- [ ] OT-P0-006 | Confirmed gone | The scenario shall call a rental gone only after the provider confirms by exact ID that its server, disks and addresses do not exist
- [ ] OT-P0-007 | Still charging is shown | If a rental cannot be ended, then the scenario shall show it as still charging with its growing cost, retry every minute and tell the person
- [ ] OT-P0-008 | A monthly limit on every paid action | If a change could take the month past the person's limit, then the scenario shall refuse it in the service itself, whichever screen, command, app or agent asked
- [ ] OT-P0-009 | One reviewed price for the whole job | Before a change that costs money, the scenario shall show what it costs and the most it can cost, and shall apply only what was reviewed
- [ ] OT-P0-010 | End times move both ways | The scenario shall make a rental longer or shorter, and shall keep one on without an end only when a person chose that after seeing the price
- [ ] OT-P0-011 | Your own account needs no credit | Where a rental is paid through the person's own provider account, the scenario shall not require Vrooli credit
- [ ] OT-P0-012 | No turn off | The scenario shall offer End and Park and no power-off, because a server that is only switched off still costs the same

### 🟠 P1 – Should have post-launch

- [ ] OT-P1-001 | Every computer in one list | The scenario should list owned, rented and found computers together, each once, with an old reading marked old and an unread source named
- [ ] OT-P1-002 | Open any computer | The scenario should show four live readings, the last hour, today's tasks and the money for one computer, without System Monitor installed on it
- [ ] OT-P1-003 | Connect a computer with three words | The scenario should let a person add a Windows, Mac or Linux computer by comparing three words, and add nothing when they differ
- [ ] OT-P1-004 | Look first, rent second | The scenario should connect a provider for looking only, ask separately before it may rent, and keep to that even when the key could do more
- [ ] OT-P1-005 | Costs that agree with the bill | The scenario should show each month by day and by computer, say where each figure comes from, and correct it from the provider's own figures and invoices
- [ ] OT-P1-006 | Savings with evidence | The scenario should suggest a saving only with the readings behind it, compared with today's prices, and never for a computer marked not to
- [ ] OT-P1-007 | A receipt for every rental | The scenario should keep what each rental cost, the most it could have cost, who confirmed its end and where its files are
- [ ] OT-P1-008 | Needs you, and what happened | The scenario should list what needs the person now and what happened before, and send the chosen kinds to their phone
- [ ] OT-P1-009 | Servers for other Vrooli apps | The scenario should rent, renew and end servers for Deployment Manager and Scenario to Cloud on the same engine and count them in the month

### 🟢 P2 – Future / expansion

- [ ] OT-P2-001 | Rent for a task | Where a task needs a bigger computer, the scenario may rent one that ends when the task is done and its files are back, inside its "at most"
- [ ] OT-P2-002 | Park and bring back | The scenario may keep a computer's files as an image at the provider and bring it back later
- [ ] OT-P2-003 | Move to a smaller computer | The scenario may build a smaller copy, check it, switch over and end the old one, changing nothing if a step fails
- [ ] OT-P2-004 | Files kept after an end | The scenario may copy a rental's files home, check them, and keep them for 30 days
- [ ] OT-P2-005 | Agents ask first | Where a person has switched an agent on, the scenario may let it rent inside its Treasury allowance and ask that person for anything above it
- [ ] OT-P2-006 | Proven on real providers | The scenario may call a provider proven only after a real rental there started, ended on time with this computer off, and matched the bill

## 🧱 Tech Direction Snapshot

- Preferred stacks / frameworks: Go API with Connect-RPC and proto-first contracts; SQLite through `api-core/storage`; a Go command line whose verbs are declared in a manifest so Bridge can carry them; React, Vite and TypeScript with the panels in `packages/compute-ui`, which System Monitor uses too.
- Data + storage expectations: one SQLite database with a schema for each domain: rentals and their operations, resources and receipts; the monthly limit; accounts; costs; computers' preferences; activity; the watcher's numbered list. Provider keys are read from the credential authority when they are used, and are never stored here, in the environment or in arguments.
- Integration strategy: one owner for each fact. Bridge owns which computers exist, trust and live readings. System Monitor owns tasks. Treasury owns what agents may spend. The credential authority owns keys. Notification Hub delivers notices. Every change to a rental goes through one path, Review then Apply, and every provider call that creates or deletes goes through one engine.
- Non-goals / guardrails: will NOT own node identity, pairing or remote commands (`vrooli-bridge`); will NOT decide when a task starts (`system-monitor` and each computer's own queue); will NOT deploy apps (`scenario-to-cloud`, `deployment-manager`); will NOT own hostnames (`tunnel-manager`), subscriptions or wallets (`landing-page-business-suite`); will NOT delete anything found by searching, only what a rental created, by exact ID; will NOT put a provider key on a computer rented to run tasks; will NOT treat an unknown reading, price or stock as zero.

## 🤝 Dependencies & Launch Plan

- Required resources: none. State is SQLite and reach is outbound HTTPS.
- Scenario dependencies: `vrooli-bridge` (computers, readings, the way to the watcher; without it the list shows rentals only and says why). `system-monitor` (tasks; without it a computer's tasks are shown as not known). `landing-page-business-suite` (only for rentals paid with Vrooli credit). `treasury` (only for agents; without it agents cannot spend). `notification-hub` (phone notices; without it Activity still lists everything).
- External dependencies: DigitalOcean, Hetzner, Linode and Vultr for ordinary servers, and Shadeform for graphics (not yet tried); RunPod is refused until a container can be joined. Each cloud is one folder and one row in `api/internal/provider/catalog/catalog.go`; AWS, Google Cloud and Microsoft Azure are rows with no adapter yet, listed and refused. See [provider support](docs/reference/provider-support.md).
- Operational risks: a provider that is down at the end time keeps charging, so the end is retried and shown; a full key on a watcher is a risk where a provider has no smaller keys, so it is limited to a project that holds only our rentals; provider bills arrive late, so figures say "our count" until then; reselling terms differ by provider and are checked before anything is sold.
- Launch sequencing: ending for real and the monthly limit come first, because every other promise rests on them. Selling compute needs the operator's decision on supplier, price and terms, and nothing in the app offers it.

## 🎨 UX & Branding

- Look & feel: a normal app that opens on your computers, with photographs of the machines, one green, and its own dark green at night. The agreed screens are in `.vrooli/work/compute-manager-redesign/SCREENS.md`; tokens are in `DESIGN.md`.
- Accessibility: every state reads without colour. Full keyboard use, focus that moves into a panel and back, 44-pixel touch targets, charts that read by touch and arrow keys, and spoken changes.
- Voice & messaging: plain words, one for each thing: provider, end, park, limit. Every cost is shown before it happens. What isn't known is said. An old reading says when it was last seen.
- Branding hooks: the shared panels take System Monitor's colours there and Compute Manager's here.
