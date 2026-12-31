# Which Providers Compute Manager Can Connect To

The direct answer, then how each one is wired and where the model is data.

## The Answer

**It can connect to seven providers today, and it can rent from six of them** —
five cloud providers and one decentralized market. One table holds every
provider, one folder holds its adapter, and the API, the watcher, the pages and
the CLI all read the same table.

| Provider | Id | Can connect | Can rent | Adapter has run for real | Ends rentals itself |
|---|---|---|---|---|---|
| DigitalOcean | `digitalocean` | Yes | Yes | **Yes** | No, a watcher ends them |
| Hetzner | `hetzner` | Yes | Yes | **Yes** | No, a watcher ends them |
| Linode (Akamai) | `linode` | Yes | Yes | No, built from its published API | No, a watcher ends them |
| Vultr | `vultr` | Yes | Yes | No, built from its published API | No, a watcher ends them |
| Shadeform | `shadeform` | Yes | Yes | No, built from its published API | **Yes**, at a time or an amount |
| Akash Network | `akash` | Yes | Yes | No, built from its published API | No, a watcher ends them |
| RunPod | `runpod` | Yes | **No** | No, built from its documentation | No, a watcher ends them |
| AWS | `aws` | No | No | — | — |
| Google Cloud | `gcp` | No | No | — | — |
| Microsoft Azure | `azure` | No | No | — | — |

"Can rent" means a rental can be started and the computer can join. RunPod rents
containers that run one command and expose no service, so Bridge cannot join one
and a rental there is refused before the press. Akash also rents containers, but
its adapter runs an SSH server in the lease and exposes its port, so a lease can
be joined like any other rental.

**Nothing has been rented from a real provider yet.** DigitalOcean and Hetzner
are the two whose adapters have run against the live service; the others have
only ever run against a pretend provider that follows the published API. Every
claim about them is a claim about the documentation.

This machine is also a source of computers ("this computer"), which is not a
cloud provider and has no row in the table.

## How One Provider Is Wired

One row in [`api/internal/provider/catalog/catalog.go`](../../api/internal/provider/catalog/catalog.go)
is everything about a provider:

- its id and name, its API address, and the system a new server starts with;
- what it can do (monthly computers, graphics, containers, whether it can be
  joined, whether it is a lease, whether it ends rentals itself, whether it can
  issue a look-only key);
- the pages a person visits, and where each kind of leftover is deleted;
- the keys it can issue, with the scopes to tick;
- how it bills, with the page that says so;
- whether changes may reach it (`live` or `stub`), and what has not been tried;
- the one adapter that speaks its wire format.

A test proves the declared scope matches the adapter's behaviour, so a row
cannot claim something its adapter does not do.

Two projections read that table, and nothing else decides by a provider's name:

- [`api/internal/provider/rentable`](../../api/internal/provider/rentable/rentable.go)
  gives every program that holds a provider key the same adapters. The watcher
  has no database, so it reads this.
- [`api/internal/accounts/catalogue.go`](../../api/internal/accounts/catalogue.go)
  gives the API and the pages what a person sees.

The adapter folder holds only its own wire format: the paths, the field names,
the error codes and the page shape of that one provider. It shares everything
else:

- [`provider.Conn`](../../api/internal/provider/conn.go) is where to send
  calls, how to reach the network, how to read the key and what time it is.
- [`provider.ReadPages`](../../api/internal/provider/pages.go) reads every page
  of a list or fails, so a partial list never passes for the whole.
- [`provider.TagList`/`ParseTags`](../../api/internal/provider/tags.go) turn
  our labels into the flat names providers with tag lists accept.

The keys are declared once, per provider, in that same row, and a test proves
every one of them has a box to type it in
([`.vrooli/service.json`](../../.vrooli/service.json)).

## A Lease Is A Different Shape, And It Is Declared

Akash does not sell a machine the provider images. It sells a **lease on a
workload** this app provisions and sends: the adapter creates a deployment,
takes the cheapest open bid, creates the lease, sends the manifest, and reads
the service's public address and port from the provider's own gateway. The
result is an `Instance` reached at an address and port like any other rental, so
**nothing in the engine treats Akash specially**. The difference is declared and
the adapter does the rest:

- `Scope.Joinable` says whether Bridge can reach and join a rental here. It is
  its own declaration: renting containers does not by itself make a rental
  unjoinable. RunPod is `Containers: true, Joinable: false`; Akash is
  `Containers: true, Joinable: true`.
- `Scope.Lease` says a rental is a lease on a workload, not an imaged machine.
  A lease has no disk or address of its own to attach or leave behind, a closed
  lease leaves nothing behind, and its remote inventory carries no mark of ours,
  so it is attributed by the intent that made it and never by a listing.

The engine refuses a rental it cannot join (`provider.Unjoinable`), and the
shared proof suite runs the machine-shaped tests against exactly the providers
that sell machines, leaving a lease to its own proof. A new decentralized
provider is a row and an adapter, not a change to the engine.

## What Was Special-Cased, And What Is Now Data

The model was not always one table. What changed:

| Before | Now |
|---|---|
| Two tables keyed by provider id: the adapter rows and the account catalogue. A test kept them in step. | One table. Both consumers are projections of it, and a test proves they cannot drift. |
| The recommended provider was the string `"digitalocean"` in the CLI. | A row declares itself recommended, the API carries it, and the CLI connects what the app recommends. |
| The system a new server starts with was one shared name, and DigitalOcean translated it. | Each row names its own system, and the adapter declares the same one. |
| Which providers may change anything was hardcoded to "this computer only", and the catalogue's `Effects` was read by nothing. | Each row declares its own effect mode, and that declaration builds the gate for sources that are not a person's account. A provider a person connected is governed by what the person allowed. |
| Renting containers meant a rental could not be joined. | Whether a rental can be joined is its own declaration, so a decentralized container that exposes a service is joinable. |
| A rental was assumed to be an imaged machine with a provider-side mark. | A lease is a declared shape with no disk, no address and no mark, attributed by the intent that made it. |
| RunPod's mark went into environment variables through a map in its own folder. | Unchanged: that is inside the declared adapter. |
| Every adapter wrote its own pagination loop. | One reader, with each provider's own page shape declared beside its adapter. |

## Adding A Provider

1. One row in `catalog.go`: the id, name, scope, keys, billing, pages and the
   effect mode.
2. One adapter folder under `api/internal/provider/<id>` that speaks its wire
   format and declares the same scope.
3. Its keys in `.vrooli/service.json`, and a pretend provider in
   `api/internal/pretend/<id>.go` that follows the published API.

Nothing else changes. The API, the watcher, the pages and the CLI pick it up
from the row. A provider whose adapter is not written yet is added as a row
with no adapter: it is listed, it says what is missing, and it is refused until
one exists. AWS, Google Cloud and Microsoft Azure are rows like that today.

## What Each Key Can Do

| Provider | Look-only key | The watcher's key | Why |
|---|---|---|---|
| DigitalOcean | Yes, scoped | A key that can read and delete, not create | DigitalOcean issues keys by scope |
| Hetzner | Read permission | Read & Write, in a project holding only rentals | Hetzner has no smaller key |
| Linode | Read-only scopes | Read & Write Linodes | Linode has no delete-only key |
| Vultr | No smaller key | A second full key | Every Vultr key can do everything |
| Shadeform | No smaller key | None needed: it ends rentals itself | Every Shadeform key can do everything |
| Akash | Yes, a read-only key | A second wallet, holding only this manager's leases | Akash has no key that can only close a lease |
| RunPod | Read-only key | Restricted key that can read and write pods | RunPod has no delete-only key |

## Cross-references

- [provider-survey.md](provider-survey.md): what each provider's terms allow, and how it bills
- [ARCHITECTURE.md](../concepts/ARCHITECTURE.md), [INTEGRATIONS.md](../concepts/INTEGRATIONS.md)
- [PROBLEMS.md](../internal/PROBLEMS.md): what is unproven, and what is missing
