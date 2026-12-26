# API Endpoints: Compute Manager

What can be called, by whom, and what it promises. The list a program reads is
[`.vrooli/endpoints.json`](../../.vrooli/endpoints.json), written by `make endpoints`. The
messages are in `packages/proto/schemas/compute-manager/v1`.

Almost everything is Connect-RPC: a POST to
`/vrooli.compute_manager.v1.<domain>.<Service>/<Method>` with JSON or protobuf. The codes an
error can have are in [ERROR-HANDLING.md](../internal/ERROR-HANDLING.md#what-a-caller-gets).
Who counts as what is in [SECURITY.md](../internal/SECURITY.md#auth-and-authorization).

A request from a web page of another address is refused, unless it carries a proof of its
own in a header.

## System

### `GET /health`

Also at `/api/v1/health`. Anyone may ask. It answers 503 when the database can't be reached,
and says nothing about providers or other apps. In the CLI: `compute-manager status`.

### `GET /api/v1/capabilities/describe`

The apps this one depends on, whether each is running, and how to start it. "Available"
means that the app runs, never that a call to it works.

### `/api/v1/auth/`

The owner's sign-in and sign-out for these pages, served by `api-core`.

## Services

### `rental`: `RentalService`

Everything a person or an agent does with a rented computer. Every change takes two
calls. `ReviewChange` shows what it costs, the most it can cost and what happens,
and changes nothing. `ApplyChange` does exactly what that review showed, or refuses.

A rental for repeating tasks may name later rounds (`rent.rounds`), all this month.
The review lists each one with the most it can cost, and that money is held. Compute
Manager rents a new computer when each round is due, for that task only. It asks the
monthly limit again each time. A round that would cost more, comes over an hour late or
meets a computer that is still on is skipped, nothing is spent, and it is listed under
what needs you. `change_rounds` adds rounds or takes them back. Before the month ends a
notice asks whether to go on. Without a new yes nothing more is rented. An agent cannot
agree to rounds.

| Method | Purpose | Who |
|---|---|---|
| `ListOffers` | What can be rented for a need and a time, with the whole price | Anyone at home |
| `ReviewChange` | Cost, at most, consequences, the limit and a digest that lasts a few minutes | Anyone at this computer. At home, only for renting an offer, and without a digest |
| `ApplyChange` | Do what the digest names. The same key twice returns the first operation | A verified person. An agent inside its allowance |
| `GetOperation`, `ListOperations` | How a change goes, step by step. A lost reply is looked up by its key | Anyone at home |
| `CancelOperation` | Cancel a start whose time has not come. The provider never hears of it | A verified person |
| `AnswerRequest` | Approve or decline what an agent asked for. A no is final | A verified person |
| `ListEnded`, `GetReceipt` | What ended, what it cost and who confirmed each part gone | Anyone at home |
| `GetSpendCosts` | What an agent's applied changes really cost, by review digest. `final` once nothing charges any more. A person's own extension never counts for the agent | Anyone at home, about their own rentals. Treasury asks it |

The changes are rent, change the end, keep, end now, end after its tasks, stay,
park, bring back, move to a smaller one, delete a leftover and change later rounds.
A review with a `gate` cannot be applied, except that an agent may ask a person.
`gate_reason` says why in plain words.

Every reason also has a code: `gate_code` on a review, `reason_code` on an operation, on the
files of a receipt and on a rental that still charges, and `RefusalDetail` on a refused call.
Pages say it in the person's language from the code. A code they don't know shows the English
text, so a new reason needs no new page. `*_detail` is what the provider or another app said.

The consequences of a review also name the computer's tasks: which ones an end cuts
short (`task_ends`), where a planned one goes instead (`task_moves`), and which one waits
because no free place is known (`task_waits`). Parking keeps them: which ones stay
(`task_stays`), start over (`task_starts_over`) or could miss their time (`task_misses`), and which were planned on that computer itself and may run
twice (`task_may_repeat`). A rental for tasks says after how long it ends when it can't take them
(`ends_without_tasks`). Moving to a smaller computer takes them along, and one that
runs starts over there. When System Monitor doesn't answer, it says
that the tasks are not known (`tasks_unknown`).

A computer that never had System Monitor can hold no tasks. Parking then says so (`no_tasks`)
and has no `rest_tasks` step. The rental's own steps are asked first, then Bridge, then the
computer's own list of apps, because a person may have started it there by hand. No answer
counts as "it may have tasks": parking waits up to 30 minutes, and then the computer stays on. A website there is
not in any queue, so it goes offline and holds nothing up.

`ApplyChange` answers `Aborted` when the review no longer holds. Nothing was rented then,
because a key that was used before is looked up first.

`really_gone` on a receipt is true only when the provider confirmed every part gone
by its exact id. A `keep` or an empty end time is never assumed.

### `instance`: `InstanceService`

The part Deployment Manager and Scenario to Cloud use, on the same engine and under
the same monthly limit. An Instance here is a rental, and its id is the rental's.

| Method | Purpose |
|---|---|
| `AcquireInstance`, `GetAcquireReceipt` | Order a server for an approved deployment, under its own cap. Look a lost reply up by the same key |
| `EnrollInstance`, `GetEnrollmentReceipt` | Join that server to Bridge, once |
| `RequestRenewal`, `GetRenewalReceipt` | Ask for a later end, with a fresh quote. It is checked against the cap and the month |
| `DestroyInstance`, `GetDestroyReceipt` | End it, with its disks and addresses. The receipt says whether that is confirmed |
| `GetSpendReceipt` | The quote and the decision for the original key |
| `GetInstance`, `ListInstances` | Read one, or all of the caller's |
| `RequestInstance` | Ask for a local test machine. Cloud computers are rented through `RentalService` |
| `SnapshotInstance`, `ResetInstance` | For test machines whose provider supports it |

A receipt that is not confirmed means that charges may continue. Keep its key and
read it again. A new key would be a new request.

### `accounts`: `AccountsService`

Provider accounts, the monthly limit and what agents may spend. No call takes
or returns a key.

| Method | Purpose | Who |
|---|---|---|
| `ListAccounts` | Each provider, what is allowed there, the state of its key and its regions | Anyone at home |
| `CheckAccount` | Test the key with read-only calls and list what is in the account, with prices | Anyone at this computer. From elsewhere the operator |
| `ReviewDisconnect` | Name what keeps running and charging out of sight | Anyone at home |
| `GetLimit`, `ListAgentAllowances` | Read the limit and what agents may spend | Anyone at home |
| `Connect` | Allow looking, or looking and renting. Renting is a second, separate choice | The operator |
| `Disconnect` | Stop using a provider. Past costs stay, and coming back restores them | The operator |
| `SetRegion` | Not served yet: see [PROBLEMS.md](../internal/PROBLEMS.md) | Nobody |
| `SetLimit`, `SetAgentAllowance` | Change what may be spent | The operator |

"Anyone at home" is a request from this computer or from a device in its home network.
"Anyone at this computer" is only the first. From anywhere else it needs a proof. "The
operator" is the person who runs this installation, never an agent. All are explained in [SECURITY.md](../internal/SECURITY.md#auth-and-authorization).

`Connect` answers with the fields that still need a key. The person enters them
in Vrooli Onboarding, which stores them in the credential authority. Where a
provider has keys that can only read, looking and renting use different keys.
What a person allowed also binds a key that could do more.

### `costs`: `CostsService`

| Method | Purpose | Who |
|---|---|---|
| `GetMonth` | One month in the person's time zone: each day and computer, the likely total, and savings with their evidence | Anyone at home |
| `SetAgentsWait` | Not served yet: see [PROBLEMS.md](../internal/PROBLEMS.md) | Nobody |

Each amount says what it rests on: our own count of price times running time,
the provider's usage, or its bill. A later one takes the place of an earlier
one. Amounts in another currency are converted at the day's European Central
Bank rate and marked. Without a rate they stay apart.

### `computers`: `ComputersService`

| Method | Purpose | Who |
|---|---|---|
| `ListComputers`, `GetComputer` | Every computer: owned, rented and found, with its cost and what could not be read | Anyone at home |
| `UpdateComputer` | Its name, whether tasks may run there, whether to suggest changes | The operator |
| `SetUpComputer` | Let Bridge install what tasks or System Monitor need | The operator |
| `RemoveComputer` | Forget an owned computer once nothing is on it. It changes nothing there | The operator |

### `activity`: `ActivityService`

| Method | Purpose | Who |
|---|---|---|
| `ListActivity` | What needs a person, and what happened | Anyone at home |
| `GetNotices`, `SetNotices` | Which notices go to the phone, and why none do | Reading: anyone at home. Changing: the operator |

### `watch`: `WatchService`

| Method | Purpose | Who |
|---|---|---|
| `GetWatcher`, `ListCandidates` | What ends rentals while this computer is off, and which computers could | Anyone at home |
| `ChooseWatcher` | Put the watcher on a computer. An empty id removes it | The operator |

`WatchKeeperService.Exchange` is not served here. It is what the watcher itself answers,
through Bridge: the list goes in, and what it ended comes out.

### `meter`: `MeterService`

Only for rentals paid with Vrooli credit, and only for the signed-in person's own.

| Method | Purpose |
|---|---|
| `Usage` | Minutes used and settled |
| `Reservations` | Minutes held and settled |
| `Ceiling` | How many minutes are held now, and the most that may be |

It can't predict an invoice and doesn't know the balance. The business suite does.

### Provider invoices

Plain HTTP under `/api/v1/provider-invoices`, for the operator:

| Call | Purpose |
|---|---|
| `POST` | Take in one line of a provider's invoice and match it to a rental |
| `GET /{id}` | Read how far it got |
| `POST /{id}/post` | Post a line a person approved to the money ledger |

### Passed on to other apps

The pages call only this app. These calls go on to their owner with the caller's own proof.
`api/internal/app/signin.go` names each one.

| To | Calls | Who |
|---|---|---|
| Bridge | List pairing requests, issue a code, approve a computer | The operator |
| System Monitor | List and read tasks, kinds, estimates, places and trials | Anyone at this computer |
| System Monitor | Plan a task, change it, start a trial | Anyone at this computer, as long as no money is involved |

## What has no call

- **Forcing a comparison or an end.** The API does both by itself: see [the runbook](../operations/RUNBOOK.md#check-that-a-rental-really-ended). What it finds appears in `ComputersService` and `CostsService`, and nothing is deleted because it was found.
- **A stop or a pause.** A server that is switched off usually costs the same (OT-P0-012). Parking saves an image and ends the server.
- **Wallets, plans, trust, dispatch, web addresses and deployments.** [They have other owners](../concepts/DOMAINS.md#non-domains).

## Adding a new endpoint

1. Change the contract in `packages/proto/schemas/compute-manager/v1/<domain>`, and run `make -C packages/proto generate SCENARIO=compute-manager` from the repository root.
2. Put the behaviour in `api/internal/<domain>` and keep the handler thin.
3. Describe it in the handler's `Endpoints`, and say who may call it with the helpers in `api/internal/ownership`.
4. Give it a command in `cli/manifest.json`, or list it under `omitted` with the reason.
5. Run `make endpoints`, test what changed, and add a row here.

A new domain also gets its lines in `api/internal/modules/registry.go` and `api/internal/app`.

## Cross-references

- [CLI commands](cli-commands.md)
- [Configuration](configuration.md)
- [FLOWS.md](../concepts/FLOWS.md): what happens behind a call
- [DOMAINS.md](../concepts/DOMAINS.md): who owns what
