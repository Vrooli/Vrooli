// Keep the Studio and every other UI consumer on the generated tool records.
// Detect text in expressions, including escaped strings and static templates.
// A port or browser API can legitimately use a word that also names a tool.
import { readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const root = process.argv[2] ?? fileURLToPath(new URL("../..", import.meta.url));
const seed = JSON.parse(readFileSync(join(root, "api/internal/capability/manifests.seed.json"), "utf8"));
const ids = new Set([...seed.manifests.map(tool => tool.id), ...Object.keys(seed.retired)]);
const files = ts.sys.readDirectory(join(root, "ui/src"), [".ts", ".tsx", ".js", ".jsx"]);

function unrelated(node, source) {
  const parent = node.parent;
  if (ts.isJsxAttribute(parent)) {
    return node.text === "metadata" && parent.name.getText(source) === "preload";
  }
  if (ts.isCallExpression(parent)) {
    const method = parent.expression.getText(source);
    return (node.text === "canvas" && method === "document.createElement") ||
      (node.text === "overlay" && method === "asksFor" && parent.arguments[1] === node);
  }
  // Manifest actions and operation IDs are independent vocabularies.
  if (node.text === "adjust" && ts.isBinaryExpression(parent)) {
    return ts.isPropertyAccessExpression(parent.left) && parent.left.name.text === "act";
  }
  if (node.text === "overlay" && ts.isBinaryExpression(parent)) {
    return ts.isPropertyAccessExpression(parent.left) && parent.left.name.text === "name";
  }
  if (node.text === "crop" && ts.isConditionalExpression(parent)) {
    const attribute = parent.parent.parent;
    return ts.isJsxAttribute(attribute) && attribute.name.getText(source) === "icon";
  }
  return false;
}

for (const file of files) {
  if (/\.(test|spec|generated|d)\.[jt]sx?$/.test(file)) continue;
  const source = ts.createSourceFile(file, readFileSync(file, "utf8"), ts.ScriptTarget.Latest, true);
  function visit(node) {
    if (ts.isStringLiteralLike(node) && ids.has(node.text) && !unrelated(node, source)) {
      const where = source.getLineAndCharacterOfPosition(node.getStart(source));
      console.error(`${relative(root, file)}:${where.line + 1} use toolById.${node.text}.id for this operation`);
      process.exitCode = 1;
    }
    ts.forEachChild(node, visit);
  }
  visit(source);
}
