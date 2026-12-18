# PP9 current-tree cross-consumer rehearsal — 2026-12-11

## Result

The synthetic Portfolio-to-Planner rehearsal passed against the current shared
tree. It ran Portfolio's standalone `portfolio-schedule-projection` CLI over a
temporary owner-work journal and exercised Planner's actual
`TestPP9CrossConsumerScheduleRefresh` handler test. No source API or live
schedule entry was read.

## Evidence

Command, run from the repository root:

```sh
python3 /home/matthalloran8/.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/tools/rehearse_cross_consumer_schedule.py
```

The output reported `portfolio.schedule` v2 available/partial, zero synthetic
legacy events and roadmap windows, and both fixture owner items:
`content-desk:intent-review-7` and `seo-optimizer:seo-verify-4`. Repeated
producer reads had the same schedule revision
`sha256:14614778700776a1e06a2edc4555ac6ff88e40cd51b9efcf6f31a8888babb21c`
and the same owner-work revision within the run. Content Desk was observed one
hour before the run and reported fresh; SEO was observed 48 hours before and
reported stale. Planner's accepted locked synthetic allocation remained
unchanged (`2026-12-15`, 10:00, 45 minutes). The nested Go test passed.

## Boundary

This demonstrates fixture-to-producer-to-mounted-consumer composition only.
It does not prove current source-row identity, live authorization, deployed
transport, or owner/Planner recovery during a real outage. Full run evidence
and hashes are in the [PP9 schedule-integration receipt](../../../../../.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/G11-CROSS-CONSUMER-REHEARSAL-20261210.md#current-tree-cross-consumer-rerun--2026-12-11-1341-utc).

No Planner code, calendar record, credential, grant, or service changed.
