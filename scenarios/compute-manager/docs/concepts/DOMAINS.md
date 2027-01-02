# Domains — Compute Manager


This document is the domain map: the bounded contexts this scenario owns, what
each one is responsible for, and which data it is the authority over. Read it
before adding a package, a table, or an API surface, so new work lands in the
domain that already owns the concept instead of creating a second owner for it.

> The `Source Paths` column names where each domain lives.

The load-bearing rule for this scenario: **it owns capacity and cost, and
nothing else.** Node trust, public exposure, deployment, subscriptions and
agent spend limits all have existing owners elsewhere in the fleet. When a
change here starts to look like one of those, it belongs in the other scenario.

## Domain Inventory

| Domain | Responsibility | Owns Data | Primary Archetype | Secondary Traits | Glossary | Source Paths |
|---|---|---|---|---|---|---|
| rental | The one owner of a rental: its record, its changes, its end and its receipt. Nothing else calls a provider's create or delete | `rentals`, `rental_resources`, `rental_operations`, `rental_reviews`, `rental_list`, `rental_joins`, `spend_quotes`, `spend_admissions`, `renewal_operations` | orchestration | mutation, crud | rental, review, operation, round, receipt | api/internal/rental, api/handlers/rental, api/handlers/instance, cli/domains/rental, cli/domains/instance |
| limit | The monthly limit: what is spent, what is promised and whether a change still fits | `spending_limit`, `spending_commitments` | service | validation | limit, promise | api/internal/limit, cli/domains/limit |
| provider | One interface to every provider, with optional parts, and each provider's billing facts | none | provider | infrastructure | provider, adapter, resource owner | api/internal/provider |
| meter | Holds and settles Vrooli credit at the business suite, for rentals that are paid with it | `reservations`, `usage_records` | service | mutation, validation | reservation, settlement | api/internal/meter, api/handlers/meter, cli/domains/meter |
| reconcile | Compares each connected provider account with our rentals and records what we did not rent. Matches provider invoices to rentals | `provider_found`, `provider_comparisons`, `invoice_reconciliation_receipts`, `invoice_confirmation_receipts` | reporting | aggregation, validation | found computer, leftover | api/internal/reconcile, api/handlers/invoice |
| accounts | Providers as data, what the person allowed at each, key checks and disconnecting | `provider_accounts`, `provider_setup_steps`, `provider_setup_prices` | service | validation, mutation | permission, key state | api/internal/accounts, api/handlers/accounts, cli/domains/accounts, cli/domains/limit |
| costs | What each day and computer cost, the likely total, and savings with evidence | `provider_charges`, `provider_charge_reads` | reporting | aggregation | basis, leftover, saving | api/internal/costs, api/handlers/costs, cli/domains/costs |
| computers | One list of every computer, what the person chose about each, and setting one up through Bridge | `computer_preferences`, `computer_ids`, `computer_idle`, `computer_hours`, `computer_setups` | aggregation | mutation | card, readings | api/internal/computers, api/handlers/computers, cli/domains/computers |
| activity | What needs a person, what happened, and notices about it | `activity_entries`, `activity_notice_settings`, `activity_notices_sent` | reporting | aggregation | needs you, notice | api/internal/activity, api/handlers/activity, cli/domains/activity |
| watch | The computer that ends rentals while this one is off: choosing it, its list, its keys and what it did | `watch_sender`, `watch_hosts`, `watch_keys`, `watch_results` | orchestration | validation | watcher, list | api/internal/watch, api/handlers/watch, api/cmd/watcher, cli/domains/watcher |
| integration | How this app talks to the other apps, each behind an interface of the domain that needs it. Copies of a rental's files | `rental_file_copies` | infrastructure | orchestration | copy | api/internal/integration |
| rates | One stored exchange rate for each currency and day | `exchange_rates` | service | infrastructure | reference rate | api/internal/rates |
| enroll | Checks Bridge's public key and writes the first boot that trusts it | none | service | validation | enrollment, first boot, locator | api/internal/enroll |
| health | Liveness and readiness for the scenario itself, and the capability descriptor surface | none | reporting | infrastructure | health, readiness | api/handlers/health, api/handlers/capabilities, api/internal/capabilities |

## Domain Details

### rental

One engine rents, changes and ends every computer, for a person, an agent or
another Vrooli app. `RentalService` and `InstanceService` are two ways in.

A rental is always in one state: `held`, `starting`, `on`, `leaving`, `ending`,
`still_charging`, `parking`, `parked`, `returning`, `never_started` or `ended`.
[FLOWS.md](FLOWS.md#rental) shows how they follow each other.

Every change is reviewed first. The review gets a digest, and Apply does exactly
what that digest names or refuses. Apply writes the operation, the rental and its
promise to the limit in one transaction, **before** the provider hears of it. A
server carries a mark made from the rental's id, so a lost reply is looked up and
never bought twice.

A rental owns only what its create request made. A disk or address that a person
attached later is theirs. It is never deleted with the rental, and the receipt names it.

Tasks stay with a computer that parks. They leave its queue before the image is saved, because
the image would bring the old queue back and could run one twice. What was running starts over
once the computer is back, and what was due meanwhile starts then. When its tasks can't be taken
off within half an hour, the computer isn't parked and stays on.

A computer that was rented only for tasks ends again when it can't take any ten minutes after it
joined, or when it can't join. The review says so first, the receipt says `cannot_take_tasks`, and
nothing is rented again by itself. It stays when a person kept it, when anything ever ran there,
and when nobody can say whether something did.

Kept files are brought back once. The receipt offers it again only when the new computer never
came on, ended before the files arrived, or lost them.

Who pays is a stored fact on each rental: the person's own account, or Vrooli
credit. It is never worked out from the provider's name.

The rental is deliberately **not** called a machine. `vrooli-bridge` owns Machine,
and one bridge Machine may point at the rental behind it.

Owns `OT-P0-002`, `OT-P0-006`, `OT-P0-007`, `OT-P0-009`, `OT-P0-010`, `OT-P1-007`,
`OT-P1-009` and `OT-P2-001` to `OT-P2-005`.

### limit

One gate for everything that costs money. It adds up what this month already
cost and what is promised: running rentals, kept ones to the end of the month,
later rounds, parked images and deployment servers. It runs in the same
transaction that records the change, so two requests at once cannot both take the
last room.

No limit set means no renting. Reaching the limit never ends what is on.
Deployment Manager's own cap on each order applies as well.

Owns `OT-P0-008`.

### provider

Every provider has four calls: create, describe, list and destroy. Everything
else is an optional part: its resources by exact id, saved images, stock and
prices, leftovers and what its key may do. Where a part is missing, the review
says so in plain words and does not offer the change.

There is no stop, and that is a decision. A server that is only switched off
costs the same at most providers. `COMPUTEM-P0-012` has a structural test that no
such call exists. Parking saves an image and then ends the server.

Each adapter also declares its provider's billing facts as data instead of
hiding them: rounding behaviour, minimum billable unit, whether a stopped
instance bills, and whether inbound traffic counts against the transfer
allowance. No code outside a provider's own folder names a provider.

Owns `OT-P0-001` and `OT-P0-012`.

### meter

Vrooli credit is held before the server is asked for, kept alive while it runs
and settled once it is gone. It counts the minutes used, up to the end time. A
refused hold means no call to the provider.

A rental on the person's own account never comes here and works without the
business suite.

This domain holds no wallet, no plan and no invoice. It stores the reservation
ids it needs to settle, and `COMPUTE_MANAGER_TENANT_CEILING_MINUTES` caps how
much one person may hold at once.

### reconcile

On a schedule it lists each connected provider account and compares it with our
rentals. A server we did not rent becomes a found computer. A disk, address or
image nothing uses becomes a leftover. A live rental whose server the provider
confirms gone is reported to the rental engine, which closes it.

It **records and never deletes.** Only the rental engine deletes, by the exact
id it created, so a mistake here cannot destroy a running machine. A failed
comparison keeps the last findings and says when they were good.

Owns `OT-P0-003`.

### accounts

One catalogue row describes each provider: its terms, regions, key fields and
console steps. That row is one declarative table
(`api/internal/provider/catalog/catalog.go`), projected for the API and the watcher, so nothing
else decides by a provider's name. An account starts at looking. Renting is a second, separate
permission, and it binds even when the key could do more. Disconnecting hides a
provider and stops using its key. Its past costs stay, and coming back restores
everything. While a rental there still has to end, disconnecting is refused and
the refusal names it and its end time.

Owns `OT-P1-004`.

### computers

One list of every computer, owned and rented. Bridge says which exist and how
they are now; rentals come from `rental`, money from `costs`. This computer has
its own card under the id `this`, also when no Bridge record stands for it.
A rented computer that has joined Bridge is one card, not two. Readings are
Bridge's four basics and its last hour; when Bridge does not answer, the card
stays and says why nothing is known.

Owns `OT-P1-001`, `OT-P1-002` and `OT-P1-003`.

### activity

Reads what needs a person from the domains that know it, so nothing is reported that is
already settled. What happened is written down once. Each fact becomes at most one notice.

Owns `OT-P1-008`.

### watch

Sends the numbered list of rentals to the chosen computer through Bridge, and takes in what
that computer ended. A later end counts only once it has confirmed the list. An old watcher
stays on record until its program and keys are gone, because until then it can still end a
rental.

Owns `OT-P0-004` and `OT-P0-005`.

### costs

Counts price times running time for each day in the person's time zone, then
puts the provider's usage and later its bill in its place. It advises only with
evidence, leaves out computers marked "never suggest" and never advises on
deployment servers. A leftover counts as unused for its whole price since it was
last in use. A computer needs hourly readings before any of it does.

Owns `OT-P1-005` and `OT-P1-006`.

### enroll

Checks Bridge's public key against its fingerprint and writes the first boot that
trusts it, before a server is asked for. The rental engine joins the server to
Bridge once and looks a lost reply up. Bridge owns first touch, SSH and trust. See
[the integration](INTEGRATIONS.md#vrooli-bridge).

Nothing in the server ends the rental. A server that switches itself off still
costs the same, and it must never hold a provider key.

### health

Liveness, readiness and the capability descriptor surface.

Generated by the template and kept deliberately. It is listed here because a
domain map that omits code which exists on day one is incomplete rather than
aspirational.

Owns no operational target.

## Shared Concepts

**Rental.** A server this scenario created and must end, with everything its
create request made. Other apps read it as an Instance. Distinct from a bridge
Machine.

**Operation.** One change to a rental, with its steps. Written before the provider
is called, under the caller's key, so a second send returns the first result.

**Promise.** Money the limit keeps free for something agreed to but not yet spent.

**Round.** A later run of a repeating task, agreed to in one review and rented when
its time comes.

**Reservation.** A hold on Vrooli credit. The business suite keeps it, and this
scenario stores its id.

**Found computer.** A server in a connected provider account that this scenario
did not rent. It is shown with its price and is never changed.

**Leftover.** A disk, address or image that nothing uses and that still costs
money.

**Billing facts.** The per-provider constants an adapter declares: rounding,
minimum billable unit, stopped-instance behaviour, and inbound traffic
treatment. Product decisions depend on these, so they are data rather than
assumptions buried in an adapter.

### Agents and money

Treasury keeps what each agent may spend and what it spent; Compute Manager
keeps no second book. An agent is its launch profile. A rental the agent asks
for is counted at Treasury with the agent's own proof, or waits as a request:
the person answers on this app (their password sign-in is passed to Treasury) or
on Treasury's notice, after which the agent sends the same request again and it
goes through once, for no more than was asked. The monthly limit still applies.
Treasury away means agents cannot spend; people still can. Ending its own
computer costs nothing and needs no allowance.

`go test -tags journey -count=1 -run Journey ./internal/rental` runs this
against a real Treasury in a scratch home.

## Deferred Domains

| Domain | Why deferred | Trigger to build |
|---|---|---|
| pooling | Warm instance reuse only pays for itself once measured churn shows provider hour rounding dominating the bill | Real usage data showing short-lived instances are a material cost |
| tenancy | Isolation between paying customers is a larger surface than a single-operator fleet needs | The operator decides to sell compute |
| placement | Choosing a region or provider by cost or latency needs real measurements. Offers are sorted by price today | Cost data has accumulated |
| image | Building and pinning custom machine images would speed boot but adds a build pipeline | First-boot configuration proves too slow or too fragile in practice |

### Pooling

Warm instance reuse, left out on purpose.

Most providers round a partial hour up to a full one, so an instance created and
destroyed inside forty minutes still costs an hour. Reusing a warm instance
instead of creating a new one turns that rounding waste back into capacity. It
is worth building only once real usage data shows short-lived instances are a
material share of the bill, because a pool that nobody fills is a second
lifecycle to maintain for no saving.

It would live in the `rental` domain, because a pooled server is still a rental.

## Non-Domains

Things that look like they might belong here and do not.

- **Node identity, pairing, scopes and dispatch.** Owned by `vrooli-bridge`. An
  instance becoming a trusted node is a bridge concern that this scenario
  triggers, not one it performs.
- **SSH, first touch and bootstrap.** Owned by `vrooli-bridge`. This scenario
  never opens a shell on anything.
- **Public hostnames, DNS and ingress.** Owned by `tunnel-manager`.
- **Deploying scenarios onto a machine.** Owned by `scenario-to-cloud` and
  `deployment-manager`. This scenario delivers a node, not a running workload.
- **Subscriptions, entitlements, wallets and invoices.** Owned by
  `landing-page-business-suite`. This scenario reserves and settles against it.
- **Bounding what an agent may spend.** Owned by `treasury`.
- **The sellable definition.** Owned by `offer-desk`.

## Cross-References

- [ARCHITECTURE.md](ARCHITECTURE.md) — the scenario shape these domains sit in
- [FLOWS.md](FLOWS.md) — how the domains sequence during a provisioning run
- [DATA.md](DATA.md) — the tables each domain owns
- [INTEGRATIONS.md](INTEGRATIONS.md) — the scenarios these domains delegate to
- [../internal/SEAMS.md](../internal/SEAMS.md) — the substitution boundaries
