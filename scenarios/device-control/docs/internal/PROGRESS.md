# Device Control changes

Keep the latest customer-visible milestones here. Use [open issues](PROBLEMS.md) for the missing proof and [decisions](DECISIONS.md) for tradeoffs. Earlier platform experiments remain in [the research archive](goal/device-control-maturity/archive/) and repository history.

## Progress Log

| Date | Author | Status | Summary |
| --- | --- | --- | --- |
| 2026-12-17 | Codex | Implemented | Device Control owns browser and device execution. Imported local workflows, execution records, recordings and their artifacts. [Recovery](../operations/RECOVERY.md) checks database and media independently. |
| 2026-12-17 | Codex | Verified locally | The local operator opens Studio without signing in. Ordinary agents can use an isolated browser. Sharing a personal tab and completing account consent stay with the person. See [access](SECURITY.md). |
| 2026-12-17 | Codex | Implemented | [Studio](../../DESIGN.md) provides device selection, live supervision, a unified Library, run reports and schedules. The editor turns a recorded interaction into a reviewable revision. |
| 2026-12-17 | Codex | Verified on fixtures | Reopened an isolated page after eight hours without a viewer. Tested human takeover, browser actions, recording, Android emulator control and a local desktop fixture. [Qualification limits](PERFORMANCE.md) apply to each environment separately. |
| 2026-12-17 | Codex | Verified on fixtures | [Independent verification](../../verification/RELEASE.md) delivered a bounded evaluation with a synthetic purchase and retrievable evidence. A fresh worker still needs approved compute, isolation and settlement before a public sale. |
| 2026-12-17 | Codex | Verified locally | Rehearsed capture, retained startup, a fresh managed-browser action and a return to source on a separate instance. Follow the [release checklist](../operations/DEPLOYMENT.md). |

## Add a milestone

Record the date, author, what changed and where someone can reproduce the result. Distinguish installed builds, fixture checks and real provider use. Link to the owning procedure instead of copying a transcript here.
