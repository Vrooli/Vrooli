import { existsSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const scenarioDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const libraryDir = path.join(scenarioDir, "library", "components");
const catalogDir = path.join(scenarioDir, "catalog", "assets");

export function variantContractErrors(asset, source, file = "asset.json") {
  const errors = [];
  if (asset.schemaVersion !== "1.0.0") errors.push(`${file}: schemaVersion must be 1.0.0`);
  if (!asset.catalogId) errors.push(`${file}: catalogId is required`);
  if (!Array.isArray(asset.requiredStates) || asset.requiredStates.length === 0) {
    errors.push(`${file}: requiredStates must be a non-empty array`);
  }

  const moduleMatch = source.match(/import\s+(\w+)\s+from\s+["']\.\/asset\.json["']/);
  if (!moduleMatch) errors.push(`${file}: source must import ./asset.json`);
  for (const [axisName, axis] of Object.entries(asset.axes ?? {})) {
    const label = `${file} axis ${axisName}`;
    if (!Array.isArray(axis.values) || axis.values.length === 0 || new Set(axis.values).size !== axis.values.length) {
      errors.push(`${label}: values must be a non-empty unique array`);
      continue;
    }
    if (!axis.values.includes(axis.default)) errors.push(`${label}: default must be one of its values`);
    if (!axis.attribute?.startsWith("data-")) errors.push(`${label}: attribute must be a data-* name`);
    if (axis.defaultBinding && (
      !source.includes(`${moduleMatch?.[1] ?? "asset"}.axes.${axisName}.default`) ||
      !source.includes(axis.defaultBinding)
    )) {
      errors.push(`${label}: default must flow through ${axis.defaultBinding}`);
    }
    if (!axis.export) errors.push(`${label}: export is required`);
    if (moduleMatch && axis.export && !new RegExp(
      `export\\s+const\\s+${escapeRegExp(axis.export)}\\s*=\\s*${moduleMatch[1]}\\.axes\\.${escapeRegExp(axisName)}\\.values\\s*;`,
    ).test(source)) {
      errors.push(`${label}: ${axis.export} must read ${moduleMatch[1]}.axes.${axisName}.values`);
    }
    if (axis.typeExport) {
      const type = source.match(new RegExp(`export\\s+type\\s+${escapeRegExp(axis.typeExport)}\\s*=\\s*([^;]+);`));
      const values = type?.[1].split("|").map((part) => part.trim().replace(/^['\"]|['\"]$/g, ""));
      if (JSON.stringify(values) !== JSON.stringify(axis.values)) {
        errors.push(`${label}: ${axis.typeExport} values differ from asset.json`);
      }
    }
    if (axis.attribute && !source.includes(`[${moduleMatch?.[1] ?? ""}.axes.${axisName}.attribute]`)) {
      errors.push(`${label}: data-* attribute must read ${moduleMatch?.[1] ?? "asset"}.axes.${axisName}.attribute`);
    }
  }
  if (Object.keys(asset.axes ?? {}).length === 0) errors.push(`${file}: at least one axis is required`);
  return errors;
}

function escapeRegExp(value) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function filesBelow(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const target = path.join(dir, entry.name);
    return entry.isDirectory() ? filesBelow(target) : [target];
  });
}

function catalogAsset(catalogId) {
  return filesBelow(catalogDir)
    .filter((file) => file.endsWith(".json"))
    .map((file) => ({ file, data: JSON.parse(readFileSync(file, "utf8")) }))
    .find(({ data }) => data.asset?.id === catalogId);
}

function check() {
  const failures = [];
  const catalogUpdates = [];
  for (const file of filesBelow(libraryDir).filter((candidate) => path.basename(candidate) === "asset.json")) {
    const asset = JSON.parse(readFileSync(file, "utf8"));
    const sourceFile = path.join(path.dirname(file), `${path.basename(path.dirname(path.dirname(path.dirname(file))))}.tsx`);
    const source = existsSync(sourceFile) ? readFileSync(sourceFile, "utf8") : "";
    const errors = variantContractErrors(asset, source, path.relative(scenarioDir, file));
    failures.push(...errors);
    if (errors.length) continue;

    const catalog = catalogAsset(asset.catalogId);
    if (!catalog) {
      failures.push(`${path.relative(scenarioDir, file)}: no catalog asset ${asset.catalogId}`);
      continue;
    }
    const variants = Object.fromEntries(Object.entries(asset.axes).map(([axis, value]) => [axis, value.values]));
    const requiredStates = asset.requiredStates;
    if (process.argv.includes("--write")) {
      catalog.data.api ??= {};
      catalog.data.api.variants = variants;
      catalog.data.requiredStates = requiredStates;
      catalogUpdates.push({ file: catalog.file, data: catalog.data });
    } else {
      if (JSON.stringify(catalog.data.api?.variants ?? {}) !== JSON.stringify(variants)) {
        failures.push(`${path.relative(scenarioDir, catalog.file)}: api.variants differ from ${path.relative(scenarioDir, file)}`);
      }
      if (JSON.stringify(catalog.data.requiredStates ?? []) !== JSON.stringify(requiredStates)) {
        failures.push(`${path.relative(scenarioDir, catalog.file)}: requiredStates differ from ${path.relative(scenarioDir, file)}`);
      }
    }
  }
  if (catalogUpdates.length) {
    for (const update of catalogUpdates) writeFileSync(update.file, `${JSON.stringify(update.data, null, 2)}\n`);
    console.log(`Synced ${catalogUpdates.length} catalog variant contract(s).`);
  }
  if (failures.length) {
    console.error(failures.join("\n"));
    process.exitCode = 1;
    return;
  }
  console.log("Variant data matches exported constants, data attributes and catalog contracts.");
}

if (process.argv[1] === fileURLToPath(import.meta.url)) check();
