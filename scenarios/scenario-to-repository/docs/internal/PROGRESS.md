# Progress — Source repository

Historical details: `plan-artifacts/docs-html-progress-20260908/scenarios/scenario-to-repository/docs/internal/PROGRESS.md`. See the [runtime-home retention contract](../../../../docs/reference/storage-retention.md#control-plane-runtime-home-contract) for backup custody and readiness semantics.
Copied July 7 template history was removed from this scenario’s log.

Lifecycle log for meaningful scenario changes. Future agents read this
file to understand what changed without reconstructing history from git.

Append concise milestones when work lands. Keep detailed execution receipts
with the owning plan.

## Progress Log

| Date | Author | Status | Summary |
|---|---|---|---|
| 2026-12-07 | codex | done | Added the typed `DownloadVerifiedExport` server stream for persisted, owner-verified artifacts. It checks the requested digest and stored receipt, re-verifies one bounded byte snapshot, sends ordered 256 KiB chunks, and finishes with the archive digest. Artifact paths remain source-owned; `VerifyExport` now refuses a caller path that differs from the recorded path. Focused handler and archive tests pass with temporary module/cache files and no Git operations. |
| 2026-12-07 | codex | done | Source export assembly now refuses source drift and reserved-manifest collisions; verification checks each archived file against the exact manifest and file set. Focused temporary-filesystem tests passed without Git operations. |

## Entry Template

Use this table shape when appending entries.

```markdown
| YYYY-MM-DD | author | done | Concise summary of the completed change |
```

## Cross-references

- [`PROBLEMS.md`](PROBLEMS.md) — known issues, tech debt, and deferred work
- [`DECISIONS.md`](DECISIONS.md) — durable decisions and tradeoffs
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — system map
