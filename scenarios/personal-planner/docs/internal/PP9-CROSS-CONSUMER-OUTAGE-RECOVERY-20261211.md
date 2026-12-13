# PP9 synthetic Portfolio source outage and recovery — 2026-12-11

## Result

The PP9 rehearsal now sends three outputs from Portfolio's actual `portfolio-schedule-projection` CLI through Planner's mounted `/api/v1/portfolio-read/schedule/refresh` handler: both owner fixtures initially available; SEO unavailable while Content Desk advances to source revision 18; and SEO recovered at revision 7. Planner preserved SEO's last-good revision 6/item during the partial observation, adopted the healthy Content Desk revision, persisted that state across file-backed SQLite close/reopen, and recovered SEO as one item at revision 4. A separate synthetic accepted locked allocation retained its identity, date, time, duration, accepted state and lock through refresh, reopen and recovery.

The focused test passed: `TestPP9CrossConsumerScheduleOutageRecovery`. The runner also repeated the baseline `TestPP9CrossConsumerScheduleRefresh` successfully. Test SHA-256: `68b2cb604954f67280fe295ca86a415c60a1c24349493d4181c12569fe306fff`. Exact command, Portfolio revisions, evidence limits, both operator stances, and companion Portfolio note are in the [G11 PP9 outage/recovery receipt](../../../../../.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/G11-CROSS-CONSUMER-OUTAGE-RECOVERY-20261211.md).

## Boundary

All source observations and SQLite storage were disposable synthetic fixtures. No live source APIs, credentials, grants, services, current source rows, or calendar entries were accessed or changed. This does not establish live outage/recovery, deployed identity/transport, source authorization, or current source-item binding. G10/G11 and PP9 remain open at 15/17 in the 130–200h scope.

Operator stance: “...the most reliable setup is one where the agents are antifagile to our infra, meaning that all of the planning should still work just fine even if personal-planner or other scenarios are broken or experience downtime. But at the same time, I do want to make sure that all things we have planned to progress these projects are properly stored in a data-driven, ssot way and that the portfolio steward can see everything and that personal-planner can see it too.”

Operator stance: “Most problems are solved by removing patches and making the topology more pure and idiomatic. And we are trying to make Vrooli’s understanding of its own work operational: something it can query, execute, check, and improve.”

## Sanitized rejected schedule row round-trip — 2026-12-11

Extended the existing temporary Portfolio-to-Planner outage/recovery rehearsal
with one invalid draft reference. Portfolio's actual v2 CLI produced its
fixed rejection diagnostic without the rejected path; Planner's actual
schedule refresh handler preserved it during the baseline, a separate owner
source outage/advance, SQLite close/reopen, and recovery. The accepted locked
allocation's identity, date, time, duration, state, and lock remained
unchanged. The test asserts the diagnostic fields at every route stage.

Verification: `python3 -I
/home/matthalloran8/.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/tools/rehearse_cross_consumer_schedule.py`
passed both focused Planner route tests. It uses a temporary Portfolio root,
synthetic owner-work journal, and disposable file-backed SQLite. Exact
hashes/results and remaining limits are in the [PP9 G3 receipt](</home/matthalloran8/.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/G3-PORTFOLIO-PRODUCER-20261210.md#rejected-row-diagnostics-through-the-cross-consumer-outage-rehearsal--2026-12-11-1621-utc>).
