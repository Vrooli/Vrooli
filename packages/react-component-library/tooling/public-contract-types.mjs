import { readFile } from "node:fs/promises";
import { join, relative } from "node:path";
import ts from "typescript";

const pascalCase = (name) =>
  name.split("-").map((part) => part.charAt(0).toUpperCase() + part.slice(1)).join("");

function exportedValueNames(source, fileName) {
  const ast = ts.createSourceFile(fileName, source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const names = new Set();
  for (const statement of ast.statements) {
    if (!statement.modifiers?.some((modifier) => modifier.kind === ts.SyntaxKind.ExportKeyword)) continue;
    if (ts.isVariableStatement(statement)) {
      for (const declaration of statement.declarationList.declarations) {
        if (ts.isIdentifier(declaration.name)) names.add(declaration.name.text);
      }
    } else if (
      (ts.isFunctionDeclaration(statement) || ts.isClassDeclaration(statement)) &&
      statement.name
    ) {
      names.add(statement.name.text);
    }
  }
  return names;
}

/** Returns a declaration facade that applies the exact version's contract. */
export async function publicContractAliasDeclaration({
  libraryRoot,
  resolution,
  sourceSpecifier,
  helperSpecifier = "../../usage-contracts/public-contract-types",
}) {
  if (resolution.kind !== "components") return null;
  const contractPath = join(
    libraryRoot,
    resolution.kind,
    resolution.name,
    "versions",
    resolution.version,
    "usage-contract.json",
  );
  let contract;
  try {
    contract = JSON.parse(await readFile(contractPath, "utf8"));
  } catch (error) {
    if (error.code === "ENOENT") return null;
    throw error;
  }
  const items = contract.items ?? {};
  const properties = [];
  const hasItemLimits = Number.isInteger(items.maximumCount) ||
    (Array.isArray(items.requiredFields) && items.requiredFields.length > 0) ||
    typeof items.stableIdField === "string" || typeof items.labelField === "string";
  if (typeof items.property === "string" && hasItemLimits) {
    properties.push({ property: items.property, kind: "items", rebindCallbacks: true });
  }
  for (const collection of contract.collections ?? []) {
    const hasCollectionLimits = Number.isInteger(collection.maximumCount) ||
      (Array.isArray(collection.requiredFields) && collection.requiredFields.length > 0) ||
      typeof collection.stableIdField === "string" || typeof collection.labelField === "string";
    if (typeof collection.property === "string" && hasCollectionLimits) {
      properties.push({
        property: collection.property,
        kind: "collection",
        rebindCallbacks: typeof collection.identityCallbackProp === "string",
      });
    }
  }
  // Legacy contracts may flatten one collection onto the root object.
  if (typeof contract.property === "string" && Number.isInteger(contract.maximumCount)) {
    properties.push({ property: contract.property, kind: "collection", rebindCallbacks: false });
  }
  const uniqueProperties = [...new Map(properties.map((entry) => [entry.property, entry])).values()];
  if (uniqueProperties.length === 0) return null;

  const sourcePath = join(libraryRoot, resolution.source);
  const source = await readFile(sourcePath, "utf8");
  const preferredExport = pascalCase(resolution.name);
  if (!exportedValueNames(source, sourcePath).has(preferredExport)) {
    throw new Error(
      `${relative(libraryRoot, sourcePath)} has a usage contract for ${uniqueProperties.map(({ property }) => property).join(", ")}, but does not export ${preferredExport}; add an explicit public-contract adapter`,
    );
  }

  const componentId = typeof contract.componentId === "string"
    ? contract.componentId
    : `react-component-library:${resolution.name}`;
  // The version directory is the immutable identity. Some legacy contracts
  // carry a copied `version` field from their predecessor; alias selection
  // must still bind to the path's exact version rather than that stale field.
  const contractId = `${componentId}@${resolution.version}`;
  const declarationSourceSpecifier = sourceSpecifier.replace(/\.js$/, "");

  const orderedProperties = [...uniqueProperties].sort(
    (left, right) => Number(right.rebindCallbacks) - Number(left.rebindCallbacks),
  );
  const wrapped = orderedProperties.reduceRight(
    (component, { property, kind, rebindCallbacks }) => `ContractedComponent<${component}, ${JSON.stringify(contractId)}, ${JSON.stringify(property)}, ${JSON.stringify(kind)}, ${rebindCallbacks}>`,
    `typeof __rclSource.${preferredExport}`,
  );
  return [
    `export * from "${declarationSourceSpecifier}";`,
    `import * as __rclSource from "${declarationSourceSpecifier}";`,
    `import type { ContractedComponent } from "${helperSpecifier}";`,
    `export declare const ${preferredExport}: ${wrapped};`,
    "",
  ].join("\n");
}
