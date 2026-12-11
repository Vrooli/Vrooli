# Git Control Tower rendering and subscription work

## Changes

- Moved approved-change and provenance polling into `FileList`, which owns the
  run attribution derived from those queries. The root `App` no longer
  subscribes to those updates or rebuilds the run index on every refresh.
- Moved the health query to the active status header. Health polling no longer
  invalidates the root workspace render; the `app-interactive` mark is emitted
  by the health hook when the first result arrives.
- Changed `VirtualizedFileSections` to store one compact range per section or
  custom header and resolve rows on demand. The DOM remains virtualized, and
  the backing model no longer allocates a wrapper object for every file.
- Kept group drill-in stageability and agent-run file selection on indexed
  membership paths, and retained the exact/prefix history lookup index from
  the preceding pass.
- Moved branch-list polling out of the root `App` subscription and into the
  visible header. Health and branch results now survive quick responsive
  remounts, and health reads consume the query cancellation signal.
- Changed bulk diff invalidation to scan the repo-scoped diff cache once and
  match changed paths, instead of doing three cache scans per staged path.
- Batched proposal base-tree lookup and canonical blob reads with bounded
  `cat-file --batch` streams. Per-file clean-filter hashing remains separate;
  literal paths and the existing 8 MiB per-file / 64 MiB capture limits remain
  in force.
- Routed branch listing, sync status, and branch-operation metadata reads
  through the summary-only porcelain snapshot. These controls need branch
  fields and file counts; they no longer launch diff-stat work, read untracked
  file contents for line counts, or resolve author settings.
- Publish without a fetch reuses its initial status snapshot during the sync
  preflight. Publish with a fetch still rereads status after fetching.
- Unified desktop and mobile file search ranking. Each path now has its fuzzy
  score computed once, instead of a match pass followed by a second scoring
  pass in two separately maintained components; the 100-result cap is kept.
- Made the query cache the single owner of agent transcripts. The component no
  longer mirrors, deduplicates, and sorts a second event array; polling appends
  only the bounded page after the cached sequence.
- Indexed push-safety reports once per immutable report object: unique commit
  prefixes, blocker paths, staged paths, and summary counts now serve history
  rows without repeatedly rescanning the full report.
- Bounded aggregate push-safety tree output to 256 MiB per inspection. An
  oversized scan returns an explicit incomplete/unknown result. Tree records
  are parsed incrementally from bytes to avoid a full output string copy and a
  second array of per-file slices.
- Closed the agent attachment lifecycle: removed, cleared, abandoned, and
  upload-race attachments are deleted through an owner-scoped Agent Manager
  route. Sent attachments are retained. Cleanup errors remain visible and
  retryable, and typed not-found handling keeps idempotent retries distinct
  from storage failures.

## Evidence

- GCT `pnpm type-check`, GCT API `GOWORK=off go build ./...`, and Agent Manager
  API `GOWORK=off go build ./...` passed. `git diff --check` passed. No tests
  were run.
- `make restart` completed healthy. API and UI health reported the same build
  identity (`sha256:73c8223b50e24864433f651530679b94d923ccca1d0f3e7a83affda4e71e4c5f`).
- Agent Manager was restarted to activate its owner-scoped delete route; its
  health and startup recovery readiness are healthy. The 34 still-running
  pre-restart runs retained their status and session identities; three
  imported runs completed while replacement artifacts were staged.
- Current production UI entry: 1,393.51 KB (384.67 KB gzip). Vite still warns
  that the main chunk exceeds 500 KB.
- `performance-health audit run git-control-tower --workflow
  perf-grouped-changes` returned `AUDIT_OUTCOME_FAILED`: Browser Automation
  Studio requires an authenticated account. No before/after browser trace was
  available, so this change is not claimed as a measured trace improvement.

## Follow-up

Re-run the grouped Changes capture with an authenticated BAS account. Compare
FileList average and maximum commit time, dropped frames, Layout, and
UpdateLayoutTree against the 2026-09-07 audit before tightening budgets.
