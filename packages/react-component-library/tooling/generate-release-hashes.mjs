import { readFile, readdir, writeFile } from "node:fs/promises";
import { createHash } from "node:crypto";
import { existsSync } from "node:fs";
import { basename, dirname, join, resolve } from "node:path";
import { authoredRoot } from "./catalog-source.mjs";

/**
 * Only a published release is immutable. Open drafts (`1.2.0-draft.1`) are
 * mutable by design until `draft-publish` copies them into a plain `X.Y.Z`
 * folder, so they never enter the hash oracle; recording them froze the first
 * draft bytes as "released" and failed every later governed draft edit.
 */
export function isReleasedVersionDir(name) {
  return /^\d+\.\d+\.\d+$/.test(name);
}

/**
 * Every file a release ships is immutable except the two the catalog build
 * re-derives in place: the dependency lock (`generate-locks.mjs`) and the
 * captured preview image. Contracts, styles and strings are release bytes too:
 * hashing only `.ts`/`.tsx` let a released story.json, usage-contract.json or
 * stylesheet change or vanish unnoticed.
 */
const TOOLING_OWNED_RELEASE_FILES = new Set(["dependencies.json", "preview.png"]);

export function isTrackedReleaseFile(name) {
  return !TOOLING_OWNED_RELEASE_FILES.has(name);
}

function isReleasedPath(path) {
  const segments = String(path).split("/");
  const index = segments.indexOf("versions");
  return index >= 0 && isReleasedVersionDir(segments[index + 1] ?? "");
}

/**
 * Read sanctioned repairs keyed by path. A repair names both the published and
 * repaired digest, so it can only cover the publication it was reviewed
 * against. A malformed or unexplained repair is an error, not a warning: the
 * whole point is that a published-byte change is never silent.
 */
async function readRepairs(entries, repairsPath) {
  if (!existsSync(repairsPath)) return new Map();
  const document = JSON.parse(await readFile(repairsPath, "utf8"));
  const repairs = Array.isArray(document.repairs) ? document.repairs : [];
  const published = new Map(entries.map((entry) => [entry.path, entry.sha256]));
  const out = new Map();
  for (const repair of repairs) {
    const path = String(repair.path ?? "").trim();
    const publishedSha256 = String(repair.publishedSha256 ?? "").trim();
    const repairedSha256 = String(repair.repairedSha256 ?? "").trim();
    const reason = String(repair.reason ?? "").trim();
    if (!path || !publishedSha256 || !repairedSha256) {
      throw new Error(`release-repairs.json: ${path || "(missing path)"} must name publishedSha256 and repairedSha256`);
    }
    if (!reason) {
      throw new Error(`release-repairs.json: ${path} must state why the published bytes changed`);
    }
    if (!isReleasedPath(path)) {
      throw new Error(`release-repairs.json: ${path} is not a released version; drafts are mutable and take no repair`);
    }
    // An evicted version has no local release ledger entry. Retain the
    // historical repair without granting it authority over any local bytes.
    const match = /^([\w-]+\/[\w-]+)\/versions\/([\d.]+)\/[^/]+$/.exec(path);
    if (!published.has(path) && match && !existsSync(join(dirname(repairsPath), dirname(path)))) {
      const manifest = join(dirname(repairsPath), match[1], "component.json");
      if (existsSync(manifest)) {
        const { evictedVersions } = JSON.parse(await readFile(manifest, "utf8"));
        if (Array.isArray(evictedVersions) && evictedVersions.includes(match[2])) continue;
      }
    }
    if (published.get(path) !== publishedSha256) {
      throw new Error(`release-repairs.json: ${path} does not match the published digest in released-version-hashes.json`);
    }
    out.set(path, repairedSha256);
  }
  return out;
}

export async function generateReleaseHashes({ check = false, root = authoredRoot } = {}) {
  const ledgerPath = join(root, "released-version-hashes.json");
  const repairsPath = join(root, "release-repairs.json");
  if (!existsSync(ledgerPath)) return { stale: false, removed: 0 };
  const document = JSON.parse(await readFile(ledgerPath, "utf8"));
  const entries = Array.isArray(document.entries) ? document.entries : [];
  // An entry leaves the oracle only when its whole release left the library
  // (eviction removes the version folder). A file missing from a release that
  // is still present is a deletion of published bytes, reported as drift.
  const retained = entries.filter((entry) =>
    isTrackedReleaseFile(basename(String(entry.path ?? ""))) &&
    isReleasedPath(entry.path) &&
    existsSync(join(root, dirname(entry.path)))
  );
  // Existing release bytes are immutable during ordinary builds. The one-time
  // canonical-shape migration may explicitly accept the already-applied
  // authored bytes, but an unqualified build must leave the historical hash
  // oracle untouched so a later in-place edit remains observable.
  const acceptMigration = process.env.RCL_ACCEPT_RELEASE_MIGRATION === "1";
  const repairs = await readRepairs(retained, repairsPath);
  const drifted = [];
  const refreshed = [];
  for (const entry of retained) {
    const present = existsSync(join(root, entry.path));
    if (!present) {
      drifted.push({ path: entry.path, published: entry.sha256, current: null });
      refreshed.push(entry);
      continue;
    }
    if (!acceptMigration) {
      const current = createHash("sha256").update(await readFile(join(root, entry.path))).digest("hex");
      const repaired = repairs.get(entry.path);
      if (current !== entry.sha256 && current !== repaired) {
        drifted.push({ path: entry.path, published: entry.sha256, current });
      }
    }
    refreshed.push({
      ...entry,
      sha256: acceptMigration
        ? createHash("sha256").update(await readFile(join(root, entry.path))).digest("hex")
        : entry.sha256,
    });
  }
  if (drifted.length > 0) {
    for (const item of drifted) {
      console.error(item.current === null
        ? `released file removed: ${item.path} (published ${item.published.slice(0, 12)}); restore it — a release is immutable`
        : `released bytes changed without a repair: ${item.path} (published ${item.published.slice(0, 12)}, current ${item.current.slice(0, 12)})`);
    }
    if (check) return { stale: true, removed: 0, drifted };
  }
  const known = new Set(refreshed.map((entry) => entry.path));
  const additions = [];
  for (const kind of ["foundations", "hooks", "services", "primitives", "components"]) {
    const kindRoot = join(root, kind);
    if (!existsSync(kindRoot)) continue;
    for (const asset of await readdir(kindRoot, { withFileTypes: true })) {
      if (!asset.isDirectory()) continue;
      const versionsRoot = join(kindRoot, asset.name, "versions");
      if (!existsSync(versionsRoot)) continue;
      for (const version of await readdir(versionsRoot, { withFileTypes: true })) {
        if (!version.isDirectory() || !isReleasedVersionDir(version.name)) continue;
        for (const dirent of await readdir(join(versionsRoot, version.name), { withFileTypes: true })) {
          const file = dirent.name;
          if (!dirent.isFile() || !isTrackedReleaseFile(file)) continue;
          const path = `${kind}/${asset.name}/versions/${version.name}/${file}`;
          if (known.has(path)) continue;
          const bytes = await readFile(join(versionsRoot, version.name, file));
          additions.push({ path, sha256: createHash("sha256").update(bytes).digest("hex") });
        }
      }
    }
  }
  const nextEntries = [...refreshed, ...additions].sort((left, right) => left.path.localeCompare(right.path));
  const content = `${JSON.stringify({ ...document, entries: nextEntries }, null, 2)}\n`;
  const stale = JSON.stringify(entries) !== JSON.stringify(nextEntries);
  if (stale && !check) await writeFile(ledgerPath, content);
  return { stale, removed: entries.length - retained.length, added: additions.length };
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  const result = await generateReleaseHashes({ check: process.argv.includes("--check") });
  if (result.stale && process.argv.includes("--check")) {
    console.error(JSON.stringify({ staleReleaseHashes: true, removed: result.removed }));
    process.exitCode = 1;
  } else {
    console.log(`${process.argv.includes("--check") ? "Checked" : "Generated"} authored release hashes (${result.removed} derived entries removed, ${result.added} missing entries added).`);
  }
}
