import { readFile, readdir } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const ui = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const scenarios = join(resolve(ui, "../../.."), "scenarios");
const prefix = "@vrooli/react-component-library/";
const exactPinAllowlist = new Set([]);
const failures = [];
let imports = 0;
async function visitDirectory(directory) {
  for (const entry of await readdir(directory, { withFileTypes: true })) {
    const path = join(directory, entry.name);
    if (entry.isDirectory()) { await visitDirectory(path); continue; }
    if (!entry.isFile() || !/\.[cm]?[jt]sx?$/.test(entry.name)) continue;
    const source = ts.createSourceFile(path, await readFile(path, "utf8"), ts.ScriptTarget.Latest, true);
    function check(node) {
      let specifier;
      if (ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) specifier = node.moduleSpecifier;
      else if (ts.isImportTypeNode(node) && ts.isLiteralTypeNode(node.argument)) specifier = node.argument.literal;
      else if (ts.isCallExpression(node) && (node.expression.kind === ts.SyntaxKind.ImportKeyword || node.expression.getText(source) === "require")) specifier = node.arguments[0];
      if (specifier && ts.isStringLiteralLike(specifier) && specifier.text.startsWith(prefix)) {
        imports++;
        const pin = specifier.text.slice(prefix.length).split("/")[1];
        if (/^\d+\.\d+\.\d+$/.test(pin || "") && !exactPinAllowlist.has(specifier.text)) {
          const line = source.getLineAndCharacterOfPosition(specifier.getStart(source)).line + 1;
          failures.push(`${path.slice(scenarios.length + 1)}:${line}: ${specifier.text}; use a major pin or allow-list it`);
        }
      }
      ts.forEachChild(node, check);
    }
    check(source);
  }
}
for (const scenario of await readdir(scenarios, { withFileTypes: true })) {
  if (scenario.isDirectory()) {
    const source = join(scenarios, scenario.name, "ui", "src");
    try { await visitDirectory(source); }
    catch (error) { if (error.code !== "ENOENT") throw error; }
  }
}
if (failures.length) {
  console.error(`Library pins need updating:\n${failures.join("\n")}`);
  process.exitCode = 1;
} else console.log(`Checked ${imports} library imports: 0 unallowlisted exact pins.`);
