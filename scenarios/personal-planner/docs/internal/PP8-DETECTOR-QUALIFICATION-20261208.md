# PP8 shared browser detector qualification — 2026-12-08

## Qualification thresholds

These thresholds are frozen for the next qualification run before any further detector tuning:

- **Seeded-fault recall:** detect every seeded fault in the network, console, bounded-wait, duplicate-request, and temporal-flicker families (100% over this fixed fixture set).
- **Healthy-control false alarms:** zero detector findings across the fixed healthy controls below.
- **Actionable attribution:** identify the source path for a seeded console stack when present, and attribute temporal flicker to the transient capture. Never copy console message payloads into reports.
- **Runtime:** each real-browser collector/wait canary completes in under 1 second; temporal image analysis completes in under 1 second for its three-frame fixture. The missing-target wait remains bounded by the requested timeout and the test's 1-second ceiling.
- **Interpretation:** repeated network requests remain warnings until request intent/idempotency semantics exist. A warning is a detector result, not proof that repeating a request is incorrect.

## Fixed fixture matrix

| Family | Seeded fault | Healthy control | Expected attribution |
|---|---|---|---|
| Network | HTTP 503 and an aborted fetch appear in real Chromium telemetry; duplicate GET and POST application calls are reported | Repeated static image requests and distinct cursor queries produce no duplicate-request finding | Request URL/method for duplicate warning; request status/type for failed network evidence |
| Console | Real Chromium `console.error` is collected; runtime evidence emits a warning for an error with a stack | No error entry emits no console warning | Source path retained; private message text omitted |
| Waiting | A never-present selector fails within the requested bound | A delayed readiness control appears and passes | The wait step and its declared timeout |
| Flicker | A labeled three-frame steady-state sequence changes and returns to its initial image | Stable repeated captures and an ordinary unlabeled route transition produce no flicker finding | The transient middle frame |
| Preview continuity | A deliberately conditional preview renderer unmounts and remounts its canvas | The real stable preview retains the same canvas node through style changes | Mount/unmount counts from the preview probe |

This report records detector qualification, not participant usability or an application release acceptance. The second live scenario check is required before the shared detector is considered qualified for promotion.

## Current-run evidence

- UI Health `internal/visualhealth` and `internal/uiruntime` package suites passed uncached with loopback access: 232 ms and 117 ms. The duplicate-request matrix detected both duplicate GET and POST cases and returned no finding for its repeated-static-asset/distinct-query control. Flicker analysis detected the transient middle frame and returned no findings for its two healthy image controls. Runtime attribution retained the console source path while omitting `private-plan-value`.
- BAS focused real-Chromium canaries passed for failed network/console capture and bounded delayed/missing readiness. Latest test timings were 694 ms and 267 ms, within the frozen 1-second ceiling.
- BAS `StablePreviewWrapper` remount guard passed 1/1 in 1.1 seconds, including its deliberately faulty renderer negative control; the healthy preview retained the same canvas through both style changes.
- Live `ui-health validate scenario personal-planner --json` ran static checks but skipped runtime capture for all seven routes. BAS logs show `ExecuteAdhocWorkflow` returning 401. The available agent session has no authorized BAS execution grant, so this is not a healthy-control sample and does not satisfy the second-consumer runtime requirement.

The fixed analyzer controls produced zero findings. This is a fixture result, not a field false-alarm rate; participant and second-scenario observations remain required.

## Tested source identities

```text
563e6d2389acb0c995f6062e7e16f5d38df09290133bdf28ecc99a1955354b3a  scenarios/ui-health/api/internal/visualhealth/analyzer.go
806282ece20f2127e92f667fcf1ea98f0747ee51b32c652d17963ddee5b257a9  scenarios/ui-health/api/internal/visualhealth/duplicate_requests.go
b902e73c40191261357dcc43ea6acf2ad365e698819842765870e698414a4be2  scenarios/ui-health/api/internal/visualhealth/temporal.go
3c6d532d09daef5e61ed276e5a47a4aa0b1c3bc1e43c85e8462ae929e344d4d9  scenarios/ui-health/api/internal/visualhealth/analyzer_test.go
dc746b964e917292ab765f20744fe0f79bb651aa643d955df86703ab7822c89a  scenarios/ui-health/api/internal/uiruntime/runtime.go
028b703900ef18765aeded0506fc966aaddb5d67fdf44c95bb7deb3991cff559  scenarios/ui-health/api/internal/uiruntime/runtime_contract_test.go
6756d4eb2e2c3af37b213c4d550f3d13d7b08be916f9d5431ef5677e318c4dbb  scenarios/browser-automation-studio/playwright-driver/tests/integration/typed-action-semantics.test.ts
a5dbd3d63286fd62235d7f7ab71c1de55c3e5c63b93cb0bf51877143bdde2270  scenarios/browser-automation-studio/ui/src/domains/recording/shared/StablePreviewWrapper.test.tsx
```

## Remaining PP8 evidence

- Re-run this frozen matrix after the next detector change and attach machine-readable outputs.
- Exercise the shared runtime analyzer on a second authorized live scenario and include healthy controls there.
- Complete independent participant tasks, six-surface desktop/phone comparisons, calibrated reference judging, accessibility matrix, and RCL second-caller adoption/retirement evidence.

## Current-source requalification — 2026-12-08 12:36 UTC

Reran the real Chromium network/console and bounded-wait canaries, the UI
Health duplicate-request/flicker analyzer controls, and the BAS preview remount
guard against current source. All selected cases passed. The exact commands,
case counts, timings, source hashes, and limits are pinned in
`~/.vrooli/research/topics/personal-planner-maturity/runs/20261202-planner-maturity/quality/pp8/detector/PP8-DETECTOR-REQUALIFICATION-20261208.json`.

The browser canaries need host Chromium access; the sandboxed attempt failed
before assertions because Chromium could not create its sandbox host. The
focused Jest selection also disables its suite-wide coverage check because the
selection cannot meet the whole-file coverage floor. This rerun does not close
the second authorized live scenario, measured field false-alarm rate, or user
task gates.

## RCL HTTP status handoff — 2026-12-08 13:51 UTC

A review found that the shared RCL component executor consumed BAS console
counts and partial-resource lens reasons but ignored BAS's redacted network
artifact. An API response with HTTP 503 could therefore be present in the
capture telemetry without reaching RCL's `catalog.console_clean` finding.
RCL now requires the redacted network artifact and carries each HTTP 4xx/5xx
as a bounded, redacted `FailedRequests` summary containing only status, method,
and resource type. The existing resource-failure lens and console-error count
remain connected to the same gate.

Current-source verification passed:

```text
GOCACHE=/tmp/pp-current-rcl-cache GOTMPDIR=/tmp go test ./internal/componenttests -run 'TestBASCaptureExecutor(PreservesConsoleAndFailedResourceEvidence|FlagsHTTPFailuresFromRedactedNetworkEvidence)$' -count=1
ok react-component-library/internal/componenttests

GOCACHE=/tmp/pp-current-rcl-cache GOTMPDIR=/tmp go test ./internal/gates -run '^TestValidateConsoleCleanReadsTheCurrentReportOfTheLiveVersion$' -count=1
ok react-component-library/internal/gates

GOCACHE=/tmp/pp-current-rcl-cache GOTMPDIR=/tmp go test ./handlers/catalog -run '^TestStoryMeasurementsReadsTheDeclaredBehaviorOfTheSameCurrentReport$' -count=1
ok react-component-library/handlers/catalog

GOCACHE=/tmp/pp-current-uihealth-cache GOTMPDIR=/tmp go test ./internal/visualhealth -run 'TestAnalyze(DetectsTransientChangeInRepeatedSteadyStateCaptures|TemporalFlickerHealthyControls|DoesNotReportDuplicateStaticAssetsOrDistinctRequests|DetectsDuplicateApplicationRequestsWithoutAssumingIntent)$' -count=1
ok ui-health/internal/visualhealth
```

The RCL synthetic capture seeds a 503 and a 200; only the 503 appears in
`FailedRequests`. A separate gate case verifies that this 503 summary produces
a `catalog.console_clean` finding. The failed-resource lens, console error,
duplicate-request and temporal-flicker controls pass. The BAS preview continuity
guard also passes 1/1. This proves the seeded detector path, not a second live
scenario or a field false-alarm rate. The real Chromium network/console and
bounded-wait canaries remain the earlier 12:36 UTC qualification; the current
turn did not rerun Chromium. Independent task studies and PP5 device checks
remain open.

### Incomplete network telemetry fails closed

The RCL executor now requires BAS network lens `L5` to be `present` before it
accepts the redacted network artifact. Missing, absent, or partial telemetry
(including capture-budget truncation) blocks the story evidence instead of
letting unobserved requests read as clean. `TestRequireCompleteNetworkLensRejectsMissingAndTruncatedTelemetry` covers missing, absent, partial, and present states. Current focused component-test, console-clean gate, and catalog evidence-mapping packages all pass.

Current source digests after the final focused rerun:

```text
9f3daf62f11bb7dc07327d8a1c302fc73d1610b7ddc7517d8a8915d34288b4ed  scenarios/react-component-library/api/internal/componenttests/bas_executor.go
642949c81df7cd505ad41711fcf8615eb3c2e3fa2f9da45d2ec62491a5b8649c  scenarios/react-component-library/api/internal/componenttests/bas_executor_test.go
db880a78e4ee7fbc71584f4db96c510f045425415bcc71fc6e83e2888acffd12  scenarios/react-component-library/api/internal/gates/quality_gates_coverage_test.go

### Current-source gate recheck — 2026-12-08 14:43 UTC

Rechecked the detector owner tests against the current shared workspace. The
RCL focused capture tests pass with host loopback access; the same command in
the restricted sandbox failed before assertions because `httptest` could not
bind `[::1]:0`. The current RCL `console_clean` gate and UI Health duplicate
request / temporal flicker analyzer cases pass in the sandbox. This recheck
confirms the seeded current-source contracts, but does not close the BAS
second-authorized-live-scenario requirement or constitute Planner route
telemetry.

```text
GOCACHE=/tmp/pp-maturity-rcl-gocache GOTMPDIR=/tmp go test ./internal/componenttests -run 'TestBASCaptureExecutor(PreservesConsoleAndFailedResourceEvidence|FlagsHTTPFailuresFromRedactedNetworkEvidence)$' -count=1
ok react-component-library/internal/componenttests

GOCACHE=/tmp/pp-maturity-recheck-1-gocache GOTMPDIR=/tmp go test ./internal/gates -run '^TestValidateConsoleCleanReadsTheCurrentReportOfTheLiveVersion$' -count=1
ok react-component-library/internal/gates

GOCACHE=/tmp/pp-maturity-recheck-2-gocache GOTMPDIR=/tmp go test ./internal/visualhealth -run 'TestAnalyze(DetectsTransientChangeInRepeatedSteadyStateCaptures|TemporalFlickerHealthyControls|DoesNotReportDuplicateStaticAssetsOrDistinctRequests|DetectsDuplicateApplicationRequestsWithoutAssumingIntent)$' -count=1
ok ui-health/internal/visualhealth
```

### Sub-second real-browser collection gate — 2026-12-08 15:36 UTC

Review of the fixed threshold found the real-Chromium network/console canary
waited up to 1.5 seconds but did not assert the frozen sub-second collection
limit. The test now uses a 1-second deadline and fails if HTTP 503, aborted
fetch, or console-error telemetry does not arrive within that bound. The
delayed/missing readiness canary also retains its explicit requested-timeout
and sub-second assertions.

Current-source run: both real-browser canaries passed in 237 ms and 242 ms,
respectively. The UI Health duplicate-request and flicker/healthy-control set
passed 6/6 in 10 ms. RCL capture evidence, fail-closed network completeness,
current-report console-clean gate and catalog mapping tests all passed. Exact
commands, result counts, source hashes and the enforced bounds are recorded in
`~/.vrooli/research/topics/personal-planner-maturity/runs/20261202-planner-maturity/quality/pp8/detector/PP8-DETECTOR-CURRENT-SOURCE-RERUN-20261208.json`.

This closes the missing sub-second assertion and refreshes seeded evidence. It
does not close the second authorized live-scenario check (the available BAS
execution route still returns 401), a field false-alarm rate, or participant
usability/design acceptance.
```
