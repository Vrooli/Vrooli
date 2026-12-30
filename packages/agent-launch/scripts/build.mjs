import { copyFile, mkdir, readdir, readFile, rm, stat, writeFile } from "node:fs/promises";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

// Build dist/ by copying the runtime .js, declarations and stylesheet from
// src/. This package is authored in plain ESM (no compiler), so the build is a
// stage-and-swap that keeps the previous dist recoverable if the copy fails.
const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const src = join(root, "src");
const dist = join(root, "dist");
const stage = join(root, `.dist-stage-${process.pid}`);
const backup = join(root, `.dist-backup-${process.pid}`);
const EXTENSIONS = [".js", ".d.ts", ".css"];

async function collect(dir) {
  const files = [];
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (["test", "__tests__", "test-utils", "node_modules"].includes(entry.name)) continue;
      files.push(...(await collect(path)));
    } else if (EXTENSIONS.some((extension) => entry.name.endsWith(extension))) {
      files.push(path);
    }
  }
  return files;
}

const files = await collect(src);

await rm(stage, { recursive: true, force: true });
await rm(backup, { recursive: true, force: true });
await mkdir(stage, { recursive: true });
for (const file of files) {
  const target = join(stage, relative(src, file));
  await mkdir(dirname(target), { recursive: true });
  await copyFile(file, target);
}

// Stamp the package name and version into the emitted entry for provenance.
const pkg = JSON.parse(await readFile(join(root, "package.json"), "utf8"));
const entry = join(stage, "index.js");
const banner = `// ${pkg.name}@${pkg.version} — built ${new Date().toISOString()} from src/\n`;
await writeFile(entry, banner + (await readFile(entry, "utf8")));

let hadPrevious = false;
try {
  await stat(dist);
  await rm(backup, { recursive: true, force: true });
  // Node has no rename-over-directory; move old dist to backup, then swap.
  const { rename } = await import("node:fs/promises");
  await rename(dist, backup);
  hadPrevious = true;
} catch (error) {
  if (error.code !== "ENOENT") throw error;
}
try {
  const { rename } = await import("node:fs/promises");
  await rename(stage, dist);
} catch (error) {
  if (hadPrevious) {
    const { rename } = await import("node:fs/promises");
    await rename(backup, dist);
  }
  throw error;
}
await rm(backup, { recursive: true, force: true });
console.log(`agent-launch: copied ${String(files.length)} files to dist/`);
