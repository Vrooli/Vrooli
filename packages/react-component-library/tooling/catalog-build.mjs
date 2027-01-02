import { spawnSync } from "node:child_process";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { assetFilter } from "./catalog-source.mjs";

const scripts = dirname(fileURLToPath(import.meta.url));
const run = (script, args = []) => {
  const result = spawnSync(process.execPath, [join(scripts, script), ...args], { cwd: join(scripts, ".."), stdio: "inherit" });
  if (result.status !== 0) process.exit(result.status ?? 1);
};
const check = process.argv.includes("--check");
const releases = process.argv.includes("--releases");
const assets = assetFilter(process.argv);
const scope = (assets ?? []).flatMap((name) => ["--asset", name]);
if (assets) {
  // An authoring operation re-derives only what its asset owns: its manifest,
  // its missing story contracts and its dependency locks. A check also judges
  // the asset's own entries in the package export map, and a publication
  // (`--releases`) re-derives them, because a release is what the export map
  // lists; a draft never changes it. Nothing another asset owns is read as a
  // finding of this one. The release-hash ledger is not rederived here:
  // publication records its own release bytes.
  run("generate-manifests.mjs", [...(check ? ["--check"] : []), ...scope]);
  run("generate-story-contracts.mjs", [...(check ? ["--check"] : []), ...scope]);
  run("generate-locks.mjs", [...(check ? ["--check"] : []), ...scope]);
  if (check || releases) run("sync-exports.mjs", [...(check ? ["--check"] : []), ...scope]);
  console.log(JSON.stringify({ generator: "catalog-build/v1", check, status: "ok", assets }));
} else {
  // The public catalog projection has one entry point. Its internal projections
  // are deliberately not exposed as independent repair choices.
  run("sync-exports.mjs", check ? ["--check"] : []);
  run("generate-manifests.mjs", check ? ["--check"] : []);
  run("generate-release-hashes.mjs", check ? ["--check"] : []);
  run("generate-story-contracts.mjs", check ? ["--check"] : []);
  run("generate-locks.mjs", check ? ["--check"] : []);
  console.log(JSON.stringify({ generator: "catalog-build/v1", check, status: "ok" }));
}
