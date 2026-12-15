# Open defects and deployment boundaries

This file tracks unresolved issues only. The redesign's current state and
acceptance gaps live in [PROGRESS.md](PROGRESS.md); feature-retention choices
live in [DESIGN-ADOPTION.md](DESIGN-ADOPTION.md).

## Supported-product boundaries

- **Process termination** (`SYSTEM-MONITOR-PROCESS-KILL`): no termination API
  exists. The UI states this explicitly and exposes no inert kill control.
  Any future implementation needs an authorized process-identity contract;
  see [process-monitoring requirements](../../requirements/09-process-monitoring-and-management/).
- **Authentication** (`SYSTEM-MONITOR-AUTH`): the API has no authentication
  middleware. Run only in a trusted local environment; networked deployment
  requires an owning security design.
- **Development memory storage** (`SYSTEM-MONITOR-MEMORY-LIFETIME`): SQLite is
  the runtime default. Explicit `SYSTEM_MONITOR_STORAGE_MODE=memory` is
  development-only and loses history on restart.

## UX and acceptance

The source candidate remains unaccepted. The DTI5 exact-build capture and DTI3
restart hold remain active. See [current proof and open gates](PROGRESS.md#open-proof)
and the [feature-retention decisions](DESIGN-ADOPTION.md#unresolved-feature-retention-decision).
