import { readFile, readdir, stat } from "node:fs/promises";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const ui = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const root = resolve(ui, "../../..");
const canonicalPath = join(root, "templates/design/_base/tokens.css");
const allowlistPath = join(ui, "scripts/consumer-token-allowlist.json");
const contractsPath = join(ui, "scripts/consumer-token-contracts.json");
const sourceExtensions = new Set([".css", ".html", ".js", ".jsx", ".json", ".ts", ".tsx"]);
const rclSourceExtensions = new Set([".css", ".html", ".js", ".jsx", ".ts", ".tsx"]);
const buildDataFiles = new Set(["tailwind.theme.json", "token-map.json"]);
// Test fixtures exercise arbitrary CSS variables but are not shipped consumers.
const nonConsumerDirectories = new Set(["__mocks__", "__tests__", "test-utils"]);
const generatedDirectories = new Set(["node_modules", "dist", "dist-live", "build", "coverage", ".vite"]);
const browserExtensionRoots = {
  "device-control": ["extension"],
  "scenario-to-extension": ["templates/vanilla"],
};

export function isConsumerSource(path) {
  const normalized = path.replaceAll("\\", "/");
  const segments = normalized.split("/");
  const file = segments.at(-1);
  const extension = file.slice(file.lastIndexOf(".")).toLowerCase();
  if (extension === ".json" && !buildDataFiles.has(file)) return false;
  return !segments.some(segment => nonConsumerDirectories.has(segment))
    && !segments.some(isGeneratedDirectory)
    && !/\.(?:test|spec)\.[^.]+$/i.test(file)
    && file !== "test-setup.ts"
    && sourceExtensions.has(extension);
}

function isGeneratedDirectory(segment) {
  return generatedDirectories.has(segment)
    || /^(?:dist|build)(?:-|$)/.test(segment)
    || /^lab-dist(?:-|$)/.test(segment);
}

function names(pattern, source) {
  return new Set([...source.matchAll(pattern)]
    .filter(match => {
      const token = match[1] ?? match[0];
      const tokenStart = match.index + match[0].indexOf(token);
      return !source.slice(tokenStart + token.length).startsWith("${");
    })
    .map(match => match[1] ?? match[0]));
}

function withoutComments(source) {
  return source.replace(/\/\*[\s\S]*?\*\/|(^|[^:])\/\/.*$/gm, "$1");
}

function localAssetReference(reference, baseDir, allowedRoot) {
  if (!reference || /^(?:[a-z]+:|\/\/|#|data:)/i.test(reference)) return null;
  const pathname = reference.split(/[?#]/, 1)[0];
  if (!pathname || !sourceExtensions.has(pathname.slice(pathname.lastIndexOf(".")).toLowerCase())) return null;
  const target = resolve(reference.startsWith("/") ? allowedRoot : baseDir, `.${reference.startsWith("/") ? pathname : `/${pathname}`}`);
  return target.startsWith(`${allowedRoot}/`) ? target : null;
}

function referencedAssets(source, sourcePath, uiRoot) {
  const references = [];
  for (const match of source.matchAll(/(?:src|href)\s*=\s*["']([^"']+)["']/gi)) references.push(match[1]);
  for (const match of source.matchAll(/(?:from\s*|import\s*\(|require\s*\()\s*["']([^"']+)["']/g)) references.push(match[1]);
  for (const match of source.matchAll(/@import\s+(?:url\()?\s*["']([^"']+)["']/gi)) references.push(match[1]);
  return references.map(reference => localAssetReference(reference, dirname(sourcePath), uiRoot)).filter(Boolean);
}

export async function collectBrowserSources(scenarioRoot, scenarioName) {
  const uiRoot = join(scenarioRoot, "ui");
  let uiBuildsReact = false;
  try {
    const uiPackage = JSON.parse(await readFile(join(uiRoot, "package.json"), "utf8"));
    uiBuildsReact = typeof uiPackage.scripts?.build === "string" && /(?:\.\.\/)?ui-react(?:\/|\s|$)/.test(uiPackage.scripts.build);
  } catch (error) {
    if (error.code !== "ENOENT" && !(error instanceof SyntaxError)) throw error;
  }
  const sources = new Map();
  const roots = new Map();
  const expectedRoots = [];
  async function expectRoot(path, rootName, condition = "exists") {
    try {
      const info = await stat(path);
      if (condition === "directory" && !info.isDirectory()) return;
      if (condition === "file" && !info.isFile()) return;
      expectedRoots.push(rootName);
      roots.set(rootName, new Set());
    } catch (error) {
      if (error.code !== "ENOENT") throw error;
    }
  }
  async function addFile(path, rootName, rootBoundary, kind = "browser") {
    if (!path.startsWith(`${scenarioRoot}/`) || !isConsumerSource(path)) return;
    if (sources.has(path)) return sources.get(path).source;
    let source;
    try {
      source = await readFile(path, "utf8");
    } catch (error) {
      if (error.code === "ENOENT") return;
      throw error;
    }
    sources.set(path, { path, source, rootBoundary, kind });
    if (!roots.has(rootName)) roots.set(rootName, new Set());
    roots.get(rootName).add(path);
    return source;
  }
  async function walkRoot(rootPath, rootName, { htmlEntries = false } = {}) {
    const referenceBoundary = rootName.startsWith("ui/") ? uiRoot
      : rootName.startsWith("ui-react/") ? join(scenarioRoot, "ui-react")
        : rootPath;
    let entries;
    try {
      entries = await readdir(rootPath, { withFileTypes: true });
    } catch (error) {
      if (error.code === "ENOENT") return;
      if (error.code !== "ENOTDIR") throw error;
    }
    if (htmlEntries) {
      const queue = entries
        ? entries.filter(item => item.isFile() && item.name.toLowerCase().endsWith(".html")).map(item => join(rootPath, item.name))
        : rootPath.toLowerCase().endsWith(".html") ? [rootPath] : [];
      const seen = new Set();
      while (queue.length) {
        const path = queue.shift();
        if (seen.has(path)) continue;
        seen.add(path);
        const source = await addFile(path, rootName, referenceBoundary);
        if (!source) continue;
        for (const reference of referencedAssets(source, path, referenceBoundary)) queue.push(reference);
      }
      return;
    }
    if (!entries) {
      await addFile(rootPath, rootName, uiRoot);
      return;
    }
    async function walk(current) {
      for (const entry of await readdir(current, { withFileTypes: true })) {
        const path = join(current, entry.name);
        if (entry.isDirectory()) {
          if (!isGeneratedDirectory(entry.name) && !nonConsumerDirectories.has(entry.name)) await walk(path);
        } else await addFile(path, rootName, referenceBoundary);
      }
    }
    await walk(rootPath);
  }

  if (uiBuildsReact) {
    for (const [relativeRoot, condition, htmlEntries] of [
      ["ui-react/src", "directory", false],
      ["ui-react/public", "directory", false],
      ["ui-react/index.html", "file", true],
    ]) {
      await expectRoot(join(scenarioRoot, relativeRoot), relativeRoot, condition);
      await walkRoot(join(scenarioRoot, relativeRoot), relativeRoot, { htmlEntries });
    }
  } else {
    await expectRoot(join(uiRoot, "src"), "ui/src", "directory");
    await expectRoot(join(uiRoot, "public"), "ui/public", "directory");
    await expectRoot(join(uiRoot, "index.html"), "ui/index.html", "file");
  }
  const frontendRoots = uiBuildsReact ? [join(scenarioRoot, "ui-react")] : [uiRoot];
  for (const frontendRoot of frontendRoots) {
    let entries = [];
    try {
      entries = await readdir(frontendRoot, { withFileTypes: true });
    } catch (error) {
      if (error.code !== "ENOENT") throw error;
    }
    const configurationFiles = entries
      .filter(entry => entry.isFile()
        && (/^(?:tailwind|vite|postcss)\.config\.[^.]+$/.test(entry.name) || buildDataFiles.has(entry.name)))
      .map(entry => join(frontendRoot, entry.name));
    if (configurationFiles.length) {
      const rootName = "ui/build configuration";
      expectedRoots.push(rootName);
      roots.set(rootName, new Set());
      for (const path of configurationFiles) await addFile(path, rootName, frontendRoot, "build-config");
    }
  }
  await expectRoot(join(uiRoot, "electron"), "ui/electron", "directory");
  await expectRoot(join(scenarioRoot, "api/static"), "api/static", "directory");
  for (const rootName of expectedRoots) {
    const rootPath = join(scenarioRoot, rootName);
    if (uiBuildsReact && ["ui/src", "ui/public", "ui/index.html"].includes(rootName)) continue;
    if (uiBuildsReact && rootName.startsWith("ui-react/")) continue;
    await walkRoot(rootPath, rootName, { htmlEntries: rootName === "ui/index.html" || rootName === "ui/electron" || rootName === "api/static" });
  }
  for (const relativeRoot of browserExtensionRoots[scenarioName] ?? []) {
    await expectRoot(join(scenarioRoot, relativeRoot), relativeRoot, "directory");
    await walkRoot(join(scenarioRoot, relativeRoot), relativeRoot, { htmlEntries: true });
  }

  // Root HTML entries can import JavaScript modules that in turn import local CSS/TS modules.
  const queue = [...sources.values()];
  const processed = new Set();
  while (queue.length) {
    const entry = queue.shift();
    if (processed.has(entry.path)) continue;
    processed.add(entry.path);
    for (const path of referencedAssets(entry.source, entry.path, entry.rootBoundary)) {
      if (sources.has(path)) continue;
      const source = await addFile(path, "ui entry dependencies", entry.rootBoundary);
      if (source) queue.push({ path, source, rootBoundary: entry.rootBoundary });
    }
  }
  return {
    sources: [...sources.values()],
    sourceRoots: [...roots.entries()].map(([root, files]) => ({ root, sourceFiles: files.size })).sort((a, b) => a.root.localeCompare(b.root)),
    expectedSourceRoots: [...new Set(expectedRoots)].sort(),
  };
}

async function collectLatestRclTokenConsumers(libraryRoot) {
  const consumers = new Map();
  const interpolations = [];
  const sourceRoots = ["components", "foundations", "primitives", "services"];
  async function walk(directory) {
    let entries;
    try {
      entries = await readdir(directory, { withFileTypes: true });
    } catch (error) {
      if (error.code === "ENOENT") return;
      throw error;
    }
    for (const entry of entries) {
      const path = join(directory, entry.name);
      if (entry.isDirectory()) {
        if (entry.name !== "versions") await walk(path);
        continue;
      }
      if (entry.name !== "component.json") continue;
      const manifest = JSON.parse(await readFile(path, "utf8"));
      if (!manifest.latest) continue;
      const latestRoot = join(dirname(path), "versions", manifest.latest);
      for (const file of await readdir(latestRoot, { withFileTypes: true }).catch(error => error.code === "ENOENT" ? [] : Promise.reject(error))) {
        if (!file.isFile() || !rclSourceExtensions.has(file.name.slice(file.name.lastIndexOf(".")).toLowerCase())) continue;
        const sourcePath = join(latestRoot, file.name);
        const source = withoutComments(await readFile(sourcePath, "utf8"));
        for (const match of source.matchAll(/var\(\s*(--[^)\s]*\$\{[^}]+\}[^)\s]*)\s*\)/g)) {
          interpolations.push({ expression: match[1], sourceFile: sourcePath });
        }
        for (const token of names(/(--[\w-]+)/g, source)) {
          if (!consumers.has(token)) consumers.set(token, new Set());
          consumers.get(token).add(sourcePath);
        }
      }
    }
  }
  for (const directory of sourceRoots) await walk(join(libraryRoot, directory));
  return { consumers, interpolations: interpolations.sort((a, b) => a.sourceFile.localeCompare(b.sourceFile) || a.expression.localeCompare(b.expression)) };
}

export function resolveClosedTokenFamily({ expression, source, typeSource, typeName, canonicalTokens }) {
  if (!source.includes(`var(${expression})`)) return { error: `source does not contain var(${expression})`, tokens: [] };
  const type = typeSource.match(new RegExp(`(?:export\\s+)?type\\s+${typeName}\\s*=\\s*([^;]+);`));
  if (!type) return { error: `closed type ${typeName} is missing`, tokens: [] };
  const values = [...type[1].matchAll(/["']([^"']+)["']/g)].map(match => match[1]);
  if (!values.length || values.join("").length !== type[1].replace(/\s/g, "").replaceAll("|", "").replaceAll('"', "").replaceAll("'", "").length) {
    return { error: `type ${typeName} is not a quoted string union`, tokens: [] };
  }
  const prefix = expression.slice(0, expression.indexOf("${"));
  const tokens = values.map(value => `${prefix}${value}`);
  const missing = tokens.filter(token => !canonicalTokens.has(token));
  return { error: missing.length ? `canonical tokens missing: ${missing.join(", ")}` : null, tokens, values };
}

function declaredProperties(source) {
  const properties = [];
  for (const match of source.matchAll(/(--[\w-]+)\s*:/g)) {
    const index = match.index;
    if (source.lastIndexOf("{", index) > source.lastIndexOf("}", index)) properties.push(match[1]);
  }
  for (const match of source.matchAll(/(["'`])(--[\w-]+)\1\s*:/g)) {
    const index = match.index;
    if (source.lastIndexOf("{", index) > source.lastIndexOf("}", index)) properties.push(match[2]);
  }
  for (const match of source.matchAll(/\[\s*(["'`])(--[\w-]+)\1\s*\]\s*=/g)) {
    properties.push(match[2]);
  }
  for (const match of source.matchAll(/\bstyle\s*=\s*(["'`])([\s\S]*?)\1/gi)) {
    for (const declaration of match[2].matchAll(/(--[\w-]+)\s*:/g)) properties.push(declaration[1]);
  }
  return properties;
}

export function auditScenario({ name, sources, canonical, allowed = [], sourceRoots = [], expectedSourceRoots = [] }) {
  const declared = new Set();
  const used = new Set();
  const declaredIn = new Map();
  const usedIn = new Map();
  const canonicalAliases = new Map();
  const unresolvedInterpolations = new Set();
  const sourceEntries = sources.map((entry, index) => typeof entry === "string" ? { path: `<source-${index}>`, source: entry } : entry);
  const browserEntries = sourceEntries.filter(entry => entry.kind !== "build-config");
  const recordPath = (map, token, path) => {
    if (!map.has(token)) map.set(token, new Set());
    map.get(token).add(path);
  };
  for (const entry of browserEntries) {
    const text = withoutComments(entry.source);
    for (const token of declaredProperties(text)) {
      declared.add(token);
      recordPath(declaredIn, token, entry.path);
    }
    for (const token of names(/var\(\s*(--[\w-]+)/g, text)) {
      used.add(token);
      recordPath(usedIn, token, entry.path);
    }
    for (const token of names(/setProperty\(\s*["'`](--[\w-]+)/g, text)) {
      declared.add(token);
      recordPath(declaredIn, token, entry.path);
    }
    for (const token of names(/getPropertyValue\(\s*["'`](--[\w-]+)/g, text)) {
      used.add(token);
      recordPath(usedIn, token, entry.path);
    }
    for (const match of text.matchAll(/(--[\w-]+)\s*:\s*var\(\s*(--[\w-]+)/g)) {
      if (!canonicalAliases.has(match[1])) canonicalAliases.set(match[1], new Map());
      const sites = canonicalAliases.get(match[1]);
      if (!sites.has(match[2])) sites.set(match[2], new Set());
      sites.get(match[2]).add(entry.path);
    }
    for (const match of text.matchAll(/var\(\s*(--[^)\s]+\$\{[^}]+\}[^)\s]*)\)/g)) unresolvedInterpolations.add(`${match[1]} @ ${entry.path}`);
    for (const match of text.matchAll(/(?:setProperty|getPropertyValue)\(\s*[`"'](--[^`"']*\$\{[^}]+\}[^`"']*)[`"']/g)) unresolvedInterpolations.add(`${match[1]} @ ${entry.path}`);
  }
  const canonicalNames = names(/(--[\w-]+)\s*:/g, withoutComments(canonical));
  const allow = new Set(allowed);
  const undefinedUsed = [...used].filter(token => !declared.has(token) && !canonicalNames.has(token)).sort();
  const definedNoncanonical = [...declared].filter(token => !canonicalNames.has(token)).sort();
  const definedNoncanonicalOutsideAllowlist = definedNoncanonical.filter(token => !allow.has(token));
  const definedUnused = [...declared].filter(token => !canonicalNames.has(token) && !used.has(token) && !allow.has(token)).sort();
  return {
    scenario: name,
    sourceFiles: sourceEntries.length,
    sourceRoots,
    expectedSourceRoots,
    uncoveredSourceRoots: expectedSourceRoots.filter(root => !sourceRoots.some(entry => entry.root === root)),
    buildConfigurationTokenReferences: sourceEntries.filter(entry => entry.kind === "build-config").map(entry => ({
      sourceFile: entry.path,
      tokens: [...new Set([...entry.source.matchAll(/(--[\w-]+)/g)].map(match => match[1]))].sort(),
    })).sort((a, b) => a.sourceFile.localeCompare(b.sourceFile)),
    unresolvedInterpolatedTokens: [...unresolvedInterpolations].sort(),
    tokenEvidence: [...new Set([...declared, ...used])].filter(token => !canonicalNames.has(token)).sort().map(token => ({
      token,
      declaredIn: [...(declaredIn.get(token) ?? [])].sort(),
      usedIn: [...(usedIn.get(token) ?? [])].sort(),
      canonicalAliasTargets: [...(canonicalAliases.get(token)?.entries() ?? [])]
        .filter(([target]) => canonicalNames.has(target))
        .map(([target, paths]) => ({ token: target, sourceFiles: [...paths].sort() }))
        .sort((a, b) => a.token.localeCompare(b.token)),
    })),
    undefinedUsedTokens: undefinedUsed,
    definedNoncanonicalTokens: definedNoncanonical,
    definedNoncanonicalOutsideAllowlistTokens: definedNoncanonicalOutsideAllowlist,
    definedUnusedTokens: definedUnused,
    undefinedUsedCount: undefinedUsed.length,
    definedNoncanonicalCount: definedNoncanonical.length,
    definedNoncanonicalOutsideAllowlistCount: definedNoncanonicalOutsideAllowlist.length,
    definedUnusedCount: definedUnused.length,
    unresolvedInterpolatedCount: unresolvedInterpolations.size,
  };
}

export function tokenContractErrors({ token, contract, evidence, buildConfigurationSources = [] }) {
  const errors = [];
  const same = (left, right) => JSON.stringify([...new Set(left)].sort()) === JSON.stringify([...new Set(right)].sort());
  const declaredIn = evidence?.declaredIn ?? [];
  const usedIn = evidence?.usedIn ?? [];
  const canonicalRoles = (evidence?.canonicalAliasTargets ?? []).flatMap(item => item.sourceFiles.map(sourceFile => `${item.token}\t${sourceFile}`));
  const declaredRoles = (contract?.canonicalRoles ?? []).flatMap(item => (item.sourceFiles ?? []).map(sourceFile => `${item.token}\t${sourceFile}`));
  const rclConsumers = evidence?.rclConsumerSources ?? [];
  const contractRclConsumers = contract?.rclConsumers ?? [];
  const contractTypes = new Set([
    "canonical-role-adapter", "local-design-variable", "local-theme-data", "rcl-public-variable",
    "build-time-theme-variable", "fullcalendar-css-property", "tailwind-ring-property", "file-viewer-theme-property",
  ]);
  if (!contract || !contractTypes.has(contract.contractType)) errors.push(`${token}: missing or unknown contract type`);
  if (!same(contract?.declaredIn ?? [], declaredIn)) errors.push(`${token}: declaration paths differ from current source evidence`);
  if (!same(contract?.usedIn ?? [], usedIn)) errors.push(`${token}: consumer paths differ from current source evidence`);
  if (!same(declaredRoles, canonicalRoles)) errors.push(`${token}: canonical role mapping differs from current source evidence`);
  if (!same(contractRclConsumers, rclConsumers)) errors.push(`${token}: RCL consumer paths differ from current published assets`);
  if (!same(contract?.buildConfigurationSources ?? [], buildConfigurationSources)) errors.push(`${token}: build configuration paths differ from current source evidence`);
  if (!declaredIn.length && !usedIn.length && !rclConsumers.length && !buildConfigurationSources.length && !(contract?.externalContractSources ?? []).length) {
    errors.push(`${token}: contract has no source evidence`);
  }
  if (contract?.contractType === "canonical-role-adapter" && !canonicalRoles.length) errors.push(`${token}: adapter has no observed canonical role`);
  if (contract?.contractType === "local-design-variable" && (!declaredIn.length || !usedIn.length)) errors.push(`${token}: local variable needs a declaration and consumer`);
  if (contract?.contractType === "local-theme-data" && (!declaredIn.length || !usedIn.length)) errors.push(`${token}: theme data needs a declaration and consumer`);
  if (contract?.contractType === "rcl-public-variable" && !rclConsumers.length) errors.push(`${token}: RCL contract has no current published consumer`);
  if (contract?.contractType === "build-time-theme-variable" && (!declaredIn.length || !buildConfigurationSources.length)) errors.push(`${token}: build-time token needs a declaration and config reference`);
  if (["fullcalendar-css-property", "tailwind-ring-property", "file-viewer-theme-property"].includes(contract?.contractType)
      && !(contract?.externalContractSources ?? []).length) errors.push(`${token}: framework contract has no exact source path`);
  return errors;
}

async function main(args) {
  if (args.length !== 2 || args[0] !== "--all" || args[1] !== "--json") {
    throw new Error("usage: node ui/scripts/consumer-token-audit.mjs --all --json");
  }
  const scenariosRoot = join(root, "scenarios");
  const [canonical, allowlist, contractsDocument, entries, rclTokenConsumerAudit] = await Promise.all([
    readFile(canonicalPath, "utf8"),
    readFile(allowlistPath, "utf8").then(JSON.parse),
    readFile(contractsPath, "utf8").then(JSON.parse),
    readdir(scenariosRoot, { withFileTypes: true }),
    collectLatestRclTokenConsumers(join(ui, "../library")),
  ]);
  const { consumers: rclTokenConsumers, interpolations: rclInterpolations } = rclTokenConsumerAudit;
  if (contractsDocument.schema !== "rcl-consumer-token-contracts/v1" || !contractsDocument.scenarios || typeof contractsDocument.scenarios !== "object") {
    throw new Error("invalid consumer-token contract document");
  }
  const directories = entries.filter(item => item.isDirectory() && !item.name.startsWith("."));
  const scenarioNames = new Set(directories.map(item => item.name));
  for (const [scenario, tokens] of Object.entries(allowlist)) {
    if (!scenarioNames.has(scenario) || !Array.isArray(tokens) || tokens.some(token => typeof token !== "string" || !/^--[\w-]+$/.test(token))) {
      throw new Error(`invalid consumer-token allow-list entry for ${scenario}`);
    }
  }
  const contractErrors = [];
  const contractScenarioNames = new Set(Object.keys(contractsDocument.scenarios));
  for (const scenario of new Set([...Object.keys(allowlist), ...contractScenarioNames])) {
    const tokens = allowlist[scenario] ?? [];
    const scenarioContracts = contractsDocument.scenarios[scenario] ?? {};
    for (const token of new Set([...tokens, ...Object.keys(scenarioContracts)])) {
      if (!tokens.includes(token)) contractErrors.push(`${scenario} ${token}: contract has no allow-list entry`);
      if (!Object.hasOwn(scenarioContracts, token)) contractErrors.push(`${scenario} ${token}: allow-list entry has no contract`);
    }
  }
  const scenarios = [];
  for (const entry of directories.sort((a, b) => a.name.localeCompare(b.name))) {
    const scenarioRoot = join(scenariosRoot, entry.name);
    const { sources, sourceRoots, expectedSourceRoots } = await collectBrowserSources(scenarioRoot, entry.name);
    const row = auditScenario({ name: entry.name, sources, sourceRoots, expectedSourceRoots, canonical, allowed: allowlist[entry.name] ?? [] });
    for (const evidence of row.tokenEvidence) {
      evidence.rclConsumerSources = [...(rclTokenConsumers.get(evidence.token) ?? [])].sort();
      const contract = contractsDocument.scenarios[entry.name]?.[evidence.token];
      if (allowlist[entry.name]?.includes(evidence.token)) {
        const configPaths = row.buildConfigurationTokenReferences.filter(reference => reference.tokens.includes(evidence.token)).map(reference => reference.sourceFile).map(path => relative(root, path).split("\\").join("/"));
        const evidenceForContract = {
          ...evidence,
          declaredIn: evidence.declaredIn.map(path => relative(root, path).split("\\").join("/")),
          usedIn: evidence.usedIn.map(path => relative(root, path).split("\\").join("/")),
          canonicalAliasTargets: evidence.canonicalAliasTargets.map(item => ({ ...item, sourceFiles: item.sourceFiles.map(path => relative(root, path).split("\\").join("/")) })),
          rclConsumerSources: evidence.rclConsumerSources.map(path => relative(root, path).split("\\").join("/")),
        };
        contractErrors.push(...tokenContractErrors({ token: evidence.token, contract, evidence: evidenceForContract, buildConfigurationSources: configPaths }).map(error => `${entry.name}: ${error}`));
        for (const sourcePath of contract?.externalContractSources ?? []) {
          if (sourcePath.startsWith("/") || sourcePath.split("/").includes("..")) {
            contractErrors.push(`${entry.name} ${evidence.token}: external contract path must stay repository-relative`);
            continue;
          }
          try {
            const externalSource = await readFile(join(root, sourcePath), "utf8");
            if (!externalSource.includes(evidence.token)) contractErrors.push(`${entry.name} ${evidence.token}: ${sourcePath} does not mention the token`);
          } catch {
            contractErrors.push(`${entry.name} ${evidence.token}: missing external contract source ${sourcePath}`);
          }
        }
      }
    }
    scenarios.push(row);
  }
  const closedFamilyContracts = [{
    expression: "--elev-${elevation}",
    typeName: "SurfaceElevation",
    sourceFile: "scenarios/react-component-library/library/components/Card/versions/1.4.1/Card.tsx",
    typeSourceFile: "scenarios/react-component-library/library/foundations/Contracts/versions/1.0.1/Contracts.tsx",
  }, {
    expression: "--dur-${duration}",
    typeName: "MotionDuration",
    sourceFile: "scenarios/react-component-library/library/primitives/MotionPrimitive/versions/1.0.8/MotionPrimitive.tsx",
    typeSourceFile: "scenarios/react-component-library/library/primitives/MotionPrimitive/versions/1.0.8/MotionPrimitive.tsx",
  }, {
    expression: "--space-${gap}",
    typeName: "ClusterGap",
    sourceFile: "scenarios/react-component-library/library/primitives/Cluster/versions/1.0.2/Cluster.tsx",
    typeSourceFile: "scenarios/react-component-library/library/primitives/Cluster/versions/1.0.2/Cluster.tsx",
  }];
  const canonicalTokens = names(/(--[\w-]+)\s*:/g, withoutComments(canonical));
  const rclInterpolatedTokenFamilies = [];
  const unresolvedRclInterpolatedTokenFamilies = [];
  for (const interpolation of rclInterpolations) {
    const sourceFile = relative(root, interpolation.sourceFile).split("\\").join("/");
    const contract = closedFamilyContracts.find(item => item.expression === interpolation.expression && item.sourceFile === sourceFile);
    if (!contract) {
      unresolvedRclInterpolatedTokenFamilies.push({ ...interpolation, sourceFile });
      continue;
    }
    const [source, typeSource] = await Promise.all([
      readFile(join(root, contract.sourceFile), "utf8"),
      readFile(join(root, contract.typeSourceFile), "utf8"),
    ]);
    const result = resolveClosedTokenFamily({
      expression: contract.expression,
      source,
      typeSource,
      typeName: contract.typeName,
      canonicalTokens,
    });
    const family = {
      expression: contract.expression,
      sourceFile: contract.sourceFile,
      typeName: contract.typeName,
      typeSourceFile: contract.typeSourceFile,
      values: result.values ?? [],
      tokens: result.tokens,
      error: result.error,
    };
    rclInterpolatedTokenFamilies.push(family);
    if (result.error) unresolvedRclInterpolatedTokenFamilies.push(family);
  }
  for (const contract of closedFamilyContracts) {
    if (!rclInterpolations.some(item => item.expression === contract.expression && relative(root, item.sourceFile).split("\\").join("/") === contract.sourceFile)) {
      unresolvedRclInterpolatedTokenFamilies.push({ ...contract, error: "contracted interpolation is absent from the latest asset" });
    }
  }
  const report = {
    schema: "rcl-consumer-token-audit/v1",
    scenarios,
    assertions: {
      allScenariosReported: scenarios.length === directories.length,
      allBrowserSourceRootsReported: scenarios.every(row => Array.isArray(row.sourceRoots)
        && row.sourceFiles === row.sourceRoots.reduce((sum, root) => sum + root.sourceFiles, 0)
        && Array.isArray(row.expectedSourceRoots)
        && row.uncoveredSourceRoots.length === 0),
      undefinedUsedTokens: scenarios.reduce((sum, row) => sum + row.undefinedUsedCount, 0) === 0,
      definedNoncanonicalTokensOutsideAllowlist: scenarios.reduce((sum, row) => sum + row.definedNoncanonicalOutsideAllowlistCount, 0) === 0,
      definedUnusedTokensOutsideAllowlist: scenarios.reduce((sum, row) => sum + row.definedUnusedCount, 0) === 0,
      interpolatedTokenFamiliesResolved: scenarios.reduce((sum, row) => sum + row.unresolvedInterpolatedCount, 0) === 0 && unresolvedRclInterpolatedTokenFamilies.length === 0,
      allowlistContractsCurrent: contractErrors.length === 0,
    },
    allowlistContractErrors: contractErrors,
    rclInterpolatedTokenFamilies,
    unresolvedRclInterpolatedTokenFamilies,
  };
  process.stdout.write(`${JSON.stringify(report, null, 2)}\n`);
  if (Object.values(report.assertions).some(assertion => !assertion)) process.exitCode = 1;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  main(process.argv.slice(2)).catch(error => {
    console.error(error.message);
    process.exitCode = 1;
  });
}
