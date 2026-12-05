import { readFile, readdir, writeFile } from "node:fs/promises";
import { existsSync } from "node:fs";
import { join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { assetFilter, authoredRoot } from "./catalog-source.mjs";
import { entryForVersion } from "./export-resolution.mjs";
import { resolveVersionImports, scanModuleSpecifiers } from "./resolve-imports.mjs";

const prefix = "@vrooli/react-component-library/";
const semver = /^\d+\.\d+\.\d+$/;
const major = /^\d+$/;
const compareVersions = (left, right) => left.localeCompare(right, undefined, { numeric: true });

// The materialized releases of an asset: exact x.y.z directories, oldest first.
// A draft (any prerelease directory) is never one: it is a lock consumer, not a
// dependency resolution target.
export const releasesOf = (directoryNames) => directoryNames.filter((name) => semver.test(name)).sort(compareVersions);

// The release an `<Asset>/<major>` import resolves to for anything that is not
// frozen: the newest release on that major that is neither deprecated nor
// evicted, or null when there is none. api/internal/components
// (ActiveReleaseOnMajor) implements the same rule; both are pinned by
// library/dependency-resolution-cases.json.
export function activeReleaseOnMajor(releases, manifest, majorVersion) {
  const deprecated = new Set(manifest.deprecatedVersions ?? []);
  const evicted = new Set(manifest.evictedVersions ?? []);
  const active = releases.filter((version) => !deprecated.has(version) && !evicted.has(version));
  return active.filter((version) => version.startsWith(`${majorVersion}.`)).at(-1) ?? null;
}
const rankByRoot = new Map([
  ["foundations", 1],
  ["hooks", 2],
  ["services", 2],
  ["adapters", 2],
  ["primitives", 3],
  ["components", 4],
  ["patterns", 5],
  ["navigation", 5],
  ["page-templates", 6],
  ["preview-harnesses", 7],
]);

async function assetIndex(libraryRoot) {
  const byName = new Map();
  for (const rootEntry of await readdir(libraryRoot, { withFileTypes: true })) {
    if (!rootEntry.isDirectory() || !rankByRoot.has(rootEntry.name)) continue;
    const kindRoot = join(libraryRoot, rootEntry.name);
    for (const assetEntry of await readdir(kindRoot, { withFileTypes: true })) {
      if (!assetEntry.isDirectory()) continue;
      const manifestPath = join(kindRoot, assetEntry.name, "component.json");
      if (!existsSync(manifestPath)) continue;
      const manifest = JSON.parse(await readFile(manifestPath, "utf8"));
      const versionsRoot = join(kindRoot, assetEntry.name, "versions");
      const versions = existsSync(versionsRoot)
        ? releasesOf((await readdir(versionsRoot, { withFileTypes: true })).filter((entry) => entry.isDirectory()).map((entry) => entry.name))
        : [];
      byName.set(assetEntry.name, {
        kind: rootEntry.name,
        rank: rankByRoot.get(rootEntry.name),
        manifest,
        manifestPath,
        versions,
        // A draft is a lock consumer, never a dependency resolution target.
        draft: typeof manifest.draft === "string" && /^\d+\.\d+\.\d+-[A-Za-z0-9.-]+$/.test(manifest.draft)
          && existsSync(join(versionsRoot, manifest.draft)) ? manifest.draft : null,
      });
    }
  }
  return byName;
}

function resolveTarget(asset, requested) {
  const deprecated = new Set(asset.manifest.deprecatedVersions ?? []);
  const evicted = new Set(asset.manifest.evictedVersions ?? []);
  const active = asset.versions.filter((version) => !deprecated.has(version) && !evicted.has(version));
  if (semver.test(requested)) {
    if (!asset.versions.includes(requested)) throw new Error(`exact dependency version ${requested} is not materialized`);
    return requested;
  }
  if (major.test(requested)) {
    const match = activeReleaseOnMajor(asset.versions, asset.manifest, requested);
    if (!match) throw new Error(`dependency has no active release on major ${requested}`);
    return match;
  }
  const latest = String(asset.manifest.latest ?? "").trim();
  if (!latest || !active.includes(latest)) throw new Error("dependency manifest latest is not an active materialized release");
  return latest;
}

function lockDependency(specifier, assets, libraryRoot) {
  let name;
  let requested;
  if (specifier.startsWith(prefix)) {
    [name, requested = ""] = specifier.slice(prefix.length).split("/");
  } else if (specifier.startsWith("file://")) {
    const target = relative(libraryRoot, specifier.slice("file://".length)).replaceAll("\\", "/");
    const match = target.match(/^(?:components|primitives|hooks|foundations|services|adapters|patterns|navigation|page-templates)\/([^/]+)\/versions\/([^/]+)\//);
    if (!match) return null;
    [, name, requested] = match;
  } else {
    return null;
  }
  const asset = assets.get(name);
  if (!asset) throw new Error(`unknown intra-library dependency ${JSON.stringify(specifier)}`);
  let version;
  try {
    version = resolveTarget(asset, requested);
  } catch (error) {
    throw new Error(`${specifier}: ${error.message}`);
  }
  return { libraryId: String(asset.manifest.libraryId), major: Number(version.split(".")[0]), observed: version, rank: asset.rank };
}

// `only` limits the derivation to the named asset directories. Resolution
// still sees every asset's manifest, and the import scan covers just the named
// assets' own sources, which is all a version's lock is derived from.
export async function generateLocks({ libraryRoot = authoredRoot, resolvedAt = new Date().toISOString(), check = false, only = null } = {}) {
  const root = resolve(libraryRoot);
  const assets = await assetIndex(root);
  const scoped = only ? [...assets.entries()].filter(([name]) => only.includes(name)) : [...assets.entries()];
  const specifiersByFile = scanModuleSpecifiers(only ? scoped.map(([name, asset]) => join(root, asset.kind, name)) : root);
  const pendingWrites = [];

  for (const [name, asset] of scoped.sort(([left], [right]) => left.localeCompare(right))) {
    for (const version of [...asset.versions, ...(asset.draft ? [asset.draft] : [])]) {
      // Evicted and deprecated releases are durable history, not active
      // package inputs. Their sources can legitimately pin a cold release
      // that is no longer materialized locally, so retain their existing
      // ledger lock instead of pretending it can be recomputed from absent
      // source.
      if ((asset.manifest.evictedVersions ?? []).includes(version)) continue;
      const versionRoot = join(root, asset.kind, name, "versions", version);
      const lockPath = join(versionRoot, "dependencies.json");
      // A released ledger is part of the attested source unit. Publishing a
      // newer child must not silently change an older parent's dependency.
      if (semver.test(version) && existsSync(lockPath)) {
        const existing = JSON.parse(await readFile(lockPath, "utf8"));
        if (existing.libraryId !== asset.manifest.libraryId || existing.version !== version || !Array.isArray(existing.dependencies)) {
          throw new Error(`released dependency ledger has invalid identity: ${lockPath}`);
        }
        continue;
      }
      const entry = await entryForVersion(root, asset.kind, name, version, asset.manifest.entry);
      if (!entry) continue;
      const imports = await resolveVersionImports({ entryFile: join(root, entry.source), versionRoot, specifiersByFile });
      const dependencies = imports.map((specifier) => lockDependency(specifier, assets, root)).filter(Boolean);
      const unique = [...new Map(dependencies.map((dependency) => [`${dependency.libraryId}@${dependency.major}`, dependency])).values()]
        .sort((left, right) => left.libraryId.localeCompare(right.libraryId) || left.major - right.major);
      let lockResolvedAt = resolvedAt;
      if (existsSync(lockPath)) {
        const existing = JSON.parse(await readFile(lockPath, "utf8"));
        if (existing.libraryId === asset.manifest.libraryId && existing.version === version && JSON.stringify(existing.dependencies) === JSON.stringify(unique)) {
          lockResolvedAt = existing.resolvedAt;
        }
      }
      const lock = { schemaVersion: 2, libraryId: String(asset.manifest.libraryId), version, resolvedAt: lockResolvedAt, dependencies: unique };
      pendingWrites.push({ path: lockPath, content: `${JSON.stringify(lock, null, 2)}\n` });
    }
  }
  const changed = [];
  for (const pending of pendingWrites) {
    if (!existsSync(pending.path) || await readFile(pending.path, "utf8") !== pending.content) changed.push(pending);
  }
  if (check) return { written: 0, stale: changed.map(({ path }) => path) };
  for (const pending of changed) await writeFile(pending.path, pending.content);
  return { written: changed.length, stale: [] };
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
	const result = await generateLocks({ check: process.argv.includes("--check"), only: assetFilter(process.argv) });
	if (result.stale.length > 0) {
		console.error(JSON.stringify({ staleLocks: result.stale.map((path) => relative(process.cwd(), path)) }, null, 2));
		process.exitCode = 1;
	} else {
		console.log(process.argv.includes("--check")
			? "Checked dependency locks against the authored TypeScript graph."
			: `Updated ${result.written} dependency lock(s) from the authored TypeScript graph.`);
	}
}
