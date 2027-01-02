# Asset update flow


> The D · Nocturne workbench redesign changes the workbench UI, not this authored-source loop. The governed draft → validate → publish → compile → inspect sequence remains the implementation procedure. See [WORKBENCH-REDESIGN.md](../concepts/WORKBENCH-REDESIGN.md).

Use one governed draft for an asset change, then rebuild the consumer and inspect the rendered result. The checked boundaries are listed in [Testing](../internal/TESTING.md#behavior-claim-register); broader quality recommendations here are design intent.

## Run the scenario

From `scenarios/react-component-library`, run `make start`. Lifecycle owns compilation prerequisites, ports, health and installed CLI freshness. Use `make logs` for startup errors. Dependency installation goes through Scenario Dependency Analyzer.

For source-current browser evidence while a shared token draft blocks the package
build, use `make start-authoring-preview` and stop it with
`make stop-authoring-preview`. Lifecycle builds a static snapshot for this
instance and serves it on loopback alongside its paired authoring API. Stop
and start the preview again after source changes. The production output stays
untouched. Only the production package build runs `tokens:check`, so use the
preview for development evidence and run the package checks before release.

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

Every browser run, from `components test`, a publish proof, a sweep step or a gate's capture, goes through one queue inside the API, so no caller needs a lock of its own and none should take one. The queue admits `RCL_BAS_CONCURRENCY` runs at once (default 2, measured: see the 2026-11-26 throughput entry in the effort LEDGER), serves waiters first in, first out, and lets a run that is alone borrow the free slots to capture its stories side by side. A run that waited behind a run for the same inputs serves that run's report instead of repeating it. A report names the source revision it measured: the run reads the revision before the first story and again after the last, and when a `content-set` landed in between it is repeated (twice at most) instead of stored, so a report never mixes readings of two revisions; a source that keeps changing fails the call with `aborted`. `components test` and `draft-publish` print where they stand on stderr while they wait (`component test queue: position 2 of 3 waiting (2 of 2 slots busy)`) and identify the draft and release browser runs separately during publish. A standalone test stays quiet when it starts immediately. `GetComponentTestQueue` returns the same view.

A corpus sweep belongs to the server, not to the command that started it. `components sweep` starts it (or joins the one already running for the same `--component-id` filter), waits by polling its status and prints a progress line whenever it changes (`sweep cts_...: 42/301 done (passed 40, failed 2, blocked 0), now Alert@1.0.8`), and exits non-zero only when the answer is incomplete: blocked, interrupted, cancelled or recorded errors. Failed verdicts are listed under "Needs attention" and are the answer itself. Ctrl-C or a client timeout stops the waiting, never the sweep; `--no-wait` returns the sweep id at once. `components sweep-status [<sweep-id>]` reads progress (the newest sweep without an id) and `components sweep-cancel <sweep-id>` stops it after the version in flight. A sweep is durable per version: after a cancel, a block or a server restart it reads `cancelled`, `blocked` or `interrupted` and `components sweep --resume` continues it, retesting only untested and blocked versions.

`react-component-library components test <library-id> --version <draft-version> --json` is a separate operation that invokes BAS story capture; it is not an offline validation command. Run it only when the exact capture target and BAS route are cleared for capture. If capture is paused, do not invoke it as a substitute for preflight. A zero-input, missing-result, or unmeasured capture is not a behavioral pass. `asset check <catalog-id>` provides the broader aggregate without writes and reuses existing evidence; stale generated files or test evidence remain stale. `asset record-check <catalog-id>` is the explicit write path that refreshes generated files and records scoped gates. Appearance gates may capture, so use it only after capture clearance. Historical corpus failures must be dispositioned rather than hidden by exemptions.

Catalog gate commands follow the same read/write boundary: `catalog gates <gate>` inspects and returns findings without persisting evidence or starting BAS capture; `catalog record-gate <gate>` explicitly persists evidence and can capture for appearance gates. Use the recording command only when durable evidence is intended and its exact capture route is cleared.

### Prove a layout contract in the story

Use a version-local story that renders the real component with representative props. For a boundary, constrain the available space so the condition occurs at every viewport. Put the expected behavior in the story description and use a browser `layout` expectation to measure it. Button's long-label story constrains the button to 12rem and checks its complete accessible name, centered content with at least 3px of inset, and an actually truncated single-line label.

A `layout` expectation selects the outer element with `selector`. Set `contentSelector` to a descendant and use `centered` to compare the opposing insets on both axes (2px tolerance), or `minInset` to set a floor on all four edges. Set `ellipsized` on a separate expectation that selects the text element. It verifies the computed single-line ellipsis styles and that the text is wider than its rendered box. These checks use the shared preview evaluator and require a real browser.

The canonical experience file records portable claims. Its `storyRef` selects an exact specimen version for reconciliation. Update that reference as part of promoting the experience proof to a new release. Before advancing CollectionPage's reference, retain the prior file at `experience/components/history/collection-page/<version>.json` so running consumers of that release keep their contract. Experience Manager reports a missing version as unverified. Major Button imports follow the supported major version while exact imports need a version change to pick up a release.

### Review Button in context

Run the [Button review tool](../../tools/button_review.py) against a running RCL API with Python Playwright and Chromium. It renders the published and draft versions with the same props, frame widths, themes, and interaction states. Review the save and destructive footers, the toolbar, and the pending transition before looking at the full story matrix. The toolbar uses a native search field to show relative sizing.

```bash
python3 tools/button_review.py \
  --api "http://localhost:$(vrooli scenario port react-component-library API_PORT)" \
  --published 2.2.16 --draft 2.2.17 --output /tmp/rcl-button-review
```

The review checks real keyboard activation and focus, the 44px coarse-pointer target, disabled activation, pending dimensions, and progress readability. Compare visual hierarchy and proportions in the resulting light and dark PNGs. Pending reserves room for a visible label when the caller passes `pendingLabel`.

### Review grouped actions

Use `ButtonGroup` when the caller supplies the controls and owns selection. It provides spacing, alignment, and wrapping. A segmented group uses `aria-pressed` on its buttons. Use `OverlayActionBar` through a drawer's `actions` prop when the footer owns action priority and a one-row overflow policy. Supply the primary action first and use short, verb-led labels. The overlay renders visible actions through Button and manages focus in its overflow menu.

For a group change, run the component preflight and browser test for its exact version. Review a Save/Cancel footer, a destructive primary action, a narrow frame with long labels, and overflow. Open overflow with the keyboard, move between items, and verify Escape closes the menu and restores focus. For segmented groups, verify activation transfers the pressed state. Review light and dark treatments at phone and desktop widths.

### Review a component as it appears in a product

Use this pass when the request is to make an asset ready for reuse. A green story matrix establishes specific claims about the rendered asset. The visual review establishes whether the asset works in the compositions people will actually build.

1. **Start with real usage.** Read the asset, its experience spec, and representative consumers. Write down what the component promises, what its parent supplies, and what changes across interaction states. Trace companion assets that draw their own version of the control. ButtonGroup owns layout. OverlayActionBar owns footer priority and overflow. Both can use the same Button treatment.
2. **Establish the baseline before editing.** Capture the current release in representative compositions with the neighboring controls present. Include a constrained layout, a state transition, and the themes the asset supports. Inspect the images at their intended reading size. Keep the rendered props, available space, theme, and state fixed when comparing versions. Review newly introduced stress specimens on their own.
3. **Design the showcase around decisions.** Lead with examples that help a consumer choose a variant, size, or behavior. Include ordinary usage, a meaningful alternative, and the interaction and constraint cases where failure is likely. Choose cases for the component category. For action groups, try a dialog footer, a compact toolbar, and a long-label row with overflow. Keep the exhaustive prop matrix for reference.
4. **Turn observed defects into checks.** Put the check at the layer that owns the failure. Shared layout assertions cover geometry such as containment and alignment. Asset stories prove promises such as the selected state changing, overflow staying within the viewport, or a pending label remaining legible. A failure caused by a shared renderer or control belongs at that shared seam. Run the browser checks against the exact final revision.
5. **Review the final render before handing it off.** Inspect the actual captures for alignment with neighbors, optical centering, visual hierarchy, contrast, and state feedback. Look for tiny, clipped, overstretched, or visually indistinguishable controls. Verify that the artifact opens from the operator's viewing surface. If an interactive embed is unavailable, provide screenshots and record the limitation. Report the evidence, any remaining defect, and the release and adoption status.

A useful review should explain which user task each showcase example represents, which defects were visible in the baseline, and what evidence shows that they were repaired. Button's original layout checks passed while the bevel and clipped pending label were still visible. The grouped-action examples exposed forced growth and a menu that escaped the viewport. Both are reasons to inspect the rendered composition before accepting a passing report.

### Review tabs

Review underline tabs in a real settings or detail panel and segmented tabs as a compact view selector. Use `Tabs` for new work. `ScrollableTabs` is a compatibility wrapper. Show overflow at a constrained width, including a selected tab near the end, and review an RTL strip when the component supports it. In the browser, prove selection and focus move together, the strip reveals the active tab without moving the page, and each tab with a panel has a valid ARIA target. Verify compact touch targets and inspect the selected treatment in both themes. Keep icons and counts alongside the label in at least one representative example. When a notification count conveys meaning, compose `NotificationBadge` inside the tab label, leave room for its indicator, and include the count in the accessible name.

Use the [Tabs review tool](../../tools/tabs_review.py) to check every authored story and assemble native-scale contact sheets in both themes. It also checks what the story actually rendered, including empty and single-item counts, 44px touch targets on both axes, active-tab visibility after a resize, clearance from the scroll fades, and whether the rendered icon stroke follows the tab label as selection changes. Inspect the sheets after the run. A story with an empty-state name must actually exercise an empty collection. In product contexts, horizontally scrolling tabs can have partially visible inactive neighbors. The active tab must stay clear and readable.

```bash
python3 tools/tabs_review.py \
  --api "http://localhost:$(vrooli scenario port react-component-library API_PORT)" \
  --version 1.3.9-draft.1 --output /tmp/rcl-tabs-review
```

### Review bottom navigation

`BottomNav` owns destination layout and selection. `AppShell` places it in a flow footer on mobile, outside the primary scroll region. In the BottomNav draft, `variant="bar"` is the default opaque surface. It covers the full width and includes the bottom safe area. `variant="floating"` opts into a rounded bar with a visible gap above the home indicator and space on both sides. The floating treatment defaults to a filled current item. Use `safeArea` to select the inset, a minimum floor, or an explicitly inset-free surface. On a fixed bar, the caller owns spacing at the end of its scrollable content.

In Workbench, select the BottomNav version, then open In Context on the phone preset. Choose the edge-to-edge, floating fixed, or floating flow story. Compare the five-destination bar, icon-only bar, and icon-only pill with an unread count on the same phone preset. The device frame supplies the real iframe viewport and passes its modeled safe inset to the component. Guides display the modeled boundary. Device presets are browser simulations, so native mobile runs still supply their own measured safe areas.

The draft supports one to five destinations. The zero- and six-destination stories assert the count diagnostic, and the runtime contract tests run those same fixtures through the evaluator used by consumer development builds. The consumer source check reports bounds for statically known arrays. Run `node scenarios/react-component-library/ui/scripts/check-usage-contracts.mjs --draft-contracts --roots scenarios/<scenario>/ui/src` to check source against active drafts. Run without `--draft-contracts` to check against released contracts. Arrays assembled at runtime are checked by the development wrapper when rendered with the matching component version.

Labels default to visible. Set `labelVisibility="hidden"` for recognizable icons in a compact bar. Each destination still requires a label for its accessible name. Give notification badges a short contextual `badge.label`, such as “4 unread messages,” so the count is also conveyed through the destination name.

Use [the bottom navigation review tool](../../tools/bottom_nav_review.py) with a running API. Add `--workbench` with the Workbench UI URL to verify the served phone preview and capture the actual device-frame renders. Review both variants on top of content and with simulated phone insets. Check viewport coverage and opacity for the bar, clearance for the floating pill, and 44px targets for both. Portal currently uses local CSS for a floating layout. Moving that use case onto the shared variant requires a released BottomNav dependency and a corresponding AppShell prop.

## 5. Publish

```bash
react-component-library components draft-publish react-component-library:Button --json
```

`draft-publish` is the only step that both checks and tests. It runs, in order:

1. the draft check (source, type, contract, catalog generator for this asset, and the `story-retirement` stage, which fails a draft that drops a story that had interactions, a non-`visible` expectation or a specimen without listing it in `story.json` `retired`);
2. the preview bundle compile;
3. the draft's component test in a real browser, refusing the publish if any result did not pass. This is the authored-story gate: a story the browser cannot run never becomes a release, and `library/jsdom-browser-only.json` does not excuse it, because that list only exists for what jsdom cannot measure;
4. one final preflight under the mutation lock, followed by a check that the draft browser evidence still matches the inputs. The publish then freezes the release and re-derives only what that release changes (the asset's manifest, lock, story contract, its own `package.json` export entries and the release-hash ledger);
5. the release's own component test, so the new latest has current evidence the moment it exists. Evidence is not copied from the draft: a report is keyed by the version's source revision, and publishing changes that revision, so a copy would claim a measurement of bytes that were never rendered.

Steps 3 and 5 start BAS capture, so `draft-publish` needs the capture route cleared, like `components test`. A publish whose step 5 cannot complete still succeeds (the release is immutable) and logs it; the evidence gate then reports the release as untested.

Resolve reported draft failures and retry the owning operation. A published successor is immutable. A major import resolves only a compatible released version, so opening a draft alone does not change the running app's package import.

To publish several independent drafts in one command, pass exact draft pins.

```bash
react-component-library components draft-publish-batch \
  react-component-library:Button@2.2.18-draft.1 \
  react-component-library:Tabs@1.3.10-draft.1 --json
```

The batch submits up to two publishes at a time through the same release gates. The API still controls capture admission and serializes release writes. The summary lists every outcome in input order, and a failure produces a nonzero exit after the other drafts finish. Retrying the same exact pins is safe. For custom release versions, per-asset changelogs, or an ingest parity waiver, use the single-draft command.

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
