import { defineConfig, type UserConfig } from "vite";
import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { sourceLibraryResolver } from "../../../packages/react-component-library/tooling/resolve-specifier.mjs";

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
export default defineConfig(({ mode }): UserConfig => {
  const isProfile = mode === "profile";
  return {
    // INTEROP-CRITICAL: relative base required for tunnel/iframe proxy contexts.
    base: './',
    plugins: [sourceLibraryResolver({ devOnly: true }), react(), stringsCodegen()],
    // Keep the packaged digest worker next to its client during development.
    optimizeDeps: { exclude: ['@vrooli/audio-capture-browser'] },
    server: {
      // Audio Tools intentionally loads scenario-root Markdown in the docs
      // viewer; keep the development server scoped to that scenario plus the
      // shared UI packages rather than opening the whole repository.
      fs: { allow: ['../../', '../../../packages'] },
    },
    resolve: isProfile
      ? {
          alias: {
            "react-dom/client": "react-dom/profiling",
            // Internal references inside react-dom/client.js do
            // `require('react-dom')`, which would resolve back to the
            // stripped-prod bundle. Force them through the profiling entry too.
            "react-dom$": "react-dom/profiling",
          },
        }
      : undefined,
    esbuild: isProfile
      ? {
          keepNames: true,
        }
      : undefined,
    test: {
      globals: true,
      environment: 'jsdom',
      setupFiles: ['./src/test-setup.ts'],
      // The shared audio package is a workspace file. Inline it so Vitest
      // resolves its TypeScript graph through Vite instead of asking Node to
      // load extensionless ESM imports from the package's dist/ directory.
      // The adopted voice-input hook imports the shared audio package through
      // react-component-library. Inline both workspace packages so Vitest
      // follows their TypeScript graphs instead of loading extensionless ESM
      // from either package's dist/ directory under Node.
      server: {
        deps: { inline: [/@vrooli\/(audio-capture-browser|react-component-library)/] },
      },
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
        // committed coverage floor (.vrooli/testing.json coverage.committed,
        // gated by Unit Health). The default position is: every new src/
        // file ships with its own *.test.{ts,tsx} and lands inside the
        // include set.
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
