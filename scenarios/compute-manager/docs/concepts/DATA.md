# Data — Compute Manager


This document is the data contract: what this scenario stores, which domain is
the authority over each table, what it deliberately does not store, and how the
data is expected to age. Read it before adding a table or a column, so a fact
gets exactly one owner.

> Each domain declares its tables in its own `schema.sql`, and
> `api/internal/modules/registry.go` applies them at startup.

## Storage Overview

One scenario-owned SQLite database, reached through `api-core/storage` and
resolved from the scenario's own data directory. No external database, no cache,
no object store, and no local service of any kind.

The volumes here are small by construction. A single-operator fleet holds tens
of rentals, and even a modest resale product holds thousands rather than
millions. The design constraint is not throughput; it is that **every row that
represents money must be durable and attributable**, because a server this
database forgets goes on charging.

## Data Ownership

| Table | Owning domain | Authority for |
|---|---|---|
| `rentals` | rental | Every computer rented: who for, who pays, its state, its end time and what it cost |
| `rental_resources` | rental | The server, disks and addresses each rental was given, by exact id, and when each was confirmed gone |
| `rental_operations` | rental | Every change asked for, with its steps. Also each later round a person agreed to |
| `rental_reviews` | rental | What was shown, so that Apply does exactly that |
| `rental_list` | rental | The number of the list a watcher holds |
| `rental_joins` | rental | Joining each server to Bridge, once |
| `spending_limit`, `spending_commitments` | limit | The monthly limit, and the money promised against it |
| `spend_quotes`, `spend_admissions`, `renewal_operations` | rental | The price another app's order was approved at, its cap, and its requests for a later end |
| `reservations`, `usage_records` | meter | Holds on Vrooli credit, and the minutes settled |
| `provider_found`, `provider_comparisons` | reconcile | What a provider account holds that we did not rent, and how the last comparison went |
| `provider_accounts`, `provider_setup_steps`, `provider_setup_prices` | accounts | What the person allowed at each provider, its onboarding steps and the prices orders are checked against |
| `provider_charges`, `provider_charge_reads` | costs | What providers say each resource cost |
| `invoice_reconciliation_receipts`, `invoice_confirmation_receipts` | reconcile | Each line of a provider's invoice, and the person's answer to it |
| `computer_preferences`, `computer_ids`, `computer_idle`, `computer_hours`, `computer_setups` | computers | What a person chose about each computer, its one id, what each watched hour showed, and what is being installed |
| `activity_entries`, `activity_notice_settings`, `activity_notices_sent` | activity | What happened, which notices a person wants, and which facts were told |
| `watch_sender`, `watch_hosts`, `watch_keys`, `watch_results` | watch | Which computers hold a list or a key, and what they ended |
| `rental_file_copies` | integration | How far each copy of a rental's files got |
| `exchange_rates` | rates | One reference rate for each currency and day. A stored day never changes |
| `instances`, `instance_intents`, `managed_acquisitions`, `managed_enrollments`, `release_operations`, `enrollment_queue`, `adopted_vps_instances` | rental | Records from before `rentals`. Read once and never written |

Two ownership rules follow from the fleet boundary:

- **Bridge owns node trust.** This database stores a bridge machine identifier
  as a pointer and nothing else. No node key, no pairing state, no scope list is
  copied here. A join by pointer survives a rename; a join by name does not.
- **The business suite owns wallets and plans.** This database stores
  reservation ids and minutes. It stores no balance, no plan and no card.

## Schema Map

### `rentals`

| Column | Notes |
|---|---|
| `id` | Part of the mark the server carries at its provider, so a lost reply can be matched |
| `request_key` | Unique. A second send returns the first rental |
| `owner`, `purpose` | Whose it is, and whether a person, a deployment or another service looks after it |
| `payer` | Own account or Vrooli credit. Stored, never worked out from the provider |
| `state` | See [the states](FLOWS.md#rental) |
| `server_id`, `region`, `size`, `image`, `address` | What the provider made |
| `bridge_machine_id` | A pointer to Bridge's record |
| `starts_at`, `started_at`, `ends_at`, `ended_at` | `ends_at` is the latest it may run |
| `kept` | True only when a person chose "keep it on" after seeing the price. `ends_at` may be empty only then |
| `detail_json` | The rest of its facts, such as the price it was rented at |
| `version` | Two writers cannot both change the same version |

A row is written before the provider is asked. A create without an answer stays
`starting` until the provider's own list shows whether the server exists.

### `rental_resources`

One row for each server, disk, address and image the create request made. An empty
"gone" time means it may still cost money. Only the provider's "not found" for
that exact id fills it. A refused key or a network error does not.

### `rental_operations`

One row for each change, under the caller's key. A later round of a repeating task
is a row that is held until its time, with its money already promised. It turns
into a rental in one transaction, so it is rented at most once.

### `spending_commitments`

One row for each thing that will cost money. The limit adds them up for the
current month in this installation's time zone.

### `reservations`

| Column | Notes |
|---|---|
| `id` | The business suite's id for the hold |
| `instance_id` | The rental |
| `intent_id` | The key the hold was asked for under. Asking again returns the same hold |
| `state` | `held`, `finalized` or `released` |
| `expires_at` | The business suite's own deadline. Empty for old holds that never had one |
| `quantity` | Whole minutes held, rounded up |

A hold lasts a day and is refreshed at half time, without holding twice. A refresh
never buys more time. After the server is confirmed gone, the minutes used are
charged once. A retry after a lost reply asks for the same amount.

### `provider_found`

| Column | Notes |
|---|---|
| `provider_id`, `kind`, `resource_id` | The key. `kind` is `server`, `disk`, `address` or `image` |
| `monthly_currency`, `monthly_micros` | An empty currency means the price is not known |
| `rental_id` | The ended rental it came with, when that is known |
| `first_seen_at`, `last_seen_at` | |
| `gone_at` | Set once the provider answers "not found" for this exact id. Missing from a list is not enough |

A row is only a record. Nothing is deleted because it is listed here.

## Migrations And Compatibility

`rentals` is filled once from the older `instances` records at startup. The old
rows stay as they were. An old record that cannot be read stops the start, so that
no running server is forgotten.

- `request_key` and an operation's key are never reusable. Deployment Manager
  finds its orders by them.
- Provider ids are opaque. No code takes one apart.

## Import / Export

There is no bulk import, and there should not be one. A rental that did not come
from this scenario asking a provider is one nobody is responsible for ending.

There is no export of its own. `compute-manager rental receipt` and
`compute-manager costs month` give everything about a rental or a month as JSON with
`--json`, and neither holds a key.

## Retention And Deletion

| Data | Retention |
|---|---|
| `rentals` and `rental_resources` (ended) | Retained. They are the receipt |
| `rental_operations` | Retained with their rental |
| `rental_reviews` | Removed once they have expired |
| `computer_hours` | 40 days |
| What a person chose about a computer | Removed with the computer |
| `activity_entries` | Retained |
| `provider_found` (gone) | Retained, because past costs name it |
| `provider_charges`, `exchange_rates` | Retained. A past month must keep its total |
| `reservations` (settled) | Retained, as the settlement evidence |

The lesson taken from elsewhere in the fleet is that an append-only evidence
table with no retention policy becomes half the database. The rest here grows with
the number of rentals, which is small, and the budget in the service manifest
is the tripwire.

Deleting a rental's row is not supported. A rental that should not have existed is recorded as such, because deleting the evidence of a
charge does not undo the charge.

## Privacy Notes

- **No credential is ever written here.** Provider API tokens resolve through
  the credential authority at call time and never reach this database, the
  process environment, or a command line.
- **No payment data is ever written here.** Card details, balances and invoices
  belong to the business suite.
- Tenant identity is stored as a reference, resolved server-side from the
  authenticated caller, and never read from a request body.
- Instance addresses are operational data rather than personal data, but they
  are still real network locations and are excluded from any shared diagnostic
  bundle by default.

## Cross-References

- [DOMAINS.md](DOMAINS.md) — which domain owns each table
- [ARCHITECTURE.md](ARCHITECTURE.md) — where storage sits in the scenario shape
- [FLOWS.md](FLOWS.md) — the order these rows are written in
- [INTEGRATIONS.md](INTEGRATIONS.md) — the data deliberately owned elsewhere
