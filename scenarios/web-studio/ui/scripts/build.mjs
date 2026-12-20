import { build } from "vite";
import { cpSync, existsSync, mkdirSync, rmSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const uiRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const source = join(uiRoot, "src");
const outDirIndex = process.argv.indexOf("--outDir");
const requestedOutDir = outDirIndex >= 0 ? process.argv[outDirIndex + 1] : "";
const dist = requestedOutDir && !requestedOutDir.startsWith("-")
  ? resolve(requestedOutDir)
  : join(uiRoot, "dist");

if (!existsSync(source)) {
  console.error(`Missing source directory: ${source}`);
  process.exit(1);
}
rmSync(dist, { recursive: true, force: true });
mkdirSync(dist, { recursive: true });
cpSync(source, dist, { recursive: true });
await build({
  configFile: false,
  publicDir: false,
  build: {
    outDir: dist,
    emptyOutDir: false,
    lib: { entry: join(source, "app.js"), formats: ["es"], fileName: () => "app.js" },
  },
});
console.log(`Staged ui/src into ${dist}`);
