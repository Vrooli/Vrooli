import assert from "node:assert/strict";
import test from "node:test";
import { auditScenario, collectBrowserSources, isConsumerSource, resolveClosedTokenFamily, tokenContractErrors } from "./consumer-token-audit.mjs";
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { readFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const canonical = ":root { --color-primary: blue; }";

test("finds used names that have no consumer or canonical definition", () => {
  const row = auditScenario({ name: "broken-use", canonical, sources: [".x { color: var(--color-missing); }"] });
  assert.deepEqual(row.undefinedUsedTokens, ["--color-missing"]);
  assert.equal(row.undefinedUsedCount, 1);
});

test("reports a used noncanonical definition and permits declared allow-list names", () => {
  const row = auditScenario({
    name: "noncanonical-definition",
    canonical,
    sources: [".x { --used-local: red; --unused: blue; --approved: green; color: var(--used-local); }"],
    allowed: ["--approved"],
  });
  assert.deepEqual(row.definedNoncanonicalTokens, ["--approved", "--unused", "--used-local"]);
  assert.equal(row.definedNoncanonicalCount, 3);
  assert.deepEqual(row.definedNoncanonicalOutsideAllowlistTokens, ["--unused", "--used-local"]);
  assert.equal(row.definedNoncanonicalOutsideAllowlistCount, 2);
  assert.deepEqual(row.definedUnusedTokens, ["--unused"]);
  assert.equal(row.definedUnusedCount, 1);
});

test("requires each allow-list contract to match current source and canonical-role evidence", () => {
  const evidence = {
    declaredIn: ["scenario/styles.css"],
    usedIn: ["scenario/styles.css"],
    canonicalAliasTargets: [{ token: "--color-primary", sourceFiles: ["scenario/styles.css"] }],
    rclConsumerSources: [],
  };
  const valid = {
    contractType: "canonical-role-adapter",
    declaredIn: ["scenario/styles.css"],
    usedIn: ["scenario/styles.css"],
    canonicalRoles: [{ token: "--color-primary", sourceFiles: ["scenario/styles.css"] }],
    rclConsumers: [],
    buildConfigurationSources: [],
    externalContractSources: [],
  };
  assert.deepEqual(tokenContractErrors({ token: "--local-primary", contract: valid, evidence }), []);
  assert.match(tokenContractErrors({ token: "--local-primary", contract: { ...valid, usedIn: [] }, evidence })[0], /consumer paths differ/);
  assert.match(tokenContractErrors({ token: "--local-primary", contract: { ...valid, canonicalRoles: [] }, evidence })[0], /role mapping differs/);
});

test("runtime writes define a property and runtime reads use one", () => {
  const row = auditScenario({
    name: "runtime-use",
    canonical,
    sources: ['element.style.setProperty("--runtime-size", "2rem"); getComputedStyle(element).getPropertyValue("--color-primary");'],
  });
  assert.deepEqual(row.undefinedUsedTokens, []);
  assert.deepEqual(row.definedUnusedTokens, ["--runtime-size"]);
});


test("does not read BEM selector modifiers as CSS property declarations", () => {
  const row = auditScenario({
    name: "bem-selector",
    canonical,
    sources: [".modal-btn--danger:hover { color: red; }"],
  });
  assert.deepEqual(row.definedNoncanonicalTokens, []);
  assert.equal(row.definedNoncanonicalCount, 0);
});

test("counts quoted custom properties in inline style objects", () => {
  const row = auditScenario({
    name: "inline-style-property",
    canonical,
    sources: ['const style = { "--runtime-size": "2rem" }; element.style = style; color: var(--runtime-size);'],
  });
  assert.deepEqual(row.undefinedUsedTokens, []);
  assert.deepEqual(row.definedUnusedTokens, []);
});

test("counts custom properties written through a keyed style map", () => {
  const row = auditScenario({
    name: "style-map-write",
    canonical,
    sources: ['function apply() { const variables = {}; variables["--runtime-color"] = "red"; color: var(--runtime-color); }'],
  });
  assert.deepEqual(row.undefinedUsedTokens, []);
  assert.deepEqual(row.definedUnusedTokens, []);
});

test("counts custom properties declared by shipped inline style attributes", () => {
  const row = auditScenario({
    name: "inline-style-attribute",
    canonical,
    sources: [{ path: "app.js", source: 'const markup = `<div style="--score-angle: ${scoreAngle}deg"></div>`; .score { transform: rotate(var(--score-angle)); }' }],
  });
  assert.deepEqual(row.undefinedUsedTokens, []);
  assert.deepEqual(row.definedNoncanonicalTokens, ["--score-angle"]);
});

test("records build-time variable contracts without treating config strings as emitted CSS", () => {
  const row = auditScenario({
    name: "tailwind-contract",
    canonical,
    sources: [{ path: "ui/tailwind.config.ts", kind: "build-config", source: 'colors: { primary: "hsl(var(--color-primary))" }' }],
  });
  assert.deepEqual(row.undefinedUsedTokens, []);
  assert.deepEqual(row.buildConfigurationTokenReferences, [{
    sourceFile: "ui/tailwind.config.ts",
    tokens: ["--color-primary"],
  }]);
});

test("reports unresolved interpolated token names instead of dropping them", () => {
  const row = auditScenario({
    name: "dynamic-token-family",
    canonical,
    sources: ['element.style.getPropertyValue(`--color-${name}`); element.style.setProperty(`--color-${name}`, value); color: var(--color-${name});'],
  });
  assert.deepEqual(row.undefinedUsedTokens, []);
  assert.deepEqual(row.definedNoncanonicalTokens, []);
  assert.equal(row.unresolvedInterpolatedCount, 1);
  assert.match(row.unresolvedInterpolatedTokens[0], /^--color-\$\{name\} @/);
});

test("closed unions are expanded to explicit canonical token references", () => {
  const row = auditScenario({
    name: "closed-token-union",
    canonical: ":root { --elev-flat: none; --elev-raised: shadow; }",
    sources: ['type Elevation = "flat" | "raised"; const shadows: Record<Elevation, string> = { flat: "var(--elev-flat)", raised: "var(--elev-raised)" };'],
  });
  assert.deepEqual(row.undefinedUsedTokens, []);
  assert.equal(row.unresolvedInterpolatedCount, 0);
});

test("latest RCL interpolations resolve closed unions and report open string inputs", async () => {
  const repositoryRoot = resolve(dirname(fileURLToPath(import.meta.url)), "../../../..");
  const [card, contract, canonicalSource] = await Promise.all([
    readFile(join(repositoryRoot, "scenarios/react-component-library/library/components/Card/versions/1.4.1/Card.tsx"), "utf8"),
    readFile(join(repositoryRoot, "scenarios/react-component-library/library/foundations/Contracts/versions/1.0.1/Contracts.tsx"), "utf8"),
    readFile(join(repositoryRoot, "templates/design/_base/tokens.css"), "utf8"),
  ]);
  const canonicalTokens = new Set([...canonicalSource.matchAll(/(--[\w-]+)\s*:/g)].map(match => match[1]));
  const resolved = resolveClosedTokenFamily({
    expression: "--elev-${elevation}",
    source: card,
    typeSource: contract,
    typeName: "SurfaceElevation",
    canonicalTokens,
  });
  assert.equal(resolved.error, null);
  assert.deepEqual(resolved.values, ["flat", "raised", "floating", "overlay"]);
  assert.deepEqual(resolved.tokens, ["--elev-flat", "--elev-raised", "--elev-floating", "--elev-overlay"]);
  const motionPath = join(repositoryRoot, "scenarios/react-component-library/library/primitives/MotionPrimitive/versions/1.0.8/MotionPrimitive.tsx");
  const motion = await readFile(motionPath, "utf8");
  const motionFamily = resolveClosedTokenFamily({
    expression: "--dur-${duration}",
    source: motion,
    typeSource: motion,
    typeName: "MotionDuration",
    canonicalTokens,
  });
  assert.equal(motionFamily.error, null);
  assert.deepEqual(motionFamily.tokens, ["--dur-instant", "--dur-quick", "--dur-moderate", "--dur-deliberate"]);
  const clusterPath = join(repositoryRoot, "scenarios/react-component-library/library/primitives/Cluster/versions/1.0.2/Cluster.tsx");
  const cluster = await readFile(clusterPath, "utf8");
  assert.match(resolveClosedTokenFamily({
    expression: "--space-${gap}",
    source: cluster,
    typeSource: cluster,
    typeName: "ClusterGap",
    canonicalTokens,
  }).error, /closed type ClusterGap is missing/);
  assert.deepEqual(resolveClosedTokenFamily({
    expression: "--wb-${tone}",
    source: "var(--wb-${tone})",
    typeSource: 'type Tone = "one" | string;',
    typeName: "Tone",
    canonicalTokens,
  }).error, "type Tone is not a quoted string union");
});

test("collects shipped UI roots and referenced files while excluding generated output", async () => {
  const scenarioRoot = await mkdtemp(join(tmpdir(), "rcl-token-roots-"));
  try {
    const files = {
      "ui/index.html": '<link rel="stylesheet" href="./styles.css"><script src="./app.js"></script>',
      "ui/styles.css": ".page { color: var(--color-primary); }",
      "ui/app.js": 'document.body.style.color = "var(--color-primary)";',
      "ui/src/main.tsx": 'export const title = "app";',
      "ui/public/service-worker.js": 'const cache = "styles.css";',
      "ui/dist/generated.js": 'document.body.style.color = "var(--not-a-consumer)";',
      "ui/dist-lab/generated.css": ".built { color: var(--not-a-consumer); }",
      "ui/tailwind.config.js": 'colors: { primary: "hsl(var(--color-primary))" }',
      "ui/tailwind.theme.json": '{"colors":{"primary":"hsl(var(--color-primary))"}}',
      "templates/selected-tab-bridge/popup.html": '<script src="popup.js"></script>',
      "templates/selected-tab-bridge/popup.js": 'document.body.style.color = "var(--color-primary)";',
    };
    for (const [path, source] of Object.entries(files)) {
      const absolute = join(scenarioRoot, path);
      await mkdir(join(absolute, ".."), { recursive: true });
      await writeFile(absolute, source);
    }
    const result = await collectBrowserSources(scenarioRoot, "scenario-to-extension");
    assert.equal(result.sources.length, 9);
    assert.equal(result.sources.filter(entry => entry.kind === "build-config").length, 2);
    assert.deepEqual(result.sourceRoots.map(root => root.root), [
      "templates/selected-tab-bridge",
      "ui/build configuration",
      "ui/index.html",
      "ui/public",
      "ui/src",
    ]);
    assert.equal(result.sources.some(entry => entry.path.endsWith("generated.js")), false);
    assert.equal(result.sources.some(entry => entry.path.endsWith("generated.css")), false);
    assert.deepEqual(result.expectedSourceRoots, [
      "templates/selected-tab-bridge",
      "ui/build configuration",
      "ui/index.html",
      "ui/public",
      "ui/src",
    ]);
  } finally {
    await rm(scenarioRoot, { recursive: true, force: true });
  }
});

test("follows an explicit UI build script into its authored frontend root", async () => {
  const scenarioRoot = await mkdtemp(join(tmpdir(), "rcl-token-build-root-"));
  try {
    const files = {
      "ui/package.json": JSON.stringify({ scripts: { build: "npm --prefix ../ui-react run build" } }),
      "ui/index.html": '<script src="legacy.js"></script>',
      "ui/legacy.js": 'var(--legacy-token);',
      "ui/src/legacy.ts": 'var(--legacy-source-token);',
      "ui-react/index.html": '<script type="module" src="/src/main.tsx"></script>',
      "ui-react/src/main.tsx": 'import "./styles.css";',
      "ui-react/src/styles.css": ".page { color: var(--color-primary); }",
      "ui-react/public/icon.svg": "<svg />",
    };
    for (const [path, source] of Object.entries(files)) {
      const absolute = join(scenarioRoot, path);
      await mkdir(join(absolute, ".."), { recursive: true });
      await writeFile(absolute, source);
    }
    const result = await collectBrowserSources(scenarioRoot, "text-tools");
    assert.equal(result.sources.length, 3);
    assert.deepEqual(result.expectedSourceRoots, ["ui-react/index.html", "ui-react/public", "ui-react/src"]);
    assert.equal(result.sourceRoots.reduce((sum, root) => sum + root.sourceFiles, 0), 3);
    assert.equal(result.sources.some(entry => entry.path.includes("/ui/index.html") || entry.path.includes("/ui/src/")), false);
  } finally {
    await rm(scenarioRoot, { recursive: true, force: true });
  }
});

test("scans shipped UI sources and skips test fixtures", () => {
  assert.equal(isConsumerSource("src/components/Panel.css"), true);
  assert.equal(isConsumerSource("src/components/Panel.test.tsx"), false);
  assert.equal(isConsumerSource("src/test-utils/factory.ts"), false);
  assert.equal(isConsumerSource("src/test-setup.ts"), false);
  assert.equal(isConsumerSource("ui/dist/assets/index.js"), false);
});
