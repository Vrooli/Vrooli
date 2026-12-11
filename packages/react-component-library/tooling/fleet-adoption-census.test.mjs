import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtemp, mkdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, relative } from "node:path";
import test from "node:test";
import ts from "typescript";

import { analyzeUI, discoverScenarioUIs, importsIn, moduleRequests } from "./fleet-adoption-census.mjs";

async function fixture(t, { withKit = true } = {}) {
  const root = await mkdtemp(join(tmpdir(), "rcl-fleet-census-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const uiDir = join(root, "scenarios", "fixture", "ui");
  const src = join(uiDir, "src");
  await mkdir(src, { recursive: true });
  await writeFile(join(uiDir, "package.json"), JSON.stringify({ dependencies: { react: "18", "react-dom": "18" } }));
  await writeFile(join(uiDir, "tsconfig.json"), JSON.stringify({ compilerOptions: { baseUrl: ".", paths: { "@/*": ["src/*"] } } }));
  if (withKit) {
    await mkdir(join(src, "components", "ui"), { recursive: true });
    await writeFile(join(src, "components", "ui", "button.tsx"), "export const Button = () => null;\n");
    await writeFile(join(src, "components", "ui", "dialog.tsx"), "export const Dialog = () => null;\n");
  }
  return { root, uiDir, src };
}

test("finds multiline aliased named and namespace imports through relative and tsconfig paths", async (t) => {
  const { root, uiDir, src } = await fixture(t);
  const buttonFile = join(src, "components", "ui", "button.tsx");
  await mkdir(join(src, "features"), { recursive: true });
  await writeFile(join(src, "features", "RelativeUse.tsx"), `import {\n  Button as ActionButton,\n} from "../components/ui/button";\nexport const RelativeUse = () => <ActionButton />;\n`);
  await writeFile(join(src, "features", "AliasUse.tsx"), `import * as Controls from "@/components/ui/button";\nexport const AliasUse = () => <Controls.Button />;\n`);

  const result = await analyzeUI("fixture", uiDir, { dependencies: { react: "18", "react-dom": "18" } }, new Map(), root);
  const button = result.localKitCopies.find((copy) => copy.file.endsWith("components/ui/button.tsx"));

  assert.equal(button.sha256, createHash("sha256").update("export const Button = () => null;\n").digest("hex"));
  assert.equal(button.referenceStatus, "referenced");
  assert.equal(button.orphan, false);
  assert.equal(button.importerCount, 2);
  assert.equal(button.liveImporterCount, 2);
  assert.deepEqual(button.importers.map((entry) => entry.file).sort(), [
    relative(root, join(src, "features", "AliasUse.tsx")),
    relative(root, join(src, "features", "RelativeUse.tsx")),
  ]);
  const relativeImporter = button.importers.find((entry) => entry.file.endsWith("RelativeUse.tsx"));
  assert.deepEqual(relativeImporter.symbols, [{ imported: "Button", local: "ActionButton", kind: "named", usageCount: 1 }]);
  assert.equal(relativeImporter.imports[0].specifier, "../components/ui/button");
  const aliasImporter = button.importers.find((entry) => entry.file.endsWith("AliasUse.tsx"));
  assert.deepEqual(aliasImporter.symbols, [{ imported: "*", local: "Controls", kind: "namespace", usageCount: 1 }]);
});

test("records dead imports without treating them as live adoption and supports dynamic import and require", async (t) => {
  const { root, uiDir, src } = await fixture(t);
  await mkdir(join(src, "features"), { recursive: true });
  await writeFile(join(src, "features", "DeadUse.ts"), `import { Dialog as UnusedDialog } from "../components/ui/dialog";\nexport const answer = 42;\n`);
  await writeFile(join(src, "features", "LazyUse.ts"), `export const lazy = () => import("@/components/ui/button");\n`);
  await writeFile(join(src, "features", "CommonJsUse.cjs"), `const kit = require("../components/ui/button");\nmodule.exports = kit;\n`);

  const result = await analyzeUI("fixture", uiDir, { dependencies: { react: "18", "react-dom": "18" } }, new Map(), root);
  const dialog = result.localKitCopies.find((copy) => copy.kind === "dialog");
  const button = result.localKitCopies.find((copy) => copy.kind === "button");

  assert.equal(dialog.referenceStatus, "unreferenced");
  assert.equal(dialog.orphan, true);
  assert.equal(dialog.importers.length, 1);
  assert.equal(dialog.importers[0].status, "dead");
  assert.equal(dialog.importers[0].symbols[0].usageCount, 0);
  assert.deepEqual(button.importers.flatMap((entry) => entry.imports.map((request) => request.syntax)).sort(), ["dynamic-import", "require"]);
  assert.ok(button.importers.every((entry) => entry.status === "live" && entry.symbols[0].usageCount === null));
});

test("parses type-only and re-export import syntax without counting type-only kit use", () => {
  const source = `import type { ButtonProps } from "./components/ui/button";\nexport { Button as SharedButton } from "./components/ui/button";\n`;
  const sourceFile = ts.createSourceFile("entry.ts", source, ts.ScriptTarget.Latest, true);
  const requests = moduleRequests(sourceFile);
  assert.deepEqual(requests.map((request) => request.syntax), ["re-export"]);
  assert.deepEqual(requests[0].bindings, [{ local: "SharedButton", imported: "Button", kind: "re-export", usageCount: 1 }]);
});

test("keeps RCL bindings inside their import declaration and prevents routes.tsx-style false adoption", async (t) => {
  const { root, uiDir, src } = await fixture(t, { withKit: false });
  const routeSource = `import { lazy, Suspense, useCallback, useEffect, useMemo } from "react";\nimport { AlertCircle } from "lucide-react";\nimport { createBrowserRouter, RouterProvider, type RouteObject } from "react-router-dom";\nimport { Card, CardContent } from "@vrooli/react-component-library/Card/1.3.1";\nexport const value = useMemo(() => lazy(() => null), []);\nexport const routeSet = [Suspense, useCallback, useEffect, AlertCircle, createBrowserRouter, RouterProvider] as const;\n`;
  await writeFile(join(src, "routes.tsx"), routeSource);

  const parsed = importsIn(routeSource);
  assert.deepEqual(parsed.map((entry) => ({ asset: entry.asset, bindings: entry.bindings })), [
    { asset: "Card", bindings: ["Card", "CardContent"] },
  ]);
  const result = await analyzeUI("fixture", uiDir, { dependencies: { react: "18", "react-dom": "18" } }, new Map([["Card", "1.3.1"]]), root);
  assert.deepEqual(result.imports, []);
  assert.equal(result.adoption, "none");
  assert.equal(result.distinctComponents, 0);
});

test("reports an empty kit inventory cleanly when a UI has no selected local kit files", async (t) => {
  const { root, uiDir } = await fixture(t, { withKit: false });
  const packageJson = { dependencies: { react: "18", "react-dom": "18" } };
  const result = await analyzeUI("fixture", uiDir, packageJson, new Map(), root);
  const replay = await analyzeUI("fixture", uiDir, packageJson, new Map(), root);
  assert.deepEqual(result.localKitCopies, []);
  assert.equal(result.localKitCopies.length, 0);
  assert.equal(result.sourceFingerprint, replay.sourceFingerprint);
});

test("does not count hidden staging worktrees as scenario UI targets", async (t) => {
  const { root } = await fixture(t, { withKit: false });
  const scenariosRoot = join(root, "scenarios");
  const stagedUI = join(scenariosRoot, ".fixture-staging", "ui");
  await mkdir(stagedUI, { recursive: true });
  await writeFile(join(stagedUI, "package.json"), JSON.stringify({ dependencies: { react: "18", "react-dom": "18" } }));

  const scenarios = await discoverScenarioUIs(scenariosRoot);

  assert.deepEqual(scenarios.map(({ scenario }) => scenario), ["fixture"]);
});
