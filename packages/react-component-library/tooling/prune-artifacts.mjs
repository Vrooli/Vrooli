// Owner entry point for the React Component Library runtime artifact store.
// The store is a content-addressed build cache: the current selection and its
// previous rollback selection are always protected, and up to --keep of the
// newest remaining artifacts survive. Everything else is reproducible from
// source and may be removed.
import { readdir, stat } from "node:fs/promises";
import { join } from "node:path";
import { ArtifactStore, defaultArtifactStoreRoot } from "./runtime-artifact.mjs";

const args = process.argv.slice(2);
let keep = 3;
let dryRun = false;

for (let index = 0; index < args.length; index++) {
  const arg = args[index];
  if (arg === "--keep") {
    const value = args[++index];
    if (!/^\d+$/.test(value ?? "")) throw new Error("--keep requires a positive integer");
    keep = Number.parseInt(value, 10);
    if (keep < 1) throw new Error("--keep requires a positive integer");
  } else if (arg === "--dry-run") {
    dryRun = true;
  } else {
    throw new Error("usage: node tooling/prune-artifacts.mjs [--keep N] [--dry-run]");
  }
}

async function directorySize(root) {
  let total = 0;
  const entries = await readdir(root, { withFileTypes: true }).catch(() => []);
  for (const entry of entries) {
    if (entry.isSymbolicLink()) continue;
    const path = join(root, entry.name);
    if (entry.isDirectory()) {
      total += await directorySize(path);
      continue;
    }
    if (entry.isFile()) {
      const info = await stat(path).catch(() => null);
      if (info) total += info.size;
    }
  }
  return total;
}

const store = new ArtifactStore(defaultArtifactStoreRoot());
const artifactsRoot = join(store.root, "artifacts");
const entries = await readdir(artifactsRoot, { withFileTypes: true }).catch(() => []);
const sizes = new Map();
for (const entry of entries) {
  if (!entry.isDirectory() || !/^[0-9a-f]{64}$/.test(entry.name)) continue;
  sizes.set("sha256:" + entry.name, await directorySize(join(artifactsRoot, entry.name)));
}
const storeBytes = [...sizes.values()].reduce((sum, value) => sum + value, 0);
const result = await store.prune(keep, { dryRun });
const removedBytes = result.removed.reduce((sum, id) => sum + (sizes.get(id) ?? 0), 0);
const keptBytes = result.kept.reduce((sum, id) => sum + (sizes.get(id) ?? 0), 0);
console.log(JSON.stringify({
  root: store.root,
  keep,
  dry_run: result.dryRun,
  kept: result.kept.length,
  removed: result.removed.length,
  removed_ids: result.removed,
  kept_bytes: keptBytes,
  removed_bytes: removedBytes,
  reclaimable_bytes: removedBytes,
  store_bytes: storeBytes,
}, null, 2));
