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
  const property = items.property;
  const hasLimits = Number.isInteger(items.maximumCount) ||
    (Array.isArray(items.requiredFields) && items.requiredFields.length > 0) ||
    typeof items.stableIdField === "string" || typeof items.labelField === "string";
  if (typeof property !== "string" || !hasLimits) return null;

  const sourcePath = join(libraryRoot, resolution.source);
  const source = await readFile(sourcePath, "utf8");
  const preferredExport = pascalCase(resolution.name);
  if (!exportedValueNames(source, sourcePath).has(preferredExport)) {
    throw new Error(
      `${relative(libraryRoot, sourcePath)} has a usage contract for ${property}, but does not export ${preferredExport}; add an explicit public-contract adapter`,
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

  return [
    `export * from "${declarationSourceSpecifier}";`,
    `import * as __rclSource from "${declarationSourceSpecifier}";`,
    `import type { ContractedComponent } from "${helperSpecifier}";`,
    `export declare const ${preferredExport}: ContractedComponent<typeof __rclSource.${preferredExport}, ${JSON.stringify(contractId)}, ${JSON.stringify(property)}>;`,
    "",
  ].join("\n");
}
