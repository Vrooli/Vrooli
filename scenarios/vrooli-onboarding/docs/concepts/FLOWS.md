# Flows


How a wish becomes something that runs, and what happens when it does not.

## Flow inventory

| Flow | Trigger | Ends when |
|---|---|---|
| First day | Nobody chose anything yet | Something was chosen, and nothing needed is missing |
| Changing what runs | A wish in the library | Every step is done, failed or held back, and the way back is known |
| Setting up a computer | A paragraph, wishes, or a file | The library's change is done |
| A first job | A person agrees to its paragraph, or the clock runs it | It is kept, thrown away, stopped or failed |
| [Supporting Vrooli](SUPPORT.md) | A person signs in or checks a payment | The apps read the signed answer, or the person can try again without paying twice |
| A computer joins | Its line was run there, and it knocks | A person compares three words and says yes with a level, or no |
| Moving an app | A person agrees to one plan | The new copy has answered and the old one stopped, or it went back |
| Saving app data | A person asks on the recovery page | Data Backup Manager finished the manual run, fully or partly, and each item's result is shown |
| Resetting one app | A person chooses Reset saved data on an app | The same release starts fresh with a kept copy, or the explicit deletion finished and its result is shown |
| Recovery sheet | A person presses for it | The words and the locked file are in their window, or no sheet was made |
| Bringing a house | A person agrees to one plan | Every app that can come has arrived or says why it stays |
| Giving back | A person types the computer's name | The provider confirmed that it is gone |
| Following | A screen shows the library | The screen closes |
| Giving a key | An app asks for one that is not here | The key store has it, and it was tried when that is free |
| Setting up another computer | Bridge brings the choices there | `readiness` there ends with 0 |

## A setting is written

Everybody who changes a setting names the fields and gives them to
`internal/operatorstate`. It reads the file, puts the fields in, checks the whole and
writes it in one step, under a lock.

- A field that a program does not know stays as it is.
- Two programs that change different fields at the same time both succeed.
- A result that is not valid is refused, with the field, and the file stays the same.

## A wish in the library

```mermaid
sequenceDiagram
  autonumber
  participant P as Person (screen · terminal)
  participant L as Library
  participant E as Engine (own process)
  participant C as Control plane

  P->>L: PlanChange (wishes)
  L-->>P: changes, what is lost, what is in the way, digest
  Note over P,L: Nothing has happened yet
  P->>L: ApplyChange (plan, digest)
  alt the plan is still the same
    L->>E: journal, then start
    L-->>P: change id
    E->>C: one step at a time, what others need first
    P->>L: GetChange until finished
    L-->>P: each step, and the wishes that undo it
  else something changed, 15 minutes passed, or something is in the way
    L-->>P: refused, with the reason
  end
```

- An app that Vrooli cannot run without stays on. An app or part that others
  cannot work without is refused, and those others are named.
- A plan can add several apps. It sets up required helpers before their
  callers. When removing both, it takes the caller away first.
- A new helper starts in `when_needed` mode. An app a person selects starts
  in `always_on` mode by default.
- A computer can join before anyone chooses an app. When the person adds
  or enables one, the plan also names missing parts required by the core
  apps. Each part appears once, with the name of an app that needs it.
  Pairing alone and putting apps away leave those parts alone.
- The control plane saves that choice before starting the app. If the start
  fails, planning the same addition again checks the running state. A stopped
  app set to stay on gets a start step. An active app keeps running and a
  sleeping helper stays asleep.
- One change runs at a time on one computer.
- A shared part can be removed when no app needs it. What is stored in it stays:
  a wish to delete that too is refused, because nothing can do it yet.
- "Keep mine" stops the question about one new version of an app that was changed
  here. The next release is asked about again.
- A release that was used here and then failed is not tried again by itself. What
  was made with it stays as a kept copy until a person deletes it. A person may say
  "try again" for that release; a newer one is tried as usual. Where a kept copy
  lies is told only to a person who may change that computer.
- `ListChanges` reads the journal back, newest first. A change sums up as what the
  person asked for, never as what came along. A file that cannot be read is left
  out and logged; the rest of the list stays.

## A first job

```mermaid
stateDiagram-v2
  [*] --> Working: agreed, nothing is missing
  Working --> Ready: test report or verified changes
  Working --> Failed: no fix, or no answer
  Working --> Stopped: the person stops it
  Ready --> Kept: yes
  Ready --> Discarded: no
  Kept --> Undone: undo
  Kept --> Kept: undo refused, files changed since
```

- Tests run offline on a copy, in a protected process without the host home
  folder. Workspace Sandbox checks the selected driver and its process
  isolation backend at `GET /api/v1/driver/info` and again at launch.
  Older installations report the selected driver's capabilities in
  `/driver/options`. A driver that only tracks files cannot run this job.
  Use a toolchain available inside the sandbox and prepare dependencies
  that would normally be downloaded before starting.
- When every test passes already, no agent is used. "Tell me what fails" runs
  the tests without a helper or sign-in and names the failures when the test
  runner supplies names. If it only supplies counts, the report gives the
  command to see the details.
- A missing command, timeout or unrecognized result gives the next step to try.
  A fix needs a confirmed failing test. If fewer tests run after the change,
  the job stops before saving.
- When Agent Manager wants the yes itself, keep says where. An answer given there
  moves the run on here.
- "Save it, I will look later" saves only when every test passes, and can be
  undone. Otherwise it waits for a yes.
- A missing or signed-out agent gets a recovery action before the start.
  Helpers that may cost extra require an explicit choice. The payment guard
  covers commands that look like payments. The provider can still bill for
  model use.
- One job works on one project at a time. The same yes twice is one run.
- Projects are looked for in the home folder only: changed lately, with a
  repository and a test command we know, four folders deep at most. Links are not
  followed. On macOS, folders that make the system ask a question are skipped.
- A repeat runs `vrooli-onboarding job start … --wait` on the shared clock.
  Saving an enabled repeat first checks that the safe copy is ready and, for a
  fix, that the agent service and the selected worker are ready too. Missing
  readiness is refused with its reason rather than promised as overnight work.
  Turning a repeat off works without those services. The saved command for a
  fix checks the same helper, role and cost category; a change to any of these
  requires a fresh choice. The exit status tells the clock how the job went.
  The shared clock keeps its checked-until watermark and one due-time run
  identity in the runtime registry, so a recreated supervisor does not launch
  the same repeat twice. A shared computer needs a signed-in person to start it.

## Moving an app

```mermaid
stateDiagram-v2
  [*] --> Copied: put away, copied, back as it was
  Copied --> Placed: carried there and put in place
  Placed --> Answers: started there
  Answers --> Finished: the old copy stops
  Copied --> WentBack: any fault
  Placed --> WentBack: any fault
```

- Every step is written down before and after it is done, so a move that was cut
  off goes on. Until the new copy has answered, a fault goes back; after that it
  only goes on.
- The old copy and its data stay. What was saved in it while it moved is named at
  the end, and nothing is merged.
- Nothing at the other computer is replaced. An app that keeps something there
  already is refused.
- An app that keeps things in a shared part, such as a database, cannot move yet.

## Saving app data and resetting one app

- `/rules/recovery` shows **Save your app data** separately from **Keys and
  sign-in**. Saving previews the exact destination and manual plan, then starts
  Data Backup Manager's existing run. A lost reply reuses the same idempotency
  key; partial results keep the saved and failed items apart.
- Resetting one app goes through the normal library plan and yes. Default keeps a
  copy and starts the same release fresh; deleting data and copies needs an
  explicit consent before the reviewed plan. The app is stopped first, and an
  interruption leaves a record that restarts the release.
- A kept copy can be put back through a reviewed `GoBack` with its exact
  `data_copy`. Reinstalling a removed app still uses its kept or retained data.
- A mounted backup is restored into new folders by `HeldCopyService`; keys are
  recovered only through the credential authority. Details and limits are in
  [Backup and reset](BACKUP_AND_RESET.md).

## Recovery sheet

The window makes the words and sends them with the request. The computer runs
`vrooli credentials recovery export --all --record sheet`, then `verify` on the file, and
answers with the file. A file that does not open is not given. The words come in
on standard input, are never part of an answer, and are kept nowhere. The file is
deleted from the computer before the answer goes. For a joined computer the same
call goes over Vrooli Bridge.

## Bringing a house

One plan for every app of a joined computer, then one move after another to this
one, the helpers first. An app that is not here is added put away first.

Keys come before the apps. Every key a coming app can use, that is on the old
computer and not here, is asked for there (`MovingService.PackKeys`): locked
into a file with words made here for this once, and put in here with
`restore --only-missing`. A key that is here is never replaced, and is named. If
they cannot come, they are named as missing and the apps still come. The file is
deleted on both computers at once, and the words are kept nowhere.

- What stays, and why, is in the plan: apps every computer has, apps that are
  not in use there, apps that keep things in a shared part, apps in use here
  already, and apps this computer cannot have.
- The plan and what arrived are kept in `brought.json`, so a restart goes on
  where it was. One house comes at a time.
- Stop lets the app under way arrive or go back. No other one begins. The rest
  keeps running on the old computer.
- While the old computer does not answer, nothing is given up: it is asked
  again.
- Nothing is removed on the old computer and nothing here is replaced. An app
  that did not arrive is put back into the mode it had here.

## Changes that wait

They are made in order when the computer wakes. Each is planned again there: one
that would now do something else, or warns about something new, stops and asks to be
read. After seven days a change is dropped, and the message stays until somebody
clears it.

## Staying fresh

A screen asks `AwaitChange` with the revision it shows. The answer comes when
the revision differs, or after at most 10 seconds. Memory and "last seen" change
all the time and do not count as news. The site is asked for a new list only
while somebody looks at what can be added, and at most every 15 minutes.

## Is this computer set up

A computer is set up when somebody chose something and nothing needed is missing.
This is looked at when a change is done, and when a key was given. Once it was so,
it stays so: an app that is added later with a missing key is one thing that needs
you, not a new setup.

- A check that could not run is `not known`. For something needed, that is not ready.
- A check that is still running is waited for, at most a short while.
- Something optional that is missing is told, and stops nothing.
- A step that worked is not a check that passed. Both are said.

There is no saved place in setup. The first day goes on with the first thing that is
not there yet.

## A question of the set-up

`vrooli setup` never waits for a person. What it cannot decide, such as how to go on
when the saved keys are locked, it leaves as a question. While one is open, Home has
one item for each computer that asks, and it leads to the page of that computer,
where `ListOperatorInputs` gives the questions and `ResolveOperatorInputs` takes the
answers. A declined question is not open. A wrong passphrase is an answer that was
not taken, with a sentence, and the question stays. An error means that the answer
could not be tried. The answers of one call count together, or none does.

Joined computers are asked when the list of computers is made, and only those that
may be changed from here. One that is silent for a moment keeps the questions it had.

## A change runs in its own process

The change is a file, and a process that is not the server works through it. The
server may restart, also because the change restarts it.

- The process says every few seconds that it lives. When it does not, the change is
  shown as interrupted, and the next one may begin.
- Asking twice for the same change gives the same one.
- A step ends once: done, there already, failed, timed out, not for this computer, or
  held back by one that failed. `api/internal/engine/lifecycle.go` is the only place that
  moves a change or a step from one state to the next.

## Setting up another computer

```mermaid
flowchart LR
  C["who prepares it<br/>scenario-to-cloud"] -- "handoff" --> O["this app"]
  B["Vrooli Bridge"] -- "reads the handoff" --> O
  B -- "handoff apply, readiness" --> R["this app, over there"]
  R -- "rows and an exit code" --> B
```

Bridge reaches the computer. This app over there decides what a choice brings along,
and does it. Nothing of its settings is kept here.

## When something fails

| What | Then |
|---|---|
| The files of the apps cannot be found | Said, with what to repair. The rest works |
| The key store does not answer | Said, with the reason and the remedy. Not "no key" |
| Nobody is signed in on a screen | The encrypted store is offered |
| One step fails | What needs it is held back and named. The rest goes on |
| One file cannot be read | That row is `not known`. The rest of the list stays |

## Deferred flows

Integration Hub owns current OpenRouter connection metadata and explicit
bindings. Onboarding reads declared integration requirements but does not query
the Hub, compare scopes, or write bindings. Keep the step deferred until the
manifest-to-connection flow has an explicit owner contract; see
[Integrations](INTEGRATIONS.md).

## Cross-References

- [Architecture](ARCHITECTURE.md) · [Data](DATA.md) · [Domains](DOMAINS.md)
- [Screens](../SCREENS.md)
- [Runbook](../operations/RUNBOOK.md)
