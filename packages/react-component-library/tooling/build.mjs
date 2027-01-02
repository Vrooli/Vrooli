import { mkdir, mkdtemp, readFile, readdir, realpath, rm, writeFile } from "node:fs/promises";
import { existsSync } from "node:fs";
import { join, dirname, relative as relativePath } from "node:path";
import { tmpdir } from "node:os";
import { fileURLToPath } from "node:url";
import { spawnSync } from "node:child_process";
import { createHash, randomUUID } from "node:crypto";
import { authoredRoot } from "./catalog-source.mjs";
import { resolveCatalogExports } from "./export-resolution.mjs";
import { packageDependencyPaths as derivePackageDependencyPaths } from "./dependency-paths.mjs";
import { packageBuildEnvironmentDeclarations, packageBuildTypes } from "./build-environment.mjs";
import { scanModuleSpecifiers } from "./resolve-imports.mjs";
import { ArtifactStore, defaultArtifactStoreRoot, directoryDigest, fileDigest } from "./runtime-artifact.mjs";
import { publicContractAliasDeclaration } from "./public-contract-types.mjs";

const packageRoot = dirname(fileURLToPath(import.meta.url)).replace(/\/tooling$/, "");
const sourceRoot = authoredRoot;
const checkOnly = process.argv.includes("--check-only");
const strictBuild = process.argv.includes("--strict");
const runtimeBuild = process.argv.includes("--runtime") || process.env.VROOLI_PACKAGE_RUNTIME === "1";
const allowVerifiedFallback = runtimeBuild && !strictBuild;
const draftTypecheck = process.argv.includes("--draft-typecheck");
const scenarioArgumentIndex = process.argv.indexOf("--scenario");
const requestingScenario = scenarioArgumentIndex >= 0 ? process.argv[scenarioArgumentIndex + 1] : "";
const artifactStore = new ArtifactStore(defaultArtifactStoreRoot());
const candidateRoot = join(packageRoot, `.rcl-candidate-${randomUUID()}`);
const candidateIdentity = `candidate:${randomUUID()}`;
// Every compiler input this build generates lives under its own candidate
// directory. Fixed names in the package root were shared by concurrent builds
// (a lifecycle start, a refresh and an agent's build can overlap), and each
// one's cleanup deleted the files another's tsc was still reading: the
// environment declaration vanished and `process` became undeclared.
const scratchRoot = join(candidateRoot, ".scratch");
const generatedConfigPath = join(scratchRoot, "tsconfig.json");
const environmentDeclarationPath = join(scratchRoot, "environment.d.ts");

function requestedConsumerExports(scenario) {
  if (!scenario || scenario.startsWith("-") || !/^[a-z0-9][a-z0-9-]*$/.test(scenario)) return [];
  const root = join(packageRoot, "..", "..", "scenarios", scenario, "ui", "src");
  if (!existsSync(root)) return [];
  const required = new Set();
  for (const [, specifiers] of scanModuleSpecifiers(root)) {
    for (const specifier of specifiers) {
      if (specifier.startsWith("@vrooli/react-component-library/")) {
        required.add(`./${specifier.slice("@vrooli/react-component-library/".length)}`);
      }
    }
  }
  return [...required].sort();
}

async function assertArtifactSupportsScenario(id, scenario) {
  const required = requestedConsumerExports(scenario);
  if (required.length === 0) return;
  await artifactStore.requireCompatible(id, required);
}
const { resolutions: exportResolutions } = await resolveCatalogExports({
  libraryRoot: sourceRoot,
  manifestRoot: authoredRoot,
});

// The workbench is the first package consumer. Check it before compiling the
// library so an invalid released subpath is reported with the exact consumer
// file and specifier that needs repair. Keep this scan ahead of the broad
// scenario scan in sync-exports: the workbench is the highest-signal client
// for a shared-library build and must fail the build deterministically.
const workbenchRoot = join(packageRoot, "..", "..", "scenarios", "react-component-library", "ui", "src");
const workbenchBrokenImports = [];
if (existsSync(workbenchRoot)) {
  for (const [file, specifiers] of scanModuleSpecifiers(workbenchRoot)) {
    if (/\.(?:test|spec)\.[cm]?[jt]sx?$/.test(file)) continue;
    for (const specifier of specifiers) {
      if (!specifier.startsWith("@vrooli/react-component-library/")) continue;
      const key = `./${specifier.slice("@vrooli/react-component-library/".length)}`;
      if (!exportResolutions[key]) {
        workbenchBrokenImports.push({
          consumer: "scenarios/react-component-library/ui",
          file: relativePath(join(packageRoot, "..", ".."), file).replaceAll("\\", "/"),
          specifier,
        });
      }
    }
  }
}
const fallbackOrExit = async (code, reason) => {
  let selectedArtifact = null;
  if (allowVerifiedFallback) {
    try {
      const selected = await artifactStore.readCurrentVerified();
      selectedArtifact = selected.verification.id;
      await assertArtifactSupportsScenario(selectedArtifact, requestingScenario);
      await artifactStore.writeStatus({
        status: "degraded",
        packageName: "@vrooli/react-component-library",
        candidateIdentity,
        candidateArtifact: null,
        selectedArtifact,
        reason,
        compatibility: "verified",
        updatedAt: new Date().toISOString(),
      });
      console.error(JSON.stringify({
        built: "@vrooli/react-component-library",
        status: "degraded",
        reason,
        candidate: candidateIdentity,
        selectedArtifact,
        compatibility: "verified",
      }));
      await rm(candidateRoot, { recursive: true, force: true });
      process.exit(0);
    } catch (fallbackError) {
      await artifactStore.writeStatus({
        status: "failed",
        packageName: "@vrooli/react-component-library",
        candidateIdentity,
        candidateArtifact: null,
        selectedArtifact,
        reason: `${reason}; fallback unavailable: ${fallbackError.message}`,
        compatibility: selectedArtifact ? "incompatible" : "missing",
        updatedAt: new Date().toISOString(),
      }).catch(() => {});
      console.error(`react-component-library runtime fallback unavailable: ${fallbackError.message}`);
    }
  }
  await rm(candidateRoot, { recursive: true, force: true });
  await artifactStore.writeStatus({
    status: "failed",
    packageName: "@vrooli/react-component-library",
    candidateIdentity,
    candidateArtifact: null,
    selectedArtifact,
    reason,
    compatibility: selectedArtifact ? "incompatible" : "missing",
    updatedAt: new Date().toISOString(),
  }).catch(() => {});
  process.exit(code ?? 1);
};
const maybeInjectFailure = async (stage) => {
  if (process.env.RCL_BUILD_FAIL_STAGE !== stage) return;
  console.error(`react-component-library failure injection: ${stage}`);
  await fallbackOrExit(1, `injected ${stage} failure`);
};
if (workbenchBrokenImports.length > 0 && !draftTypecheck) {
  console.error("react-component-library build failed: workbench consumer imports are not published");
  for (const finding of workbenchBrokenImports) {
    console.error(`  ${finding.file}: ${finding.specifier}`);
  }
  await fallbackOrExit(1, "workbench export preflight failed");
}
const baseConfig = JSON.parse(await readFile(join(packageRoot, "tsconfig.build.json"), "utf8"));
const packageNodeModules = join(packageRoot, "node_modules");
const packageManifest = JSON.parse(await readFile(join(packageRoot, "package.json"), "utf8"));
const evictedSourceRoots = [];
for (const kindEntry of await readdir(sourceRoot, { withFileTypes: true })) {
  if (!kindEntry.isDirectory()) continue;
  const kindRoot = join(sourceRoot, kindEntry.name);
  for (const assetEntry of await readdir(kindRoot, { withFileTypes: true })) {
    if (!assetEntry.isDirectory()) continue;
    const manifestPath = join(kindRoot, assetEntry.name, "component.json");
    if (!existsSync(manifestPath)) continue;
    const manifest = JSON.parse(await readFile(manifestPath, "utf8"));
    for (const version of Array.isArray(manifest.evictedVersions) ? manifest.evictedVersions : []) {
      const versionRoot = join(kindRoot, assetEntry.name, "versions", version);
      if (existsSync(versionRoot)) evictedSourceRoots.push(versionRoot);
    }
  }
}
// Dependencies are discovered from package.json. Workspace packages linked
// outside this package's node_modules tree keep explicit overrides.
const packageDependencyPaths = derivePackageDependencyPaths(packageRoot, packageManifest, {
  "@vrooli/audio-capture-browser": [join(packageRoot, "..", "audio-capture-browser", "dist", "index.d.ts")],
  "@vrooli/api-base": [join(packageRoot, "..", "api-base", "dist", "index.d.ts")],
  "@vrooli/api-base/notifications": [
    join(packageRoot, "..", "api-base", "dist", "client", "notification-preferences.d.ts"),
  ],
  "@vrooli/api-base/notifications/react": [
    join(packageRoot, "..", "api-base", "dist", "client", "notification-preferences-react.d.ts"),
  ],
});
const selfPaths = Object.fromEntries(Object.entries(exportResolutions).map(([subpath, resolution]) => [
  `@vrooli/react-component-library/${subpath.slice(2)}`,
  [relativePath(packageRoot, join(sourceRoot, resolution.source)).replaceAll("\\", "/")],
]));
baseConfig.compilerOptions.rootDir = sourceRoot;
baseConfig.compilerOptions.baseUrl = packageRoot;
baseConfig.compilerOptions.types = [...packageBuildTypes];
// The generated config sits below the candidate directory; resolve ambient
// types from the package, not from wherever the config happens to live.
baseConfig.compilerOptions.typeRoots = [join(packageNodeModules, "@types")];
baseConfig.compilerOptions.paths = { ...packageDependencyPaths, ...selfPaths };
baseConfig.include = [join(sourceRoot, "**/*.ts"), join(sourceRoot, "**/*.tsx"), environmentDeclarationPath];
baseConfig.exclude = [
  join(sourceRoot, "**/story.tsx"),
  join(sourceRoot, "**/story.json"),
  join(sourceRoot, "**/*.test.ts"),
  join(sourceRoot, "**/*.test.tsx"),
  join(sourceRoot, "**/*.spec.ts"),
  join(sourceRoot, "**/*.spec.tsx"),
  join(sourceRoot, "story-contracts.spec.ts"),
  join(sourceRoot, "preview-harnesses/**"),
  // Drafts are mutable workbench records. They are previewed by the scenario
  // API, not published in the package, and may intentionally import a release
  // that is still being staged. Keep them out of the released package's type
  // boundary so a draft cannot invalidate an otherwise consumable build.
  join(sourceRoot, "**/versions/**/*-draft.*"),
  // Component companion APIs belong to the originating scenario and may
  // depend on scenario-only transport packages. They are indexed for
  // provenance, but are not library entrypoints or package build inputs.
  join(sourceRoot, "**/api.ts"),
  // Evicted source remains durable for recovery and ledger operations, but is
  // not part of the published package or its compiler input. Derive this from
  // each component manifest so retention never needs component-name cases.
  ...evictedSourceRoots,
];

const tsc = join(packageRoot, "node_modules", ".bin", "tsc");

if (draftTypecheck) {
  const argument = (name) => {
    const index = process.argv.indexOf(name);
    return index < 0 ? "" : process.argv[index + 1] || "";
  };
  const manifestArgument = argument("--manifest");
  const sourceArgument = argument("--source");
  const component = argument("--component");
  const version = argument("--version");
  const draftRoot = process.env.NODE_ENV === "test" && process.env.RCL_DRAFT_TYPECHECK_TEST_ROOT
    ? process.env.RCL_DRAFT_TYPECHECK_TEST_ROOT
    : sourceRoot;
  let temporaryRoot = "";
  let draftExitCode = 0;
  try {
    if (!manifestArgument || !sourceArgument || !/^[A-Za-z0-9][A-Za-z0-9-]*$/.test(component) || !/^[0-9]+\.[0-9]+\.[0-9]+-draft\.[0-9]+$/.test(version)) {
      throw new Error("draft check requires --component, --version, --manifest, and --source for one active draft");
    }
    const manifestPath = await realpath(manifestArgument);
    const authoredPath = await realpath(draftRoot);
    const manifestRelative = relativePath(authoredPath, manifestPath);
    if (!manifestRelative || manifestRelative.startsWith("..") || manifestRelative.split(/[\\/]/).includes("..") || !manifestPath.endsWith(`${component}/component.json`)) {
      throw new Error("draft manifest must be the selected component manifest inside the authored library root");
    }
    const manifest = JSON.parse(await readFile(manifestPath, "utf8"));
    if (manifest.libraryId !== `react-component-library:${component}` || manifest.draft !== version) {
      throw new Error(`${component}@${version} is not the exact active draft recorded by its authored manifest`);
    }
    const sourcePath = await realpath(sourceArgument);
    const versionRoot = await realpath(join(dirname(manifestPath), "versions", version));
    const sourceRelative = relativePath(versionRoot, sourcePath);
    if (!sourceRelative || sourceRelative.startsWith("..") || sourceRelative.split(/[\\/]/).includes("..") || !/\.tsx?$/.test(sourcePath)) {
      throw new Error("draft source must resolve to one TypeScript entry inside the selected active version record");
    }
    if (!tsc || !existsSync(tsc)) throw new Error("TypeScript runner unavailable: compiler not found in the package toolchain");

    // Keep every generated input in a temporary directory. The package build's
    // outputs, export map, manifest, and artifact status are read-only here.
    temporaryRoot = await mkdtemp(join(tmpdir(), "rcl-draft-typecheck-"));
    const environmentPath = join(temporaryRoot, "build-environment.d.ts");
    const configPath = join(temporaryRoot, "tsconfig.json");
    const config = structuredClone(baseConfig);
    config.compilerOptions.noEmit = true;
    config.compilerOptions.rootDir = authoredPath;
    config.compilerOptions.typeRoots = [join(packageRoot, "node_modules", "@types")];
    config.include = [sourcePath, environmentPath];
    config.exclude = config.exclude.filter((pattern) => !pattern.includes("versions/**/*-draft.*"));
    await writeFile(environmentPath, packageBuildEnvironmentDeclarations);
    await writeFile(configPath, `${JSON.stringify(config, null, 2)}\n`);
    const result = spawnSync(tsc, ["-p", configPath, "--noEmit"], { cwd: packageRoot, stdio: "inherit" });
    if (result.error) throw new Error(`TypeScript runner unavailable: ${result.error.message}`);
    if (result.status !== 0) draftExitCode = result.status ?? 1;
    else console.log(`Checked active draft ${component}@${version} without emitting files.`);
  } catch (error) {
    console.error(`react-component-library draft TypeScript check failed: ${error.message}`);
    draftExitCode = 1;
  } finally {
    if (temporaryRoot) await rm(temporaryRoot, { recursive: true, force: true });
  }
  process.exit(draftExitCode);
}

await mkdir(scratchRoot, { recursive: true });
await writeFile(environmentDeclarationPath, packageBuildEnvironmentDeclarations);
await writeFile(generatedConfigPath, `${JSON.stringify(baseConfig, null, 2)}\n`);

if (checkOnly) {
  if (!tsc || !existsSync(tsc)) {
    console.error("TypeScript compiler not found in the package toolchain or configured build environment");
    process.exit(1);
  }
  const result = spawnSync(tsc, ["-p", generatedConfigPath, "--noEmit"], { cwd: packageRoot, stdio: "inherit" });
  await rm(candidateRoot, { recursive: true, force: true });
  if (result.status !== 0) process.exit(result.status ?? 1);
  console.log("Checked @vrooli/react-component-library sources.");
  process.exit(0);
}

// The artifact is built into a staging directory and published with a rename.
// Compiling straight into `dist` meant deleting it first, so for the whole
// length of a tsc run anything reading the package — a dev server, a test
// suite, the running scenario that triggers this build — resolved modules that
// did not exist. Staging narrows that window to a single rename, and a failed
// build now leaves the previous artifact in place instead of no artifact.
const stagingRoot = join(candidateRoot, "dist");
// candidateRoot is unique to this build and already holds its scratch inputs.
await mkdir(stagingRoot, { recursive: true });
await maybeInjectFailure("candidate");

const abandonStaging = async (code) => {
  await rm(candidateRoot, { recursive: true, force: true });
  process.exit(code ?? 1);
};
const sync = spawnSync(process.execPath, [join(packageRoot, "tooling", "sync-exports.mjs"), "--output-package", join(candidateRoot, "package.json")], { cwd: packageRoot, stdio: "inherit" });
if (sync.status !== 0) await fallbackOrExit(sync.status ?? 1, "export generation failed");
await maybeInjectFailure("export");
if (!tsc || !existsSync(tsc)) {
  console.error("TypeScript compiler not found in the package toolchain or configured build environment");
  await fallbackOrExit(1, "package TypeScript compiler is unavailable");
}
const result = spawnSync(tsc, ["-p", generatedConfigPath, "--outDir", stagingRoot], { cwd: packageRoot, stdio: "inherit" });
if (result.status !== 0) {
  if (allowVerifiedFallback) await fallbackOrExit(result.status, "candidate TypeScript compilation failed");
  await abandonStaging(result.status);
}
await maybeInjectFailure("compile");


// CSS remains pleasant to author beside a component, but it is not a
// published file. Replace each side-effect stylesheet import in the emitted
// module with the library's one runtime registration mechanism. The emitted
// package is therefore consumable by plain Node/tsc environments as well as
// bundlers that do not understand CSS modules.
const inlineStyles = async (root, base = root) => {
  for (const entry of await readdir(root, { withFileTypes: true })) {
    const path = join(root, entry.name);
    if (entry.isDirectory()) { await inlineStyles(path, base); continue; }
    if (path.endsWith(".d.ts")) {
      const declaration = await readFile(path, "utf8");
      // The build's type-only React path keeps the workspace sources
      // type-checkable, but TypeScript may preserve that path in emitted
      // declarations. Consumers import the runtime module, so normalize the
      // public declaration back to the supported package names.
      const cleaned = declaration
        .replace(/import\s+["']\.[^"']+\.css["'];?\s*/g, "")
        .replaceAll('import("@types/react")', 'import("react")')
        .replaceAll('import("@types/react-dom")', 'import("react-dom")');
      if (cleaned !== declaration) await writeFile(path, cleaned);
      continue;
    }
    if (!path.endsWith(".js")) continue;
    let source = await readFile(path, "utf8");
    const imports = [...source.matchAll(/import\s+["'](\.[^"']+\.css)["'];?/g)];
    if (imports.length === 0) continue;
    let prefix = "";
    for (const match of imports) {
      const emittedRelative = relativePath(base, path);
      const cssPath = join(sourceRoot, dirname(emittedRelative), match[1]);
      const css = await readFile(cssPath, "utf8");
      const key = relativePath(sourceRoot, cssPath).replaceAll("\\", "/");
      // CSS side-effect imports are compiled into the same idempotent head
      // registration semantics as useLibraryStyleSheet. Keep this helper in
      // the emitted module because the immutable StyleSheet foundation
      // exposes the hook API, not a module-load side-effect API.
      prefix += `const __rclRegisterStyleSheet = (key, css) => { if (typeof document === "undefined" || !css.trim() || document.querySelector(\`style[data-rcl-sheet="\${key.replace(/[^a-zA-Z0-9_-]/g, "\\\\$&")}"]\`)) return; const style = document.createElement("style"); style.dataset.rclSheet = key; style.setAttribute("data-rcl-sheet", key); style.textContent = css; document.head.insertBefore(style, document.head.firstChild); };\n__rclRegisterStyleSheet(${JSON.stringify(key)}, ${JSON.stringify(css)});\n`;
      source = source.replace(match[0], "");
    }
    await writeFile(path, prefix + source);
  }
};
await inlineStyles(stagingRoot);
// The artifact publishes the whole candidate directory; compiler inputs are not part of it.
await rm(scratchRoot, { recursive: true, force: true });

// TypeScript's bundler resolution intentionally leaves relative imports
// extensionless. The published package is native ESM, however, so Node's
// resolver requires the emitted .js suffix for every relative module edge.
// Keep authored library sources ergonomic and normalize only the disposable
// package artifact after compilation.
const rewriteRelativeImports = async (root) => {
  for (const entry of await readdir(root, { withFileTypes: true })) {
    const path = join(root, entry.name);
    if (entry.isDirectory()) {
      await rewriteRelativeImports(path);
      continue;
    }
    if (!path.endsWith(".js")) continue;
    const source = await readFile(path, "utf8");
    const rewritten = source.replace(
      /((?:from\s+|import\s*\()(["']))(\.[^"']+)(\2)/g,
      (_match, prefix, _quote, modulePath, suffix) =>
        /\.[a-z0-9]+$/i.test(modulePath) ? `${prefix}${modulePath}${suffix}` : `${prefix}${modulePath}.js${suffix}`,
    );
    if (rewritten !== source) await writeFile(path, rewritten);
  }
};
await rewriteRelativeImports(stagingRoot);

// Generate the exact, major-scoped, and bare aliases from the same
// manifest-aware resolution used by sync-exports. Deprecated versions and
// drafts therefore cannot leak back into the package through filename order.
const aliasTargets = new Map();
for (const [subpath, resolution] of Object.entries(exportResolutions)) {
  const alias = subpath.slice(2);
  const relativeSource = resolution.source.replace(/\.(?:tsx?|jsx?)$/, ".js");
  aliasTargets.set(subpath, {
    target: join(stagingRoot, "exports", `${alias}.js`),
    relativeSource,
    version: resolution.version,
    resolution,
  });
}
const writeAlias = async (target, relativeSource, resolution) => {
  await mkdir(dirname(target), { recursive: true });
  const fromAlias = relativePath(dirname(target), join(stagingRoot, relativeSource)).replaceAll("\\", "/");
  const specifier = fromAlias.startsWith(".") ? fromAlias : `./${fromAlias}`;
  // `export *` never forwards a default binding, so an asset authored with a
  // default export would resolve through the alias with its primary component
  // missing. Forward it explicitly for the assets that have one.
  const emitted = join(stagingRoot, relativeSource);
  const hasDefault = existsSync(emitted)
    && /(^|\n)export default[\s({]|\bas default\b/.test(await readFile(emitted, "utf8"));
  const defaultLine = hasDefault ? `export { default } from "${specifier}";\n` : "";
  const defaultTypeLine = hasDefault ? `export { default } from "${specifier.replace(/\.js$/, "")}";\n` : "";
  await writeFile(target, `export * from "${specifier}";\n${defaultLine}`);
  const declaration = await publicContractAliasDeclaration({
    libraryRoot: sourceRoot,
    resolution,
    sourceSpecifier: specifier,
  });
  await writeFile(
    target.replace(/\.js$/, ".d.ts"),
    declaration ?? `export * from "${specifier.replace(/\.js$/, "")}";\n${defaultTypeLine}`,
  );
};
for (const { target, relativeSource, resolution } of aliasTargets.values()) {
  await writeAlias(target, relativeSource, resolution);
}
await mkdir(join(stagingRoot, "exports"), { recursive: true });
const bareAliases = [...aliasTargets.keys()]
  .filter((subpath) => subpath.slice(2).split("/").length === 1)
  .map((subpath) => subpath.slice(2))
  .sort();
const indexEntries = bareAliases.map((name) => `export * from "./${name}.js";`).join("\n");
await writeFile(join(stagingRoot, "exports", "index.js"), `${indexEntries}\n`);
await writeFile(join(stagingRoot, "exports", "index.d.ts"), `${indexEntries.replaceAll(".js", "")}\n`);
const resolutionReport = Object.fromEntries(
  [...aliasTargets.entries()].sort(([left], [right]) => left.localeCompare(right)).map(([subpath, value]) => [
    subpath,
    {
      version: value.version,
      source: `./${value.relativeSource}`,
    },
  ]),
);
await writeFile(join(stagingRoot, "exports", "resolution.json"), `${JSON.stringify(resolutionReport, null, 2)}\n`);

// Bundler-injected environment never survives the trip to a consumer. Vite
// substitutes the literal token `import.meta.env`; an alias through a local
// defeats that substitution, and the consumer's minifier re-emits a member
// read that is undefined in every browser. Vitest hides this because
// vite-node materializes import.meta.env, so the artifact is the only place
// the contract can be checked honestly. `import.meta.url` stays legal.
//
// A released version that already shipped such a read cannot be edited in
// place, so it would need a dated exception here keyed by its emitted path.
// There are none today; keep it that way by fixing the source, not the guard.
const metaReadExceptions = new Map();
const collectMetaReads = async (root, base = root) => {
  const offenders = [];
  for (const entry of await readdir(root, { withFileTypes: true })) {
    const path = join(root, entry.name);
    if (entry.isDirectory()) {
      offenders.push(...await collectMetaReads(path, base));
      continue;
    }
    if (!path.endsWith(".js")) continue;
    const relative = relativePath(base, path).replaceAll("\\", "/");
    if (metaReadExceptions.has(relative)) continue;
    // Comments are allowed to name the hazard; only executable reads fail.
    const source = await readFile(path, "utf8");
    const executable = source
      .replace(/\/\*[\s\S]*?\*\//g, (block) => block.replace(/[^\n]/g, " "))
      .replace(/\/\/[^\n]*/g, "");
    executable.split("\n").forEach((line, index) => {
      if (/import\.meta(?!\.url\b)/.test(line)) {
        offenders.push(`${relative}:${index + 1}: ${line.trim()}`);
      }
    });
  }
  return offenders;
};
const metaReads = await collectMetaReads(stagingRoot);
const staleExceptions = [...metaReadExceptions.keys()].filter((relative) => !existsSync(join(stagingRoot, relative)));
if (metaReads.length > 0 || staleExceptions.length > 0) {
  console.error("react-component-library build failed: bundler-injected import.meta contract violated");
  for (const offender of metaReads) console.error(`  reads import.meta: ${offender}`);
  for (const relative of staleExceptions) console.error(`  stale exception for a version that is no longer emitted: ${relative}`);
  console.error("Derive the behavior from a runtime-observable signal instead; see .ast-grep/rules/no-bundler-env-in-shared-library.yml");
  await fallbackOrExit(1, "emitted artifact contains an invalid bundler environment read");
}

const packageLockDigest = existsSync(join(packageRoot, "pnpm-lock.yaml"))
  ? await fileDigest(packageRoot, ["pnpm-lock.yaml"])
  : `sha256:${createHash("sha256").update("missing-pnpm-lock").digest("hex")}`;
const sourceDigest = await directoryDigest(sourceRoot);
const toolchainDigest = `sha256:${createHash("sha256").update(JSON.stringify({
  node: process.version,
  packageManager: packageManifest.packageManager,
  typescript: packageManifest.devDependencies?.typescript,
})).digest("hex")}`;
const selectedVersions = Object.fromEntries(
  Object.entries(exportResolutions)
    .filter(([key]) => /\/\d+\.\d+\.\d+$/.test(key))
    .map(([key, resolution]) => [key.slice(2), resolution.version]),
);
const dependencyClosure = Object.keys(exportResolutions).sort();
await maybeInjectFailure("publish");
const published = await artifactStore.publish(candidateRoot, {
  sourceDigest,
  selectedVersions,
  dependencyClosure,
  packageLockDigest,
  toolchainDigest,
  requiredExports: requestedConsumerExports(requestingScenario),
});
await assertArtifactSupportsScenario(published.id, requestingScenario);
await artifactStore.materialize(published.id, packageRoot);
await artifactStore.writeStatus({
  status: "verified",
  packageName: "@vrooli/react-component-library",
  candidateIdentity,
  candidateArtifact: published.id,
  selectedArtifact: published.id,
  reason: "candidate published and materialized",
  compatibility: "verified",
  updatedAt: new Date().toISOString(),
});
// The store is a build cache, not a release archive: current and previous are
// protected, and a few recent artifacts are enough for comparison. Pruning is
// best-effort so a successful build is still reported if another builder holds
// the store lock.
try {
  const keep = Number.parseInt(process.env.RCL_ARTIFACT_KEEP ?? "3", 10);
  const pruned = await artifactStore.prune(Number.isInteger(keep) && keep > 0 ? keep : 3);
  if (pruned.removed.length > 0) console.error(`react-component-library: pruned ${pruned.removed.length} superseded artifact(s)`);
} catch (error) {
  console.error(`react-component-library: artifact prune skipped: ${error.message}`);
}
await rm(candidateRoot, { recursive: true, force: true });

console.log(JSON.stringify({
  built: "@vrooli/react-component-library",
  consumer: "scenarios/react-component-library/ui",
  workbenchBrokenImports: 0,
  declarations: true,
  status: "verified",
  candidateArtifact: published.id,
  selectedArtifact: published.id,
  compatibility: "verified",
}));
