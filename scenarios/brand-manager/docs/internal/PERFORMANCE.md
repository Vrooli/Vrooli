# Performance

Diagnose startup delays separately from library rendering, editing and export costs.

## Budgets

The local lifecycle allowed 15 seconds for API readiness during the migration. The editor coalesces saves over 180 ms. These are implementation limits. There is no measured end-to-end latency guarantee.

## Current Measurements

On 2026-12-31, a first migration exceeded the readiness window after copying the studies and projecting nine brands. A subsequent start resumed the import. In the same checkout, the race-instrumented migration rehearsal took 17.53 seconds before parallel study copying and 4.09 seconds afterward. Each run used the 756-file archive, 12 identities and 140 candidates. The test includes verification and differs from a normal warm startup.

## Known Constraints

Eight workers copy and hash the studies. The library fetches all saved documents and the complete app catalog. Inline images multiply payload size across large versions. Large exports and display effects also consume browser memory. The flat fallback remains useful when graphics acceleration is unavailable.

## Regression Procedure

Repeat the [migration rehearsal](../operations/RUNBOOK.md) on the same source. Record cold and warm timings separately. In a browser, record workspace and catalog transfer sizes, time to library readiness, scroll behavior, layer editing latency and export time. Repeat at phone width with reduced motion and without hardware acceleration.

## Cross-References

[Testing](TESTING.md) · [Data](../concepts/DATA.md)
