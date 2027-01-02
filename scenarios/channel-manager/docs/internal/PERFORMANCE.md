# Performance checks

Detect regressions in workspace load, editing and recovery before increasing campaign volume.

## Budgets

The workspace write path limits the entire request to 8 MiB. Count embedded images, inactive campaigns, conversations and activity when evaluating that limit. Leave enough room for further edits.

## Current Measurements

There is no measured production latency baseline. A lifecycle health response does not measure time to usable content.

## Known Constraints

The writer queues complete snapshots. Slow asset checks can delay later edits. Long histories increase the cost of every save. SQLite is configured with a single open connection.

## Regression Procedure

1. Measure first content and first usable action in an empty and a populated isolated workspace at desktop and phone widths.
2. Save several drafts while a service lookup is pending. Record request sizes and time until the last write commits.
3. Compare the saved revision and post order after reload. Check that delayed saves or rejected payloads leave the latest edits recoverable.
4. Report fixture size, build, viewport, timings and any unavailable measurement alongside the run.

## Cross-References

[Signals](../operations/OBSERVABILITY.md) · [Verification](TESTING.md)
