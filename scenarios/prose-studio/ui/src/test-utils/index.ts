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
 *   - `mocks/` — shared mock builders for external SDKs (e.g. the
 *     spatial-nav module). Inline `vi.mock(...)` factories invoke
 *     these so the contract for each SDK lives in one file.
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
import { renderWithProviders as renderWithBaseProviders } from "@vrooli/api-base/testing";
import { createElement, type ReactElement, type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { i18n } from "../i18n";
import type {
  ProviderRenderOptions as BaseRenderOptions,
  ProviderRenderResult as BaseRenderResult,
} from "@vrooli/api-base/testing";
export type ProviderRenderOptions = Omit<BaseRenderOptions, "queryClient"> & {
  queryClient?: QueryClient;
};
export type ProviderRenderResult = Omit<BaseRenderResult, "queryClient"> & {
  queryClient: QueryClient;
};
export const renderWithProviders = (
  ui: ReactElement,
  options: ProviderRenderOptions = {},
): ProviderRenderResult => {
  // Use this scenario's query context; the shared helper may resolve a separate
  // installed copy after a governed local package refresh.
  const {
    queryClient: providedClient,
    wrapper: Wrapper,
    ...baseOptions
  } = options;
  const queryClient =
    providedClient ??
    new QueryClient({
      defaultOptions: {
        queries: { retry: false },
        mutations: { retry: false },
      },
    });
  // Keep the same local context when Testing Library rerenders the child.
  const WithClient = ({ children }: { children: ReactNode }) => {
    const content = Wrapper ? createElement(Wrapper, { children }) : children;
    return options.withoutQueryClient
      ? content
      : createElement(QueryClientProvider, { client: queryClient }, content);
  };
  return {
    ...renderWithBaseProviders(ui, {
      i18n,
      ...baseOptions,
      withoutQueryClient: true,
      wrapper: WithClient,
    }),
    queryClient,
  };
};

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

// Internal-seam mock builders for cross-domain HTTP wrappers (the
// generic `api/health` health/error path). Domain-specific mocks
// (e.g. `makeNotesMocks`) live with their feature.
// Use `...makeApiMocks()` *inside* the
// `vi.mock(..., async (importOriginal) => …)` factory closure — never
// at module top level. See mocks/api.ts for the canonical usage shape.
export { makeApiMocks } from "./mocks/api";
export type { ApiMocks } from "./mocks/api";
