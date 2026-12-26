# Vega presentation capture

This fixture harness captures **the actual, unchanged Vega frontend**, not a
reconstruction of its UI. It supplies authored responses at the browser network
boundary. It does not start a scenario, bind a server, collect host observations,
query live APIs, or write a database. Use it only for explicitly staged UI demos;
keep a visible `Demo data` label in compositions. It proves frontend interactions
and rendering only. Backend claims require independent real-runtime evidence.

The operator authorized fictional/mock presentation data on 2026-09-22 while
protecting Aquila and all remote-control infrastructure. Normal presentation
startup and Baseline Modes traversed optional live dependency reconciliation in
that assessment; Agent Manager was degraded. Reassess current code and runtime
before any later lifecycle action. This alternative preserves real UI without taking that
startup path. It is not a replacement lifecycle or a fake running scenario.

Copy `ui/` to an evidence directory (exclude node_modules, dist, coverage), point
its node_modules at the existing governed installation, and use the installed
Vite build with `--configLoader runner` in that copy. Build output stays in the
copy. Do not install packages or build shared packages. Hash source and output.

Run `capture.mjs <copied-ui/dist> <new-output-dir> <puppeteer-module-path>` using
an already installed Puppeteer and Chrome. Requests for fixture procedures are
answered in memory; local static assets are read from the supplied bundle; every
other request fails closed and is recorded. A fresh browser profile and disabled
service workers prevent persistence or proxy routing into live data. Capture
actions use the product's existing controls, navigation, hover, and scrolling.
Add `record` as the final argument to retain moving captures. The harness uses a
3200×2000 viewport at 200% browser presentation zoom; it leaves the app source
unchanged. Inspect the pixels, not just encoded dimensions: CDP screencasting with
deviceScaleFactor alone can produce padding instead of additional source detail.
The capture records timestamps and encodes at 30 fps; it does not guarantee 30
distinct captured frames each second.

The default `preview` run requires its Overview checkpoint. `record` requires
all five named checkpoints in the Overview → CPU diagnosis → chart → attribution
→ GPU journey; missing, duplicate, or unexpected checkpoints fail quality
review. Unsupported modes are rejected before an output directory is created.

Fonts must already be bundled locally. `dist/capture-font-map.json` maps each
original font request URL to `{ "file": "relative/local/font", "contentType":
"font/woff2" }`. Keep original font licenses. The browser never fetches them.
Bundle `validate.mjs` with the existing governed esbuild installation (resolve it
through Vite); set `nodePaths` to the original UI's node_modules. Run that bundle
on `responses.json` to check the current generated Protobuf response schemas.
Use `node --test world.test.mjs quality.test.mjs` for fixture consistency and
fail-closed regressions.

`incident-corpus.mjs` contains offline-only synthetic cases for idle swap vs.
thrashing, disk capacity vs. I/O saturation, transport degradation, high-CPU
controls, collector loss, and the two-machine in-flight switch and recovery.
Its tests validate internal consistency and expected evidence transitions; the
corpus is not host evidence, a diagnosis score, or served-product acceptance.
Run it with `node --test incident-corpus.test.mjs`.

The capture also writes `quality.json` and exits nonzero when any request is
denied or unfulfilled, an accepted request lacks an observed valid HTTP
response, an HTTP error is returned, a browser exception is
recorded, a named UI landmark never becomes ready, network/render settling
times out, or the visible landmark layout does not stay stable for 800 ms.
Each task wait budget starts at its triggering navigation or pointer action;
fixed sleeps after the action cannot hide slow rendering. Readiness
requires its named landmark to be rendered inside the viewport, not merely
present elsewhere in the DOM. The layout is sampled on each rendered frame. A landmark signature that
changes and reverses within 100 ms is recorded as a one-frame substitution and
fails the run, even if the page later settles. The capture retains
`request-events.json`; two same-method API calls to the same path within 100 ms
are flagged as duplicate activity, while ordinary polling outside that burst
window is allowed. The activity stream must align one-to-one with the retained
request audit by method and path+query; missing or misattributed events fail
closed so a dropped observer stream cannot disable duplicate detection.
Overview, dashboard-to-CPU, and GPU checkpoints also bind
their named readiness proof to the request-audit slice for that task: current
metrics for the overview, and detailed metrics, timeline, and process-snapshot
responses for the CPU route, plus detailed metrics and timeline responses for
GPU. A successful request elsewhere in the capture cannot cover a missing or
failed task request. These checks validate a retained
presentation run; they do not authorize or replace the held BAS capture route.
Each task slice must fit within the retained audit log. Response statuses and
request failures are joined to their originating browser request object, so
overlapping requests to the same URL cannot exchange outcomes. Malformed
observer collections or entries fail closed instead of being silently skipped.
`node --test quality.test.mjs request-audit.test.mjs` exercises the quality
decision logic and same-URL response attribution without opening a browser or
producing capture evidence.

DTI7 coverage is checked separately from presentation captures. The matrix
must use schema version 2 and name its exact build, catalog signal inventory,
signal/transition/consumer dispositions, typed evidence references,
independent review, and a disposition
for every native profile. The executable gate owns the required transition and
consumer inventories and requires every signal × transition × consumer tuple
to be explicitly required or excluded with a reason and evidence. This catches
omitted dimensions and rows structurally; reviewers still decide whether an
exclusion is valid. The checker reads signal keys from
the executable Go catalogs and compares them with the metric contract. Each
cell reference must identify its evidence kind, rooted path, SHA-256 digest,
checked scope, and independent assertion. The review receipt binds the
reviewer, decision, exact build, and matrix payload digest. The checker compares
the digest-verified outcome summary with the canonical incident corpus and
computes false-healthy and semantic-discrepancy counts from those outcomes.
It also requires every native profile slot named in the platform roster to be
qualified or explicitly excluded. The CLI verifies receipt bytes and bindings,
but does not authenticate the reviewer; reviewer identity and approval must be
established by the Research Desk review record.
Generate the required cell-set and false-healthy summary
with:

```sh
node check-telemetry-coverage.mjs <coverage-matrix.json> [summary.json]
```

The command fails closed on missing cells or evidence, incomplete signal
inventory, an invalid review receipt, unresolved native profiles, digest
mismatches, incomplete native roster, corpus outcome mismatches, or any
false-healthy outcome. Its
output is a structural gate: SHA-256 verifies file integrity, not that an
outcome summary came from a canonical product run. The unsigned receipt binds
fields but does not authenticate reviewer identity. Independent reviewers
still assess whether the declared matrix is complete, whether each referenced
artifact supports its cell, and whether outcomes reflect actual product runs.
The checker also does not turn synthetic replay, mocked UI tests, or cross-builds
into native qualification.
Run `node --test telemetry-coverage.test.mjs` for planted incomplete-matrix
regressions. The checked-in DTI7 artifact remains a draft until independently
reviewed; no native or served-product claim follows from this checker alone.

The gate's lifecycle cases are measured, measured zero, failed, unsupported,
stale, not yet sampled, invalid, and recovery. Its consumer paths are
collection, storage, API/CLI, history/charts, alerts, and reports. These names
are coverage obligations; they do not assert every combination applies. The
matrix must record and evidence a reason for every exclusion.

`world.mjs` authors one coherent fictional workstation. Changes to values must
remain internally consistent and use the current generated proto schemas.
Retain fixture responses, network audit, source/bundle hashes, and raw captures.
Never label these as real host metrics or end-to-end investigation results.
