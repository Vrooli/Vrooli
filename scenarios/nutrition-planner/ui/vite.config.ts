import { createHash } from "node:crypto";
import { readFileSync, readdirSync } from "node:fs";
import { defineConfig, type UserConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { sourceLibraryResolver } from "../../../packages/react-component-library/tooling/resolve-specifier.mjs";

function offlineWorker(): Plugin {
  return {
    name: "nooch-offline-worker",
    apply: "build",
    enforce: "post",
    generateBundle(_options, bundle) {
      const mealMedia = readdirSync(new URL("./public/assets/meal-media", import.meta.url), { withFileTypes: true })
        .filter((entry) => entry.isFile() && /\.[a-f0-9]{12}\.webp$/.test(entry.name))
        .map((entry) => `assets/meal-media/${entry.name}`);
      const assets = [...Object.keys(bundle).filter((file) => file.startsWith("assets/")), ...mealMedia].sort();
      const worker = readFileSync(new URL("./scripts/service-worker.js", import.meta.url), "utf8");
      const version = createHash("sha256").update(worker).update("\n").update(assets.join("\n")).digest("hex").slice(0, 16);
      this.emitFile({
        type: "asset",
        fileName: "sw.js",
        source: `const shellVersion = ${JSON.stringify(version)};\nconst assets = ${JSON.stringify(assets)};\n${worker}`,
      });
    },
  };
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
export default defineConfig(({ mode }): UserConfig => {
  const isProfile = mode === "profile";

  return {
    // INTEROP-CRITICAL: Relative assets keep the app mounted under a host iframe or proxy path.
    base: './',
    plugins: [sourceLibraryResolver({ devOnly: true }), react(), stringsCodegen(), offlineWorker()],
    resolve: {
      dedupe: ["react", "react-dom", "react-router-dom", "@tanstack/react-query", "react-i18next", "i18next", "@testing-library/react"],
      ...(isProfile && {
        alias: {
          "react-dom/client": "react-dom/profiling",
          // Internal references inside react-dom/client.js do
          // `require('react-dom')`, which would resolve back to the
          // stripped-prod bundle. Force them through the profiling entry too.
          "react-dom$": "react-dom/profiling",
        },
      }),
    },
    esbuild: isProfile
      ? {
          keepNames: true,
        }
      : undefined,
    test: {
      globals: true,
      server: { deps: { inline: [/@vrooli\/api-base/] } },
      environment: 'jsdom',
      setupFiles: ['./src/test-setup.ts'],
      // `scripts/*.test.mjs` are node:test suites run by `pnpm test:template-library`;
      // vitest must not collect them.
      include: ['src/**/*.{test,spec}.{ts,tsx}'],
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
