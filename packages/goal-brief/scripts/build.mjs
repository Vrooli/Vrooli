import { copyFile, mkdir, rename, rm } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const dist = join(root, "dist");
const stage = join(root, `.dist-stage-${process.pid}`);
const backup = join(root, `.dist-backup-${process.pid}`);

await rm(stage, { recursive: true, force: true });
await rm(backup, { recursive: true, force: true });
await mkdir(stage, { recursive: true });
await Promise.all([
  copyFile(join(root, "src/goalBrief.mjs"), join(stage, "goalBrief.mjs")),
  copyFile(join(root, "src/goalBrief.d.mts"), join(stage, "goalBrief.d.mts")),
]);

let hadPrevious = false;
try {
  await rename(dist, backup);
  hadPrevious = true;
} catch (error) {
  if (error.code !== "ENOENT") throw error;
}

try {
  await rename(stage, dist);
} catch (error) {
  if (hadPrevious) await rename(backup, dist);
  throw error;
}

await rm(backup, { recursive: true, force: true });
