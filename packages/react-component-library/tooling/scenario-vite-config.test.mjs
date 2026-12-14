import { mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import assert from "node:assert/strict";
import test from "node:test";
import { scenarioViteConfig } from "./scenario-vite-config.mjs";

const plugin = { name: "consumer" };

test("owns shared base, source resolver order, and additive coverage exclusions", () => {
  const config = scenarioViteConfig([plugin], { coverageExclude: ["src/generated/**"] })({ mode: "production" });

  assert.equal(config.base, "./");
  assert.deepEqual(config.plugins.map(({ name }) => name), ["react-component-library-source-resolver", "consumer"]);
  assert.equal(config.plugins[0].apply, "serve");
  assert.ok(config.test.coverage.exclude.includes("src/**/generated/**"));
  assert.ok(config.test.coverage.exclude.includes("src/generated/**"));
});

test("merges mode-aware profile options without losing custom test settings", () => {
  const config = scenarioViteConfig([plugin], ({ mode }) => ({
    resolve: { alias: [{ find: "@", replacement: "/src" }] },
    test: { include: ["src/**/*.spec.ts"] },
  }))({ mode: "profile" });

  assert.equal(config.esbuild.keepNames, true);
  assert.deepEqual(config.resolve.alias, [
    { find: "react-dom/client", replacement: "react-dom/profiling" },
    { find: "react-dom$", replacement: "react-dom/profiling" },
    { find: "@", replacement: "/src" },
  ]);
  assert.deepEqual(config.test.include, ["src/**/*.spec.ts"]);
  assert.ok(config.test.coverage.exclude.includes("src/**/generated/**"));
});

test("lets a profile retain intentional alias and name-emission differences", () => {
  const config = scenarioViteConfig([plugin], {
    profileAliases: false,
    profileKeepNames: false,
    sourceLibrary: false,
    resolve: { alias: [{ find: "react-dom/client", replacement: "/custom-profiler.js" }] },
    esbuild: { keepNames: false },
  })({ mode: "profile" });

  assert.deepEqual(config.plugins, [plugin]);
  assert.deepEqual(config.resolve.alias, [{ find: "react-dom/client", replacement: "/custom-profiler.js" }]);
  assert.equal(config.esbuild.keepNames, false);
});

test("shares only locally installed context providers with test helpers", t => {
  const root = mkdtempSync(path.join(tmpdir(), "rcl-test-router-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const config = scenarioViteConfig([], {
    root, resolve: { dedupe: ["react"] },
    test: { server: { deps: { inline: ["other-helper"] } } },
  });
  const before = config({ mode: "test" });
  assert.deepEqual(before.resolve.dedupe, ["react"]);
  assert.deepEqual(before.test.server.deps.inline, ["other-helper"]);
  mkdirSync(path.join(root, "node_modules/react-router-dom"), { recursive: true });
  const after = config({ mode: "test" });
  assert.deepEqual(after.resolve.dedupe, ["react", "react-router-dom"]);
  mkdirSync(path.join(root, "node_modules/@tanstack/react-query"), { recursive: true });
  assert.deepEqual(config({ mode: "test" }).resolve.dedupe, ["react", "react-router-dom", "@tanstack/react-query"]);
  const [original, helper] = after.test.server.deps.inline;
  assert.equal(original, "other-helper");
  assert.match("C:\\repo\\node_modules\\@vrooli\\api-base\\dist\\testing\\index.js", helper);
  assert.match("/repo/node_modules/@vrooli/api-base/dist/testing/index.js", helper);
  assert.deepEqual(config({ mode: "production" }).resolve.dedupe, ["react"]);
});
