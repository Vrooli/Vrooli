# Problems: Compute Manager

What is wrong or unproven and stays so for now. A failing test gets fixed instead, a wish
belongs in [PRD.md](../../PRD.md), a choice in [DECISIONS.md](DECISIONS.md), and trouble with
tools in [troubleshooting](../guides/troubleshooting.md). An entry goes when its last line is done.

## Entries

### Nothing has been rented from a real provider

Everything is tested against pretend providers that follow the documentation. The live
services may answer differently, and no real bill has been compared with our count.
Only DigitalOcean's and Hetzner's adapters have run against the live service; Linode,
Vultr, RunPod, Shadeform and Akash have only ever run against a pretend provider.
**Until then** no provider counts as proven (OT-P2-006).
**Needs:** a connected account, and the operator's yes to spend.

### Akash cannot be rented for real yet

The adapter speaks Akash's published market, lease and manifest API and is proved against a
pretend provider end to end, but a real lease needs two things this app does not yet have:
a **funded wallet** (a lease is paid from an escrow in the chain's own token) and a
**transaction signer** (creating a deployment, a lease and a manifest are signed chain
transactions, not REST calls). Both are the operator's to provide; nothing here spends.
The price is also quoted per block in `uakt`, so the spend gate needs a rate from `uakt`
to the person's currency before it can admit a lease. Until a rate source is connected,
an Akash offer shows its own token price and the gate says the day's rate is not known.
**Until then** the row is listed, explained and refused like the other unproven providers.
**Needs:** a funded Akash wallet the operator creates, a signer that signs the four chain
messages, and an `uakt`-to-currency rate. Then one real lease, ended on time.

### A lease carries no mark of ours at the provider

A rented machine carries a label this app writes, so the watcher can find it again by that
label even if the local record is lost. An Akash lease carries none: the chain has no place
for one. So a lease is found by the **intent that made it** — the adapter chooses the
deployment sequence from the intent, so a create whose reply was lost is read back rather
than made twice — and never by listing the account. The cost: if this app's database is lost
while a lease runs, the lease can no longer be attributed to the intent and only a person
closing it on the Akash Console ends it. `provider.LeaseHost` declares this shape, and the
shared proof suite skips a lease from the tests that assume a provider-side mark.
**Needs:** nothing yet; it is a property of a chain with no labels. Recorded so a future
provider with the same shape is a row and an adapter, not a surprise.

### The three biggest clouds are listed and cannot be connected

AWS, Google Cloud and Microsoft Azure have a row in the catalogue with their scope,
billing shape and the page a person would visit. They have no adapter, so they are
listed and refused. The reason is in the row: each needs a credential this app's key
store does not carry as one value (an access key and a secret, a service-account
file, a client id with a secret and a tenant).
**Needs:** a key store that can hold a small structured credential, and then one
adapter each.

### A task we lost track of counts as over

When a queue loses its hold on a task, nobody sees how the task ends. System Monitor then
reports it as failed with the kind `computer_lost`. Here it counts as finished, so nothing
waits for it forever, but its command may still be running. Parking or ending a rented
computer then could cut that work off. This was read in the code, not tried.
Every queue can lose a task when it crashes. The queue of 24 December loses each task that
takes more than about 30 seconds.
**Until then** nothing is rented.
**Needs:** the current queue installed here, and on every computer that is rented.

### Steps that the rehearsal leaves out

It prints them as "left out: …":

- An agent asks and a person answers. It needs an approved identity from Agent Manager, and Treasury.
- Files are copied home before the end. It needs Data Backup Manager in the box.
- The page for the watcher's own key: `watch.v1.ProviderKey` carries no address for it.
- The suggestion of a smaller computer, which needs days of readings.
- An owned computer that joins on its page.

A task between two rented computers is not in it either, because no System Monitor answers
on a pretend server.
**Until then** each has tests of its own in the app that does it.
**Needs:** those programs in the box, and a System Monitor on the pretend servers.

### This computer is only known through the page servers

A page server that passes calls on without naming its caller makes the network look like this
computer. Then anyone in the network can look, and plan a task that costs nothing. Money is
not reachable that way. See [SECURITY.md](SECURITY.md#what-at-this-computer-is-worth).
**Until then** every app that embeds others must run the current page server.
**Needs:** all of them restarted with it.

### Background work uses the owner's whole sign-in

Joining a rental, starting System Monitor there, copying its files and giving the watcher its
program and keys happen after the press, some of it minutes later. Then no request of the person
is left to pass on, so `Host.Owner` in `api/internal/app/host.go` takes their sign-in session from
this computer. Bridge can't tell that from the person asking for anything else. Only this app's own
code keeps it narrow: one record per computer, one request ID and fixed arguments.

While their request is there, their own proof goes to Bridge instead. That covers planning a copy in
a review, listing the computers that could keep watch, and handing the watcher the new list. Bridge
can't read a sign-in through the tunnel, so for those the session is still used.
**Until then** nothing else may use it. A rented computer gets no System Monitor this way.
**Needs:** the app's own identity with narrow scopes at Bridge for reading and for folders, and a
grant for each change, given at the press: one yes for a rental until its end, bound to operation
and target.
Never the scope `vrooli-bridge:dispatch`, which allows any command on any computer ([AUTHORIZATION.md](../../../../docs/concepts/AUTHORIZATION.md)). Sending an app to a
rental becomes one change in the app library, which waits there until the computer has joined.
Then the session is no longer read here.

### Files are lost when both this computer and the watcher can't take them

When a rental ends while this computer is off, its files go to the computer that keeps watch.
Without one, or when it has no room, they are lost. The provider's own storage could take
them, but nothing puts them there: `Files.Storage` in `api/internal/integration/files.go` is
never set.
**Until then** the review of every rental says that they would be lost, and the page doesn't
mention the provider's storage.
**Needs:** storage at each provider, with its price and its own end.

### A leftover disk can't be deleted here

Its files can't be copied first, because a disk has to be attached to a server for that. So
the page shows what it costs and the way to the provider's own page. Leftover addresses and
images of our own rentals can be deleted here.
**Needs:** a small server that attaches the disk, copies it and ends, inside the monthly limit.

### Agents' tasks don't wait for a computer you own

The plan was that an agent that wants to rent for a task waits up to 12 hours for an owned
computer to be free. Agents can't rent for a task yet, so there is nothing to wait and the
page doesn't offer it. `SetAgentsWait` refuses.
**Needs:** agents allowed to rent for a task. Then a clear no with the time when an owned
computer is expected to be free, and "start it now" for the person.

### Nobody can choose where new rentals run

Offers come cheapest first, from every place a provider has. A choice for each account was
stored and followed by nothing, so it is gone, and `SetRegion` refuses.
**Needs:** offers in the chosen place come first, a way back to "anywhere", and System Monitor
no longer takes the first offer for the cheapest (`rank` in its `api/internal/tasks/places.go`).

### Every rental starts with the provider's own system

Each provider's row names the system a new server starts with, and its adapter
declares the same one, so a rental asks each provider for the name that provider
uses. **Shadeform names none**, so a rental there asks for the shared
`ubuntu-24.04`, which Shadeform may refuse or read as another system. This was
not tried.
**Needs:** the system Shadeform itself calls Ubuntu 24.04.

### RunPod cannot be rented from

A RunPod computer is a container. Nothing in it runs services, and Bridge installs one on what it
joins, so renting there is refused before the press. This comes from reading the code; no RunPod
computer was tried.
**Needs:** a way for Bridge to keep its agent running in a container.

### Syncing requirements drops two fields

A comprehensive Test Genie run writes `requirements/` again without `out_of_band` and
`delivery_scope`, because its writer doesn't know them
(`scenarios/test-genie/api/internal/requirements`). The first marks proof that the run can't
make itself, such as the rehearsal.
**Until then** put `out_of_band` back after a sync. No sync has run on these entries yet, so
`requirements validate` warns that the evidence is stale.
**Needs:** the writer keeps fields it doesn't know.

### An old offer still says that Bridge delivers compute minutes

In Offer Desk's catalogue an `unlocks` edge runs from `vrooli-bridge` to the compute minutes
stream, beside the right one from Compute Manager. It reports a missing meter.
**Until then** nothing is sold, so nobody meets it.
**Needs:** the operator removes that edge. Agents can't.

### Plan offers are named in English when the plan is opened from here

Compute Manager passes the plan's questions on to System Monitor through the shared relay
(`packages/api-core/authn/relay.go`), which drops the reader's language. So the offers in that
plan are named in English. Offers on Compute Manager's own pages, and a plan opened in System
Monitor, are in the reader's language.
**Needs:** the patch in `.vrooli/work/compute-manager-redesign/after-install/relay-language/`.

### Who is at home is written down twice

`api/internal/ownership/home.go` is a copy of System Monitor's rule for a device in the home
network. `TestBothAppsKnowTheSameHome` fails when one of the two changes alone.
**Needs:** the move in `.vrooli/work/compute-manager-redesign/after-install/home-network.md`.

### Tasks stay closed to other devices at home

A task holds its command as it was typed, and a command can hold a password. So the list of tasks
and planning one need a sign-in there, and a task without a name is called "A task".
**Needs:** System Monitor leaves the command out for such a device. Same note.

## Notices are in English only

A notice is sent in the background, so this app does not know the reader's language. The language
belongs to the person and Notification Hub should know it.
**Needs:** the proposal in `.vrooli/work/compute-manager-redesign/after-install/notice-languages.md`.

## Drift To Watch For

| What creeps in | Why | What catches it |
|---|---|---|
| A stop or a pause | It is what people ask for, and it costs the full price | The word tests, OT-P0-012 |
| A second record of computers | Every app wants its own list | Bridge owns it. Review against [DOMAINS.md](../concepts/DOMAINS.md) |
| Repairs at the provider | The fix looks obvious | Comparing never writes there. A person decides |
| A provider's name in shared code | One special case | `api/internal/provider/rentable/names_test.go` |

## Cross-references

- [INTEGRATIONS.md](../concepts/INTEGRATIONS.md): what we depend on and how it fails
- [TESTING.md](TESTING.md): what the tests prove
