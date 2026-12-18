# Progress — Prose Studio

Historical details: `plan-artifacts/docs-html-progress-20260908/scenarios/prose-studio/docs/internal/PROGRESS.md`. See the [runtime-home retention contract](../../../../docs/reference/storage-retention.md#control-plane-runtime-home-contract) for backup custody and readiness semantics.
Copied July 7 template history was removed from this scenario’s log.

Lifecycle log for meaningful scenario changes. Future agents read this
file to understand what changed without reconstructing history from git.

Append concise milestones when work lands. Keep detailed execution receipts
with the owning plan.

## Progress Log

| Date | Author | Status | Summary |
|---|---|---|---|
| 2026-11-12 | Codex | done | Exposed keep/reject/save actions on measured candidates with touch-sized controls and retry-preserved drafts; replaced the duplicate HTTP fake with api-core's shared test fake. Test Genie unit phase passes. |
| 2026-11-12 | Codex | done | Added persistent opening intake and categorization, optional Remote OK search, a reusable evidence bank, current-resume baseline and role-specific resume drafts with hostile review, and cover-letter practice. Focused UI/API checks and the Test Genie unit phase pass; private resume import and phone visual review remain operator-side follow-ups. |
| 2026-12-03 | Platform agent | done | Added a Prose-backed human-voice lane. Profiles may declare `privacy_class`; `prose-studio/human-voice` uses `write.human` with `INTERNAL` sensitivity and is the UI default for short-form generation. Existing profiles keep the `CONFIDENTIAL` default, and local-only/application-document paths are unchanged. Added a recorded short-form comparison harness (`evals/human-voice.primary.json`, `evals/run-human-voice-compare.sh`), which currently records the OpenRouter fallback because Prose access is waitlisted. Verified focused API/UI tests and a live default-profile generation through `write.human` → OpenRouter. |

## Entry Template

Use this table shape when appending entries.

```markdown
| YYYY-MM-DD | author | done | Concise summary of the completed change |
```

## Cross-references

- [`PROBLEMS.md`](PROBLEMS.md) — known issues, tech debt, and deferred work
- [`DECISIONS.md`](DECISIONS.md) — durable decisions and tradeoffs
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — system map
