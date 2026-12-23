import { stageFolio } from "./folio.mjs";
import { stageFieldwork } from "./fieldwork.mjs";
import { build } from "vite";
import { createHash } from "node:crypto";
import {
  readFileSync,
  renameSync,
  writeFileSync,
  cpSync,
  existsSync,
  mkdirSync,
  rmSync,
} from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const uiRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const source = join(uiRoot, "src");
const outDirIndex = process.argv.indexOf("--outDir");
const requestedOutDir = outDirIndex >= 0 ? process.argv[outDirIndex + 1] : "";
const dist =
  requestedOutDir && !requestedOutDir.startsWith("-")
    ? resolve(requestedOutDir)
    : join(uiRoot, "dist");

if (!existsSync(source)) {
  console.error(`Missing source directory: ${source}`);
  process.exit(1);
}
rmSync(dist, { recursive: true, force: true });
mkdirSync(dist, { recursive: true });
cpSync(source, dist, { recursive: true });
stageFieldwork(join(dist, "fieldwork"));
stageFolio(dist);
for (const entry of ["app", "preview-view"]) {
  await build({
    configFile: false,
    publicDir: false,
    build: {
      outDir: dist,
      emptyOutDir: false,
      lib: {
        entry: join(source, `${entry}.js`),
        formats: ["es"],
        fileName: () => `${entry}.js`,
      },
    },
  });
}
// HTML entry points are revalidated. Give their scripts and styles
// content-specific paths so an intermediate cache cannot serve a prior build.
const assets = new Map();
for (const entry of ["index.html", "preview-view.html", "fieldwork/index.html", "library/index.html", "commission/index.html"]) {
  const index = join(dist, entry);
  const directory = dirname(index);
  const html = readFileSync(index, "utf8").replace(
    /\b(src|href)="((?:\.\.\/fieldwork\/)?[\w-]+)\.(js|css)"/g,
    (_, attr, name, ext) => {
      const file = join(directory, name + "." + ext);
      if (!assets.has(file)) {
        const hash = createHash("sha256")
          .update(readFileSync(file))
          .digest("hex")
          .slice(0, 12);
        const asset = `${name.split("/").at(-1)}.${hash}.${ext}`;
        renameSync(file, join(dirname(file), asset));
        assets.set(file, asset);
      }
      const asset = name.slice(0, name.lastIndexOf("/") + 1) + assets.get(file);
      return `${attr}="${asset}"`;
    },
  );
  writeFileSync(index, html);
}
console.log(`Staged ui/src into ${dist}`);
