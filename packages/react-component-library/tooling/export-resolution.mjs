import { readFile, readdir } from "node:fs/promises";
import { existsSync } from "node:fs";
import { join, relative } from "node:path";

const pascalCase = (name) =>
  name.split("-").map((segment) => segment.charAt(0).toUpperCase() + segment.slice(1)).join("");

const compareVersions = (left, right) => left.localeCompare(right, undefined, { numeric: true });
const isRelease = (version) => /^\d+\.\d+\.\d+$/.test(version);

export async function entryForVersion(libraryRoot, kind, name, version, declaredEntry = "") {
  const root = join(libraryRoot, kind, name, "versions", version);
  if (!existsSync(root)) return null;
  const candidates = await readdir(root, { withFileTypes: true });
  const declaredStem = declaredEntry.replace(/\.(?:ts|tsx)$/, "");
  const stems = new Set([name, pascalCase(name), declaredStem]);
  const sourceEntries = candidates.filter(
    (candidate) => candidate.isFile() && /\.(?:ts|tsx)$/.test(candidate.name),
  );
  const entry = sourceEntries.find((candidate) =>
    stems.has(candidate.name.replace(/\.(?:ts|tsx)$/, "")),
  ) ?? (sourceEntries.length === 1 ? sourceEntries[0] : undefined);
  if (!entry) return null;
  return {
    kind,
    name,
    version,
    stem: entry.name.replace(/\.(?:ts|tsx)$/, ""),
    source: `${kind}/${name}/versions/${version}/${entry.name}`,
  };
}

/**
 * Whether a package subpath belongs to one of the named assets: the bare
 * alias, a major alias or an exact release (`./Card`, `./Card/1`,
 * `./Card/1.2.3`). Matching is on whole path segments, so `Card` never owns
 * `./CardShell`.
 */
export const ownsExport = (subpath, assetNames) =>
  assetNames.some((name) => subpath === `./${name}` || subpath.startsWith(`./${name}/`));

/**
 * The package `exports` map for a set of resolutions. Without `only` it is the
 * whole map, derived from the catalog alone. With `only` (asset directory
 * names) it is the current map with just those assets' entries re-derived, so
 * one asset's publication neither depends on nor rewrites any other asset's
 * entries. Keys are ordered as a whole-library derivation would order them, so
 * a scoped result over an otherwise current map equals the whole one.
 */
export function projectExports(currentExports, resolutions, only = null) {
  const exportsMap = { ".": { types: "./dist/exports/index.d.ts", import: "./dist/exports/index.js" } };
  const entries = new Map();
  if (only) {
    for (const [subpath, value] of Object.entries(currentExports ?? {})) {
      if (subpath !== "." && !ownsExport(subpath, only)) entries.set(subpath, value);
    }
  }
  for (const subpath of Object.keys(resolutions)) {
    const alias = subpath.slice(2);
    entries.set(subpath, { types: `./dist/exports/${alias}.d.ts`, import: `./dist/exports/${alias}.js` });
  }
  for (const subpath of [...entries.keys()].sort()) exportsMap[subpath] = entries.get(subpath);
  return exportsMap;
}

export async function resolveCatalogExports({ libraryRoot, manifestRoot = libraryRoot, only = null }) {
  const resolutions = {};
  const assets = [];
  const failures = [];

  for (const kindEntry of await readdir(manifestRoot, { withFileTypes: true })) {
    if (!kindEntry.isDirectory() || kindEntry.name === ".retired") continue;
    const kind = kindEntry.name;
    const kindRoot = join(manifestRoot, kind);
    for (const assetEntry of await readdir(kindRoot, { withFileTypes: true })) {
      if (!assetEntry.isDirectory() || (only && !only.includes(assetEntry.name))) continue;
      const name = assetEntry.name;
      const manifestPath = join(kindRoot, name, "component.json");
      if (!existsSync(manifestPath)) continue;
      const manifest = JSON.parse(await readFile(manifestPath, "utf8"));
      const versionsRoot = join(libraryRoot, kind, name, "versions");
      if (!existsSync(versionsRoot)) {
        failures.push(`${relative(manifestRoot, manifestPath)}: versions directory does not exist`);
        continue;
      }
      const diskVersions = (await readdir(versionsRoot, { withFileTypes: true }))
        .filter((entry) => entry.isDirectory() && isRelease(entry.name))
        .map((entry) => entry.name)
        .sort(compareVersions);
      const deprecated = new Set(Array.isArray(manifest.deprecatedVersions) ? manifest.deprecatedVersions : []);
      const evicted = new Set(Array.isArray(manifest.evictedVersions) ? manifest.evictedVersions : []);
      const latest = typeof manifest.latest === "string" ? manifest.latest.trim() : "";
      const draft = typeof manifest.draft === "string" ? manifest.draft.trim() : "";
      // A new asset exists as its first draft until that draft is published.
      // It has nothing to export yet; consumers can only import releases.
      if (!latest && draft && diskVersions.length === 0) continue;
      if (!latest || !diskVersions.includes(latest)) {
        failures.push(`${relative(manifestRoot, manifestPath)}: latest ${JSON.stringify(latest)} does not name a released version on disk`);
        continue;
      }
      if (deprecated.has(latest)) {
        failures.push(`${relative(manifestRoot, manifestPath)}: latest ${latest} is deprecated`);
        continue;
      }
      const retiredMajorAliases = manifest.retiredMajorAliases ?? [];
      if (!Array.isArray(retiredMajorAliases) || retiredMajorAliases.some((major) =>
        typeof major !== "string" || !/^(0|[1-9][0-9]*)$/.test(major) || major === latest.split(".")[0])) {
        failures.push(`${relative(manifestRoot, manifestPath)}: retiredMajorAliases must name canonical non-current major strings`);
        continue;
      }
      const retiredMajors = new Set(retiredMajorAliases);
      const highest = diskVersions.at(-1);
      if (highest !== latest && !(typeof manifest.latestRationale === "string" && manifest.latestRationale.trim())) {
        failures.push(`${relative(manifestRoot, manifestPath)}: latest ${latest} differs from highest release ${highest} without latestRationale`);
        continue;
      }

      const active = [];
      const materialized = [];
      for (const version of diskVersions) {
        // Eviction removes a version from the package's reachable export
        // surface even when its historical source is still present as a
        // cleanup/recovery mirror. Durable retention history is not a build
        // input: advertising it would create aliases whose transitive source
        // dependencies are intentionally no longer published.
        if (evicted.has(version)) continue;
        const entry = await entryForVersion(libraryRoot, kind, name, version, manifest.entry);
        if (!entry) {
          failures.push(`${relative(manifestRoot, manifestPath)}: ${version} has no public entry module`);
          continue;
        }
        resolutions[`./${name}/${version}`] = entry;
        materialized.push(entry);
        if (!deprecated.has(version)) active.push(entry);
      }
      const latestEntry = active.find((entry) => entry.version === latest);
      if (!latestEntry) {
        failures.push(`${relative(manifestRoot, manifestPath)}: latest ${latest} has no resolvable public entry module`);
        continue;
      }
      const latestByMajor = new Map();
      for (const entry of active) {
        const major = entry.version.split(".")[0];
        const current = latestByMajor.get(major);
        if (!current || compareVersions(entry.version, current.version) > 0) latestByMajor.set(major, entry);
      }
      // Historical source files can still import a major that has since been
      // deprecated. Preserve that major alias when no active release remains;
      // otherwise the package cannot compile its own immutable historical
      // sources. Bare selectors continue to resolve only active releases.
      for (const entry of materialized) {
        const major = entry.version.split(".")[0];
        if (!latestByMajor.has(major)) latestByMajor.set(major, entry);
      }
      for (const [major, entry] of latestByMajor) {
        if (!retiredMajors.has(major)) resolutions[`./${name}/${major}`] = entry;
      }
      resolutions[`./${name}`] = latestEntry;
      assets.push({ kind, name, latest, activeVersions: active.map((entry) => entry.version) });
    }
  }

  if (failures.length > 0) {
    throw new Error(`react-component-library export resolution failed:\n${failures.map((failure) => `  - ${failure}`).join("\n")}`);
  }
  return { assets, resolutions };
}
