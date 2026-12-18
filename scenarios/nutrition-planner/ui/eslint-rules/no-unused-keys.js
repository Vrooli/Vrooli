import { existsSync, readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const UI_ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");
const SRC_DIR = join(UI_ROOT, "src");
const CATALOG_PATH = join(SRC_DIR, "i18n/locales/en.json");
const ANCHOR_PATH = join(SRC_DIR, "consts/strings.generated.ts");
const PLURAL_SUFFIX = /_(zero|one|two|few|many|other)$/;
const baseKey = (key) => key.replace(PLURAL_SUFFIX, "");

function collectKeys(catalog, keys, prefix = "") {
  for (const [name, value] of Object.entries(catalog)) {
    if (name.startsWith("_")) continue;
    const key = prefix ? `${prefix}.${name}` : name;
    if (typeof value === "string") keys.add(baseKey(key));
    else if (value && typeof value === "object" && !Array.isArray(value)) collectKeys(value, keys, key);
  }
}

// The generated registry gives each leaf its dotted path as a string literal
// type. Checking that type follows aliases, destructuring and typed indexes
// without interpreting comments or treating a referenced section as all used.
export function unusedCatalogKeys(program, files, catalog) {
  const unused = new Set();
  collectKeys(catalog, unused);
  const checker = program.getTypeChecker();

  function markLiteralType(type) {
    if (type.isUnion()) {
      for (const member of type.types) markLiteralType(member);
    } else if (type.isStringLiteral()) {
      unused.delete(baseKey(type.value));
    }
  }

  function visit(node) {
    if (ts.isStringLiteralLike(node)) {
      unused.delete(baseKey(node.text));
    } else if (ts.isPropertyAccessExpression(node) || ts.isElementAccessExpression(node)) {
      markLiteralType(checker.getTypeAtLocation(node));
    } else if (ts.isBindingElement(node) && ts.isIdentifier(node.name)) {
      markLiteralType(checker.getTypeAtLocation(node.name));
    }
    ts.forEachChild(node, visit);
  }

  for (const file of files) visit(file);
  return [...unused];
}

export default {
  meta: {
    type: "problem",
    docs: { description: "Detect unused logical translation keys." },
    schema: [],
    messages: {
      orphan: "Catalog key '{{key}}' has no callsite in src/. Use it through the typed registry or remove it from the locale catalogs.",
      catalogMissing: "Could not read catalog at {{path}}.",
      typeInformationMissing: "The unused-strings audit requires TypeScript project information.",
    },
  },
  create(context) {
    if (context.filename !== ANCHOR_PATH) return {};

    return {
      Program(node) {
        if (!existsSync(CATALOG_PATH)) {
          context.report({ node, messageId: "catalogMissing", data: { path: relative(UI_ROOT, CATALOG_PATH) } });
          return;
        }
        const program = context.sourceCode.parserServices?.program;
        if (!program) {
          context.report({ node, messageId: "typeInformationMissing" });
          return;
        }
        const files = program.getSourceFiles().filter((file) =>
          file.fileName.startsWith(SRC_DIR + "/") && !file.isDeclarationFile && file.fileName !== ANCHOR_PATH,
        );
        const catalog = JSON.parse(readFileSync(CATALOG_PATH, "utf-8"));
        for (const key of unusedCatalogKeys(program, files, catalog)) {
          context.report({ node, messageId: "orphan", data: { key } });
        }
      },
    };
  },
};
