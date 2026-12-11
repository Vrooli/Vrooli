# Progress

- Built the Model Studio API, embedded dashboard, and CLI.
- Added the PRD and requirements registry.
- Wired standard health, preflight, and server lifecycle.
- Added structured logging and security headers.
- Added fake-forge API tests and CLI tests.
- Verified live start, dashboard, report, compare, adapter check, adapter
  materialize, dataset verify, and engine qualify.
- Added durable job progress (`jobs watch`, `jobs logs`) with an SSE proxy and
  dashboard watch dialog.
- Added a derived lineage graph and interactive SVG.
- Added per-case experiment drill-down with base/candidate outputs.
- Added the training-capacity estimator and folded it into admission handoff.
- Added resumable interrupted jobs with checkpoint discovery and attempt increments.
- Added toolchain receipts, plan tool pinning, and run-time executable verification.
- Added shared-root worker registration, dispatch, claim, release, and studio projection.
- Added paired per-case statistics and a bootstrap confidence interval to experiments.
- Added image adapter handoff projection with the exact image-tools import-bundle command and owner receipt state.
- Added measured resource evidence to jobs: peak VRAM, wall time, throughput, rows/tokens, parameters, and abliteration strength read from the durable training/abliteration receipts.
