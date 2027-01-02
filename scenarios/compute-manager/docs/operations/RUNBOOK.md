# Runbook: Compute Manager

What a person or an agent does to run it, and what to do when something is wrong.

Two facts are behind everything here. A rental costs money until the provider confirms
that it is gone, so a small fault is a growing bill. And Compute Manager deletes only what
its own rental made, by exact id: a server it merely found may be somebody's live machine,
so a person decides about it.

## Start / Stop / Status

From the scenario's folder:

```bash
make start
make status
make logs
make stop
```

Don't start the programs directly. The lifecycle owns names, ports and logs.

Read `compute-manager rental operations` before you stop or restart it. While it is off,
rentals end only if [a watcher](#rentals-that-end-while-this-computer-is-off) keeps watch.

## Renting

Every change is a review first and changes nothing. The review ends with the `apply`
command that does it. The commands are in
[the CLI reference](../reference/cli-commands.md).

### Review a provider purchase

A person rents on the page or with the CLI. Deployment Manager has its own approval and
cap for each order.

1. Set a monthly limit: `compute-manager limit set <amount>`. Without one nothing is rented.
2. Connect the provider for renting: `compute-manager accounts connect <provider> --allow rent`. It names the page where the key is entered. A key is never typed in the terminal or a chat.
   A key entered before the provider is connected can be checked first, changing nothing and printing no key: from `api/`, `COMPUTE_MANAGER_LIVE_<PROVIDER>=1 go run ./cmd/live-check <provider>` reads the account with read-only calls and says what it can see.
3. Look at what is offered: `compute-manager rental offers --cores 2 --memory 4 --for 3h`.
4. Review one: `compute-manager rental rent <offer> --for 3h`. Check the cost, the most it can cost, the end time and what it says about this computer being off. Nothing has been rented.
5. Do it with the `apply` command the review prints. If the price changed since, it refuses and you review again.
6. If the answer is lost, send the same `apply` with the same key, or read `compute-manager rental operations`. Never use a new key for the same purchase.

### Rent for a repeating task

One yes covers the rounds, times and "at most" that the review showed, until the end of
this month. Compute Manager rents each round itself and checks the limit each time. Next
month asks again.

- `compute-manager rental rent <offer> --task <id> --round <time>` reviews the rounds. Give `--round` once for each.
- `compute-manager rental change-rounds <operation>` adds one (`--add`), leaves one out (`--leave-out`) or leaves out the rest (`--leave-out-rest`).
- A round that can't be rented costs nothing, and "needs you" says why.

### Release an owned instance

1. `compute-manager rental end <computer>` shows what ends with it and which files are lost. `--copy-files` brings them home first.
2. Do it with the `apply` command the review prints.
3. `compute-manager rental receipt <id>` lists the server, each disk and each address with the time the provider confirmed it gone. "Really gone" needs all of them.

A rental keeps a copy at its end time, unless it was rented or changed with `--no-copy`.
Only `~/Files` on that computer is copied: not the rest of the home folder, programs,
databases, system folders or added disks. The copy starts at least 10 minutes before the
end, and earlier when the files need it. **The end time always wins.** If the copy isn't
done by then the computer ends anyway and the receipt says what was lost. "Needs you" warns
before that, with an end time that is long enough:
`compute-manager rental change-end <computer> --until <time>`.
Folders of tasks are left out when their files are home already and unchanged since. In
any doubt they are copied. With nothing else there, there is no copy and no waiting.

A disk or address that a person attached at the provider stays and keeps costing money.
The receipt names such a disk and says that it can't be copied yet.

A server of another Vrooli app is best ended in that app. Otherwise use
`compute-manager instance destroy <id> --confirm-id <id> --idempotency-key <key>`, and read
a lost reply with `instance release-receipt <key>`, never with a new key. If it carries
customer traffic, stop that first. Retire its trust in Bridge by its exact
[enrollment](../../../vrooli-bridge/docs/operations/RUNBOOK.md#retire-an-exact-rental-enrollment):
revoking by machine alone can hit its replacement, and an end by itself revokes nothing.

### Check that a rental really ended

A passed end time, a server that is switched off, an accepted delete or a server missing
from a list don't show that the cost has stopped. Only the provider's "not found" for each
exact id does.

1. `compute-manager rental ended` says for each one whether it is really gone.
2. **Still charging** means that the provider did not confirm. Compute Manager tries again every minute and keeps counting. `compute-manager rental operations` says why. To try at once, end it again.
3. A refused key: replace it under Accounts. A key of another account is refused too, because it proves nothing about this server.
4. The provider is down: wait. If it stays that way, end the server by its exact id in the provider's own console. Compute Manager notices and closes the rental.
5. Compare the cost with the provider's bill when it comes. A provider may round up.

### Respond to a rental that is still on after its end

1. `compute-manager rental operations` shows the end that is being tried, and why it does not finish. Follow [the steps above](#check-that-a-rental-really-ended).
2. No end is listed: check that Compute Manager runs, then `vrooli scenario logs compute-manager --tail 100`. It looks at every open rental at least once a minute, also after a restart in the middle of an end.
3. A computer without an end was kept on by a person. `compute-manager rental end <computer>` ends it.
4. It is gone, but Vrooli credit is still held: see [settlement](#provider-deletion-confirmed-with-usage-still-open).

### Review a computer we did not rent

A server in a connected account that Compute Manager did not rent may be a lost record or
someone else's machine. It keeps charging while you look.

1. `compute-manager accounts check <provider>` lists what is in the account with its price. A refused key or an outage leaves the answer uncertain.
2. `compute-manager computers list` shows its name and address.
3. `compute-manager rental operations`: a rental that is still starting may be this server. Compute Manager finds it by its mark within a minute. Do nothing at the provider until it has.
4. If someone else owns it, let them decide. Being listed here gives nobody the right to delete it.
5. If it is yours and you want it gone, delete it in the provider's own console. It leaves the list once the provider answers "not found" for its exact id. Its past costs stay.

### Respond to a provider outage, rate limit or timeout

The danger is a call whose outcome nobody knows: a timeout may have made a server.

1. `compute-manager accounts list` says which provider does not answer. Computers already there keep running and keep costing money.
2. `compute-manager rental operations`: a rental that is still starting may have a server whose answer was lost. Within a minute Compute Manager finds it by its mark, or closes the rental once it is proved that none exists. It never asks for a second one.
3. Press again only with the original key. A new key is how one lost answer becomes two servers.
4. When the provider answers again: `compute-manager accounts check <provider>`. For a server that stays unexplained, see [above](#review-a-computer-we-did-not-rent).
5. A rental whose end comes during the outage shows as still charging until the provider confirms.

### Rotate a provider credential

Keys are read from the credential authority when they are used, under
`vrooli/compute-manager`. `compute-manager accounts list` names the field for each provider
and permission. No file, setting or command argument here ever holds one.

1. A planned change: make the new key at the provider first and revoke the old one last. **A key that may have leaked: revoke it first** and accept the outage.
2. Give the new key the same rights as the old one, not more.
3. Enter it on the page that Accounts opens. The watcher's key is a separate one.
4. `compute-manager accounts check <provider>` uses the new key, says what it may do and costs nothing.
5. Revoke the old key and check once more. A failure now means that something still used the old one.

A key that shows up in a log is a serious fault: read
[SECURITY.md](../internal/SECURITY.md#secrets).

## The Watcher

### Rentals that end while this computer is off

A chosen watcher on another computer ends a rental one minute after its end, by
exact ID and only while the server still carries our mark. `compute-manager
watcher status` says what it does now:

| It says | What to do |
|---|---|
| none | `compute-manager watcher candidates`, then `watcher choose <computer-id>`. Until then rentals end only while this computer is on |
| installing | Nothing. It lasts seconds. The reason says which key is on its way |
| quiet | The reason says which: it couldn't be set up, it won't take the list, or it has not answered for five minutes. A failed setup is tried again every five minutes, or at once when you choose it again. For silence: Turn that computer on, or choose another. A later end does not count until a watcher confirms it |
| clock wrong | Set that computer's clock. It ends nothing while its clock can't be trusted |
| key refused | Replace the watcher's key under Accounts. The status names the provider |

A candidate that can't be chosen says why. `needs_update` means its Bridge agent
is too old. `store_needs_a_person` means its credential store waits for somebody
after a restart, so the watcher would have no key. `starts_after_sign_in` means
programs there wait for somebody to sign in. A Linux computer where they
do can be told not to: `watcher candidates` says so beforehand, choosing it makes
the change, and removing the watcher puts it back. `no_watcher_in_this_copy`
means this copy of the app came without a watcher for that kind of computer. A
source checkout builds its own. A packaged app carries one for each kind of
computer in `watchers/<os>-<arch>/`, and packaging fails if one is missing.

The watcher keeps its list and `watcher.log` in `~/.vrooli/compute-watcher` on
its own computer. `watcher remove` deletes the program, that folder and the keys
lent to it.

#### Rehearse it on another computer

This rents nothing. `api/cmd/watcher/rehearsal_test.go` does the same with three
programs on one computer. Do this only while no real provider is connected:
the pretend keys take the place of real ones.

A forgotten step can't reach a real provider. The list says that it is a
rehearsal and for which providers. A watcher takes it only with pretend addresses
for exactly those, and a watcher with pretend addresses takes no real list. A key
that begins with `pretend-` goes only to a pretend address, and any other key
only to a real one.

1. Build `./cmd/pretend-provider` for the other computer (`GOOS`, `GOARCH`), copy
   it there and run it with `-listen 127.0.0.1:18999`.
2. Before choosing the watcher, write
   `~/.vrooli/compute-watcher/providers.json` there. Without it the watcher
   refuses the list and the status says so.

   ```json
   {"digitalocean":"http://127.0.0.1:18999/digitalocean/v2","hetzner":"http://127.0.0.1:18999/hetzner/v1","runpod":"http://127.0.0.1:18999/runpod"}
   ```

   Only addresses on that same computer are accepted. The names must be the same
   in step 3.
3. Here, open `ssh -N -L 18999:127.0.0.1:18999 <that computer>` and restart
   Compute Manager with the same JSON in `COMPUTE_MANAGER_PRETEND_PROVIDERS`.
4. Connect DigitalOcean with `pretend-full` for renting and `pretend-watch` for
   the watcher. Then `compute-manager watcher candidates`, `watcher choose
   <computer-id>`, and `watcher status` until it says it is watching.
5. Rent the smallest size for five minutes, wait until the status shows the same
   sent and confirmed number, and stop Compute Manager.
6. Two minutes after the end, `curl http://127.0.0.1:18999/_pretend/digitalocean`
   shows no machines.
7. Start Compute Manager. The receipt says the watcher ended it.
8. `compute-manager watcher remove`, disconnect the pretend account, unset
   `COMPUTE_MANAGER_PRETEND_PROVIDERS`, restart, and stop the pretend provider.

To see that the watcher starts at boot, restart the other computer between steps
4 and 5, start the pretend provider there again and reopen the tunnel.

#### Check what a restart would do, without one

Run these on the other computer. They change nothing but the watcher's process.

1. Before choosing it, `vrooli credentials store status --format json`. It can keep
   watch only with `"unattended": {"enabled": true}` and a `key_store` other than
   `keychain`. Anything else means its keys wait for a person or for this
   computer, and `watcher candidates` says `store_needs_a_person`. That refusal
   is right: don't work around it.
2. After choosing it, the service has to start without a login:

   | System | Command | Right answer |
   |---|---|---|
   | Linux | `systemctl --user is-enabled vrooli-compute-watcher` and `loginctl show-user "$USER" -p Linger` | `enabled` and `Linger=yes` |
   | Mac | `sudo launchctl print system/com.vrooli.bridge.vrooli-compute-watcher` | It is found in `system`, not in `gui` |
   | Windows | `schtasks /query /tn vrooli-compute-watcher /xml` | A `BootTrigger`, and `LogonType` `S4U` |

3. End the program and let the system start a new one: `systemctl --user restart
   vrooli-compute-watcher`, or on a Mac `sudo launchctl kickstart -k
   system/com.vrooli.bridge.vrooli-compute-watcher`. Within two minutes `watcher
   status` here says it is watching, with a newer time. A new process reads its
   list from the disk and its keys from the store, so both work without the one
   that was there before.

Only a real restart shows that the system starts the service by itself, that the
store opens before anybody signs in, and that the Bridge agent comes back.

## Servers For Other Vrooli Apps

### First unattended enrollment

A server for Deployment Manager joins Bridge by itself on its first start.

1. Compute Manager needs Bridge's address and its own `VROOLI_BRIDGE_API_TOKEN`, over HTTPS unless it is on the same computer. Keep that token away from the page, the CLI and the rented server.
2. Before renting it reads Bridge's public key and checks its fingerprint. Without a valid key nothing is rented. Never paste a password or a private key.
3. Afterwards check the server in Bridge: a new identity, at its only address, online. An older machine at a reused address needs a person's look. Keep that record and don't deploy.
4. If joining fails, the server still costs money. Restore Bridge and look at the same operation. Don't rent a second server, and don't lengthen the first to try again. Or [end it](#release-an-owned-instance).

No real server has joined this way yet.

### Respond to a reservation settle failure

Only for rentals paid with Vrooli credit. A rental on the person's own account holds none
and works while the business suite is down.

1. Compare `compute-manager meter reservations --json` with `compute-manager instance list --json`.
2. A running server without a hold is not covered. A person decides whether it stays. To keep it, check the credit and `compute-manager meter ceiling` with the owner. To end it, see [ending](#release-an-owned-instance).
3. A hold without a server settles by itself once the business suite answers. If it stays, give `landing-page-business-suite` the reservation id and the receipt.
4. Settle what was used, never the amount that was held.

### Provider deletion confirmed with usage still open

Sign in with the account that paid, then read the release receipt again after a minute.
Compute Manager settles by the time the server went, and never deletes a second time for
it. If the hold has expired or the owners don't match, keep the receipt and settle by hand
with the business suite.

`compute-manager meter usage --instance-id <id> --json` shows the settled minutes. An empty
answer can mean that settling is still open, so read the receipt before saying what it cost.

### Compare the subscription account before ordering

The review names the subscription account that will pay, by a reference that is the same
for one owner and one account. Compare it with an earlier purchase, and stop if it changed
unexpectedly. `compute-manager instance spend-receipt <original-key>` reads the one that was
stored, also after switching accounts. The reference gives no rights.

Switching accounts never moves a rental to another payer. Sign in with the original account
to go on. A hold is refreshed under the same reservation id, and that never moves the end of
the rental. See [compute minutes](../../../landing-page-business-suite/docs/reference/COMPUTE_QUOTA.md).

### Reconcile a provider invoice line

Money Ledger gets an expense only from an invoice line that a person approved. Hetzner has
no billing API, so its lines are typed in. The calls need the owner's sign-in, and
`COMPUTE_MANAGER_MONEY_LEDGER_BOOK_ID` and `COMPUTE_MANAGER_MONEY_LEDGER_ACCOUNT_ID` must
be set.

1. `POST /api/v1/provider-invoices` with one line:

   ```json
   {
     "provider": "hetzner",
     "invoice_id": "<stable invoice id>",
     "line_id": "<stable line id>",
     "provider_instance_id": "<server id>",
     "amount_minor": -709,
     "currency": "EUR",
     "provenance": "Hetzner invoice <date>",
     "occurred_at": "<line time>",
     "range_from": "<start>",
     "range_to": "<end>"
   }
   ```

   Without a matching rental it answers `invoice_unmatched`. To correct a posted line add
   `"replaces_external_id"`.
2. A person approves or declines it in Notification Hub.
3. `POST /api/v1/provider-invoices/<external-id>/post` writes it to Money Ledger. After a lost answer send the same line again. `GET /api/v1/provider-invoices/<external-id>` reads the receipt.

A correction leaves three entries: the expense, its reversal and the replacement.

## Website Verification Worker

LPBS sells website checks that need one small server. No such server has been rented. These
steps prepare and rehearse it without an account.

### Compare a website verification worker

1. **Compare.** `compute-manager rental offers --cores 2 --memory 4 --for 1h` shows places with the whole price. The plan is one slot on an Ubuntu 24.04 amd64 server: 2 cores, 4 GB, at most USD 7.09 a month before tax with its IPv4 address. Looking permits no spending.
2. **Check that it fits.** Two shared cores leave no spare room beside a worker capped at two, and 4 GB leave about 743 MiB beyond its 3072 MiB limit. A one-hour rental with two minutes to finish holds at most 29 checks of two minutes. Measure all of it on the real server, with the checkout and disk use. If it does not hold, don't open it.
3. **Rent it** as in [review a provider purchase](#review-a-provider-purchase). An approval for other work doesn't count here. What customers pay gives no right to spend at a provider.
4. **Inspect it** in Scenario to Cloud's dashboard under **Website verification host**, or with `scenario-to-cloud preflight capacity website-verification <instance_id> --json`. Both need the original owner's sign-in. [The check](../../../scenario-to-cloud/docs/reference/api-endpoints.md#get-preflightcapacity) reads the receipt, the end and the one online Bridge enrollment. A changed address, enrollment, key or receipt needs a new review. New work stops two minutes before the end.
5. **Keep customers away** until Deployment Manager approved that exact server and the [dedicated worker](../../../device-control/verification/DEDICATED.md) passed its checks there. The supervisor compares `target_sha256`, `binding_sha256`, the last admission and the end with that review.
6. **While it runs**, refresh the capacity review and the deployment health every minute, each file replaced whole. An observation counts for at most 120 seconds. Close at once when enrollment, funding, health or approval is lost, and let running checks finish. [Buyers see](../../../landing-page-business-suite/docs/reference/WEBSITE_VERIFICATION.md#observe-price-and-capacity) whether it is open.

### Boot one offline Linux verification guest

From the repository root, run this focused owner qualification with an
unprivileged Ubuntu 24.04 amd64 account. It takes roughly six minutes.

```sh
make -C scenarios/compute-manager verification-guest
```

Prepare the [approved Ubuntu image](../../../scenario-to-cloud/certification/lanes/qemu-images.json),
KVM access, QEMU, cloud-localds, genisoimage, bubblewrap with the
Vrooli AppArmor profile, systemd user bus units, the distribution
Chromium libraries and DejaVu fonts. Cache Go dependencies and the
[pinned verifier runtime](../../../device-control/verification/RELEASE.md)
first. The target disables Go downloads. It stops on missing inputs,
an image mismatch or denied shared host admission. Keep the host disk
floor intact. The isolated build and media need additional scratch space.

For the complete buyer rehearsal, also cache the managed Linux amd64
PostgreSQL 16 artifact and supply a verified [Linux rehearsal package](../../../device-control/verification/INSTALL.md)
and the [isolated SDK workspace](../../../landing-page-business-suite/docs/reference/WEBSITE_VERIFICATION.md#exercise-an-independent-agent-buyer).
`CLIENT_DIR` is the absolute package directory containing `rehearsal/`,
`rehearsal-public.pem` and `client.tar.gz.sha256`. Keep the SDK installation
separate with no linked packages. Both inputs are required together.

```sh
make -C scenarios/compute-manager verification-guest \
  CLIENT_DIR="${CLIENT_DIR:?private Linux amd64 rehearsal package}" \
  VROOLI_X402_SDK_DIR="${VROOLI_X402_SDK_DIR:?isolated test SDK directory}"
```

The fixture exercises the final five minutes of one synthetic hour.
It carries the original generated cloud-init bootstrap and Scenario to
Cloud review into the guest. Compute Manager reacquires process-bound disk
and CPU/RAM leases after a manager restart. There is no QEMU network
device, shared host filesystem or forwarded port. Its internal dummy
link has no default route. Two fixed events on a private serial channel
let the host fixture deliver a fresh review and later an explicit denial.
Only that fixture selects the disposable Bridge peer. It uses isolated
Machine and Registry state, withdraws that reviewed enrollment, repeats
the same request after a lost reply and verifies that presence is gone.

The packaged worker runs unprivileged under systemd with nested Chromium
isolation and a separate 128 MiB ephemeral encrypted volume. The exercise
requires a bounded memory pressure event and CPU throttling with no OOM.
With 8 MiB free, new orders must fail while existing evidence stays readable.
The basic route checks a pinned LPBS delivery and erasure. The combined
route also runs the installed client, an isolated PostgreSQL Unix socket,
the order and ledger peers and an independent x402 client. A lost
settlement response must yield one synthetic transfer, one posting and
one reconciled order. The HTTPS example site uses a test-only adapter.
The x402 fixture uses the packaged worker's normal connector.

Both paths check that withdrawal of deployment health and revocation of
enrollment each stop a running listener. Verify state detachment,
guest reboot, process exit and closure of
all claims. An ambiguous simulated provider deletion still needs observed
absence and one final reservation. No provider or payment account is used.

The local headless profile admits two CPUs and 2 GiB. The guest's worker
slice enforces 150% CPU, 384 MiB memory high, 768 MiB maximum, 320 tasks
and zero swap. Tighter thresholds of 128 and 224 MiB were unreliable for
the fixture. The worker's 3 GiB ceiling is an upper bound.
Verify real page loads, total
host memory, disk and checkout headroom on the intended host before
opening admission. This local test uses synthetic host approval and
isolated storage. Production still requires an approved enrolled host,
current measured packages and runtime, encrypted storage, management
and egress policy, buyer authority and independent spend approval.
The [full cloud matrix](../../../scenario-to-cloud/docs/guides/qemu-qualification.md)
keeps its own admission and evidence requirements.

### Check orchestration without booting a guest

On Linux with cached Go dependencies, `bwrap`, user namespaces and `systemd-analyze`. Load
[the test environment](../internal/TESTING.md#before-any-test) first, then from
`scenarios/compute-manager/api`:

```sh
export GOWORK=off GOPROXY=off GOSUMDB=off
VROOLI_VERIFICATION_BRIDGE_TEST=1 go test -p 1 -tags compute_qualification ./internal/app \
  -run '^TestVerifiedServiceCapacityHandoff$' -count=1 -timeout 3m
```

With these set, the same test goes further:

| Also set | What it adds | Needs |
|---|---|---|
| `VROOLI_CAPACITY_OPERATOR_QUALIFICATION=1`, `VROOLI_CAPACITY_UI_BUILD=<folder>`, `VROOLI_CAPACITY_BROWSER_RUNTIME=<release>/verification/runtime/dedicated` | The real CLI and dashboard in a browser | A build of Scenario to Cloud's page in that folder |
| `VROOLI_CAPACITY_ORDER_QUALIFICATION=1`, timeout 6m | One real browser report and a local checkout | Docker, the PostgreSQL test image, Device Control's browser dependencies |

### Qualify a dedicated verification worker

The same test with a real worker process. It needs the
[isolated SDK workspace](../../../landing-page-business-suite/docs/reference/WEBSITE_VERIFICATION.md#exercise-an-independent-agent-buyer),
a Linux user session that allows bounded workers, and Device Control's browser dependencies.

```sh
test -n "${VROOLI_X402_SDK_DIR:?use an isolated SDK workspace}"
VROOLI_CAPACITY_WORKER_QUALIFICATION=1 GOWORK=off go test -p 1 \
  -tags compute_qualification ./internal/app \
  -run '^TestVerifiedServiceCapacityHandoff$' -count=1 -v -timeout 12m
```

Set `VROOLI_VERIFICATION_SECURITY_REVIEW` to the absolute path of a
[worker security review](../../../device-control/verification/DEDICATED.md#review-a-new-runtime)
to compare the signed plugin with the reviewed archive. Neither form approves a release or
any spending.

## Common Incidents

| Symptom | Check | Do |
|---|---|---|
| It does not start, or the page is blank | `make status`, `make logs` | `make restart`. After a source change `make setup` first |
| The CLI talks to an old API | `compute-manager status` | `make setup` |
| "Sign in to rent" | Who is signed in | Looking never needs it, money does. An agent can't answer for a person |
| Nothing can be rented | The reason in the review | No limit, an account set to look only, over the limit, sold out, or a refused key: each says so |
| Vrooli credit is refused | The credit, and whether the business suite answers | It refuses on purpose. The person's own account needs no credit |
| A server doesn't join Bridge | `compute-manager instance get <id>`, Bridge | [First unattended enrollment](#first-unattended-enrollment). It costs money meanwhile |
| An answer was lost | `compute-manager rental operations`, or `instance spend-receipt <key>` | Same key, never a new one |
| Our count and the bill differ | `compute-manager costs month` | The bill replaces our count. Bills come hours to days late, so only a lasting difference is real. Look for something we did not count |

## Backup / Restore

The database holds which servers are ours. **A server it forgets keeps charging**, and an old
copy can repeat what was already done. It is `compute-manager.db` in the scenario's data
folder. Keys are in the credential authority and are not in it.

Save it while it runs, with absolute paths in `SOURCE_DB` and `BACKUP_ROOT` (a private folder):

```bash
(
  set -eu
  umask 077
  checkpoint=$(mktemp -d "$BACKUP_ROOT/compute-XXXXXXXX")
  sqlite3 -bail -readonly "$SOURCE_DB" ".timeout 5000" ".backup $checkpoint/compute-manager.db"
  cd "$checkpoint"
  test "$(sqlite3 -readonly compute-manager.db 'PRAGMA integrity_check')" = ok
  sha256sum compute-manager.db > SHA256SUMS
  sqlite3 -readonly compute-manager.db 'SELECT state, count(*) FROM rentals GROUP BY state'
  pwd
)
```

To restore: stop Compute Manager, check the sum, and keep the current database with its
`-wal` and `-shm` files together. Never mix those files between copies. Before it starts
again, compare the copy with what each provider lists: a server that is on and missing from
the copy will show as one we did not rent and won't end by itself. A chosen watcher still
holds the newer list, and Compute Manager catches up with it.

## Maintenance Tasks

| When | What |
|---|---|
| Weekly | `compute-manager computers list`: computers we did not rent. `compute-manager watcher status` |
| When the bill is out | `compute-manager costs month` |
| On the provider's schedule, or on suspicion | [Rotate a provider credential](#rotate-a-provider-credential) |
| When a provider changes its terms | Read them for that service, not only in general: [provider survey](../reference/provider-survey.md) |

## Escalation

Known faults are in [PROBLEMS.md](../internal/PROBLEMS.md). Elsewhere:

| Problem | Owner |
|---|---|
| Which computers exist, trust, joining, live readings | `vrooli-bridge` |
| Tasks and when they start | `system-monitor` |
| An app on a server | `scenario-to-cloud`, `deployment-manager` |
| A public name or address | `tunnel-manager` |
| Credit, subscriptions, refunds | `landing-page-business-suite` |
| What an agent may spend | `treasury` |

## Cross-References

- [OBSERVABILITY.md](OBSERVABILITY.md) and [DEPLOYMENT.md](DEPLOYMENT.md)
- [Troubleshooting](../guides/troubleshooting.md) and [configuration](../reference/configuration.md)
- [TESTING.md](../internal/TESTING.md), with the full rehearsal
