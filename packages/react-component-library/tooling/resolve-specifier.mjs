import { existsSync, realpathSync } from "node:fs";
import { readFile, readdir } from "node:fs/promises";
import { isBuiltin, createRequire } from "node:module";
import { isAbsolute, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { authoredRoot, packageRoot } from "./catalog-source.mjs";

const packagePrefix = "@vrooli/react-component-library/";
const releasePattern = /^\d+\.\d+\.\d+$/;
const draftPattern = /^\d+\.\d+\.\d+-draft\.\d+$/;
const majorPattern = /^\d+$/;
const compareVersions = (left, right) => left.localeCompare(right, undefined, { numeric: true });
const packageRequire = createRequire(join(packageRoot, "package.json"));

function assertSourceRoot(libraryRoot) {
  const normalized = resolve(libraryRoot).replaceAll("\\", "/");
  if (normalized.split("/").includes("dist")) {
    throw new Error(`source resolver refuses build output root ${normalized}`);
  }
}

async function findAsset(libraryRoot, name) {
  assertSourceRoot(libraryRoot);
  for (const kindEntry of await readdir(libraryRoot, { withFileTypes: true })) {
    if (!kindEntry.isDirectory()) continue;
    const assetRoot = join(libraryRoot, kindEntry.name, name);
    const manifestPath = join(assetRoot, "component.json");
    if (!existsSync(manifestPath)) continue;
    return {
      kind: kindEntry.name,
      assetRoot,
      manifest: JSON.parse(await readFile(manifestPath, "utf8")),
    };
  }
  throw new Error(`unknown intra-library asset ${JSON.stringify(name)}`);
}

function declaredEntry(entries, declared) {
  if (typeof declared !== "string" || !declared) return undefined;
  return entries.find((candidate) => candidate.name === declared);
}

export async function resolveLibrarySpecifier(specifier, { libraryRoot, draftOverrides = {} } = {}) {
  const root = resolve(libraryRoot);
  assertSourceRoot(root);
  if (!specifier.startsWith(packagePrefix)) return null;
  const segments = specifier.slice(packagePrefix.length).split("/").filter(Boolean);
  const name = segments[0];
  let requested = segments[1] ?? "";
  if (!name || segments.length > 3) throw new Error(`invalid library specifier ${JSON.stringify(specifier)}`);
  if (segments.length === 3) {
    if (!majorPattern.test(segments[1]) || !releasePattern.test(segments[2]) || !segments[2].startsWith(`${segments[1]}.`)) {
      throw new Error(`invalid major-scoped library specifier ${JSON.stringify(specifier)}`);
    }
    requested = segments[2];
  }

  const asset = await findAsset(root, name);
  const versionsRoot = join(asset.assetRoot, "versions");
  const draftOverride = segments.length === 2 && majorPattern.test(segments[1])
    ? draftOverrides[name]
    : undefined;
  if (draftOverride) {
    if (!draftPattern.test(draftOverride) || asset.manifest.draft !== draftOverride) {
      throw new Error(`${specifier}: ${draftOverride} is not the active draft for ${name}`);
    }
    if (!draftOverride.startsWith(`${segments[1]}.`)) {
      throw new Error(`${specifier}: active draft ${draftOverride} does not match major ${segments[1]}`);
    }
    const draftRoot = join(versionsRoot, draftOverride);
    if (!existsSync(draftRoot)) throw new Error(`${specifier}: active draft source is missing at ${draftRoot}`);
    const draftEntries = (await readdir(draftRoot, { withFileTypes: true }))
      .filter((entry) => entry.isFile() && /\.(?:ts|tsx)$/.test(entry.name));
    const draftEntry = declaredEntry(draftEntries, asset.manifest.entry)
      ?? draftEntries.find((candidate) =>
        candidate.name.replace(/\.(?:ts|tsx)$/, "") === name,
      )
      ?? (draftEntries.length === 1 ? draftEntries[0] : undefined);
    if (!draftEntry) throw new Error(`${specifier}: ${draftOverride} has no public entry module`);
    return {
      name,
      kind: asset.kind,
      version: draftOverride,
      exactSpecifier: `${packagePrefix}${name}/${draftOverride}`,
      majorSpecifier: `${packagePrefix}${name}/${draftOverride.split(".")[0]}`,
      sourcePath: join(draftRoot, draftEntry.name),
      libraryId: String(asset.manifest.libraryId),
      draft: true,
    };
  }
  const versions = (await readdir(versionsRoot, { withFileTypes: true }))
    .filter((entry) => entry.isDirectory() && releasePattern.test(entry.name))
    .map((entry) => entry.name)
    .sort(compareVersions);
  const unavailable = new Set([...(asset.manifest.deprecatedVersions ?? []), ...(asset.manifest.evictedVersions ?? [])]);
  const active = versions.filter((version) => !unavailable.has(version));
  let version;
  if (releasePattern.test(requested)) {
    if (!versions.includes(requested)) throw new Error(`${specifier}: exact release is not materialized`);
    version = requested;
  } else if (majorPattern.test(requested)) {
    if ((asset.manifest.retiredMajorAliases ?? []).includes(requested)) {
      throw new Error(`${specifier}: major alias is retired; use a supported major or an exact historical release`);
    }
    version = active.filter((candidate) => candidate.startsWith(`${requested}.`)).at(-1);
    if (!version) {
      // Preserve explicit historical major selectors when that major no
      // longer has an active release. Bare selectors remain active-only.
      version = versions.filter((candidate) => candidate.startsWith(`${requested}.`)).at(-1);
    }
  } else if (requested === "") {
    version = active.at(-1);
  } else {
    throw new Error(`invalid library version selector ${JSON.stringify(requested)}`);
  }
  if (!version) throw new Error(`${specifier}: no active released version is available`);

  const entries = (await readdir(join(versionsRoot, version), { withFileTypes: true }))
    .filter((candidate) => candidate.isFile() && /\.(?:ts|tsx)$/.test(candidate.name));
  // The component manifest's `entry` is authoritative when it names a source
  // file in this version. Legacy releases may instead have a single public
  // module whose filename predates the catalog asset name; keep those
  // resolvable while still rejecting truly ambiguous versions.
  const entry = declaredEntry(entries, asset.manifest.entry)
    ?? entries.find((candidate) =>
      candidate.name.replace(/\.(?:ts|tsx)$/, "") === name,
    )
    ?? (entries.length === 1 ? entries[0] : undefined);
  if (!entry) throw new Error(`${specifier}: ${version} has no public entry module`);
  return {
    name,
    kind: asset.kind,
    version,
    exactSpecifier: `${packagePrefix}${name}/${version}`,
    majorSpecifier: `${packagePrefix}${name}/${version.split(".")[0]}`,
    sourcePath: join(versionsRoot, version, entry.name),
    libraryId: String(asset.manifest.libraryId),
    displayName: typeof asset.manifest.displayName === "string" ? asset.manifest.displayName : "",
  };
}

const identifierPattern = /^[A-Za-z_$][\w$]*$/;
const pascalCase = (name) => name.split(/[^A-Za-z0-9]+/).filter(Boolean).map((part) => part[0].toUpperCase() + part.slice(1)).join("");

// The names a module exports, read from its source: `export const|let|var|
// function|class X` and the exported side of `export { a, b as c }`.
export function exportedNames(source) {
  const names = new Set();
  for (const match of source.matchAll(/\bexport\s+(?:declare\s+)?(?:async\s+)?(?:const|let|var|function\*?|class)\s+([A-Za-z_$][\w$]*)/g)) names.add(match[1]);
  for (const match of source.matchAll(/\bexport\s*(?:type\s*)?\{([^}]*)\}/g)) {
    for (const item of match[1].split(",")) {
      const exported = item.trim().split(/\s+as\s+/).at(-1)?.trim();
      if (exported && identifierPattern.test(exported)) names.add(exported);
    }
  }
  return names;
}

// The export a usage-contract wrapper stands in for: the asset's component, as
// consumers import it by name. A folder name is not always an identifier
// (code-block, mermaid-diagram), so the component's export is found among the
// asset's names, in order: the folder name, the manifest display name, the
// folder name in PascalCase. Null when the module exports none of them; the
// wrapper then covers the default export only.
export function componentExportName({ name, displayName }, source) {
  const exported = exportedNames(source);
  return [name, displayName, pascalCase(name)].find((candidate) => candidate && identifierPattern.test(candidate) && exported.has(candidate)) ?? null;
}

export function classifyLibrarySpecifier(specifier) {
  if (!specifier.startsWith(packagePrefix)) return null;
  const segments = specifier.slice(packagePrefix.length).split("/").filter(Boolean);
  if (segments.length === 1) return "bare";
  if (segments.length === 2 && majorPattern.test(segments[1])) return "major";
  if (segments.length >= 2 && releasePattern.test(segments[1])) return "exact";
  return null;
}

export function majorSpecifier(name, version) {
  return `${packagePrefix}${name}/${String(version).split(".")[0]}`;
}

export function sourceLibraryResolver({
  libraryRoot = authoredRoot,
  draftOverrides = {},
  devOnly = false,
  usageContractsInTests = false,
} = {}) {
  const root = resolve(libraryRoot);
  assertSourceRoot(root);
  const realRoot = realpathSync(root);
  const wrappers = new Map();
  let nextWrapperId = 0;
  let serving = false;
  let contractWarningsEnabled = false;
  let consumerRoot = "";
  return {
    name: "react-component-library-source-resolver",
    enforce: "pre",
    ...(devOnly ? { apply: "serve" } : {}),
    configResolved(config) {
      serving = config.command === "serve";
      contractWarningsEnabled = serving && (config.mode !== "test" || usageContractsInTests);
      consumerRoot = config.root;
    },
    async resolveId(id, importer) {
      if (serving && this?.resolve && consumerRoot && !id.startsWith(packagePrefix)) {
        const cleanImporter = String(importer ?? "").split("?")[0];
        const importerPath = resolve(cleanImporter || ".");
        let realImporterPath = importerPath;
        try {
          realImporterPath = realpathSync(importerPath);
        } catch {
          // Keep the unresolved path; virtual or not-yet-created imports are
          // not expected to be authored component-library source.
        }
        const importerIsRclSource = [root, realRoot].some((sourceRoot) => {
          const relativeImporter = relative(sourceRoot, importerPath);
          const relativeRealImporter = relative(sourceRoot, realImporterPath);
          return [relativeImporter, relativeRealImporter].some((candidate) =>
            candidate === "" || (!candidate.startsWith(`..${sep}`) && candidate !== ".." && !isAbsolute(candidate)),
          );
        });
        const isBarePackage = !id.startsWith(".") && !id.startsWith("/") && !id.startsWith("#") && !isBuiltin(id);
        if (importerIsRclSource && isBarePackage) {
          const consumerImporter = join(consumerRoot, "__rcl-usage-contract-dependency__.mjs");
          const fromConsumer = await this.resolve(id, consumerImporter, { skipSelf: true });
          // Vite may preserve an unresolved bare specifier when the importer
          // is outside its root. Keep concrete aliases/virtual IDs, but do not
          // return that unresolved name and make the importer resolve it again.
          if (fromConsumer && fromConsumer.id !== id && (isAbsolute(fromConsumer.id) || fromConsumer.id.startsWith("\0") || fromConsumer.external)) {
            return fromConsumer.id;
          }
          try {
            // Vite's resolver can return null for authored source reached
            // through a frozen-worktree symlink. Resolve the dependency from
            // the consumer's package context before falling back to this
            // shared tooling package's own dependencies.
            return createRequire(join(consumerRoot, "package.json")).resolve(id);
          } catch {
            try {
              return packageRequire.resolve(id);
            } catch {
              return null;
            }
          }
        }
      }
      if (!id.startsWith(packagePrefix)) return null;
      const resolved = await resolveLibrarySpecifier(id, { libraryRoot: root, draftOverrides });
      if (!contractWarningsEnabled) return resolved.sourcePath;
      const contractPath = join(root, resolved.kind, resolved.name, "versions", resolved.version, "usage-contract.json");
      if (!existsSync(contractPath)) return resolved.sourcePath;
      const expectedId = `${resolved.libraryId}`;
      const declared = JSON.parse(await readFile(contractPath, "utf8"));
      if (declared.componentId && declared.componentId !== expectedId) {
        throw new Error(`${id}: usage contract component identity mismatch; expected ${expectedId}, received ${declared.componentId}`);
      }
      // The versioned release directory is the identity source. Older files
      // can carry stale copied version metadata without naming the wrong asset.
      const contract = { ...declared, componentId: expectedId, version: resolved.version };
      const wrapperId = `\0rcl-usage-contract:${nextWrapperId++}`;
      wrappers.set(wrapperId, { ...resolved, contractPath, contract });
      return wrapperId;
    },
    load(id) {
      const entry = wrappers.get(id);
      if (!entry) return null;
      this?.addWatchFile?.(entry.contractPath);
      return usageContractWrapper(entry);
    },
  };
}

async function usageContractWrapper(entry) {
  const original = `${entry.sourcePath}?__rcl_usage_contract_original`;
  const component = componentExportName(entry, await readFile(entry.sourcePath, "utf8"));
  const runtime = fileURLToPath(new URL("./usage-contract-runtime.mjs", import.meta.url));
  const named = component ? `__rclOriginal[${JSON.stringify(component)}] ?? __rclOriginal.default` : "__rclOriginal.default";
  const ownsDefault = component ? `__rclOriginal.default === __rclOriginal[${JSON.stringify(component)}] || !__rclOriginal.default` : "!__rclOriginal.default";
  return `import * as __rclOriginal from ${JSON.stringify(original)};\nimport { wrapUsageContract } from ${JSON.stringify(runtime)};\nexport * from ${JSON.stringify(original)};\nconst __rclComponent = ${named};\nconst __rclWrapped = wrapUsageContract(__rclComponent, ${JSON.stringify(entry.contract)});\n${component ? `export { __rclWrapped as ${component} };\n` : ""}export default ${ownsDefault} ? __rclWrapped : __rclOriginal.default;\n`;
}
