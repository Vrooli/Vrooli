# Testing `@vrooli/api-base`

## Run the owner tests

From `packages/api-base`:

```bash
pnpm exec vitest run src/testing
pnpm test
```

The first command checks the shared test helpers. The second runs the package
suite. Use a focused test while changing one behavior; use the full suite when
the change affects public package behavior.

## Use shared helpers in scenario UIs

Import from `@vrooli/api-base/testing`:

- `installConsoleGuard` fails on unexpected console errors and warnings.
- `withExpectedConsoleErrors` scopes an expected error to the operation that
  produces it; unrelated output still fails the guard.
- `installJsdomTestEnvironment` fills missing jsdom browser APIs while
  preserving consumer-provided implementations.
- `renderWithProviders` and the other exports are listed in
  [`src/testing/index.ts`](src/testing/index.ts).

The helper behavior is tested once in `src/testing`. Scenario tests cover the
scenario's own behavior. Do not copy these helper implementations or add a
scenario test that repeats their contract. Keep a local mock only when that
scenario needs a distinct browser behavior.

Scenario UIs import the built package through their local `file:` dependency.
After changing package exports, build `api-base` before reinstalling that
consumer's dependency and running its tests:

```bash
pnpm build
```

Run that command from `packages/api-base`; then follow the consumer's own
dependency workflow. Do not build or install merely to work around a failed
test environment—first identify why the expected package artifact is absent.
