# Flows — Compute Manager


This document is the sequence contract: the order in which domains act, which
step is allowed to fail, and what must already be durable before the next step
runs. Ordering is the substance here. Most of this scenario's failure modes are
ordering mistakes rather than logic mistakes.

## Flow Inventory

| Flow | Trigger | Ends when | Owns targets |
|---|---|---|---|
| Change | A person, an agent or another app asks for something | The operation is done, refused or cancelled | `OT-P0-002`, `OT-P0-008`, `OT-P0-009` |
| End | The end time, a person, finished tasks, or a watcher | Every part is confirmed gone by exact id | `OT-P0-004`, `OT-P0-006`, `OT-P0-007` |
| Change the end | A person or a task needs more or less time | The new end counts | `OT-P0-010` |
| Later rounds | The time of a round a person agreed to | That round has its computer, or the reason it has none | `OT-P2-001` |
| Reconcile | A schedule | Findings are recorded. It changes nothing at a provider | `OT-P0-003` |

## Flow Details

### Change

Every change takes this path: rent, change the end, keep, end now, end after its
tasks, stay, park, bring back, move to a smaller one, delete a leftover, and
change later rounds.

```mermaid
sequenceDiagram
    participant W as Who asks
    participant CM as compute-manager
    participant L as limit
    participant P as provider
    participant B as vrooli-bridge

    W->>CM: ReviewChange
    CM->>P: price, stock and what it can do
    CM->>L: does it fit this month?
    CM-->>W: cost, at most, what happens, digest
    W->>CM: ApplyChange(digest, key)
    CM->>CM: look again: same price, same facts?
    rect rgb(240,240,240)
    CM->>L: does it still fit?
    CM->>CM: write operation, rental and promise
    end
    CM-->>W: operation
    CM->>P: create, with the rental's mark
    P-->>CM: server, disk, address
    CM->>B: join it once
```

**The record comes first.** The shaded part is one transaction, before the provider
hears of anything. A crash or a lost reply after it leaves a rental that is
`starting`. The engine then looks for its mark in the provider's list. It never
asks for a second server while the first may exist.

**The limit is checked twice.** Once to show it, and once inside the transaction
that promises the money. Two requests at once cannot both take the last room.

**An agent asks.** Above its allowance, or above "ask me above", the operation
waits for a person's answer. A no is final for that request. When Treasury does not
answer, agents are refused. The question is in the bell, on the first page, and on the
page of the computer it is about. A yes never costs more than the agent said: when the
price went up, only a cheaper choice or a no is left.
A question nobody answers closes itself, and says until when it can be answered.

**A provider's key.** The key is typed on its own page, never here. That page opens in
place of this one with the way back in `?from=compute-manager&back=`, and `account=` and `allow=` in it name
the account the person was at. What `?key=` says on return is only a hint: the account is
checked again, and that answer is what the person sees.

**Letting go of an own computer.** It is refused while an unfinished task is on it, planned
ones too, or while System Monitor can't say. The panel names them before the press. Only
what runs now may finish first.

**Credit is only for credit.** Where Vrooli credit pays, the minutes are held
before the provider is asked. On the person's own account nothing is held and the
business suite is not needed.

**Joining is separate.** A server that has not joined Bridge yet still costs money
and still ends on time.

### End

```mermaid
sequenceDiagram
    participant T as clock, person or tasks
    participant CM as compute-manager
    participant P as provider
    T->>CM: end it
    CM->>CM: files home first, if there is time
    CM->>P: end the server, then its disks and addresses
    CM->>P: does this exact id still exist?
    alt not found, for every part
        CM->>CM: ended, cost settled once
    else anything else
        CM->>CM: still charging: tell the person, try again each minute
    end
```

Only "not found" for the exact id counts as gone. A refused key, a key of another
account or a network error proves nothing. Until then the rental is `still_charging`
and its cost keeps growing on screen. It closes itself when the provider confirms.

The end time wins over a copy of its files. The receipt says which files were lost.

The review of an end or a park names the tasks. One that still runs is cut short. A planned
one goes to a free computer, if System Monitor knows one that is not about to go too, and
otherwise back to waiting. When System Monitor doesn't answer, the review says that the
tasks are not known.

While this computer is off, a watcher ends the rentals on its list. Without a
watcher they end only while this computer is on, and the review says so before a
person rents. See [the runbook](../operations/RUNBOOK.md#rentals-that-end-while-this-computer-is-off).

### Change the end

An earlier end counts at once. A later one counts once the watcher has confirmed
it. If the watcher stays quiet, the old end stays, because the watcher would end the
server then anyway. Without a watcher a later end counts at once.

No end at all needs an explicit "keep it on" from a person who saw the price. A
missing time is refused and never means forever.

### Later rounds

A repeating task rents a computer for each round. The person agrees to them in the
first review: the times, the kind of computer and the most each can cost. Compute
Manager keeps that yes as held operations and rents each round itself. System
Monitor only asks what became of a round and never gets the right to spend.

The money of every agreed round is promised to the limit from the start. Next month
needs a new yes.

### Reconcile

Runs on a schedule, once for each connected provider.

```mermaid
flowchart TD
    S[schedule] --> L[list servers, disks, addresses and images]
    L --> D[read our rentals]
    D --> C{compare}
    C -->|not ours| F[(provider_found)]
    C -->|live rental, server missing| X{ask for the exact id}
    X -->|not found| E[rental engine closes it]
    X -->|anything else| K[keep it as it is]
    F --> M[found computers and leftovers]
```

**It records and never deletes.** Rentals are read after the provider, so a
server rented meanwhile is not taken for someone else's. A list that leaves a
server out proves nothing. Only "not found" for its exact id does.

## State Machines

### Rental

```mermaid
stateDiagram-v2
    [*] --> held: agreed for later
    [*] --> starting: record written
    held --> starting: its time has come
    held --> never_started: cancelled
    starting --> on: the provider made it
    starting --> never_started: refused, or proved not to exist
    on --> leaving: ends after its tasks
    leaving --> on: stay
    on --> ending: end time or a person
    leaving --> ending: tasks done, files home
    on --> parking: park
    parking --> parked: image ready, server gone
    parked --> returning: bring back
    returning --> on
    ending --> ended: every part confirmed gone
    ending --> still_charging: the provider did not confirm
    still_charging --> ended: confirmed later
    ended --> [*]
    never_started --> [*]
```

### Credit hold

```mermaid
stateDiagram-v2
    [*] --> held: before the server is asked for
    held --> held: refreshed at half time, same hold
    held --> finalized: gone, minutes used charged once
    held --> released: it never started
    finalized --> [*]
    released --> [*]
```

## What Runs Unattended

`api/internal/app` runs every background job under one runner. A job that breaks
starts again, because a rental must still end when something next to it went wrong.

- **The rental engine** looks at every open rental each
  `COMPUTE_MANAGER_EXPIRY_INTERVAL`, and at once after a change. One slow provider
  does not hold back another rental's end.
- **The comparison with providers** holds no lock on the serving path and changes
  nothing at a provider. Ending on time does not depend on it.

Both can stop at any point and go on from the record.

## Deferred Flows

| Flow | Why not modelled | Trigger |
|---|---|---|
| Warm pooling | Reuse only pays once measured churn shows hourly rounding dominating the bill | Real usage data |
| Migration between providers | Moving to a smaller computer stays within one provider | A concrete need |
| Customer refund | Belongs to the business suite, not here | Never in this scenario |

## Cross-References

- [DOMAINS.md](DOMAINS.md) — the domains these flows sequence
- [DATA.md](DATA.md) — the rows each step writes
- [INTEGRATIONS.md](INTEGRATIONS.md) — the failure behaviour of each participant
- [ARCHITECTURE.md](ARCHITECTURE.md) — the shape these flows run inside
