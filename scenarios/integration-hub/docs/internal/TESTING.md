# Testing

Run API tests from `api/` and CLI tests from `cli/` with race detection. Tests use synthetic identities, fake Credential Authority, local HTTP servers, temporary directories, and SQLite; tests must not contact real providers or use real credentials.

Requirement tags link behavior to `requirements/01-core/module.json`; comprehensive Test Genie runs update the traceability snapshot. Unit Health validates surface policy, helper boundaries, coverage, and execution. Quality Health validates strict Go lint baselines. Security, API, storage, docs, and lifecycle phases remain required for release readiness.

Do not assert only HTTP status: verify owner isolation, no secret reflection, idempotency, binding/scope checks, fixed destinations, freshness, concurrency limits, and previous receipt preservation.
