// Static build: stage the served assets into dist/. Node's own fs is the whole
// toolchain here — no shell, so the build runs the same on every host.
import { cpSync, mkdirSync, rmSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const uiRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const requestedOutDir =
  process.argv
    .find((arg) => arg.startsWith("--outDir="))
    ?.slice("--outDir=".length) ??
  (() => {
    const index = process.argv.indexOf("--outDir");
    return index >= 0 ? process.argv[index + 1] : null;
  })();
const dist = requestedOutDir
  ? resolve(uiRoot, requestedOutDir)
  : join(uiRoot, "dist");
rmSync(dist, { recursive: true, force: true });
mkdirSync(dist, { recursive: true });

cpSync(
  join(uiRoot, "node_modules/@vrooli/iframe-bridge/dist"),
  join(dist, "bridge"),
  { recursive: true },
);
// Lifecycle tracks src/** and index.html for static UI freshness. Keep the
// served modules in their own subtree so tests never ship to the browser.
cpSync(join(uiRoot, "src/app"), dist, { recursive: true });
cpSync(join(uiRoot, "index.html"), join(dist, "index.html"));
