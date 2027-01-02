# Brand Manager problems

## What belongs here

Record reproducible product limitations and unresolved cross-domain behavior with evidence, impact and an owner.

## What does NOT belong here

Keep completed changes in [Progress](PROGRESS.md) and operational recovery procedures in the [runbook](../operations/RUNBOOK.md).

## Entry template

Use a dated heading followed by the observed symptom, source evidence, available recovery, owner and acceptance test for a fix.

## Entries

### 2026-12-31 — Artwork separation needs visual review

Touching regions with the same color can form one layer. Inspect the extracted symbol against both light and dark backgrounds. Use the original whole icon or manually separate and adjust the affected regions. Image Tools owns the extraction logic. Preserve comparison fixtures when improving it.

### 2026-09-15 — Duplicate Aquila candidate records

Earlier imports recorded two rounds against the same original assets. The migration preserved all 140 candidate records, including these references. The picked candidate remains available. Filter set-aside records when comparing active concepts. A future merge operation should preserve prompts and avoid deleting assets still used by another attempt.

## Architecture Drift

The endpoint inventory does not enumerate all directly mounted handlers. Consult the [API reference](../reference/api-endpoints.md) alongside the generated inventory until both surfaces have a single discovery mechanism.

## Cross-references

[Seams](SEAMS.md) · [Testing](TESTING.md) · [Decisions](DECISIONS.md)
