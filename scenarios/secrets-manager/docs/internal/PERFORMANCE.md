# Performance

## Budgets

An unlock includes password verification. Searching metadata should avoid decrypting the inventory. Save latency includes the durability cost of a transaction. Report those observations separately and include the verifier cost and storage mode.

## Current measurements

Run `go test -count=1 -v -run TestThousandLoginsSurviveInterruptedSave .` inside the API module. It uses invented logins and a disposable SQLite database. The test checks that a partially completed save cannot replace the committed record. Timings from a test-cost bcrypt verifier do not predict operator unlock latency.

## Known constraints

SQLite has a bounded connection pool. Close result cursors before nested queries. Avoid measuring during a parallel repository build unless contention is the point of the measurement.

## Regression procedure

Compare the same fixture, storage settings and verifier cost. Check the saved revision and restored payload after the interruption. Use Test Genie for scenario-level runtime evidence.

## Cross-references

[Testing](TESTING.md) and [troubleshooting](../guides/troubleshooting.md).
