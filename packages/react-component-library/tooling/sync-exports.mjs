import { mkdir, readFile, rename, writeFile } from "node:fs/promises";
import { join, dirname } from "node:path";
import { assetFilter, authoredRoot } from "./catalog-source.mjs";
import { ownsExport, projectExports, resolveCatalogExports } from "./export-resolution.mjs";
import { findBrokenVersionImports } from "./version-import-scan.mjs";
import { fileURLToPath } from "node:url";

// Whole library by default. `--asset <directory name>` (repeatable) scopes the
// derivation to the exports those assets own: a check judges only their
// entries (another asset's missing export is that asset's finding), and a
// write re-derives only their entries into the current map. That is how a
// publication leaves the map current without depending on, or rewriting,
// anything another asset owns.
const scope = assetFilter(process.argv);
const check = process.argv.includes("--check");
const packageRoot = dirname(fileURLToPath(import.meta.url)).replace(/\/tooling$/, "");
const packageJSONPath = join(packageRoot, "package.json");
const outputIndex = process.argv.indexOf("--output-package");
const outputPackagePath = outputIndex >= 0 ? process.argv[outputIndex + 1] : null;
if (outputIndex >= 0 && (!outputPackagePath || outputPackagePath.startsWith("--"))) {
  throw new Error("--output-package requires a destination path");
}
// Export only what the package compiler can actually emit. Cold versions may
// remain durable in the ledger, but they have no authored source in the
// package tree and therefore must not be advertised as package subpaths.
const libraryRoot = authoredRoot;

const { assets, resolutions } = await resolveCatalogExports({ libraryRoot, manifestRoot: authoredRoot, only: scope });

const current = await readFile(packageJSONPath, "utf8");
const packageJSON = JSON.parse(current);
// Publish every materialized exact release as well as the stable bare and
// major aliases. Immutable historical assets can retain exact cross-asset
// imports, and consumers must be able to resolve those imports through the
// package exports contract instead of depending on filesystem layout.
packageJSON.exports = projectExports(JSON.parse(current).exports, resolutions, scope);
const publicSubpaths = Object.keys(packageJSON.exports).filter((subpath) => subpath !== ".");
const availableSubpaths = new Set(publicSubpaths);
const next = `${JSON.stringify(packageJSON, null, 2)
  .replace(/^(\s*)"(\.[^\"]+)": \{\n\s+"types": "([^\"]+)",\n\s+"import": "([^\"]+)"\n\s+\}/gm,
    (_match, indent, key, types, importPath) => `${indent}"${key}": {"types": "${types}", "import": "${importPath}"}`)}\n`;
const brokenVersionImports = (await findBrokenVersionImports(availableSubpaths, join(packageRoot, "..", "..")))
  .filter((broken) => !scope || ownsExport(broken.key, scope));
if (brokenVersionImports.length > 0) {
  console.error(JSON.stringify({ brokenVersionImports }, null, 2));
  process.exitCode = 1;
}
if (check) {
  const owned = (exportsMap) => JSON.stringify(Object.entries(exportsMap ?? {}).filter(([subpath]) => !scope || ownsExport(subpath, scope)));
  const stale = scope ? owned(JSON.parse(current).exports) !== owned(packageJSON.exports) : current !== next;
  if (stale) {
    console.error(scope
      ? `react-component-library exports for ${scope.join(", ")} are stale; publish through \`components draft-publish\` or run \`react-component-library catalog build\``
      : "react-component-library exports are stale; run `react-component-library catalog build`");
    process.exitCode = 1;
  }
} else if (outputPackagePath || current !== next) {
  const destination = outputPackagePath || packageJSONPath;
  await mkdir(dirname(destination), { recursive: true });
  // Temp file + rename: a reader of package.json never sees a partial map.
  const staging = `${destination}.${process.pid}.tmp`;
  await writeFile(staging, next);
  await rename(staging, destination);
}
const versionedExports = Object.keys(resolutions).filter((key) => /\/\d+\.\d+\.\d+$/.test(key)).length;
console.log(JSON.stringify({ assets: assets.length, versionedExports, exports: publicSubpaths.length + 1, sideMapEntries: availableSubpaths.size, brokenVersionImports: brokenVersionImports.length, checked: check, scope, outputPackage: outputPackagePath || packageJSONPath }));
