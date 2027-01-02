# Integrations: Compute Manager

What this app needs from others, and what happens when one doesn't answer. The other half
is `dependencies` in [`.vrooli/service.json`](../../.vrooli/service.json). Change both
together. Only Bridge is required and started with this app. It waits for no other.

## Dependency Inventory

| App | What for | Without it |
|---|---|---|
| `vrooli-bridge` | Which computers exist, their readings, joining, files on their way, the way to the watcher | The list shows rentals and says why the rest is missing. A cloud rental needs Bridge's key before it starts. What is rented already still ends on time |
| `system-monitor` | Tasks: what runs where, whether files are home, where a planned task can go | Tasks are shown as not known, and only the end time counts |
| `landing-page-business-suite` | Holding and settling Vrooli credit | Only rentals paid with credit are refused. A person's own account doesn't need it |
| `treasury` | What an agent may spend | Agents can't spend. People can |
| `scenario-authenticator` | The owner's sign-in | Looking at this computer works. Money doesn't, except from the packaged app or through the owner's Cloudflare Access |
| `vrooli-onboarding` | The page where a provider's key is typed | Keys that are stored already keep working |
| `data-backup-manager` | Keeping the files of an ended rental | No copy can be kept, and the review says so |
| `notification-hub` | Notices and questions on the phone | Activity still lists everything, and the notice settings say why nothing is sent |
| `money-ledger` | Expenses from approved invoice lines | Lines wait. The rest works |
| `offer-desk` | What is sold | Nothing. No code here calls it |
| Providers | Renting, prices, bills | See [the providers](#the-providers) |

Four apps call this one: `deployment-manager` and `scenario-to-cloud` for
[their servers](../reference/api-endpoints.md#instance-instanceservice), `system-monitor` for computers,
offers and renting for tasks, and `device-control` for its verification worker.

## Vrooli Resources

None. The database is one SQLite file, and everything else is reached over HTTP.

## Scenario Dependencies

### vrooli-bridge

Bridge owns which computers exist, trust, and every call to another computer. This app has
no SSH code and stores only a pointer to Bridge's record.

- **Before a rental:** it reads Bridge's public key and checks it against its fingerprint. The key goes into the server's first start. Without it nothing is rented.
- **After:** it asks Bridge once to join the server. A server that did not join still costs money and still ends on time. A lost answer is looked up and not repeated.
- **Joining gives full control at once.** Compute Manager changes no permission on any computer. A limit there exists only where a person set one.
- **The watcher:** Bridge installs it, delivers its keys sealed into that computer's credential store, and carries the list and the answer. No port opens on either side. While Bridge is away the watcher keeps its last list and still ends those rentals. See [the runbook](../operations/RUNBOOK.md#rentals-that-end-while-this-computer-is-off).
- **An ended rental** stays on Bridge's list. Its [record there](../operations/RUNBOOK.md#release-an-owned-instance) is retired separately.

Bridge must be on this computer or behind HTTPS, and redirects are refused.

### system-monitor

System Monitor owns every task. The engine asks it four things: whether tasks are done,
whether their files are home, where a planned task goes when its computer ends, and to take the
tasks out of a computer's queue before it parks (`RestTasks`). For a new place it names the computer that is about to go (`leaving_computer_id`), so that
one is never the answer. Only a free place is named. Without one the review says that the
task goes back to waiting.

System Monitor's own small part runs on each rental. A rented computer has nothing to build it
with, so Bridge sends it finished while the computer joins (its `rental` preset), and a step of
the rental starts it (`computers.Courier`). A failed start is named and tried again. Where a
person limited what may run there, it isn't started. A rental for a task is refused before the
press unless the rented computer has the same system and processor as this one and the Bridge
running now says, by a dry run, that it can send the package. A person can still rent such a
computer for themselves. A package that fails to arrive is asked for again, by itself (Bridge's
`rental-apps` preset), a minute apart, for 7 minutes after the computer joined. If it still does
not arrive, a computer rented only for tasks ends about 10 minutes after it joined and the task
waits again; a person's own stays, without System Monitor.

An answer that can't be had is "not known". The review says so, nothing ends for tasks, and
the end time still counts.

The pages plan tasks through this app. Who may do that is in
[SECURITY.md](../internal/SECURITY.md#auth-and-authorization).

### landing-page-business-suite

Only for rentals marked as paid with Vrooli credit. The minutes are held before the provider
is asked, refreshed under the same reservation while the server runs, and settled once when it
is gone. A server that never came releases them. See
[credit hold](FLOWS.md#credit-hold).

A 402 means "not enough credit" and is a refusal. Any other failure is a fault, and the
rental is refused too.

### treasury

Every spend of an agent carries that agent's own proof, never this app's. Treasury allows it,
asks a person, or refuses. When it doesn't answer, agents are refused and people are not
affected. Later it asks `GetSpendCosts` what those changes really cost, and gives back to the
allowance what wasn't spent. See [agents and money](DOMAINS.md#agents-and-money).

### offer-desk

Its catalogue may one day sell compute minutes. No code here calls it. An edge in its
catalogue is wrong: see [PROBLEMS.md](../internal/PROBLEMS.md).

## The Providers

| Provider | Rents | Ends a rental by itself |
|---|---|---|
| DigitalOcean, Hetzner | Servers | No. A watcher needs a key of its own |
| Linode (Akamai), Vultr | Servers | No. A watcher needs a key of its own |
| RunPod | Nothing yet: its graphics computers are containers, which can't join | No. A watcher needs a key of its own |
| Shadeform | Graphics computers of several clouds | Yes, at the time it was given |
| This computer (`local-qemu`) | Small test machines, for free | No |

Each cloud is one folder in `api/internal/provider`, and one row in
`api/internal/provider/catalog/catalog.go` with its keys, regions, billing facts and
what it can do. The API and the watcher each read that one table, so nothing else decides by a
provider's name. AWS, Google Cloud and Microsoft Azure have a row and no adapter yet: they are
listed and refused. What a provider can't do, the review says and doesn't offer. See
[provider support](../reference/provider-support.md).

Only DigitalOcean's and Hetzner's adapters have run against the live service, and none has been
tried with a real rental. Whether a provider allows selling its servers on is a separate
question: see the [provider survey](../reference/provider-survey.md).

Provider keys are read from the credential authority when they are used:
[SECURITY.md](../internal/SECURITY.md#secrets).

## Failure Modes

| What fails | What happens |
|---|---|
| The answer to a create is lost | The record was written first. The engine looks for the server by its mark for 15 minutes and never asks for a second one |
| A provider is down at the end time | The rental is "still charging", its cost keeps counting, and the end is tried every minute |
| A provider refuses the key | It proves nothing about a server. Accounts says so, and the rental stays open |
| A provider's list breaks off | The comparison fails. The last findings stay, with the time they were good |
| Bridge is down before a rental | Nothing is rented |
| Bridge is down after a rental | The server waits to join, costs money and ends on time |
| The watcher is silent | A later end does not count until it answers. A shorter one counts at once |
| System Monitor is silent | Tasks are "not known", and the end time counts |
| Credit can't be held | A rental on credit is refused. Others are not affected |
| Treasury is silent | Agents are refused |
| The day's exchange rate is missing | A price in another currency can't be checked against the limit, so that change is refused |
| A bill differs from our count | The bill takes the place of our count. It never decides whether something may be rented |

## Cross-References

- [DOMAINS.md](DOMAINS.md): which part of this app owns each connection
- [FLOWS.md](FLOWS.md): the order these calls happen in
- [ERROR-HANDLING.md](../internal/ERROR-HANDLING.md): what a person is told
- [configuration](../reference/configuration.md): addresses and keys
