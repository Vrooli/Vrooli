# What is kept where, and what was replaced

One place for each fact, so that a later change does not make a second one.

| Fact | Kept by | Never again |
|---|---|---|
| How an app runs | `internal/operatorstate`: `apps.<name>.mode` | `enabled`, `auto_restart`, a stored core set, a value in the app's own file |
| Which shared parts are on | `internal/operatorstate`: `resources` | a setting in the project's file |
| What is kept on | worked out from the modes, every time | a stored list |
| Whether a computer is set up | `internal/projectstate`: the mark of configuration | an answer kept by a screen, or by the bootstrap mark |
| A change and how it went | the journal of the engine, one file per change | progress kept in a browser |
| A plan | nowhere: its id carries the wishes, its digest says what was read | a stored plan |
| Where a person is in setup | the first thing that is not there yet | a saved step |
| What another computer should have | the handoff, until that computer took it | a copy of its settings here |
| A key | the key store of the computer | any file, log or answer of this app |

The bootstrap mark and the mark of configuration stay two facts: Vrooli can be
installed without anybody having chosen anything.

## Gone on 25 December 2026

| Was | Is now |
|---|---|
| wizard, session, drafts, step model | `setup start`, `SetupService` |
| purposes and profiles | what a person wants, `setup wants` |
| core set, union, recommendation, optional apps that came along | `library list`, `library plan` |
| capabilities | `operator inputs`, for what an engine asks a person |
| acknowledged gaps | something optional is told, and stops nothing |
| the search in source code for who uses a key | a required key that is missing stops setup by itself |

## Still here, and until when

`ApplyService` and `OperatorInputsService` are a thin face on the one engine: they
plan and apply what is already chosen, with the same journal and the same runner.
Only the machines page of Web Console uses them, and its own contract carries their
messages.

**Gone when** that page works with these instead. Then both services, their
handlers, `internal/engine/plan.go` and `readiness` for other apps' screens can go.

| It calls | It will call |
|---|---|
| `GetApplyPlan`, `ReviewApply`, `StartApply` | `LibraryService.PlanChange`, `ApplyChange` |
| `GetApplyRun` | `LibraryService.GetChange` |
| `ListOperatorInputs` | `KeysService.ListKeys`, and what a plan says is in the way |
| `ResolveOperatorInputs` | `CredentialsService` |

When you replace something, delete the old way with its tests and docs, and add a
row only when somebody could build it again by mistake.
