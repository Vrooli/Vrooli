#!/usr/bin/env node
/**
 * Reproducible, source-only RCL depth and local-copy census for React scenario UIs.
 *
 * A package.json declaration is recorded but never treated as adoption. Adoption
 * requires a versioned RCL import whose imported binding is used in source.
 * Runtime rendering, conditional paths, and visual quality need separate evidence.
 */
import { createHash } from "node:crypto";
import { readFile, readdir, stat, writeFile } from "node:fs/promises";
import { dirname, extname, isAbsolute, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const TOOL_DIR = dirname(fileURLToPath(import.meta.url));
const ROOT = resolve(TOOL_DIR, "../../..");
const SCENARIOS = join(ROOT, "scenarios");
const RCL_PREFIX = "@vrooli/react-component-library/";
const NON_SOURCE = /(?:\.test|\.spec|\.stories|\.story)\.[^.]+$/;
const SOURCE_EXT = new Set([".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"]);
const NON_PRODUCTION_DIRS = new Set(["test-utils", "__tests__"]);
const SCAFFOLD_ASSETS = new Set(["AppShell", "useLocale", "HealthCard"]);
const KIT_NAMES = new Set(["button", "input", "card", "textarea", "dialog"]);

async function filesUnder(dir) {
  let entries;
  try { entries = await readdir(dir, { withFileTypes: true }); }
  catch (error) { if (error.code === "ENOENT") return []; throw error; }
  const files = [];
  for (const entry of entries) {
    if (entry.name === "node_modules" || entry.name === "dist" || entry.name === ".git") continue;
    if (entry.isDirectory() && NON_PRODUCTION_DIRS.has(entry.name)) continue;
    const path = join(dir, entry.name);
    if (entry.isDirectory()) files.push(...await filesUnder(path));
    else if (SOURCE_EXT.has(entry.name.slice(entry.name.lastIndexOf("."))) && !NON_SOURCE.test(entry.name)) files.push(path);
  }
  return files;
}

async function readJson(path) {
  try { return JSON.parse(await readFile(path, "utf8")); }
  catch (error) { if (error.code === "ENOENT") return null; throw error; }
}

async function discoverScenarioUIs(scenariosRoot = SCENARIOS) {
  const entries = await readdir(scenariosRoot, { withFileTypes: true });
  const uis = [];
  for (const entry of entries) {
    // Hidden directories under scenarios are temporary worktrees and staging
    // copies, not members of the scenario fleet. They can contain complete UI
    // packages, so package.json alone is not sufficient to identify a target.
    if (!entry.isDirectory() || entry.name.startsWith(".")) continue;
    const uiDir = join(scenariosRoot, entry.name, "ui");
    const packageJson = await readJson(join(uiDir, "package.json"));
    if (!packageJson) continue;
    const declared = { ...(packageJson.dependencies ?? {}), ...(packageJson.devDependencies ?? {}) };
    if (!declared.react || !declared["react-dom"]) continue;
    uis.push({ scenario: entry.name, uiDir, packageJson });
  }
  return uis;
}

const SOURCE_EXTENSIONS = [".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"];

// Parse each import declaration independently, so bindings cannot bleed across
// an earlier package import or across braces in another declaration.
function importsIn(source) {
  const imports = [];
  const sourceFile = typeof source === "string"
    ? ts.createSourceFile("rcl-import-scan.tsx", source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX)
    : source;
  for (const statement of sourceFile.statements) {
    if (!ts.isImportDeclaration(statement)) continue;
    const specifier = isStringModule(statement.moduleSpecifier);
    if (!specifier?.startsWith(RCL_PREFIX) || statement.importClause?.isTypeOnly) continue;
    const subpath = specifier.startsWith(RCL_PREFIX) ? specifier.slice(RCL_PREFIX.length) : "index";
    const asset = subpath.split("/")[0] || "index";
    const bindings = importedBindings(statement.importClause).map((binding) => binding.local);
    imports.push({ specifier, asset, bindings: [...new Set(bindings)] });
  }
  return imports;
}

function importedBindings(importClause) {
  const bindings = [];
  if (!importClause || importClause.isTypeOnly) return bindings;
  if (importClause.name) bindings.push({ local: importClause.name.text, imported: "default", kind: "default" });
  if (importClause.namedBindings && ts.isNamedImports(importClause.namedBindings)) {
    for (const element of importClause.namedBindings.elements) {
      if (element.isTypeOnly) continue;
      bindings.push({ local: element.name.text, imported: element.propertyName?.text ?? element.name.text, kind: "named" });
    }
  } else if (importClause.namedBindings && ts.isNamespaceImport(importClause.namedBindings)) {
    bindings.push({ local: importClause.namedBindings.name.text, imported: "*", kind: "namespace" });
  }
  return bindings;
}

function referenceCounts(sourceFile, bindings) {
  const counts = new Map(bindings.map((binding) => [binding.local, 0]));
  const visit = (node) => {
    if (ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) return;
    if (ts.isIdentifier(node) && counts.has(node.text)) counts.set(node.text, counts.get(node.text) + 1);
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return counts;
}

function isStringModule(node) {
  return node && (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) ? node.text : null;
}

function moduleRequests(sourceFile) {
  const requests = [];
  for (const statement of sourceFile.statements) {
    if (ts.isImportDeclaration(statement)) {
      const specifier = isStringModule(statement.moduleSpecifier);
      if (!specifier) continue;
      if (statement.importClause?.isTypeOnly) continue;
      const bindings = importedBindings(statement.importClause);
      if (statement.importClause && bindings.length === 0) continue;
      const counts = referenceCounts(sourceFile, bindings);
      requests.push({
        specifier,
        bindings: bindings.map((binding) => ({ ...binding, usageCount: counts.get(binding.local) ?? 0 })),
        syntax: "import",
        sideEffect: !statement.importClause,
      });
    } else if (ts.isExportDeclaration(statement)) {
      const specifier = isStringModule(statement.moduleSpecifier);
      if (!specifier || statement.isTypeOnly) continue;
      const bindings = statement.exportClause && ts.isNamedExports(statement.exportClause)
        ? statement.exportClause.elements.filter((element) => !element.isTypeOnly).map((element) => ({
          local: element.name.text,
          imported: element.propertyName?.text ?? element.name.text,
          kind: "re-export",
          usageCount: 1,
        }))
        : [{ local: "*", imported: "*", kind: "re-export", usageCount: 1 }];
      requests.push({ specifier, bindings, syntax: "re-export", sideEffect: false });
    }
  }
  const visit = (node) => {
    if (ts.isCallExpression(node)) {
      const specifier = isStringModule(node.arguments[0]);
      if (specifier && node.expression.kind === ts.SyntaxKind.ImportKeyword) {
        requests.push({ specifier, bindings: [{ local: null, imported: null, kind: "dynamic", usageCount: null }], syntax: "dynamic-import", sideEffect: false });
      } else if (specifier && ts.isIdentifier(node.expression) && node.expression.text === "require") {
        requests.push({ specifier, bindings: [{ local: null, imported: null, kind: "require", usageCount: null }], syntax: "require", sideEffect: false });
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return requests;
}

async function pathAliases(uiDir) {
  const configPath = join(uiDir, "tsconfig.json");
  const loaded = ts.readConfigFile(configPath, ts.sys.readFile);
  if (loaded.error || !loaded.config) return { baseUrl: uiDir, paths: {} };
  const parsed = ts.parseJsonConfigFileContent(loaded.config, ts.sys, uiDir, undefined, configPath);
  return { baseUrl: parsed.options.baseUrl ?? uiDir, paths: parsed.options.paths ?? {} };
}

function aliasPaths(specifier, aliases) {
  const matches = [];
  for (const [pattern, targets] of Object.entries(aliases.paths)) {
    const star = pattern.indexOf("*");
    if (star === -1 ? pattern !== specifier : !specifier.startsWith(pattern.slice(0, star)) || !specifier.endsWith(pattern.slice(star + 1))) continue;
    const captured = star === -1 ? "" : specifier.slice(pattern.slice(0, star).length, specifier.length - pattern.slice(star + 1).length);
    for (const target of targets) matches.push(resolve(aliases.baseUrl, target.replace("*", captured)));
  }
  if (specifier.startsWith("@/")) matches.push(resolve(aliases.baseUrl, "src", specifier.slice(2)));
  return matches;
}

function candidatePaths(basePath) {
  if (extname(basePath)) return [basePath];
  return [basePath, ...SOURCE_EXTENSIONS.map((extension) => `${basePath}${extension}`), ...SOURCE_EXTENSIONS.map((extension) => join(basePath, `index${extension}`))];
}

async function resolveLocalModule(specifier, importer, uiDir, aliases, knownSourceFiles) {
  if (!specifier.startsWith(".") && !isAbsolute(specifier)) {
    const aliased = aliasPaths(specifier, aliases);
    if (!aliased.length) return null;
    for (const candidate of aliased.flatMap(candidatePaths)) if (knownSourceFiles.has(resolve(candidate))) return resolve(candidate);
    return null;
  }
  const basePath = isAbsolute(specifier) ? specifier : resolve(dirname(importer), specifier);
  for (const candidate of candidatePaths(basePath)) if (knownSourceFiles.has(resolve(candidate))) return resolve(candidate);
  return null;
}

function importVersion(specifier, latest) {
  const subpath = specifier.startsWith(RCL_PREFIX) ? specifier.slice(RCL_PREFIX.length).split("/") : [];
  const version = subpath[1];
  if (!version) return { requested: null, latest, state: "unversioned" };
  if (/^\d+$/.test(version)) return { requested: version, latest, state: String(latest).split(".")[0] === version ? "major-alias" : "stale-major" };
  return { requested: version, latest, state: version === latest ? "current-exact" : "stale-exact" };
}

async function analyzeUI(scenario, uiDir, packageJson, componentAssets, root = ROOT) {
  const srcFiles = await filesUnder(join(uiDir, "src"));
  const imported = [];
  const localCopies = [];
  const localComponentSources = [];
  const resolvedSourceFiles = new Set(srcFiles.map((file) => resolve(file)));
  const aliases = await pathAliases(uiDir);
  const importerRequests = new Map();
  const sourceHasher = createHash("sha256");
  for (const file of srcFiles) {
    const source = await readFile(file, "utf8");
    sourceHasher.update(relative(ROOT, file));
    sourceHasher.update("\0");
    sourceHasher.update(source);
    sourceHasher.update("\0");
    const sourceFile = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true, file.endsWith(".tsx") || file.endsWith(".jsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
    const imports = importsIn(sourceFile);
    for (const entry of imports) {
      const usageCounts = referenceCounts(sourceFile, entry.bindings.map((local) => ({ local })));
      const liveBindings = entry.bindings.filter((binding) => (usageCounts.get(binding) ?? 0) > 0);
      if (liveBindings.length) imported.push({
        ...entry,
        bindings: liveBindings,
        file: relative(ROOT, file),
        version: componentAssets.has(entry.asset)
          ? importVersion(entry.specifier, componentAssets.get(entry.asset))
          : { requested: null, latest: null, state: "unclassified" },
      });
    }
    const sourceParts = relative(join(uiDir, "src"), file).split("/");
    const basename = file.slice(file.lastIndexOf("/") + 1).replace(/\.[^.]+$/, "").toLowerCase();
    if (sourceParts[0] === "components") {
      localComponentSources.push({ file: relative(ROOT, file), kind: basename, sha256: createHash("sha256").update(source).digest("hex") });
    }
    const inComponentsUi = sourceParts.some((part, index) => part === "components" && sourceParts[index + 1] === "ui");
    if (inComponentsUi && KIT_NAMES.has(basename)) {
      const hash = createHash("sha256").update(source).digest("hex");
      localCopies.push({ file: relative(root, file), kind: basename, sha256: hash, absoluteFile: resolve(file) });
    }
    for (const request of moduleRequests(sourceFile)) {
      const importedFile = await resolveLocalModule(request.specifier, file, uiDir, aliases, resolvedSourceFiles);
      if (!importedFile) continue;
      const liveBindings = request.bindings.filter((binding) => binding.usageCount === null || binding.usageCount > 0 || binding.kind === "re-export");
      const entry = {
        file: relative(root, file),
        specifier: request.specifier,
        syntax: request.syntax,
        status: liveBindings.length || request.sideEffect ? "live" : "dead",
        symbols: request.sideEffect ? [{ imported: "(side effect)", local: null, kind: "side-effect", usageCount: 1 }] : request.bindings.map(({ imported, local, kind, usageCount }) => ({ imported, local, kind, usageCount })),
      };
      const requests = importerRequests.get(importedFile) ?? [];
      requests.push(entry);
      importerRequests.set(importedFile, requests);
    }
  }
  for (const copy of localCopies) {
    const byImporter = new Map();
    for (const request of importerRequests.get(copy.absoluteFile) ?? []) {
      const importer = byImporter.get(request.file) ?? { file: request.file, status: "dead", symbols: [], imports: [] };
      importer.imports.push({ specifier: request.specifier, syntax: request.syntax, status: request.status, symbols: request.symbols });
      importer.symbols.push(...request.symbols);
      if (request.status === "live") importer.status = "live";
      byImporter.set(request.file, importer);
    }
    copy.importers = [...byImporter.values()].map((importer) => ({
      ...importer,
      symbols: importer.symbols.sort((a, b) => `${a.local ?? ""}:${a.imported ?? ""}`.localeCompare(`${b.local ?? ""}:${b.imported ?? ""}`)),
      imports: importer.imports.sort((a, b) => a.specifier.localeCompare(b.specifier) || a.syntax.localeCompare(b.syntax)),
    })).sort((a, b) => a.file.localeCompare(b.file));
    copy.referenceStatus = copy.importers.some((entry) => entry.status === "live") ? "referenced" : "unreferenced";
    copy.orphan = copy.referenceStatus === "unreferenced";
    copy.importerCount = copy.importers.length;
    copy.liveImporterCount = copy.importers.filter((entry) => entry.status === "live").length;
    delete copy.absoluteFile;
  }
  const assets = [...new Set(imported.map((entry) => entry.asset))].sort();
  const components = assets.filter((asset) => componentAssets.has(asset));
  const substantive = components.filter((asset) => !SCAFFOLD_ASSETS.has(asset));
  const unclassified = assets.filter((asset) => !componentAssets.has(asset));
  const declared = { ...(packageJson.dependencies ?? {}), ...(packageJson.devDependencies ?? {}) };
  const rclDeclared = Boolean(declared["@vrooli/react-component-library"]);
  sourceHasher.update(JSON.stringify(packageJson));
  return {
    scenario,
    package: relative(root, join(uiDir, "package.json")),
    sourceFingerprint: sourceHasher.digest("hex"),
    rclDeclared,
    rclDeclaration: declared["@vrooli/react-component-library"] ?? null,
    sourceFiles: srcFiles.length,
    directImportCount: imported.length,
    distinctAssets: assets.length,
    distinctComponents: components.length,
    substantiveAssets: substantive.length,
    assets,
    componentAssets: components,
    substantiveAssetsList: substantive,
    unclassifiedAssets: unclassified,
    adoption: substantive.length ? "substantive" : components.length ? "scaffold-only" : "none",
    localComponentSourceFiles: localComponentSources.length,
    localKitCopies: localCopies,
    localComponentSources,
    imports: imported,
  };
}

async function census() {
  const componentAssets = new Map();
  const manifestHashes = [];
  const componentRoot = join(SCENARIOS, "react-component-library/library/components");
  for (const assetDir of await readdir(componentRoot, { withFileTypes: true })) {
    if (!assetDir.isDirectory()) continue;
    const manifest = await readJson(join(componentRoot, assetDir.name, "component.json"));
    if (manifest?.assetKind === "component") {
      componentAssets.set(assetDir.name, manifest.latest ?? null);
      manifestHashes.push(`${assetDir.name}:${createHash("sha256").update(JSON.stringify(manifest)).digest("hex")}`);
    }
  }
  const uis = [];
  for (const entry of await discoverScenarioUIs()) {
    uis.push(await analyzeUI(entry.scenario, entry.uiDir, entry.packageJson, componentAssets));
  }
  const adoption = Object.fromEntries(["substantive", "scaffold-only", "none"].map((state) => [state, uis.filter((ui) => ui.adoption === state).length]));
  const countBy = (field) => Object.fromEntries([...new Set(uis.flatMap((ui) => ui[field]))].sort().map((asset) => [asset, uis.filter((ui) => ui[field].includes(asset)).length]));
  const depthBands = Object.fromEntries([["zero", 0, 0], ["1-3", 1, 3], ["4-10", 4, 10], ["11-25", 11, 25], ["26+", 26, Infinity]].map(([name, min, max]) => [name, uis.filter((ui) => ui.distinctComponents >= min && ui.distinctComponents <= max).length]));
  const componentImportVersionStates = Object.fromEntries(
    ["current-exact", "major-alias", "stale-exact", "stale-major", "unversioned", "unclassified"].map((state) => [
      state,
      uis.reduce(
        (total, ui) => total + ui.imports.filter((entry) => ui.componentAssets.includes(entry.asset) && entry.version.state === state).length,
        0,
      ),
    ]),
  );
  const localCopyGroups = new Map();
  for (const ui of uis) for (const copy of ui.localKitCopies) {
    const key = `${copy.kind}:${copy.sha256}`;
    const files = localCopyGroups.get(key) ?? [];
    files.push({ scenario: ui.scenario, file: copy.file });
    localCopyGroups.set(key, files);
  }
  const groups = [...localCopyGroups].map(([key, files]) => {
    const [kind, sha256] = key.split(":");
    return { kind, sha256, files: files.length, uis: [...new Set(files.map((item) => item.scenario))].length, paths: files };
  }).sort((a, b) => b.files - a.files || a.kind.localeCompare(b.kind));
  const repeatedComponents = new Map();
  for (const ui of uis) for (const file of ui.localComponentSources) {
    const key = `${file.kind}:${file.sha256}`;
    const instances = repeatedComponents.get(key) ?? [];
    instances.push({ scenario: ui.scenario, file: file.file });
    repeatedComponents.set(key, instances);
  }
  const componentCopyGroups = [...repeatedComponents].map(([key, files]) => {
    const [kind, sha256] = key.split(":");
    return { kind, sha256, files: files.length, uis: [...new Set(files.map((item) => item.scenario))].length, paths: files };
  }).filter((group) => group.uis > 1).sort((a, b) => b.files - a.files || a.kind.localeCompare(b.kind));
  const kitFiles = uis.flatMap((ui) => ui.localKitCopies.map((copy) => ({ scenario: ui.scenario, ...copy })));
  const componentFiles = uis.flatMap((ui) => ui.localComponentSources);
  return {
    schema: "rcl-fleet-adoption-census/v2",
    measuredAt: new Date().toISOString(),
    evidenceLimit: "Source-only import and file census. A live import does not establish that a route renders it; runtime, build-output identity, and visual quality are not evaluated.",
    scope: { reactUIs: uis.length, definition: "scenario UI package declares both react and react-dom" },
    sourceFingerprint: createHash("sha256").update(uis.map((ui) => `${ui.scenario}:${ui.sourceFingerprint}`).sort().join("\n")).update(manifestHashes.sort().join("\n")).digest("hex"),
    totals: {
      rclDeclared: uis.filter((ui) => ui.rclDeclared).length,
      withLiveRclImport: uis.filter((ui) => ui.directImportCount > 0).length,
      adoption,
      rclDirectImports: uis.reduce((total, ui) => total + ui.directImportCount, 0),
      directComponentAssets: uis.reduce((total, ui) => total + ui.componentAssets.length, 0),
      componentDepthBands: depthBands,
      importVersionStates: Object.fromEntries(["current-exact", "major-alias", "stale-exact", "stale-major", "unversioned", "unclassified"].map((state) => [state, uis.reduce((total, ui) => total + ui.imports.filter((entry) => entry.version.state === state).length, 0)])),
      componentImportVersionStates,
      componentImports: Object.values(componentImportVersionStates).reduce((total, count) => total + count, 0),
      uniqueAssetUse: countBy("assets"),
      uniqueComponentUse: countBy("componentAssets"),
      localComponentSourceFiles: componentFiles.length,
      localComponentSourceUIs: new Set(componentFiles.map((item) => item.file.split("/ui/src/")[0])).size,
      exactRepeatedComponentGroups: componentCopyGroups.length,
      exactRepeatedComponentFiles: componentCopyGroups.reduce((total, group) => total + group.files, 0),
      exactComponentCopiesBeyondFirst: componentCopyGroups.reduce((total, group) => total + group.files - 1, 0),
      scaffoldAssetOnly: uis.filter((ui) => ui.adoption === "scaffold-only").length,
      localKitFiles: kitFiles.length,
      localKitUIs: new Set(kitFiles.map((item) => item.scenario)).size,
      localKitFilesWithLiveImporters: kitFiles.filter((item) => item.referenceStatus === "referenced").length,
      unreferencedLocalKitFiles: kitFiles.filter((item) => item.referenceStatus === "unreferenced").length,
      localKitProductionImporterRecords: kitFiles.reduce((total, item) => total + item.importerCount, 0),
      byteIdenticalLocalCopyGroups: groups.filter((group) => group.files > 1).length,
    },
    kitDefinition: "Source files beneath a components/ui directory named button, input, card, textarea, or dialog; tests/stories are excluded. Each row includes source SHA-256, production source import requests resolved to that exact file, imported symbols and textual usage counts where available, and referenced/unreferenced status. Type-only imports are excluded; dynamic imports and require calls have unknown symbol counts. A zero live-import row is unreferenced/orphaned. SHA-256 groups identify byte-identical candidates, not proof of API equivalence.",
    componentCopyDefinition: "Production TS/JS source under src/components. Exact copy candidates share both basename and SHA-256 across different React UIs. This is evidence of duplicate text, not proof of shared API semantics or a suitable RCL replacement.",
    localCopies: { files: kitFiles, exactGroups: groups, componentSourceFiles: componentFiles.length, exactComponentGroups: componentCopyGroups },
    uis: uis.sort((a, b) => a.scenario.localeCompare(b.scenario)),
  };
}

export { analyzeUI, discoverScenarioUIs, importsIn, moduleRequests };

function summary(report) {
  const { totals, scope } = report;
  return [
    `RCL fleet source census · ${scope.reactUIs} React UIs`,
    `Source fingerprint: ${report.sourceFingerprint}`,
    `Declarations ${totals.rclDeclared}; live imports ${totals.withLiveRclImport}; adoption: ${totals.adoption.substantive} substantive, ${totals.adoption["scaffold-only"]} scaffold-only, ${totals.adoption.none} none.`,
    `Direct component depth: ${Object.entries(totals.componentDepthBands).map(([band, count]) => `${band}: ${count}`).join(" · ")}.`,
    `RCL version imports: ${Object.entries(totals.importVersionStates).map(([state, count]) => `${state}: ${count}`).join(" · ")}.`,
    `Selected local kit: ${totals.localKitFiles} files in ${totals.localKitUIs} UIs; ${totals.byteIdenticalLocalCopyGroups} byte-identical groups shared across multiple UIs.`,
    ...(report.fleetGate ? report.fleetGate.checks.map((check) => `${check.id}: ${check.observed}/${check.target} · ${check.pass ? "PASS" : "FAIL"}`) : []),
    ...(report.fleetGates ? report.fleetGates.flatMap((gate) => [
      `${gate.mode}: ${gate.passed ? "PASS" : "FAIL"}`,
      ...gate.checks.map((check) => `  ${check.id}: ${check.observed}/${check.target} · ${check.pass ? "PASS" : "FAIL"}`),
    ]) : []),
    "Static source evidence only. Read the JSON for per-UI imports, paths, hashes, and residuals.",
  ].join("\n");
}

function makeGate(report, requireExact) {
  const versions = report.totals.componentImportVersionStates;
  const exactImports = versions["current-exact"];
  const checks = [
    {
      id: "substantive-rcl-uis",
      observed: report.totals.adoption.substantive,
      target: report.scope.reactUIs,
      pass: report.totals.adoption.substantive === report.scope.reactUIs,
    },
    {
      id: "selected-local-kit-files",
      observed: report.totals.localKitFiles,
      target: 0,
      pass: report.totals.localKitFiles === 0,
    },
    {
      id: "stale-component-imports",
      observed: versions["stale-exact"] + versions["stale-major"],
      target: 0,
      pass: versions["stale-exact"] + versions["stale-major"] === 0,
    },
  ];
  if (requireExact) {
    checks.push({
      id: "exact-current-component-imports",
      observed: exactImports,
      target: report.totals.componentImports,
      pass: exactImports === report.totals.componentImports,
    });
  }
  return {
    schema: "rcl-fleet-adoption-gate/v1",
    mode: requireExact ? "enforce-exact" : "enforce",
    passed: checks.every((check) => check.pass),
    checks,
    evidenceLimit: "Static source policy only. It does not prove route rendering, runtime identity, behavior, or visual quality.",
  };
}

async function main(args) {
  if (args.includes("--help") || args.includes("-h")) {
    process.stdout.write(`Usage: node fleet-adoption-census.mjs [--summary] [--json-out <path>] [--enforce] [--enforce-exact] [--all-modes]\n\n--enforce       Fail unless every React UI has substantive RCL depth, selected local kit copies are zero, and stale component imports are zero.\n--enforce-exact Also require every catalog component import to name its exact current release. Implies --enforce.\n--all-modes     Record both enforcement modes against the same census fingerprint.\n--json-out      Write the full reproducible source report to a file.\n--summary       Print a concise text report instead of JSON.\n`);
    return;
  }
  const outFlag = args.indexOf("--json-out");
  const report = await census();
  if (args.includes("--all-modes")) {
    report.fleetGates = [false, true].map((requireExact) => makeGate(report, requireExact));
    if (!report.fleetGates.every((gate) => gate.passed)) process.exitCode = 1;
  } else if (args.includes("--enforce") || args.includes("--enforce-exact")) {
    report.fleetGate = makeGate(report, args.includes("--enforce-exact"));
    if (!report.fleetGate.passed) process.exitCode = 1;
  }
  const json = `${JSON.stringify(report, null, 2)}\n`;
  if (outFlag !== -1 && args[outFlag + 1]) await writeFile(resolve(args[outFlag + 1]), json);
  if (args.includes("--summary")) process.stdout.write(`${summary(report)}\n`);
  else if (outFlag === -1 || !args[outFlag + 1]) process.stdout.write(json);
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await main(process.argv.slice(2));
