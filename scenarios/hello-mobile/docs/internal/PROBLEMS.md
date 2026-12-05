# Problems — Hello Mobile

Persistent register of known issues, tech debt, and deferred work
specific to **this** scenario. Future agents read this file to avoid
re-discovering the same constraint.

This file ships empty in newly generated scenarios. Append entries as
they appear.

## What belongs here

- **Known bugs** that are real but not yet worth fixing
- **Tech debt** — workarounds that need a real fix later
- **Deferred work** — features descoped from a phase, with the reason
- **Architecture drift** — code/docs/tests that no longer line up with
  the intended capability map or boundary model
- **Constraints discovered the hard way** that aren't visible from
  the code (e.g., "this resource needs warm-up before the first call;
  see commit X")

## What does NOT belong here

- **Generic template issues** — those go in
  [`../guides/troubleshooting.md`](../guides/troubleshooting.md)
- **Open feature requests** — track those in PRD operational targets
- **Code comments** — if the constraint is local to one file, a
  comment there is more discoverable
- **Test failures** — fix them, don't document them

## Entry template

Use this shape so entries are scannable. Append newest at the bottom.

```markdown
### YYYY-MM-DD — short title

**Symptom:** What goes wrong, observable from outside the system.

**Root cause:** What actually causes it (or "unknown" if not yet diagnosed).

**Workaround:** What to do today to keep moving.

**Real fix:** What needs to happen for this entry to be deleted.

**Owner:** Who should drive the fix (or "unassigned").

**Refs:** Code paths, related issues, prior commits.
```

## Entries

### 2026-08-17 — Integrated Test Genie validation is queued without a terminal verdict

**Symptom:** Fresh run `20260817-035422-beba6cf8` remains `queued/active` beyond
its estimated duration, and the waiter returns without terminal JSON.
Current owner-state check (2026-11-24): the documented read-only command
`test-genie runs status hello-mobile 20260817-035422-beba6cf8 --json` returns
`not_found: run not found in index`. This does not establish completion or
closure; keep the result unknown until Test Genie recovers producer evidence.
A focused current Test Genie unit run first failed on a distinct local test
import (`20261124-044403-47eb68a5`); PT2 fixed that test as a separate issue.
The follow-up run `20261124-044914-bb82ae05` reached terminal PASS at L2. This
shows current unit execution can complete, but neither run recovers the missing
August result or its findings, so this historical item remains unknown.

**Root cause:** Shared Test Genie scheduling/worker state is degraded while
another agent changes the test-genie scenario; this is not a hello-mobile
application failure.

**Workaround:** The earlier passing targeted UI, API, CLI, build, and
requirements checks are historical. The current unit run passes at L2 but is
not an integrated scenario verdict. Do not infer completion of the August run.

**Real fix:** Test Genie maintainers recover the producer-owned record or
receipt for this run (or document why it is irrecoverable), reconcile its
findings, and address the scheduling failure evidenced by the run. If the
producer cannot recover terminal evidence, retain the disposition as unknown;
do not infer closure from age or a missing index row.

**Owner:** Test Genie maintainers.

**Refs:** Run `20260817-035422-beba6cf8`; plan mobile-delivery-ramps; 2026-11-24
read-only status lookup returned `not_found` as recorded above.

### 2026-08-17 — Phase 9 retry is queued by shared Test Genie admission

**Symptom:** Fresh run `20260817-094636-3bbc63e0` remains queued with
`last_progress_at` equal to creation after its waiter was allowed to run; the
parallel Android and desktop attempts were rejected as admission-saturated.

**Root cause:** Test Genie caller-queued capacity is saturated during the
parallel Test Genie workstream. The fixture itself passes its targeted
workflow, API, UI, build, and requirements checks.

**Workaround:** Keep the targeted evidence as the current implementation gate
and preserve the queued run identity. Do not infer an integrated PASS.

**Real fix:** Restore Test Genie worker scheduling, let the retained run reach
terminal state, and reconcile any findings manifest.

**Owner:** Test Genie maintainers.

**Refs:** run `20260817-094636-3bbc63e0`; plan
`mobile-delivery-ramps-implement-scenario-to-ios-complete`.

### 2026-08-17 — Integrated routed-storage proof cannot acquire storage-manager

**Symptom:** Hello Mobile run `20260817-120004-44f9247e` reached 19/21 phases,
but the storage phase failed and the workflow phase reported that routed test
isolation could not resolve the `storage-manager` API port.

**Root cause:** The shared Test Genie/storage-manager runtime was unavailable
during the server-owned run. This is infrastructure admission/setup state, not
an application-owned Hello Mobile storage implementation defect.

**Workaround:** Keep the scenario-local API, UI, build, requirements, and
experience-spec validation as the actionable gate, and use the integrated run
as evidence that the notes region binding is now covered. Do not claim a full
integrated PASS until routed storage is available.

**Real fix:** Restore Test Genie's routed-storage setup and rerun the retained
mobile validation suite.

**Owner:** Test Genie/storage-manager maintainers.

**Refs:** Run `20260817-120004-44f9247e`; plan
`mobile-delivery-ramps-implement-scenario-to-ios-complete`.

### 2026-08-17 — Shared lifecycle cannot start the fixture

**Symptom:** Fresh Phase 9 run `20260817-135349-efb7c62c` failed before phase
execution because lifecycle startup could not allocate ports.

**Root cause:** The shared resource migration currently lacks
`resources/sherpa-onnx/resource.json`; lifecycle startup fails before the
hello-mobile API or UI can be exercised.

**Workaround:** Keep the targeted hello-mobile API, UI, build, requirements,
and experience checks as the actionable evidence. Do not repair the shared
resource manifest from this scenario.

**Real fix:** The control-plane/resource migration owner must restore the
managed-resource manifest and verify lifecycle startup, then rerun the
server-owned suite.

**Owner:** control-plane/resource migration maintainers.

**Refs:** Run `20260817-135349-efb7c62c`; missing
`resources/sherpa-onnx/resource.json`; plan
`mobile-delivery-ramps-implement-scenario-to-ios-complete`.

### 2026-11-24 — Unit type-check referenced a missing local Input file (resolved)

**Symptom:** The focused unit phase failed type-check and coverage on the test
import `./input`, but no scenario-owned `input.tsx` exists. Production
`DashboardPage` already uses the shared released component.

**Root cause:** `input.test.tsx` was a copied local-primitive test that did not
match the production component boundary.

**Fix:** The test now imports
`@vrooli/react-component-library/Input/1.3.6` and asserts its public marker and
forwarded-ref/native-input behavior; no duplicate local primitive was added.

**Verified:** `pnpm --dir scenarios/hello-mobile/ui run type-check`; full UI
Vitest (109 tests); UI coverage (109 tests; 95.69% statements, 89.47% branches,
87.25% functions); Test Genie unit run `20261124-044914-bb82ae05` PASS at L2.
Existing Test Genie seam/coverage warnings remain; this is not whole-scenario
readiness.

**Disposition:** Selected current test finding 1 open → 0 open after owner fix.

**Owner:** Hello Mobile UI maintainer.

**Refs:** PT2 evidence `PT2-HELLO-MOBILE-TEST-GENIE-UNKNOWN-RETENTION.md`.

## Architecture Drift

Use this section for deferred findings from `architecture-lenses`.
Do not create a standalone architecture-audit report unless the work is
a migration handoff with a planned retirement path back into
`ARCHITECTURE.md`, `SEAMS.md`, or this file.

| Area | Drift | Maturity Impact | Real Fix |
|---|---|---|---|
| _None yet._ |  |  |  |

## Cross-references

- [`PROGRESS.md`](PROGRESS.md) — lifecycle log (forward-looking)
- [`SEAMS.md`](SEAMS.md) — boundary registry (load-bearing for tests)
- [`TESTING.md`](TESTING.md) — test patterns
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — generic-template issues
