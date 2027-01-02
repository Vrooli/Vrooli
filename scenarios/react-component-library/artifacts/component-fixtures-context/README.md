# Component fixtures and evidence: state at wrap-up (2026-11-27 ~06:45Z)

Working record (charter, playbook, ledger, reviews, cleanup table):
`~/.vrooli/research/topics/experience-engineering/operator-experiments/rcl-component-fixtures-context-20261125/`

## Live (RCL restart 11, 06:26Z)
- **Fixture checks (`rcl-fixture-checks/v1`):**
  - Checks: render, size, touch, contrast, clip, contain, context and `words`. `words` judges what a user sees: hidden text is ignored, styled parts join (`Es<b>c</b>`), and a clipped split word still fails.
  - Readings: natural, widths 320/390, stress (48-char token), squeezed (shrinking flex row) and alias probes. The fixture well has a definite width.
  - Verdicts are Go-owned per row. Missing rows are unmeasured, never pass.
  - drawnHash covers SVG geometry.
- **Gates:**
  - `fixture-checks` counts failing natural/stress/squeeze rows in readiness.
  - `asset check` runs the real publish preflight on drafts (PUBLISHABLE means publish accepts).
  - Gates judge only the latest release (or the draft of a never-released asset).
  - Props come from the TypeScript compiler. Story coverage has specimen args, open sets and refutable `aliases`.
  - `raw-tone-text` gate.
  - Publish retires paid debt; the ceiling is in `library/story-gate-debt.max`.
- **Pipeline:**
  - Server-owned sweep (`components sweep`, `sweep-status`, `sweep-cancel`).
  - Runs recheck the source revision (no mixed reports).
  - Idempotent publish; own-test folders follow publish; `components draft-discard`.
  - Subpath imports in previews.
  - cli-core marks a handler-less verb unavailable instead of panicking.
- **Workbench:** environment toolbar on both the Fixtures and In Context tabs, words/squeeze/alias groups, and stale reasons.

## Operator regressions (Web Console, iPhone)
- **Causes:**
  - "Es/c", "Ta/b" and the split unread bubble: `overflow-wrap: anywhere` added to control labels during migration. The stress check rewarded it, and its remediation text even recommended it.
  - The bottom band: useViewportEnvironment keyed its frame on the status-bar meta, which Web Console changed to `default`.
- **Fixed and live in Web Console** (refreshed and restarted 02:17Z and ~06:40Z): Button 2.2.16, Pressable 1.0.8, ControlBase 1.2.3, OverlayActionBar 1.0.3, useViewportEnvironment 1.1.8 and StatusBadge 1.2.8.
- **Headless check at 390:** key labels and the unread bubble are whole. The iOS band can only be confirmed on the device.
- **Validation now catches the class:** the `words` check and the squeezed reading; Button 2.2.15 fails with 12 split-word findings.

## Not live yet: next session
- **v2 reading kind** (explicit `reading` field). The W3 UI parser is in `ui/src`; the W1 harness and w6 Go halves are unbuilt (plan in LEDGER). **Do not restart RCL until all three land together**, or the workbench fit rows read unmeasured.
- **Sweep:** `--scope latest` default (today it covers all 720 live versions). Sweep cts_1795747960026937114 was resumed after restart 11.
- **Draft ownership:** refuse writes to another agent's draft without `--take-over`. Collisions happened 4 times, including SearchInput 1.2.3 published untested.
- **Throughput:** about 2.4 min per asset; plan is one page load per story.
- **Cleanup:** about 60 latests still carry `anywhere` (owners in ANYWHERE-CLEANUP.md). The interim failing-latest list is in `sweep-r10-failures.md`.
- **Bug filed:** knw-1795746112853946583. Running consumers never receive shared-package fixes without `package refresh` plus a restart, and freshness omits the changed package.
