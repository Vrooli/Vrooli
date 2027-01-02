# Video quality evidence

Run from the scenario directory with Lean 4.37.1 and Node. The second command compares the live UI selectors with Lean using the recorded audio measurements.

```sh
lean proofs/Trust.lean
node proofs/check.mjs ui/public/quality.js
```

The dashboard reads the newest valid integer score for each aspect on a cut. An omitted aspect leaves prior feedback visible. A complete audio measurement with true peak at or above 0 dBTP raises a listening prompt. Missing readings and readings below threshold both leave the prompt off. Neither constitutes certification. The test runs the actual JavaScript selectors against Lean outputs for pairs of scores, sparse comments, invalid and missing readings, threshold boundaries and every recorded audio measurement.

The Video namespace specifies a stricter contract for future production claims. Identity, immutable keys, confirmed use and matched cohorts are assumptions. Request IDs are scoped upstream and reused only for identical payloads. A delayed retry cannot restore a cleared vote. A blocker prevents support even when a score remains observable. Two positive pairs must come from distinct works. The model does not prove causal attribution, provenance, database behavior or equivalence of the Go trust endpoint. Dashboard scores are descriptive observations.
