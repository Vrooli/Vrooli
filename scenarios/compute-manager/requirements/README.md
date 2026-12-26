# Requirements

One entry for each operational target in [PRD.md](../PRD.md), with the same number and text:
`COMPUTEM-P0-004` is OT-P0-004. Each names the tests that prove it.

- A validation with a `ref` is a real test. That test carries `// [REQ:COMPUTEM-P0-004]` on its first line.
- "Build tag rehearsal" or "Build tag compute_qualification" in its notes means that a plain `go test` leaves it out. See [TESTING.md](../docs/internal/TESTING.md#the-full-rehearsal). `out_of_band` marks proof that the suite can't make itself.
- "Missing" says what nothing shows yet, such as a real rental. It keeps the target open.
- Statuses are earned: a comprehensive Test Genie run writes them here (auto-sync). Never set one by hand.

Check with `vrooli scenario requirements validate compute-manager`.
