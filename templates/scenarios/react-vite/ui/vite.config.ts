import { defineConfig, type UserConfig } from "vite";
import { existsSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";

const rootDir = dirname(fileURLToPath(import.meta.url));

async function developmentRclPlugins(command: string) {
  // Generated scenario UIs sit three directories below the repository root.
  // The template itself has no repository package link, so its own unit suite
  // can load this config without pretending to be a consumer scenario.
  const resolverPath = resolve(rootDir, "../../../packages/react-component-library/tooling/resolve-specifier.mjs");
  if (command !== "serve" || !existsSync(resolverPath)) return [];
  const { sourceLibraryResolver } = await import(pathToFileURL(resolverPath).href);
  return [sourceLibraryResolver({ devOnly: true })];
}

// Mode-aware config. A regular `vite build` ships the lean prod artifact;
// `vite build --mode profile` produces a perf-build channel for performance
// tracing. The perf build is *still* a production bundle (minified, batched,
// no StrictMode double-renders) — it differs only in:
//
//   1. `react-dom/client` aliases to `react-dom/profiling` so React's
//      profiling instrumentation survives. This makes <React.Profiler>'s
//      onRender callbacks fire, which lets `src/lib/profiler.ts` emit
//      user_timing entries that show up in Chrome DevTools' Performance panel.
//   2. `esbuild.keepNames` preserves component/function names through
//      minification so CPU samples and React-track entries display real names
//      instead of mangled ones.
//
// Cost in the perf build: ~5–15 % extra CPU per commit, ~10–20 KB extra gz.
// Trade only when auditing.
//
// Triggering the perf build:
//   - Direct:  `pnpm run build:profile` always uses --mode profile.
//   - Via env: `VROOLI_BUILD_MODE=profile vrooli scenario restart <name>`.
//              The lifecycle builder selects the `build:profile` script for
//              that channel, so the selection is argv the whole way down and
//              carries no shell conditional.
export default defineConfig(async ({ mode, command }): Promise<UserConfig> => {
  const isProfile = mode === "profile";

  return {
    base: './',  // Required for tunnel/proxy contexts
    plugins: [react(), ...(await developmentRclPlugins(command)), stringsCodegen()],
    resolve: {
      // @vrooli/api-base pins its own React, router, query, i18n, and Testing
      // Library packages. One instance of each must serve both this UI and
      // api-base, or providers created on one side are invisible to hooks on
      // the other ("useRoutes() may be used only in the context of a
      // <Router>", "No QueryClient set").
      dedupe: ["react", "react-dom", "react-router-dom", "@tanstack/react-query", "react-i18next", "i18next", "@testing-library/react"],
      ...(isProfile
        ? {
            alias: {
              "react-dom/client": "react-dom/profiling",
              // Internal references inside react-dom/client.js do
              // `require('react-dom')`, which would resolve back to the
              // stripped-prod bundle. Force them through the profiling entry too.
              "react-dom$": "react-dom/profiling",
            },
          }
        : undefined),
    },
    esbuild: isProfile
      ? {
          keepNames: true,
        }
      : undefined,
    test: {
      globals: true,
      environment: 'jsdom',
      // Transform api-base through Vite so resolve.dedupe applies to its
      // imports; an externalized package resolves its own pinned copies.
      // Transform library usage-contract JSON imports before Node loads them.
      server: { deps: { inline: [/@vrooli\/api-base/, /react-component-library/] } },
      setupFiles: ['./src/test-setup.ts'],
      // Other `scripts/*.test.mjs` are node:test suites run by `pnpm test:template-library`;
      // vitest must not collect them.
      include: ['src/**/*.{test,spec}.{ts,tsx}', 'scripts/gen-strings.test.mjs'],
      coverage: {
        provider: 'v8',
        reporter: ['text', 'json-summary', 'json'],
        reportOnFailure: true,
        // Scope coverage to the source tree. Without `include`, v8 walks every
        // file the bundler touches — config files, eslint plugins, codegen
        // scripts — and pollutes the denominator with files that have no
        // production reason to be tested.
        include: ['src/**/*.{ts,tsx}'],
        // Exclusions cover test scaffolding and codegen only; production
        // source under src/ is exhaustively included so removing a test
        // can never silently shrink the denominator.
        //
        //   1. Test-only files (tests, setup, helpers).
        //   2. Boot/codegen artefacts (main.tsx entry, type declarations,
        //      generated registries, JSON catalogs).
        //
        // If a scenario adds genuinely-untestable code, prefer narrow file
        // exclusions with a one-line rationale comment over lowering the
        // committed coverage floor. The default position is: every new src/
        // file ships with its own *.test.{ts,tsx} and lands inside the
        // include set.
        //
        // No `thresholds` here: Unit Health owns the coverage gate. It reads
        // coverage-summary.json and compares it with `coverage.committed` in
        // .vrooli/testing.json (see scenarios/unit-health/docs/reference/configuration.md).
        exclude: [
          'src/**/*.test.{ts,tsx}',
          'src/**/*.spec.{ts,tsx}',
          'src/**/*.d.ts',
          'src/main.tsx',
          'src/test-setup.ts',
          'src/test-utils/**',
          'src/consts/strings.generated.ts',
          'src/i18n/locales/**',
          // Temporal-flow codegen. Everything under generated/ is
          // emitted by the flow-verifier scenario and verified by the
          // hand-authored thin-test at the feature root.
          'src/**/generated/**',
        ],
      }
    }
  };
});
