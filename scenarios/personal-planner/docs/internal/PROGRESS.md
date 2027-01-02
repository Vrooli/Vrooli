# Progress — Personal Planner

Lifecycle log for meaningful scenario changes. Append a row when work lands,
not while it is speculative. Detailed build records live with their effort
(for the redesign: `.vrooli/work/personal-planner-redesign/BUILD.md`).

## Progress Log

| Date | Author | Status | Notes |
|---|---|---|---|
| 2026-09-18 to 2026-12-11 | delivery agents | done | Domains built and proven: work, focus and actuals, goals and milestones, commitments, forecasts, review and learning, calendar allocations and proposals, workspace availability, integrations (fixture), sharing, portability, source intake, Portfolio projection; the first Observatory UI (since retired). |
| 2026-12-18 | backend tracks BW, BC, BG, BS | done | Contracts for the v4 redesign: work fields, steps, capture and composed Inbox with undo (BW); workspace preferences, calendar sources, calendar feed, day capacity and slot suggestions (BC); goal outlooks and pace, promises, weekly priorities, estimate ratios and padding (BG); machine activity over Vrooli Events and server-resolved open URLs (BS). |
| 2026-12-18 to 2026-12-19 | UI tracks | done | The v4 Observatory UI in `ui/src/observatory`: Today, Inbox (with Nooch handoff), Calendar, Goals, Review, Settings, drawers, capture, focus, day rollover. |
| 2026-12-19 | ui-debt-removal | done | Old UI deleted (174 files and dirs), Tailwind and 12 unused packages removed, shell ejection recorded, landmarks added with an axe sweep gate, docs rewritten to the current UI. |
| 2026-12-22 | planner placement | done | Passed un-done flexible blocks are kept as non-counting `missed` history on their original day and re-placed as new accepted blocks, so Today's "slipped" group and the Calendar no longer lose what slipped. Feed returns misses with `status: "missed"`; Today rows show a "moved to" link; capacity and the placer read only `accepted`. Covered by Go tests (`flexible_missed_test.go`, `TestFeedShowsMissedBlocksAsNonCountingHistory`) and UI tests (`groupToday`, `TodayPage`). |

## Entry Template

```markdown
| YYYY-MM-DD | author | done | Concise summary of the completed change |
```

## Cross-references

- [`PROBLEMS.md`](PROBLEMS.md) — known issues, tech debt, and deferred work
- [`DECISIONS.md`](DECISIONS.md) — durable decisions and tradeoffs
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — system map
