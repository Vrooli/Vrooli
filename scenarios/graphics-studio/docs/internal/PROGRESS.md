# Progress Log

## Documentation cleanup — 2026-09-07

Detailed historical entries were preserved byte-for-byte under the protected
runtime-home `plan_artifacts` entry:

```text
docs-cleanup-20260907-followup/scenarios/backdrop-studio/docs/internal/PROGRESS.md
```

The [repository preservation record](../../../../docs/internal/PROGRESS.md#documentation-cleanup-follow-up--2026-09-07)
locates original hashes and recovery copies. This condensation does not close
any issue or change plan status. Consult the preserved entries for unresolved
handoffs that have not yet been reconciled; historical passing counts do not
establish current validation.

## Historical milestones

- August 2026: catalog, treatment integration, surface taxonomy, and workbench
  implementation were developed; output-quality reviews exposed discrepancies
  between passing measurements and visual ship judgments.
- August 2026: vector generators, resemblance measurements, and producer
  declarations were added. Historical catalog gaps remain in the preserved
  reviews and the existing problems ledger until verified repairs close them.

Current known issues: [problems ledger](PROBLEMS.md).
Read live plan state with `plan-manager plans get <slug>`.


## Poster library migration and UI/API — 2026-12-15

- Moved poster composition into Graphics Studio: `catalog/poster-archetypes.json`, `catalog/poster-layouts.json`, `poster_library/` (model, renderer, content-addressed store, CLI and tests).
- Declared `poster_library` storage (`~/.vrooli/data/vrooli/graphics-studio/posters/`) and imported 19 works/versions plus 4 showcase sheets, including recovered earlier poster evidence and compiler-iteration contact sheets.
- Added read/streaming API (`GET /api/v1/posters`, version/showcase manifests and assets) and `/posters` UI page/nav item; added `docs/guides/poster-library.md` and Prompt Manager `poster-design` skill.
- Verification: `python3 -m poster_library validate` and `library validate` pass; `python3 -m pytest -q poster_library` 7 passed; Go `handlers/posters` tests pass; UI build and route/locale tests pass.
