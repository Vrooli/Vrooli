# Open defects and deployment boundaries

This file tracks unresolved issues only. The redesign's current state and
acceptance gaps live in [PROGRESS.md](PROGRESS.md); feature-retention choices
live in [DESIGN-ADOPTION.md](DESIGN-ADOPTION.md).

## Supported-product boundaries

- **Process termination** (`SYSTEM-MONITOR-PROCESS-KILL`): no termination API
  exists. The UI states this explicitly and exposes no inert kill control.
  Any future implementation needs an authorized process-identity contract;
  see [process-monitoring requirements](../../requirements/09-process-monitoring-and-management/).
- **Development memory storage** (`SYSTEM-MONITOR-MEMORY-LIFETIME`): SQLite is
  the runtime default. Explicit `SYSTEM_MONITOR_STORAGE_MODE=memory` is
  development-only and loses history on restart.

## Tasks

- **A task can run again when its queue is lost while it runs.** The queue
  process crashes or is stopped, the task's command goes on without it, and after
  5 minutes, when the claim runs out, the next queue starts the task again. With
  a systemd unit per task the next queue ends the first command before that.
  Without one (macOS, Linux without a user session) it cannot: a command shorter
  than 5 minutes runs a second time after it has ended, and a longer one runs
  twice side by side. The task is reported as done once. Seen with real programs
  on Linux without units; macOS is expected to do the same. The repair is
  written, not built in: a note beside the task's log names its process, and the
  next queue ends exactly that one, at once, before it starts the task again. A
  task still starts from the beginning then. What it cannot find is a command that
  leaves its process group, empties its environment and closes its output. Owner:
  `packages/capacity/schedule`.

- **The rule for a device at home exists twice.** `fromHome` in
  `api/internal/server/auth_policy.go` has a copy in Compute Manager
  (`api/internal/ownership/home.go`), whose test fails when one changes alone.
  Both move to `packages/api-core` after the install. A task that nobody named is
  also called by its typed command, which can hold a password. Both steps:
  `.vrooli/work/compute-manager-redesign/after-install/home-network.md`.

## UX and acceptance

The source candidate remains unaccepted. The DTI5 exact-build capture and DTI3
restart hold remain active. See [current proof and open gates](PROGRESS.md#open-proof)
and the [feature-retention decisions](DESIGN-ADOPTION.md#unresolved-feature-retention-decision).

## Tests

- **Tests in `ui/src/App.integration.test.tsx` can fail on a busy
  machine**, such as the process group evidence, CPU diagnosis and machine
  discovery ones. The likely cause is time: each opens lazily loaded pages, and
  most waits use the default limits, one second for a wait and five for a test.
  To tell this from a fault, run the test by itself.

## Overview animation

- **`ui/src/features/monitoring/motion/signal.ts` uses deprecated Rive calls.**
  Lint reports three errors there: `StateMachineInput`, `StateMachineInputType`
  and `stateMachineInputs`. The runtime will remove them in a future major
  version. Its replacement, already in the approved `@rive-app/canvas` 2.55.1,
  is data binding: load with `autoBind: true`, then set
  `player.viewModelInstance?.boolean('active')?.value`. That needs a new export
  of the art with a view model that has a Boolean property `active` driving the
  `Motion` state machine. The current `signal.riv` predates data binding, so the
  calls stay until then. Replace the art, its length and its hash together, as
  the motion folder's README says.
