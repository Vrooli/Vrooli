# DC7 suite runner

`go run ./cmd/dc7-suite` validates the frozen DC7 YAML manifest without device
calls. Add `--execute` only after Device Control is lifecycle-started, the exact
target has been inventoried, and the reset packages have been verified.

```sh
go run ./cmd/dc7-suite \
  --suite /home/matthalloran8/.vrooli/research/topics/device-control-and-ambient-devices/runs/device-fast-control-20261201/evidence/DC7-SUITE-v0.1.yaml \
  --api http://127.0.0.1:<device-control-api-port> \
  --expected-build-identity <lifecycle-selected-build-identity> \
  --expected-start-operation-id <lifecycle-selected-start-operation-id> \
  --device <exact-device-id> \
  --target api36-emulator \
  --home-package <observed-launcher-package> \
  --youtube-package <observed-youtube-package> \
  --out /path/to/new-scorecard.csv \
  --summary-out /path/to/new-scorecard-summary.md \
  --execute
```

For a standard/compressed measurement, run the first condition and keep its
CSV. Run the second condition with `--compare-with /path/to/first-condition.csv`
and a fresh `--summary-out`. Both invocations must use the same private
diagnostic key, for example create one with
`umask 077; openssl rand -out /path/to/private-anchor-key 32`, then pass
`--anchor-diagnostic-key /path/to/private-anchor-key` to each invocation. The
key file must be private (0600 or stricter) and at least 32 bytes. This appends
a stage-by-stage table using only exact eligible pairs and redacted per-anchor
set counts. Never publish the key. Supply one condition CSV per invocation: duplicate
task/target/route keys are marked ambiguous and excluded. Unmatched or rejected
rows remain visible in the denominator counts, and a zero-pair result reports
no admissible latency comparison.

For each task, the runner resets through a Device Control flow (Home plus the
declared start app), hashes a normalized semantic snapshot, runs the direct
route, and randomizes baseline/controller order using the recorded seed. A
paired attempt is skipped if its reset snapshot differs. CSV output is created
exclusively with mode `0600`; no screen text or images are written. Every result
keeps the Device Control run ID and both state fingerprints.

The CSV also emits `start_state_match_fingerprint` and
`end_state_match_fingerprint`. This measurement-only key compares normalized
visible anchors and selected/checked/actionability state while ignoring source
labels, class-only wrapper changes, duplicate serialized nodes, bounds, focus
churn, unlabelled structural wrappers, and non-actionable resource-ID-only
nodes omitted by compressed UIAutomator. Actionable resource IDs and explicit
selected/checked state remain in the key. Per-anchor diagnostics use keyed
HMACs, including the keyed full-state match fingerprint; summary output
contains only counts and overlap, never labels or raw UI text. A comparison
input is rejected before device calls if its CSV schema,
suite version, task, target, route, assertion, semantic source, key identity or
redacted digests do not match the frozen manifest and current key. This key is weaker
than the navigation-memory fingerprint and must not be used for replay. Reset
flows now expose the exact start foreground-package assertion separately in
`start_assertion_*`; terminal `assertion_*` remains the independent end
assertion. For a cross-source timing pair, require equal task/target/route,
equal nonempty start match keys, the same exact start assertion with
expected=observed in each row, and the same terminal assertion with
expected=observed plus a passed run. If those checks disagree, keep both rows
but exclude the pair. The key is a digest only; visible labels are not written
to the CSV.

Each row also records actual observation-call counts and aggregate microseconds
for standard UIAutomator, compressed UIAutomator, accessibility event channel,
and other sources. The paired summary reports each condition's source mix as
calls/microseconds in standard/compressed/event/other order, plus per-route
median per-row microseconds per call. The existing dump-fallback total and
snapshot reuse counters remain separate. Source time includes semantic reads
made during post-action verification, so it is a component of the stage timing
and must not be added to `observation_ms` or `verification_ms`.

`direct_agent_baseline` explicitly selects the existing local generative agent
planner; `decide_accurate_controller` selects the local semantic-option
controller. The independent v0.5 manifest marks Moto `return_home` terminals
as target-inventory expectations. Before validation or execution, the runner
binds those rows to the exact `--home-package` supplied from a fresh inventory;
without a valid package, it fails closed. Each result row and comparison table
therefore carries a concrete package, and paired rows still require an exact
typed terminal readback. Provider cost is reported from gateway evidence when available;
the runner never calls a hosted provider itself. A no-inference direct result
records `$0` provider inference cost and excludes hardware energy. Missing
usage or cost stays blank. The baseline is not a paid frontier service, and
these local comparisons must not be presented as a frontier-model comparison.

Stage metrics come from the Device Control agent run. The freshness column is
the greatest reported age among semantic snapshots consumed during the turn;
zero means the source reported current state or did not report an age.
`semantic_source` and navigation-memory fields are copied from the run when
available. The direct reset operation is recorded separately in `evidence_ref`
and excluded from route wall time; `wall_ms` measures the agent turn.

Semantic-option inference evidence also includes ordered opaque option IDs,
candidate IDs and accepted selection IDs in `semantic_option_ids`,
`candidate_option_ids` and `selected_option_ids`. No control labels or screen
text are copied into these fields. `model_calls` reports gateway-confirmed
provider calls; an attempted decision with no provider call report remains
blank rather than being counted as a successful inference.

`--summary-out` writes one comparison table with verified successes, attempted
tasks, authorization skips, median stage timings, inference attempts and
provider-cost coverage. Tasks skipped before any device call are excluded from
the attempted denominator. Cost is `unknown` if gateway evidence is missing.
A shared input-lease conflict stops the cohort after the first row to avoid
repeated false failures from one stale lock.

Every `--execute` invocation also requires `--expected-build-identity` and
`--expected-start-operation-id`, copied from the selected lifecycle candidate.
Before opening the CSV or making any task call, the runner reads `/health` and
requires readiness plus an exact match of both values. The actual IDs are
retained in each CSV row and the Markdown summary. A `--compare-with` CSV must
carry the same IDs, so a stale or differently served run cannot be paired.

The runner accepts a full multi-target cohort only with a separate, unique
exact `--target-device TARGET=DEVICE_ID` for every selected manifest target.
Reusing the same Device Control ID under two target names also fails. Bind the
freshly inventoried Home package with `--target-home-package`; bind Settings
and YouTube packages for targets whose selected tasks start there. For example,
the 30-task candidate requires three device IDs and all three Home packages,
plus the target-specific Settings/YouTube packages present in that manifest.
The runner rejects an unknown target key, a missing selected target binding,
any Device Control ID reused across target classes, or a single `--device`
applied to multiple target classes before creating output or calling Device
Control. Single-target diagnostics may continue using the
existing `--device`, `--home-package`, `--settings-package` and
`--youtube-package` flags. Offline validation checks the manifest shape only;
it does not discover devices or establish that package values are current.

Android ADB supports a direct `open_wifi_settings` route through one allowlisted
Settings intent. It reports success only when Settings is foreground and a
fresh semantic snapshot identifies the Wi-Fi page; this action is not offered
as an arbitrary deep link to the model planner.

For an explicitly selected target/task, `--capture-impact` asks Device Control's
production `/capture` owner for a screenshot immediately before and after each
suite route that starts from the launcher or explicitly launches/returns Home.
The route row's `capture_impact` JSON associates each capture with task, target,
route, AgentRun ID, the AgentRun's independently verified terminal, the
action-to-capture-request offset, capture-to-action-start gap (before capture),
and request-to-persist timing. `capture_reports` now includes these capture
reports as well as any reports produced by AgentRun. Capture identifiers,
hashes, screenshots, and video bytes are excluded from suite outputs; the
existing Device Control owner retains local artifacts under its own policy.
Capture calls are outside the agent's measured wall/stage timing and can add
substantial elapsed time to the overall command.

An explicit `--recording-seconds 1..60` requests one post-action recording for
each route row in that selected task; `--require-audio` sends the existing
audio-required contract to Device Control. This recording is correlated to the
preceding AgentRun and records its action-to-request and request-to-persist
timing, but it does not record the AgentRun itself or prove synchronized
capture/action timing. Keep this opt-in and select only a target/task whose
content is authorized for local capture. Unsupported audio or recording stays
an explicit capture failure with its unknown fidelity/drop fields; it does not
turn an action pass into a capture pass. No target FPS, geometry, playback,
A/V fidelity, drop count, speed, or showcase claim follows from source support.
