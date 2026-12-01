# Asset update flow

Behavioral claims are current only within the specific checks in the register. Other guidance and unverified descriptions below are **design intent**, not claims of current implementation. See the [behavior claim register](../internal/TESTING.md#behavior-claim-register).

> The D · Nocturne workbench redesign changes the workbench UI, not this authored-source loop. The governed draft → validate → publish → compile → inspect sequence remains the implementation procedure. See [WORKBENCH-REDESIGN.md](../concepts/WORKBENCH-REDESIGN.md).

Use one governed draft for an asset change, then rebuild the consumer and inspect the rendered result. The checked boundaries are listed in [Testing](../internal/TESTING.md#behavior-claim-register); broader quality recommendations here are design intent.

## Run the scenario

From `scenarios/react-component-library`, run `make start`. Lifecycle owns compilation prerequisites, ports, health and installed CLI freshness. Use `make logs` for startup errors. Dependency installation goes through Scenario Dependency Analyzer.

## 1. Declare intent

Update the relevant `catalog/assets/` declaration when the intended capability changes. Catalog declarations and implementation source answer different questions; catalog gates compare them.

## 2. Open and edit a draft

```bash
react-component-library components draft-begin react-component-library:Button --json
cp "<returned-draft-source-path>" /tmp/Button.tsx
sha256sum "<returned-draft-source-path>"
react-component-library components content-set "<returned-component-id>" /tmp/Button.tsx --expected-sha256 "<returned-sha256>"
```

Use the returned component identity and draft source path. Record the digest before editing. Edit a temporary copy, then send it through `content-set`; use `--path story.json` or another draft companion name for that file. Never edit a release directory. A conflicting digest requires reading and reconciling the current draft. To remove a stray companion file from the draft, use `components content-delete "<returned-component-id>" --path <file>` (add `--expected-sha256` to guard it); it works on drafts only and refuses the entry source.

To abandon the whole draft (a stray scaffold, a draft begun on the wrong version), use `components draft-discard <library-id>`: it reports what it would do, and `--apply` removes the draft directory, clears the manifest's `draft` field and drops the draft's index rows under the library mutation lock. A draft that differs from the release it was begun from by anything beyond the version stamp and whitespace (the dependency lock and preview image are re-derived and do not count) carries work and is refused with the files named; `--force` discards it anyway. A draft of an asset with no release always counts as work. The release itself is never touched.

## 3. Generate derived artifacts

`react-component-library catalog build --list-stages` lists catalog generation ownership. Run the applicable generator and check its output. Catalog generation is separate from package compilation and consumer bundling. Existing immutable dependency choices must not be silently repinned.

## 4. Validate only the changed asset

Before publishing, run `RCL_CATALOG_ASSETS=<asset-directory> pnpm run type-check:catalog` and `RCL_CATALOG_ASSETS=<asset-directory> pnpm run lint:catalog`, retaining their structured reports. Confirm the active draft version is among the compiler inputs and has no diagnostics; a failure from another inspected version must remain visible and be resolved separately, not mistaken for a clean draft compile. Then run `react-component-library components check <library-id> --version <draft-version> --json` for the focused source/type/contract preflight; this command does not invoke BAS capture.

A component draft must carry `usage-contract.json` with `componentId` and `version` matching that draft. `draft-begin` re-stamps an inherited contract; a legacy asset that has none starts its draft with the minimal contract (identity only), which you then extend in the draft. `components check` and `draft-publish` fail closed while the contract is missing, unreadable, or has stale identity. `draft-publish` stamps the immutable release version. A draft's own tests belong in `library/tests/<kind>/<asset>/<draft-version>/` (a folder named like the draft runs; one named for the unpublished release is skipped until it exists), importing `versions/<draft-version>/`; publishing moves that folder to the release version and rewrites those imports, and refuses (leaving the draft whole) if the release folder already holds a file of the same name. Publish is idempotent: a retry after success, with no draft left, answers `Already published X; nothing changed.` without running any proof, when the latest release was published from the draft the request names (or from any draft within 30 minutes if it names none); anything else still fails with `an active prerelease draft is required`.

Every browser run, from `components test`, a publish proof, a sweep step or a gate's capture, goes through one queue inside the API, so no caller needs a lock of its own and none should take one. The queue admits `RCL_BAS_CONCURRENCY` runs at once (default 2, measured: see the 2026-11-26 throughput entry in the effort LEDGER), serves waiters first in, first out, and lets a run that is alone borrow the free slots to capture its stories side by side. A run that waited behind a run for the same inputs serves that run's report instead of repeating it. A report names the source revision it measured: the run reads the revision before the first story and again after the last, and when a `content-set` landed in between it is repeated (twice at most) instead of stored, so a report never mixes readings of two revisions; a source that keeps changing fails the call with `aborted`. `components test` and `draft-publish` print where they stand on stderr while they wait (`component test queue: position 2 of 3 waiting (2 of 2 slots busy)`) and say nothing when they start at once. `GetComponentTestQueue` returns the same view.

A corpus sweep belongs to the server, not to the command that started it. `components sweep` starts it (or joins the one already running for the same `--component-id` filter), waits by polling its status and prints a progress line whenever it changes (`sweep cts_...: 42/301 done (passed 40, failed 2, blocked 0), now Alert@1.0.8`), and exits non-zero only when the answer is incomplete: blocked, interrupted, cancelled or recorded errors. Failed verdicts are listed under "Needs attention" and are the answer itself. Ctrl-C or a client timeout stops the waiting, never the sweep; `--no-wait` returns the sweep id at once. `components sweep-status [<sweep-id>]` reads progress (the newest sweep without an id) and `components sweep-cancel <sweep-id>` stops it after the version in flight. A sweep is durable per version: after a cancel, a block or a server restart it reads `cancelled`, `blocked` or `interrupted` and `components sweep --resume` continues it, retesting only untested and blocked versions.

`react-component-library components test <library-id> --version <draft-version> --json` is a separate operation that invokes BAS story capture; it is not an offline validation command. Run it only when the exact capture target and BAS route are cleared for capture. If capture is paused, do not invoke it as a substitute for preflight. A zero-input, missing-result, or unmeasured capture is not a behavioral pass. `asset check <catalog-id>` provides the broader aggregate without writes and reuses existing evidence; stale generated files or test evidence remain stale. `asset record-check <catalog-id>` is the explicit write path that refreshes generated files and records scoped gates. Appearance gates may capture, so use it only after capture clearance. Historical corpus failures must be dispositioned rather than hidden by exemptions.

Catalog gate commands follow the same read/write boundary: `catalog gates <gate>` inspects and returns findings without persisting evidence or starting BAS capture; `catalog record-gate <gate>` explicitly persists evidence and can capture for appearance gates. Use the recording command only when durable evidence is intended and its exact capture route is cleared.

## 5. Publish

```bash
react-component-library components draft-publish react-component-library:Button --json
```

`draft-publish` is the only step that both checks and tests. It runs, in order:

1. the draft check (source, type, contract, catalog generator for this asset, and the `story-retirement` stage, which fails a draft that drops a story that had interactions, a non-`visible` expectation or a specimen without listing it in `story.json` `retired`);
2. the preview bundle compile;
3. the draft's component test in a real browser, refusing the publish if any result did not pass. This is the authored-story gate: a story the browser cannot run never becomes a release, and `library/jsdom-browser-only.json` does not excuse it, because that list only exists for what jsdom cannot measure;
4. the publish itself, which freezes the release and re-derives only what that release changes (the asset's manifest, lock, story contract, its own `package.json` export entries and the release-hash ledger);
5. the release's own component test, so the new latest has current evidence the moment it exists. Evidence is not copied from the draft: a report is keyed by the version's source revision, and publishing changes that revision, so a copy would claim a measurement of bytes that were never rendered.

Steps 3 and 5 start BAS capture, so `draft-publish` needs the capture route cleared, like `components test`. A publish whose step 5 cannot complete still succeeds (the release is immutable) and logs it; the evidence gate then reports the release as untested.

Resolve reported draft failures and retry the owning operation. A published successor is immutable. A major import resolves only a compatible released version, so opening a draft alone does not change the running app's package import.

## Edit, rebuild and look

Run these steps from the repository root after publishing a library change:

```bash
(cd packages/react-component-library && pnpm build --runtime --strict)
(cd scenarios/react-component-library/ui && node scripts/design-token-generate.mjs)
(cd scenarios/react-component-library/ui && node scripts/library-pins-check.mjs)
(cd scenarios/react-component-library/ui && node scripts/experience-routes-check.mjs)
(cd scenarios/react-component-library/ui && ./node_modules/.bin/vite build)
react-component-library page inspect react-component-library / --wait-selector '[data-testid="catalog-asset"]' --json
```

The strict package build compiles source and declarations into a disposable
candidate, publishes a verified immutable artifact, and materializes the
compatibility facade only after validation. The Vite build then replaces the
bundle served by the running production UI server. A browser refresh alone
performs neither build. For a stopped or stale API/CLI, use `make start` from
the scenario directory. Inspect the returned `screenshot_path` and DOM/source
report; do not infer appearance from a successful build.

The package build measured 11.809 seconds on 2026-09-08 (a dated observation, not a budget). It reported no broken version imports. Measure it again on another machine rather than treating that cost as a guarantee.

For a shared-token change, publish BaseStyles first; generate the Tokens successor to a temporary path with `--tokens-out <file> --tokens-version <draft-version>`, write it through `content-set`, and publish it. Then run the steps above and `node ui/scripts/design-token-generate.mjs --check` from the scenario root. The generator will not alter an immutable Tokens release for you.

For a UI-only change, the Vite build and capture suffice. For an app-local token probe, save `ui/src/app-tokens.css`, change `--layout-field-wide` from `11rem` to `18rem`, build the UI, and capture `/`: the header search field widens. Restore the saved value, build again and capture the restored UI. This reversible example exercises the same served-bundle boundary without creating disposable library releases. It was executed and captured on 2026-09-08.

## Adoption obligations

Use `adoptions obligations <scenario> --json` and `adoptions preflight` before changing a consumer. The target UI manifest chooses owned locations. Linking, ejection, token synchronization and publication are distinct operations; use their CLI help and the [token contract](../reference/token-contract.md).
