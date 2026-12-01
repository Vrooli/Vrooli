/**
 * Test-only helpers shared across component and integration tests.
 *
 * Organized so consumers learn one import path and discover capabilities
 * via auto-complete. Production code MUST NOT import from this directory
 * — `eslint.config.js` enforces this via `no-restricted-imports`
 * (mirroring the Go-side AST guardrail at
 * `api/internal/testutil/no_prod_import_test.go`). The override block
 * for `*.test.{ts,tsx}` / `*.spec.{ts,tsx}` turns the rule off so
 * tests import from here freely.
 *
 * # What lives here
 *
 *   - `renderWithProviders` — render an element wrapped in QueryClient
 *     and i18n providers. Use this instead of bare `render()` so future
 *     provider additions (router, theme) propagate to every test.
 *   - `make<Domain>` factories — stable typed default test data with
 *     `Partial<Domain>` overrides.
 *   - `mocks/` — shared mock builders (the API surface). Inline
 *     `vi.mock(...)` factories invoke these so the contract lives in one file.
 *
 * # API mocking is intentionally NOT a helper
 *
 * Vitest hoists `vi.mock(path, factory)` calls to the very top of the
 * file — before any user imports run. A wrapper helper imported from
 * here would itself be in the temporal dead zone when hoisted code
 * tries to call it (we tried; the failure mode is a TDZ error). The
 * canonical pattern is therefore inline at each test:
 *
 *   import { makeHealthResponse } from "@/test-utils";
 *
 *   vi.mock("./api/health", async (importOriginal) => {
 *     const actual = await importOriginal<typeof import("./api/health")>();
 *     return {
 *       ...actual,
 *       fetchHealth: vi.fn().mockResolvedValue(makeHealthResponse()),
 *     };
 *   });
 *
 *   import App from "./App";
 *
 * `makeHealthResponse()` is referenced from inside the factory closure,
 * which runs when vitest resolves the mock — *after* imports are
 * initialised. The pattern above is hoisting-safe and preserves every
 * non-overridden export of `./api/health` via `importOriginal()`.
 */
import { createElement, type ReactElement, type ReactNode } from "react";
import { renderWithProviders as renderWithBaseProviders, type ProviderRenderOptions, type ProviderRenderResult } from "@vrooli/api-base/testing";
import { MemoryRouter } from "react-router-dom";
import { i18n } from "../i18n";
import { ThemeProvider } from "../theme/ThemeProvider";

/**
 * Renders with this scenario's providers: the shared api-base wrapper (query
 * client, router, i18n provider) fed this scenario's initialized i18n
 * instance, plus the ThemeProvider every page expects. Without the `i18n`
 * argument the base wrapper falls back to an empty `cimode` instance and every
 * "real locale" assertion fails.
 */
export function renderWithProviders(ui: ReactElement, options: ProviderRenderOptions = {}): ProviderRenderResult {
  const { withRouter, withoutRouter, routerEntries, initialEntries, initialIndex, route, ...shared } = options;
  const theme = options.extraProviders ?? ((children: ReactNode) => createElement(ThemeProvider, null, children));
  const useRouter = withRouter ?? !withoutRouter;
  // Use the same router installation as the scenario hooks and links.
  const extraProviders = (children: ReactNode) => useRouter
    ? createElement(MemoryRouter, {
      initialEntries: routerEntries ?? initialEntries ?? [route ?? "/"],
      initialIndex,
      future: { v7_startTransition: true, v7_relativeSplatPath: true },
    }, theme(children))
    : theme(children);
  return renderWithBaseProviders(ui, { ...shared, withoutRouter: true, i18n, extraProviders });
}
export type { ProviderRenderOptions, ProviderRenderResult } from "@vrooli/api-base/testing";
export { interp } from "./interp";
export { expectNoA11yViolations } from "@vrooli/api-base/testing";
// Note: HealthResponse is the *generated proto type* re-exported by
// factories.ts. Tests should always import it from here so a future
// schema change is one-import-update; consuming the proto package
// directly in tests fragments that contract.
//
// Domain-specific factories (Note, NotesListResponse, etc.) are NOT
// re-exported here — they live next to the feature they double for
// (e.g. `features/notes/mocks/factories.ts`) so deleting a feature
// folder takes them along.
export { makeHealthResponse } from "./factories";
export type { HealthResponse } from "./factories";
export {
  assertTransitionMatrix,
  validateTransitionMatrix,
} from "@vrooli/flow-runtime";
export type {
  MatrixRow,
  WorkflowTransition,
} from "@vrooli/flow-runtime";
export {
  replayTraces,
  validateTraces,
} from "@vrooli/flow-runtime";
export type {
  Trace,
  TraceStep,
} from "@vrooli/flow-runtime";
export {
  assertFormalArtifactFresh,
  assertFormalTransitionsReplay,
  assertFormalTracesReplay,
  transitionFromReplayAdapter,
  validateFormalArtifactFresh,
  validateFormalTransitionsReplay,
  validateFormalTracesReplay,
} from "@vrooli/flow-runtime";
export type {
  FormalArtifact,
  FormalArtifactTraceCoverage,
  FormalReplayAdapter,
  FormalArtifactTrace,
  FormalArtifactTraceStep,
  FormalArtifactTransition,
} from "@vrooli/flow-runtime";

// Mock builders for external SDKs. Each test file still calls
// `vi.mock(<module>, ...)` inline (Vitest hoisting requires it); the
// builders live in one place so a future API addition is a one-edit
// change rather than a fan-out across consumers.

// Internal-seam mock builders for cross-domain HTTP wrappers (the
// generic `api/health` health/error path). Domain-specific mocks
// (e.g. `makeNotesMocks`) live with their feature.
// Use `...makeApiMocks()` *inside* the
// `vi.mock(..., async (importOriginal) => …)` factory closure — never
// at module top level. See mocks/api.ts for the canonical usage shape.
export { makeApiMocks } from "./mocks/api";
export type { ApiMocks } from "./mocks/api";
