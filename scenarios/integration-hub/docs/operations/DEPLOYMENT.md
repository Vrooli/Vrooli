# Deployment

## Current maturity

The scenario declares pilot maturity. The API and CLI build from their Go modules; service metadata declares the API port and health endpoint. Start, restart, and stop through `vrooli scenario` or the scenario Makefile so lifecycle identity and health checks remain authoritative.

## Readiness before production

Before production: provide a declared backup target and restore rehearsal for connection JSON and OAuth metadata; add versioned database migrations; reconcile storage declarations and runtime receipts; validate auth against deployed Web Console identity; review dependencies and OSV findings; and run the comprehensive scenario suite without blocking findings.

## Release steps

1. Run `scenario-dependency-analyzer deps approved validate integration-hub --json`.
2. Run `golangci-lint run ./...` and race-enabled tests in both Go modules.
3. Run Test Genie comprehensive suite and inspect every failed phase.
4. Restart with `vrooli scenario restart integration-hub`, then run one `vrooli scenario wait integration-hub`.
5. Confirm health and owner workflows in the deployed environment before promoting maturity.
