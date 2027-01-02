# Testing: Compute Manager

A missed fault here is a computer that keeps costing money. So the tests ask what still
costs money at the provider, and what a person was told, not which function ran.

## Before any test

Load the test environment in every shell that builds, tests or runs anything from this tree:

```bash
. ~/Vrooli/.vrooli/work/compute-manager-redesign/testenv.sh
```

Without it a test program can open the live database, call the live API or read the
person's own keys. A private home alone is not enough. It sets:

| Setting | Why |
|---|---|
| `VROOLI_HOME`, `VROOLI_STORAGE_ROOT` | A scratch folder in place of the live store. `VROOLI_TEST_ROOT` chooses another folder |
| `VROOLI_CREDENTIAL_BACKEND=encrypted-file` | The keys come from a file in that folder |
| `DBUS_SESSION_BUS_ADDRESS` to nowhere | The person's key store can't be reached |
| `VROOLI_API_PORT=1` | Nothing answers there. An empty value means the live API |

- Nothing built from this tree runs against the live folders: no API, CLI or watcher, and no `go run`.
- No test calls a real provider or spends money. Pretend keys start with `pretend-`, and they are refused by a real provider's address, as a real key is by a pretend one.
- Two other suites need one setting back. The file says which.

## Shared guidance

- [Test authoring standard](/docs/testing/UNIT-TEST-AUTHORING.md)
- [Running tests, and Test Genie](/docs/TESTING.md)
- [Shared recipes](/scenarios/template-manager/docs/internal/TESTING-RECIPES.md)

## Scenario-specific testing

| What | From | Command |
|---|---|---|
| API, engine, adapters | `api/` | `go test ./...` |
| CLI | `cli/` | `go test ./...` |
| Pages | `ui/` | `pnpm test` |
| Shared computer and task screens | `packages/compute-ui/` | `pnpm test` |
| Real programs together | `api/` | [The full rehearsal](#the-full-rehearsal) |
| The watcher on one computer | `api/` | `go test ./cmd/watcher` |
| The whole suite, as the gates see it | anywhere | `vrooli scenario test compute-manager` |

### Renting and ending

`api/internal/rental` has one small world for its tests: a temporary database, the engine,
`provider.Fake` and a clock. `w.pass(3 * time.Hour)` lets time go by and looks as often as
the real runner. No test sleeps. `w.fake.Charging()` says what still costs money. Each case
that loses money when it breaks has a test:

| What goes wrong | Test |
|---|---|
| The reply to a create is lost | `TestLostCreateReplyIsNeverBoughtTwice`, `TestLostReplyWithNoServerFreesTheMoney` |
| A restart in the middle of an end | `TestRestartInTheMiddleOfAnEnd` |
| The provider refuses to end it, then recovers | `TestRefusedEndKeepsTryingAndCounting` |
| Two requests at once at the limit | `TestTwoAtOnceCannotBothTakeTheLastRoom` |
| Any paid change past the limit | `TestEveryPaidActionStopsAtTheLimit` |
| A key of another account | `TestAnotherAccountsKeyProvesNothing` |
| A later end the watcher has not confirmed | `TestLaterAndEarlierEnds` |

A new way to spend money adds a row to `TestEveryPaidActionStopsAtTheLimit`. Handler tests
start from `rentaltest.New`, and `api/internal/app` runs the whole server. The states and
moves these tests hold to are in [FLOWS.md](../concepts/FLOWS.md).

### Vrooli credit

`api/internal/rental/credit_test.go` checks what a person is charged: the minutes used,
once, also after a lost reply. A long rental refreshes its one hold, a server that never
came releases it, and two rents at once can't both take the last minutes. A rental on the
person's own account works with the business suite down.

### Pretend providers

`api/internal/pretend` speaks each provider's own wire format, and every behaviour names
the documentation it follows. The real adapters are tested against it. It proves nothing
about the live service. `go run ./cmd/pretend-provider` serves the same on a free local port.

- `api/internal/reconcile/service_test.go`: comparing changes nothing at the provider, records only what we did not rent, and believes only an exact "not found".
- `api/internal/pretend/rental_test.go`: a rental deletes only what its own create request made. A disk or address that a person attached stays, and shows as a leftover.

### Words that must not exist

A server that is switched off usually still costs the full price, so there is no such action
(OT-P0-012). `api/internal/provider/provider_test.go` fixes the provider interface, and
`cli/domains/domains_test.go` forbids the words pause, stop, suspend, halt and shutdown as
commands. Don't loosen them.

### Pages

`openApp("home")` from `ui/src/test-utils` opens the whole app on one scene of the invented
world in `@vrooli/compute-ui/fixtures`, with the real words. Press and read as a person
would. From `ui/`, in a real browser:

- `node scripts/shots.mjs` pictures every scene at computer and phone size, and reports faults such as text that is cut off.
- `node scripts/stories.mjs` walks whole stories, only by what is on the screen.

## The full rehearsal

`make rehearsal` runs the real programs together (API, CLI, watcher, System Monitor with its
queue, Bridge and its agent, the sign-in service, Data Backup Manager, Agent Manager, Treasury, Tunnel Manager,
the built pages) against pretend providers and repeats the stories the design was approved with. It needs Linux, `bwrap`, node and Chrome
or Chromium, and takes about 50 minutes on a busy computer. Its programs need up to 4 GB of memory.

One story, from `api/`:

```bash
go test -tags rehearsal -count=1 -v -run TestMovingATask ./rehearsal
```

- It builds the programs from this tree. `REHEARSAL_PROGRAMS=<folder>` uses ones already built.
- It runs in a closed box: no network but its own, an empty home, no settings from outside, and no program outlives it. It refuses to start if anything real is in reach.
- It fails when a provider in the catalogue has no pretend address.
- Renting stories run twice, through the API and through the CLI. Task stories use System Monitor's API.
- The stories in `ui/scripts/real-stories.mjs`, and those on System Monitor's own page in `ui/scripts/monitor-stories.mjs`, run in a real browser, at computer and phone size, only by what is on the screen. A person signs in there with an email and a password. A console error the story does not name fails it.
- `REHEARSAL_PICTURES=<folder>` keeps a picture of each page a browser story failed on, and of the steps a story names with `given.picture`.
- Its second computer, Attic, joins with a real pairing code and has its own System Monitor, queue and agent.
- Made up inside the box: the providers, the dollar's exchange rate, Vrooli Onboarding's page for a key, `systemctl`, `loginctl`, and the `vrooli` commands Bridge's agent uses.
- A pretend server has no SSH. Where a story needs a rented computer that joined, `install_test.go` stands in for Bridge's install over SSH. The real install, onto a throwaway virtual machine, is checked apart with [ssh-proof](../../../../.vrooli/work/compute-manager-redesign/ssh-proof/README.md) (`prove.py --work <folder>`, needs KVM): it proves that a rented server joins over Bridge's own SSH connection, stays reachable after a lost line, a Bridge restart and a server reset, and is let go when the rental ends. It does not prove that a task can run there. The pairing, the agent and the queue on it are real. So is System Monitor, which starts there only when a command asks for it, because joining starts no app.
- Compute Manager asks Bridge, without changing anything, whether it would join a rented computer, and refuses to rent otherwise. The box has no installed `vrooli` and no checkout to join from, so the same stand-in says yes. Only `ssh-proof` asks the real Bridge.
- A pretend server's disk is a folder. An image is a copy of it from the moment the image is made, and a server made from that image starts with the copy.
- Kept files go through the real Data Backup Manager and the installed `kopia`, onto an empty folder of this computer's disk that is removed afterwards. Without `kopia` that story is left out.
- An agent's identity comes from the Agent Manager in the box, for a session of the invented person. It means nothing anywhere else. When nobody answers an agent, the day passes by moving the deadline in both records of it.
- Two stories need the other apps whose work System Monitor lists. They are stand-ins without any work.
- Notification Hub is a stand-in that keeps what it was sent. The sender credential is real: the person issues it at the real sign-in service, from the names in `.vrooli/service-principals.json`.
- Cloudflare is a stand-in at its own address, `api.cloudflare.com`, which the box's host list leads to `127.0.0.53`. The certificate comes from an authority made for that one story. Tunnel Manager trusts only that one there, through `SSL_CERT_FILE`, and has no setting for another address. The story first checks that nothing real is in reach, and ends if it is. The same stand-in answers name questions, with the time an answer may be kept. It plays Cloudflare's proxy too: a lookup then gives the proxy's address, and the proxy passes visitors on to the address in the record.
- One story plants a rule that lets strangers past the sign-in of a published address. Tunnel Manager looks from outside there: `1.1.1.1` plays the public name server and `198.51.100.7` Cloudflare's edge, both only on the box's own `lo`.
- Programs in the box may use the ports of websites and name servers. That is a setting of the box's own network, made before the stories start. They run as the ordinary person, without extra rights.
- `limits_test.go`, `TestLimitsHold`, `TestPaidAndSaid` and `TestTheLimitStopsATasksComputer` press the actions that cost money past the monthly limit. `repeats_test.go` does the same for a repeating task that goes on renting next month, rents seven nights one at a time, and lets go of a provider and takes it back. The stories in `limits_test.go` check what the page is told, press anyway, and then compare the provider's own record of what it was asked for.
- No program here can be given another date. For a new month, `began` makes a rental's record and everything the pretend provider has older. A task whose queue died gets its five-minute lease moved into the past the same way, and so does the app's record of when it asked for an image that got no answer, which it looks for during 15 minutes.
- Another device at home reaches the pages at `192.168.1.20`, over plain http. That address is on the box's own `lo`.
- One story waits out the ten minutes after which a rental that can't take tasks ends by itself.
- While memory is short, the next story waits and says why. One that began goes on. It looks at the group of programs it runs in (waiting for more than 40% of five minutes, or 75% of the group's limit in use) and at what the whole computer has left (8 GB). At the end it says the most it used.
- After each story it compares the provider's list, the month and the limit.
- A line "left out: …" names a step it can't do yet. It is not proof.

`TestWander` presses things in a random order. After every press it checks that the provider has
a server for each computer that is on and none without a rental, that one agreed price made one
server at most, that nothing passes the limit, and that what is said to be gone is gone. It names its seed.
To repeat one walk:

```bash
go test -tags rehearsal -count=1 -run TestWander ./rehearsal \
  -rehearsal.seed=<n> -rehearsal.walks=1 -rehearsal.steps=40
```

One rehearsal needs two real computers:
[the watcher on another computer](../operations/RUNBOOK.md#rentals-that-end-while-this-computer-is-off).

## Requirements

`requirements/` has one entry for each target in [PRD.md](../../PRD.md), with the tests that
prove it. A test names its target in a comment on its first line:
`// [REQ:COMPUTEM-P0-004]`. An entry under "Missing" says what no test shows yet. A comprehensive
Test Genie run earns the statuses, so never set one by hand. Check with
`vrooli scenario requirements validate compute-manager`.

## Coverage thresholds

| Part | At least |
|---|---|
| API and CLI | 75% each |
| Pages | 85% of lines, statements and branches, 78% of functions |

They are in `.vrooli/testing.json`. Raise them, never lower them. Coverage only shows
untested files: whether money is safe is shown by the tests above.

## Cross-references

- [SEAMS.md](SEAMS.md): where a test puts something else in place
- [ERROR-HANDLING.md](ERROR-HANDLING.md): the failures and what a caller sees
- [PROBLEMS.md](PROBLEMS.md): what nothing proves yet
