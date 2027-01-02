# Testing — Secrets Manager

## Test Surfaces

API and CLI use Go tests. UI uses Vitest with jsdom, a setup file, `renderWithProviders`, and V8 coverage. Test Genie owns the scenario suite.

## Required Commands

- `go test ./...` from `api/` and `cli/`
- `pnpm test`, `pnpm run lint`, and `pnpm run type-check` from `ui/`
- `test-genie execute secrets-manager --json` for lifecycle and cross-surface evidence

If the observer exits, run the wait command printed with the run ID. Check the terminal result of each phase. A successful unit phase alone does not qualify the browser or the installed service.

From the scenario directory, run `bash test/storage-parity.sh` for disposable PostgreSQL checks and `node --test test/extension_contract.test.mjs` for extension contracts. In `api/`, use `go test -race . -run TestDailyKeyCapStopsConcurrentBrokerCalls` to exercise competing budget reservations. Use fabricated inputs throughout. Record the [field checks](PROBLEMS.md) separately.

## Coverage Policy

The UI declares an 85 percent V8 coverage threshold. API and CLI coverage are evaluated by Unit Health. Do not lower a threshold to hide uncovered behavior.

## Test Architecture

`api/internal/testutil` and `cli/internal/testutil` guard against production imports. UI tests use `src/test-utils/renderWithProviders.tsx`. Direct non-deterministic dependencies should be moved behind injectable seams.

## Cross-References

- [Architecture](../concepts/ARCHITECTURE.md)
- [Performance](PERFORMANCE.md)
