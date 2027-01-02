import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtemp, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join, relative } from "node:path";
import test from "node:test";
import ts from "typescript";

import { analyzeUI, applyScaffoldMetrics, discoverScenarioUIs, enforceBudgets, evaluateAdoptionRules, importsIn, makeGate, moduleRequests, uiMetrics } from "./fleet-adoption-census.mjs";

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
  assert.equal(result.adoptionDepth, "none");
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

test("source fingerprints do not depend on filesystem enumeration order", async (t) => {
  const { root, uiDir, src } = await fixture(t, { withKit: false });
  const packageJson = { dependencies: { react: "18", "react-dom": "18" } };
  const files = [
    ["zeta.tsx", "export const Zeta = () => <div />;\n"],
    ["nested/beta.tsx", "export const Beta = () => <span />;\n"],
    ["alpha.tsx", "export const Alpha = () => <main />;\n"],
  ];
  const createSources = async (orderedFiles) => {
    await rm(src, { recursive: true, force: true });
    for (const [path, source] of orderedFiles) {
      const file = join(src, path);
      await mkdir(dirname(file), { recursive: true });
      await writeFile(file, source);
    }
  };

  await createSources(files);
  const first = await analyzeUI("fixture", uiDir, packageJson, new Map(), root);
  await createSources([...files].reverse());
  const second = await analyzeUI("fixture", uiDir, packageJson, new Map(), root);

  assert.equal(first.sourceFingerprint, second.sourceFingerprint);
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

test("measures every section 2.1 source metric", async (t) => {
  const { uiDir, src } = await fixture(t, { withKit: false });
  await mkdir(join(src, "components"), { recursive: true });
  await writeFile(join(src, "components", "Button.tsx"), `const runtimeStyle = { color: "#abc" };\nexport const Button = () => <button className="bg-red-500 flex gap-2" style={{ color: "#abc" }}><input style={runtimeStyle} /><select /><textarea /><table /><form /><dialog /></button>;\n`);
  await writeFile(join(src, "runtime.js"), `export const Runtime = ({ style }) => <div style={style} />;\n`);
  await writeFile(join(src, "components", "Button.test.tsx"), `it("works", () => {});\n`);
  await writeFile(join(src, "components", "UserDialog.tsx"), `export const UserDialog = () => <div role="dialog" aria-modal="true" className="fixed inset-0" />;\n`);
  await writeFile(join(src, "components", "MainLayout.tsx"), `export const MainLayout = () => null;\n`);
  await writeFile(join(src, "styles.css"), `.main { display: grid; gap: 1rem; color: #123456; }\n`);
  await writeFile(join(src, "tokens.css"), `:root { --brand: #ffffff; }\n`);
  await mkdir(join(uiDir, "tests"), { recursive: true });
  await writeFile(join(uiDir, "tests", "flow.ts"), `test("flow", () => {});\n`);
  const { metrics } = await uiMetrics(uiDir);

  assert.equal(metrics.codeLines, 5);
  assert.equal(metrics.cssLines, 1);
  assert.equal(metrics.testLines, 2);
  assert.equal(metrics.rawControls.button, 1);
  for (const control of ["input", "select", "textarea", "table", "form", "dialog"]) assert.equal(metrics.rawControls[control], 1);
  assert.equal(metrics.inlineStyles, 3);
  assert.deepEqual((await uiMetrics(uiDir)).styleProps, [
    { path: "components/Button.tsx", count: 2, objectCount: 1 },
    { path: "runtime.js", count: 1, objectCount: 0 },
  ]);
  assert.equal(metrics.hex, 3);
  assert.equal(metrics.paletteTokens, 1);
  assert.ok(metrics.layoutTokens >= 3);
  assert.equal(metrics.cssLayoutDeclarations, 2);
  assert.equal(metrics.tierAFiles, 1);
  assert.equal(metrics.tierBFiles, 2);
  assert.equal(metrics.layoutFiles, 1);
  assert.equal(metrics.dialogFrameFiles, 1);
});

test("counts rendered lowercase JSX, HTML, and dynamic templates once while excluding component names and literals", async (t) => {
  const { uiDir, src } = await fixture(t, { withKit: false });
  await writeFile(join(src, "controls.tsx"), `
    // <button> in a comment is not rendered markup
    const example = "<input />";
    export const Controls = () => <section><Button /><button><Input /></button><input /></section>;
    function render(target: HTMLElement, rows: Array<{ id: string }>) {
      target.innerHTML = rows.map((row) => \`<button data-id="\${row.id}">Open</button>\`).join("");
      target.insertAdjacentHTML("beforeend", \`<form><textarea></textarea></form>\`);
    }
    function renderCard() { return \`<button>Card</button>\`; }
    function mountCard(target: HTMLElement) { target.innerHTML = renderCard(); }
    function popup(marker: { bindPopup(html: string): void }) { marker.bindPopup(\`<table><tr><td>row</td></tr></table>\`); }
    function notRendered() { return \`<select></select>\`; }
  `);
  await writeFile(join(src, "index.html"), `<!doctype html>
    <!-- <button> in an HTML comment is not an element -->
    <main><Button></Button><BUTTON title=">">native in HTML</BUTTON></main>
    <script>const sample = "<dialog>literal</dialog>";</script>
  `);

  const { metrics, fingerprint } = await uiMetrics(uiDir);

  assert.deepEqual(metrics.rawControls, {
    button: 4, input: 1, select: 0, textarea: 1, table: 1, form: 1, dialog: 0,
  });
  assert.equal(metrics.codeLines, 13);
  assert.ok(fingerprint);
});

test("adoption metrics catch banned source forms and leave token files exempt for color", async (t) => {
  const { root, uiDir, src } = await fixture(t, { withKit: false });
  await mkdir(join(src, "components"), { recursive: true });
  await writeFile(join(src, "components", "Overlay.tsx"), `export const Overlay = () => <div role="dialog" aria-modal="true" onClick={(event) => event.target === event.currentTarget}><button style={{ color: "#fff" }} className="bg-red-500" />{createPortal(<dialog />, root)}</div>;\n`);
  await writeFile(join(src, "colors.css"), `.panel { color: rgb(1, 2, 3); height: 100vh; }\n`);
  await writeFile(join(src, "tokens.css"), `:root { --brand: rgb(1, 2, 3); color: #fff; }\n`);
  const result = await uiMetrics(uiDir);

  assert.deepEqual(result.adoption, {
    rawButtons: 1, rawInputs: 0, rawSelects: 0, rawTextareas: 0, rawDialogs: 1,
    rgbHsl: 1, dialogRoles: 1, ariaModals: 1, portals: 1, clickOutside: 1, viewportHeights: 1,
  });
  assert.equal(result.metrics.inlineStyles, 1);
  assert.deepEqual(result.styleProps, [{ path: "components/Overlay.tsx", count: 1, objectCount: 1 }]);
  const analyzed = await analyzeUI("fixture", uiDir, { dependencies: { react: "18", "react-dom": "18" } }, new Map(), root);
  assert.deepEqual(analyzed.styleProps, [{ path: "scenarios/fixture/ui/src/components/Overlay.tsx", count: 1, objectCount: 1 }]);
  assert.equal(result.metrics.paletteTokens, 1);
  assert.equal(result.metrics.hex, 1);
});

test("adoption registry calibrates every rule and excludes library-owned and vanilla UIs", async () => {
  const rules = JSON.parse(await readFile(new URL("./fleet-adoption-rules.json", import.meta.url), "utf8"));
  assert.ok(rules.rules.every((rule) => rule.id && rule.measured && rule.work && Number.isFinite(rule.target)));
  assert.ok(Array.isArray(rules.rules.find((rule) => rule.id === "inline-style").exceptions));
  assert.ok(rules.styleExceptionReasons.length > 0);
  const clean = { ownership: "consumer", metrics: {}, adoptionMetrics: {}, styleProps: [] };
  for (const rule of rules.rules) (rule.group === "ui" ? clean.metrics : clean.adoptionMetrics)[rule.metric] = 0;
  const passing = evaluateAdoptionRules([
    clean,
    { ownership: "library-owned", metrics: { rawButtons: 100 }, adoptionMetrics: { rawButtons: 100 } },
    { ownership: "vanilla", metrics: { rawButtons: 100 }, adoptionMetrics: { rawButtons: 100 } },
  ], rules);
  assert.equal(passing.passed, true);
  assert.equal(passing.consumerUIs, 1);
  assert.equal(passing.checks.length, rules.rules.length);
  assert.ok(passing.checks.every((check) => check.observed === 0 && check.pass));

  const broken = structuredClone(clean);
  for (const rule of rules.rules) (rule.group === "ui" ? broken.metrics : broken.adoptionMetrics)[rule.metric] = 1;
  const failing = evaluateAdoptionRules([broken], rules);
  assert.equal(failing.passed, false);
  assert.deepEqual(failing.checks.filter((check) => !check.pass).map((check) => check.id), rules.rules.map((rule) => rule.id));
});

test("inline-style adoption accepts only live exact path exceptions with valid reasons", () => {
  const rules = JSON.parse(JSON.stringify({ styleExceptionReasons: ["runtime geometry", "runtime color", "runtime content", "third-party contract"], rules: [
    { id: "inline-style", metric: "inlineStyles", measured: "all JSX style props", work: "ADP-30", target: 0, group: "ui", exceptions: [] },
  ] }));
  const path = "scenarios/fixture/ui/src/VirtualizedRows.tsx";
  const ui = { ownership: "consumer", metrics: { inlineStyles: 2 }, adoptionMetrics: {}, styleProps: [{ path, count: 2 }] };
  const lint = () => evaluateAdoptionRules([ui], rules).checks[0];

  assert.deepEqual({ pass: lint().pass, observed: lint().observed, excepted: lint().excepted }, { pass: false, observed: 2, excepted: 0 });
  rules.rules[0].exceptions = [{ path, reason: "third-party contract: react-window supplies required row position and dimensions" }];
  assert.deepEqual({ pass: lint().pass, observed: lint().observed, total: lint().total }, { pass: true, observed: 0, total: 2 });

  rules.rules[0].exceptions = [
    { path, reason: "third-party contract: react-window supplies required row position and dimensions" },
    { path, reason: "third-party contract: react-window supplies required row position and dimensions" },
  ];
  assert.ok(lint().exceptionErrors.some((error) => error.includes("duplicate style exception path")));

  rules.rules[0].exceptions = [{ path: "scenarios/fixture/ui/src/Removed.tsx", reason: "runtime geometry: this file still uses measured dimensions from its parent" }];
  assert.ok(lint().exceptionErrors.some((error) => error.includes("stale or non-consumer")));
  rules.rules[0].exceptions = [{ path, reason: "cleanup pending" }];
  assert.equal(lint().pass, false);
  assert.ok(lint().exceptionErrors.some((error) => error.includes("invalid style exception reason")));
  rules.rules[0].exceptions = [{ path, reason: "runtime motion: this has detail but the category is unapproved" }];
  assert.equal(lint().pass, false);
  delete rules.rules[0].exceptions;
  assert.equal(lint().pass, false);
  assert.ok(lint().exceptionErrors.some((error) => error.includes("explicit array")));
});

test("the adoption scan flags local RCL name collisions and stale component imports", async (t) => {
  const { root, uiDir, src } = await fixture(t, { withKit: false });
  await mkdir(join(src, "components"), { recursive: true });
  await writeFile(join(src, "components", "Button.tsx"), `import { Button } from "@vrooli/react-component-library/Button/1.2.2";\nexport const LocalButton = () => <Button />;\n`);
  const result = await analyzeUI("fixture", uiDir, { dependencies: { react: "18", "react-dom": "18" } }, new Map([["Button", "1.3.0"]]), root);

  assert.equal(result.adoptionMetrics.localNameCollisions, 1);
  assert.equal(result.adoptionMetrics.unsupportedVersionImports, 1);
});

test("every RCL specifier, including type-only and root imports, must be versioned", async (t) => {
  const { root, uiDir, src } = await fixture(t, { withKit: false });
  await writeFile(join(src, "versions.ts"), `import type { ButtonProps } from "@vrooli/react-component-library/Button";\nimport * as RCL from "@vrooli/react-component-library";\nexport const value = RCL;\n`);
  const result = await analyzeUI("fixture", uiDir, { dependencies: { react: "18", "react-dom": "18" } }, new Map([["Button", "1.3.0"]]), root);
  assert.equal(result.adoptionMetrics.unsupportedVersionImports, 2);
});

test("the stale-component gate rejects each stale or missing version state and passes when migrated", () => {
  const gateFor = (componentImportVersionStates) => makeGate({
    scope: { reactUIs: 0, libraryOwned: 0 },
    uis: [],
    totals: { componentImportVersionStates, localKitFiles: 0, componentImports: 0 },
    adoptionLint: { checks: [] },
    sourceInvariants: { findings: [], exceptions: [], passed: true },
  }, false);
  const states = { "current-exact": 0, "major-alias": 0, "stale-exact": 0, "stale-major": 0, unversioned: 0, unclassified: 0 };
  const count = (counts) => gateFor({ ...states, ...counts }).checks.find((check) => check.id === "stale-component-imports");

  for (const state of ["stale-exact", "stale-major", "unversioned"]) {
    assert.deepEqual(count({ [state]: 1 }), {
      id: "stale-component-imports", observed: 1, target: 0, pass: false,
    }, state);
  }
  assert.deepEqual(count({ "stale-exact": 1, "stale-major": 1, unversioned: 1 }), {
    id: "stale-component-imports", observed: 3, target: 0, pass: false,
  });
  assert.equal(count({}).pass, true);
  assert.equal(gateFor(states).passed, true);
});

test("counts common scaffold paths and byte-identical excess deterministically", () => {
  const uis = Array.from({ length: 8 }, (_, index) => ({
    scenario: `ui-${index}`,
    metrics: {},
    scaffoldCandidates: [{ path: "src/shared.ts", lines: 3, hash: "same" }],
  }));
  applyScaffoldMetrics(uis);
  assert.ok(uis.every((ui) => ui.metrics.scaffoldFiles === 1 && ui.metrics.scaffoldLines === 3));
  assert.equal(uis.reduce((sum, ui) => sum + ui.metrics.scaffoldIdenticalExcess, 0), 21);
});

test("the per-UI ratchet rejects an increase in every budgeted metric", async (t) => {
  const { root } = await fixture(t, { withKit: false });
  const metrics = {
    codeLines: 1, cssLines: 2, testLines: 3,
    rawControls: { button: 1, input: 0, select: 0, textarea: 0, table: 0, form: 0, dialog: 0 },
    inlineStyles: 1, hex: 1, paletteTokens: 1, layoutTokens: 1, cssLayoutDeclarations: 1,
    tierAFiles: 1, tierALines: 1, tierBFiles: 1, tierBLines: 1,
    scaffoldFiles: 1, scaffoldLines: 1, scaffoldIdenticalExcess: 1,
    layoutFiles: 1, layoutLines: 1, dialogFrameFiles: 1, dialogFrameLines: 1,
  };
  const budgetPath = join(root, "budgets.json");
  const report = { uis: [{ scenario: "fixture", metrics }] };
  const paths = (value, prefix = "") => Object.entries(value).flatMap(([key, item]) => {
    const path = prefix ? `${prefix}.${key}` : key;
    return item && typeof item === "object" ? paths(item, path) : [[path, item]];
  });
  for (const [path] of paths(metrics)) {
    const increased = structuredClone(metrics);
    const parts = path.split(".");
    let target = increased;
    while (parts.length > 1) target = target[parts.shift()];
    target[parts[0]] += 1;
    await writeFile(budgetPath, JSON.stringify({ budgets: { fixture: metrics } }));
    assert.equal((await enforceBudgets({ uis: [{ scenario: "fixture", metrics: increased }] }, budgetPath)).passed, false, path);
  }
  await writeFile(budgetPath, JSON.stringify({ budgets: { fixture: metrics } }));
  assert.equal((await enforceBudgets(report, budgetPath)).passed, true);
});
