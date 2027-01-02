// Derives the public prop surface of library components with the TypeScript
// compiler. Story gates reason about what a component can render ("an array it
// maps", "a boolean loading flag", "an enum with these options", "text that
// reaches a child node"); reading that off source text with regular expressions
// misses every props type that is an intersection, a generic, `Omit<>`, or
// declared in another file, and it never says that it missed.
//
// The surface fails closed. A prop whose type the checker cannot resolve (any,
// unknown, an unresolved import) is reported as `underived`, and a component
// whose props type cannot be found at all is `status: "underived"`, so a gate
// never mistakes "could not read" for "has nothing to cover".
//
//   node derive-props.mjs --version-dir <dir> [--version-dir <dir> ...]
//
// Prints a JSON array with one surface per version directory.
import { existsSync } from "node:fs";
import { readFile, readdir } from "node:fs/promises";
import { basename, dirname, join, resolve } from "node:path";
import ts from "typescript";
import { authoredRoot, packageRoot } from "./catalog-source.mjs";
import { resolveLibrarySpecifier } from "./resolve-specifier.mjs";

const packagePrefix = "@vrooli/react-component-library/";
const sourceFile = /\.(?:ts|tsx)$/;
const maxNestingDepth = 2;

/** Library files that belong to the component, not to its story or tests. */
async function implementationFiles(versionDir) {
  const entries = await readdir(versionDir, { withFileTypes: true });
  return entries
    .filter((entry) => entry.isFile() && sourceFile.test(entry.name) && !entry.name.startsWith("story") && !/\.(?:test|spec)\./.test(entry.name))
    .map((entry) => join(versionDir, entry.name))
    .sort();
}

async function assetManifest(versionDir) {
  const manifestPath = join(dirname(dirname(versionDir)), "component.json");
  try {
    return JSON.parse(await readFile(manifestPath, "utf8"));
  } catch {
    return undefined;
  }
}

/**
 * Resolves every `@vrooli/react-component-library/...` import reachable from
 * the roots to a source file before the program is built, because the
 * compiler's module host is synchronous and the resolver is not.
 */
async function resolveLibraryImports(rootNames, libraryRoot) {
  const resolved = new Map();
  const failed = new Set();
  const scanned = new Set();
  const queue = [...rootNames];
  while (queue.length > 0) {
    const file = queue.pop();
    if (scanned.has(file) || !existsSync(file)) continue;
    scanned.add(file);
    const text = await readFile(file, "utf8");
    for (const imported of ts.preProcessFile(text, true, true).importedFiles) {
      const specifier = imported.fileName;
      if (!specifier.startsWith(packagePrefix) || resolved.has(specifier) || failed.has(specifier)) continue;
      try {
        const library = await resolveLibrarySpecifier(specifier, { libraryRoot });
        if (library) {
          resolved.set(specifier, library.sourcePath);
          queue.push(library.sourcePath);
        }
      } catch {
        failed.add(specifier);
      }
    }
  }
  return resolved;
}

/**
 * The library source files outside `files` that the version's props can come
 * from: every `@vrooli/react-component-library/*` import and every relative import
 * that leaves its directory, followed transitively. A caller that caches the
 * surface keys the cache on these too, since a dependency's edit changes the props
 * a re-exported type resolves to.
 */
async function dependencyFiles(files, libraryResolutions) {
  const own = new Set(files);
  const found = new Set();
  const queue = [...files];
  const seen = new Set();
  while (queue.length > 0) {
    const file = queue.pop();
    if (seen.has(file) || !existsSync(file)) continue;
    seen.add(file);
    const text = await readFile(file, "utf8");
    for (const imported of ts.preProcessFile(text, true, true).importedFiles) {
      const specifier = imported.fileName;
      let target;
      if (specifier.startsWith(packagePrefix)) {
        target = libraryResolutions.get(specifier);
      } else if (specifier.startsWith(".")) {
        const base = resolve(dirname(file), specifier);
        target = [".ts", ".tsx", "/index.ts", "/index.tsx"].map((suffix) => base + suffix).find((candidate) => existsSync(candidate));
      }
      if (!target || own.has(target) || found.has(target)) continue;
      found.add(target);
      queue.push(target);
    }
  }
  return [...found].sort();
}

function compilerOptions() {
  return {
    target: ts.ScriptTarget.ES2022,
    lib: ["lib.es2022.d.ts", "lib.dom.d.ts", "lib.dom.iterable.d.ts"],
    module: ts.ModuleKind.ESNext,
    moduleResolution: ts.ModuleResolutionKind.Bundler,
    jsx: ts.JsxEmit.ReactJSX,
    strict: true,
    skipLibCheck: true,
    noEmit: true,
    resolveJsonModule: true,
    esModuleInterop: true,
    types: ["react", "react-dom"],
    typeRoots: [join(packageRoot, "node_modules", "@types")],
  };
}

function createProgram(rootNames, libraryResolutions) {
  const options = compilerOptions();
  const host = ts.createCompilerHost(options, true);
  const fallbackContainer = join(packageRoot, "__derive-props__.ts");
  host.resolveModuleNames = (moduleNames, containingFile) => moduleNames.map((name) => {
    const library = libraryResolutions.get(name);
    if (library) return { resolvedFileName: library, extension: library.endsWith(".tsx") ? ts.Extension.Tsx : ts.Extension.Ts, isExternalLibraryImport: false };
    const direct = ts.resolveModuleName(name, containingFile, options, host).resolvedModule;
    if (direct) return direct;
    // Library sources sit outside the package, so bare imports such as `react`
    // or `lucide-react` resolve through the package's own node_modules.
    return ts.resolveModuleName(name, fallbackContainer, options, host).resolvedModule;
  });
  return ts.createProgram({ rootNames, options, host });
}

const isLibraryDeclaration = (declaration, program) => {
  const file = declaration.getSourceFile();
  return file.fileName.includes("/node_modules/") || program.isSourceFileDefaultLibrary(file);
};

const pascalCase = (name) => name.split(/[-_]/).map((part) => part.charAt(0).toUpperCase() + part.slice(1)).join("");

/** The exported component values of a module that take a props object. */
function exportedComponents(checker, program, file) {
  const moduleSymbol = checker.getSymbolAtLocation(file);
  if (!moduleSymbol) return [];
  const components = [];
  for (const symbol of checker.getExportsOfModule(moduleSymbol)) {
    const target = symbol.flags & ts.SymbolFlags.Alias ? checker.getAliasedSymbol(symbol) : symbol;
    if (!(target.flags & ts.SymbolFlags.Value)) continue;
    const declaration = target.valueDeclaration ?? target.declarations?.[0];
    if (!declaration || isLibraryDeclaration(declaration, program)) continue;
    const type = checker.getTypeOfSymbolAtLocation(target, declaration);
    for (const signature of type.getCallSignatures()) {
      const parameter = signature.getParameters()[0];
      const name = symbol.name === "default" ? (declaration.name?.getText() ?? "default") : symbol.name;
      // React components are capitalized; a lower-case export is a hook or helper.
      if (!/^[A-Z]/.test(name)) break;
      components.push({ name, declaration, signature, parameter, location: parameter?.valueDeclaration ?? declaration });
      break;
    }
  }
  return components;
}

function primaryComponent(components, assetName, entryName) {
  const preferred = [pascalCase(assetName), assetName, entryName && basename(entryName).replace(sourceFile, "")];
  for (const name of preferred) {
    const match = components.find((component) => component.name === name);
    if (match) return match;
  }
  return components.length === 1 ? components[0] : undefined;
}

// --- prop classification ---------------------------------------------------

const unionMembers = (type) => (type.isUnion() ? type.types : [type]);

function isReactNode(checker, type) {
  if (type.aliasSymbol?.name === "ReactNode") return true;
  return unionMembers(type).some((member) => {
    const name = member.aliasSymbol?.name ?? member.symbol?.name;
    return name === "ReactNode" || name === "ReactElement" || name === "ReactPortal" || name === "JSX.Element";
  });
}

function resolveConstraint(checker, type) {
  if (type.flags & ts.TypeFlags.TypeParameter) return checker.getBaseConstraintOfType(type) ?? checker.getUnknownType();
  return type;
}

function arrayElementType(checker, type) {
  if (checker.isArrayType(type) || checker.isTupleType(type)) {
    return checker.getTypeArguments(type)[0] ?? checker.getAnyType();
  }
  return undefined;
}

const cssWideKeywords = new Set(["inherit", "initial", "unset", "revert", "revert-layer"]);

function enumOptions(members) {
  const literals = members.filter((member) => member.isStringLiteral()).map((member) => member.value);
  const others = members.filter((member) => !member.isStringLiteral());
  return { literals, others };
}

/**
 * Classifies one type as the story field vocabulary (text, number, boolean,
 * enum, array, object) or reports it as underived. `item` carries the element
 * type of an array, and `nested` the fields of object-valued types.
 */
function classify(checker, program, rawType, depth) {
  // Before stripping null: NonNullable<unknown> is `{}`, which would read as an object.
  const opaque = (candidate) => candidate.flags & (ts.TypeFlags.Any | ts.TypeFlags.Unknown);
  // An unresolved import or missing declaration is the checker's error type, an
  // `any` with intrinsic name "error": the prop exists but nothing is known of it.
  // A prop deliberately typed any or unknown is an opaque value (a JSON viewer's
  // `value`), which is a structured field, not an underived one.
  const unresolved = (candidate) => candidate.flags & ts.TypeFlags.Any && candidate.intrinsicName === "error";
  if (unresolved(rawType)) return { underived: "type does not resolve (unresolved import or declaration)" };
  if (opaque(rawType)) return { kind: "structured" };
  const type = resolveConstraint(checker, checker.getNonNullableType(rawType));
  if (opaque(type)) return { kind: "structured" };
  if (type.flags & ts.TypeFlags.Never) return { underived: "type resolves to never" };
  if (type.getCallSignatures().length > 0) return { skip: "callback" };
  if (isReactNode(checker, type)) return { kind: "text", renderable: true };
  const members = unionMembers(type);
  if (members.every((member) => member.flags & ts.TypeFlags.BooleanLike)) return { kind: "boolean" };
  const { literals, others } = enumOptions(members);
  // `"a" | "b" | (string & {})` and `boolean | "mixed"` are still the literal options.
  if (literals.length > 0 && others.every((member) => member.flags & (ts.TypeFlags.BooleanLike | ts.TypeFlags.NumberLike | ts.TypeFlags.StringLike | ts.TypeFlags.Intersection))) {
    // `(string & {})` beside the literals says any string is accepted: the literals
    // are the vocabulary's suggestions (csstype writes every CSS keyword property
    // this way), not a closed set of designed options.
    // Likewise a union that carries the CSS-wide keywords is a CSS property's
    // value space (csstype's `Globals`), whose vendor-prefixed spellings and
    // `inherit`/`revert` are not options a component designs for.
    const openSet = others.some((member) => member.flags & (ts.TypeFlags.Intersection | ts.TypeFlags.StringLike))
      ? "open-string"
      : literals.some((literal) => cssWideKeywords.has(literal)) ? "css-keywords" : undefined;
    return { kind: "enum", options: literals, ...(openSet ? { openSet } : {}) };
  }
  if (members.every((member) => member.flags & ts.TypeFlags.StringLike)) return { kind: "text" };
  if (members.every((member) => member.flags & ts.TypeFlags.NumberLike || member.flags & ts.TypeFlags.BigIntLike)) return { kind: "number" };
  if (members.length === 1 || members.every((member) => !(member.flags & ts.TypeFlags.Primitive))) {
    const element = arrayElementType(checker, members[0]);
    if (element) {
      const item = classify(checker, program, element, depth + 1);
      return { kind: "array", item: item.underived ? { kind: "unresolved", unresolved: item.underived } : item };
    }
    if (members.every((member) => member.flags & ts.TypeFlags.Object || member.flags & ts.TypeFlags.Intersection)) {
      return { kind: "object", nested: depth < maxNestingDepth ? ownProperties(checker, program, members[0], depth + 1) : undefined };
    }
  }
  if (members.every((member) => member.flags & (ts.TypeFlags.Object | ts.TypeFlags.Intersection | ts.TypeFlags.Null | ts.TypeFlags.Undefined))) return { kind: "object" };
  // A mixed union (`string | number`, `ElementType`) resolved, it is just not one
  // of the simple kinds; the field exists and is structured, not underived.
  return { kind: "structured" };
}

/**
 * The string literals of a declared type in the order the author wrote them.
 * The checker orders union members by type identity, which is the order literals
 * were first created anywhere in the program, not the order of the declaration.
 */
function declaredLiteralOrder(checker, typeNode, depth = 0) {
  if (!typeNode || depth > 4) return [];
  if (ts.isUnionTypeNode(typeNode)) return typeNode.types.flatMap((member) => declaredLiteralOrder(checker, member, depth));
  if (ts.isParenthesizedTypeNode(typeNode)) return declaredLiteralOrder(checker, typeNode.type, depth);
  if (ts.isLiteralTypeNode(typeNode) && ts.isStringLiteral(typeNode.literal)) return [typeNode.literal.text];
  if (ts.isTypeReferenceNode(typeNode)) {
    let symbol = checker.getSymbolAtLocation(typeNode.typeName);
    if (symbol && symbol.flags & ts.SymbolFlags.Alias) symbol = checker.getAliasedSymbol(symbol);
    const alias = symbol?.declarations?.find(ts.isTypeAliasDeclaration);
    return alias ? declaredLiteralOrder(checker, alias.type, depth + 1) : [];
  }
  return [];
}

/**
 * The type alias declarations a declared prop type names, looking through
 * unions and parentheses (`IconName | undefined` names IconName).
 */
function referencedAliasDeclarations(checker, typeNode, depth = 0) {
  if (!typeNode || depth > 4) return [];
  if (ts.isUnionTypeNode(typeNode)) return typeNode.types.flatMap((member) => referencedAliasDeclarations(checker, member, depth));
  if (ts.isParenthesizedTypeNode(typeNode)) return referencedAliasDeclarations(checker, typeNode.type, depth);
  if (!ts.isTypeReferenceNode(typeNode)) return [];
  let symbol = checker.getSymbolAtLocation(typeNode.typeName);
  if (symbol && symbol.flags & ts.SymbolFlags.Alias) symbol = checker.getAliasedSymbol(symbol);
  return (symbol?.declarations ?? []).filter(ts.isTypeAliasDeclaration);
}

/**
 * Whether an enum prop's type is the key type of a registry: the alias is
 * declared in a file that exports a `Record<Alias, ...>` constant (the icon
 * registry's `IconName`). A registry grows by adding entries, so its keys are
 * data, not a design axis the component draws differently.
 */
function isRegistryKey(checker, declaration) {
  const aliasName = declaration.name.text;
  return declaration.getSourceFile().statements.some((statement) => {
    if (!ts.isVariableStatement(statement) || !statement.modifiers?.some((modifier) => modifier.kind === ts.SyntaxKind.ExportKeyword)) return false;
    return statement.declarationList.declarations.some((variable) => {
      const annotation = variable.type;
      if (!annotation || !ts.isTypeReferenceNode(annotation) || annotation.typeName.getText() !== "Record") return false;
      const [key] = annotation.typeArguments ?? [];
      return Boolean(key) && ts.isTypeReferenceNode(key) && key.typeName.getText() === aliasName;
    });
  });
}

function inDeclaredOrder(options, declared) {
  const rank = (option) => (declared.includes(option) ? declared.indexOf(option) : declared.length);
  return [...options].sort((left, right) => rank(left) - rank(right));
}

function docOf(checker, symbol) {
  const comment = ts.displayPartsToString(symbol.getDocumentationComment(checker)).replace(/\s+/g, " ").trim();
  const tag = symbol.getJsDocTags(checker).find((candidate) => candidate.name === "default");
  return { comment, defaultText: tag ? ts.displayPartsToString(tag.text).trim() : undefined };
}

/** The props a type declares itself, not the DOM attributes it inherits. */
function ownProperties(checker, program, type, depth) {
  const fields = [];
  const underived = [];
  for (const symbol of checker.getPropertiesOfType(checker.getApparentType(type))) {
    const declaration = symbol.valueDeclaration ?? symbol.declarations?.[0];
    if (!declaration || isLibraryDeclaration(declaration, program)) continue;
    const path = symbol.name;
    if (path === "className" || path === "key" || path === "ref") continue;
    const propType = checker.getTypeOfSymbolAtLocation(symbol, declaration);
    const optional = Boolean(symbol.flags & ts.SymbolFlags.Optional) || unionMembers(propType).some((member) => member.flags & ts.TypeFlags.Undefined);
    const classified = classify(checker, program, propType, depth);
    if (classified.skip) continue;
    if (classified.underived) {
      underived.push({ path, reason: classified.underived });
      continue;
    }
    const { comment, defaultText } = docOf(checker, symbol);
    const field = { path, kind: classified.kind, required: !optional };
    if (comment) field.label = comment.split(/[.\n]/)[0].trim();
    if (defaultText) field.default = defaultText;
    if (classified.options) field.options = inDeclaredOrder(classified.options, declaredLiteralOrder(checker, declaration.type));
    const openSet = classified.openSet ?? (classified.options && referencedAliasDeclarations(checker, declaration.type).some((alias) => isRegistryKey(checker, alias)) ? "registry-key" : undefined);
    if (openSet) field.openSet = openSet;
    if (classified.renderable || path === "children") field.renderable = true;
    if (classified.item) field.item = summarizeItem(classified.item);
    if (classified.item?.unresolved) underived.push({ path: `${path}[]`, reason: classified.item.unresolved });
    if (classified.nested?.fields.length) field.nested = classified.nested.fields;
    if (classified.nested?.underived.length) underived.push(...classified.nested.underived.map((entry) => ({ path: `${path}.${entry.path}`, reason: entry.reason })));
    field.declaredIn = declaration.getSourceFile().fileName;
    fields.push(field);
  }
  return { fields, underived };
}

/**
 * Every prop name the component accepts, own and inherited (a button accepts
 * `disabled` and `aria-label` though it declares neither), and whether it takes
 * arbitrary keys. A story arg outside this set reaches no prop.
 */
function acceptedProps(checker, propsType) {
  const apparent = checker.getApparentType(propsType);
  const accepted = checker.getPropertiesOfType(apparent).map((symbol) => symbol.name).sort();
  const open = checker.getIndexInfosOfType(apparent).some((info) => info.keyType.flags & ts.TypeFlags.String);
  return { accepted, ...(open ? { open: true } : {}) };
}

function summarizeItem(item) {
  const summary = { kind: item.kind };
  if (item.unresolved) summary.unresolved = item.unresolved;
  if (item.options) summary.options = item.options;
  if (item.nested?.fields.length) summary.fields = item.nested.fields;
  if (item.nested?.underived.length) summary.underived = item.nested.underived;
  return summary;
}

// --- where a prop value goes -----------------------------------------------

const domElement = (tag) => /^[a-z]/.test(tag);
const contentAttributes = new Set(["value", "defaultValue", "placeholder"]);
const maxDelegationDepth = 4;

function jsxElementOf(node) {
  return ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node) ? node : undefined;
}

const comparisonOperators = new Set([
  ts.SyntaxKind.EqualsEqualsToken, ts.SyntaxKind.EqualsEqualsEqualsToken, ts.SyntaxKind.ExclamationEqualsToken,
  ts.SyntaxKind.ExclamationEqualsEqualsToken, ts.SyntaxKind.LessThanToken, ts.SyntaxKind.LessThanEqualsToken,
  ts.SyntaxKind.GreaterThanToken, ts.SyntaxKind.GreaterThanEqualsToken,
]);

/**
 * True when the reference only decides what to render (a `.length` read, a
 * comparison, a ternary condition, the left side of `&&`, a negation) rather than
 * being rendered itself.
 */
function readsForLogic(node) {
  const parent = node.parent;
  if (ts.isPropertyAccessExpression(parent) && parent.expression === node && (parent.name.text === "length" || parent.name.text === "size")) return true;
  if (ts.isBinaryExpression(parent)) {
    if (comparisonOperators.has(parent.operatorToken.kind)) return true;
    if (parent.operatorToken.kind === ts.SyntaxKind.AmpersandAmpersandToken && parent.left === node) return true;
  }
  if (ts.isConditionalExpression(parent) && parent.condition === node) return true;
  return ts.isPrefixUnaryExpression(parent) && parent.operator === ts.SyntaxKind.ExclamationToken;
}

/** Where one reference to a prop value ends up: a child, an attribute, a delegate, or logic. */
function usageOf(identifier) {
  let node = identifier;
  for (let parent = identifier.parent; parent; node = parent, parent = parent.parent) {
    if (readsForLogic(node)) return { kind: "logic" };
    if (ts.isJsxExpression(parent)) {
      const owner = parent.parent;
      if (ts.isJsxAttribute(owner)) {
        return { kind: "attribute", attribute: owner.name.getText(), element: jsxElementOf(owner.parent.parent) };
      }
      return { kind: "child" };
    }
    if (ts.isJsxSpreadAttribute(parent)) return { kind: "spread", element: jsxElementOf(parent.parent.parent) };
    // `const shown = label ?? "x"`: the alias is followed where it is used.
    if (ts.isVariableDeclaration(parent) && ts.isIdentifier(parent.name) && parent.initializer === node) return { kind: "alias" };
    if (ts.isFunctionLike(parent) && !ts.isArrowFunction(parent) && !ts.isFunctionExpression(parent)) break;
  }
  return { kind: "logic" };
}

/** The function node a JSX tag renders, or undefined when it is not library source. */
function delegateFunction(checker, program, element) {
  const tag = element.tagName;
  let symbol = checker.getSymbolAtLocation(ts.isPropertyAccessExpression(tag) ? tag.name : tag);
  if (symbol && symbol.flags & ts.SymbolFlags.Alias) symbol = checker.getAliasedSymbol(symbol);
  const declaration = symbol?.valueDeclaration ?? symbol?.declarations?.[0];
  if (!declaration || isLibraryDeclaration(declaration, program)) return undefined;
  return componentFunction(declaration);
}

/**
 * How a component body uses its props. `kindsOf(prop)` is the set of places the
 * prop's value can end up. A prop reaches text when it is a JSX child, a form
 * value or placeholder, or is handed to another library component whose own body
 * renders it; a prop used only in aria-*, title, alt or ids cannot, whatever its
 * name says. A prop handed to a component whose source the compiler cannot reach
 * is reported as `delegated`, which means unknown, not rendered.
 */
class PropUsage {
  constructor() {
    this.byProp = new Map();
    this.whole = new Set();
    this.delegates = [];
  }

  add(prop, kind) {
    const kinds = this.byProp.get(prop) ?? new Set();
    kinds.add(kind);
    this.byProp.set(prop, kinds);
  }

  kindsOf(prop) {
    const kinds = new Set([...(this.byProp.get(prop) ?? []), ...this.whole]);
    for (const delegate of this.delegates) for (const kind of delegate.kindsOf(prop)) kinds.add(kind);
    return kinds;
  }
}

function analyzeUsage(checker, program, functionNode, depth, memo) {
  if (memo.has(functionNode)) return memo.get(functionNode);
  const usage = new PropUsage();
  memo.set(functionNode, usage);
  const parameter = functionNode?.parameters?.[0];
  if (!functionNode?.body || !parameter) return usage;
  // `everyProp` stands for the props the body never names: a rest element, or the
  // props object handed on whole.
  const everyProp = "*";
  const aliases = new Map();
  if (ts.isObjectBindingPattern(parameter.name)) {
    for (const element of parameter.name.elements) {
      if (!ts.isIdentifier(element.name)) continue;
      const symbol = checker.getSymbolAtLocation(element.name);
      if (symbol) aliases.set(symbol, element.dotDotDotToken ? everyProp : (element.propertyName ?? element.name).getText());
    }
  }
  const propsSymbol = ts.isIdentifier(parameter.name) ? checker.getSymbolAtLocation(parameter.name) : undefined;
  if (propsSymbol) aliases.set(propsSymbol, everyProp);

  const note = (propName, entry) => {
    const target = {
      add: (kind) => (propName === everyProp ? usage.whole.add(kind) : usage.add(propName, kind)),
    };
    if (entry.kind === "attribute" || entry.kind === "spread") {
      const element = entry.element;
      const tag = element?.tagName.getText() ?? "div";
      if (domElement(tag)) {
        target.add(entry.kind === "spread" ? "spread" : contentAttributes.has(entry.attribute) ? "content-attribute" : "attribute");
        return;
      }
      const delegate = depth < maxDelegationDepth && element ? delegateFunction(checker, program, element) : undefined;
      if (!delegate) {
        target.add("delegated");
        return;
      }
      const delegated = analyzeUsage(checker, program, delegate, depth + 1, memo);
      if (entry.kind === "spread") {
        if (propName === everyProp) usage.delegates.push(delegated);
        else target.add("delegated");
      } else {
        for (const kind of delegated.kindsOf(entry.attribute)) target.add(kind);
      }
      return;
    }
    if (entry.kind !== "alias") target.add(entry.kind);
  };

  const linkAlias = (declaration) => {
    // `const text = label ?? fallback`: the alias carries the prop's usage.
    const alias = checker.getSymbolAtLocation(declaration.name);
    const link = (node) => {
      if (ts.isIdentifier(node) && usageOf(node).kind === "alias") {
        const referenced = aliases.get(checker.getSymbolAtLocation(node));
        if (referenced && alias) aliases.set(alias, referenced);
      }
      ts.forEachChild(node, link);
    };
    link(declaration.initializer);
  };

  const visit = (node) => {
    if (ts.isVariableDeclaration(node) && node.initializer && ts.isIdentifier(node.name)) linkAlias(node);
    if (ts.isIdentifier(node)) {
      const isPropsAccess = ts.isPropertyAccessExpression(node.parent) && node.parent.expression === node;
      const symbol = checker.getSymbolAtLocation(node);
      const propName = symbol && aliases.get(symbol);
      const isDeclaration = (ts.isBindingElement(node.parent) || ts.isVariableDeclaration(node.parent)) && node.parent.name === node;
      if (propName && !isDeclaration && node !== functionNode.name && !(isPropsAccess && symbol === propsSymbol)) note(propName, usageOf(node));
    }
    if (ts.isPropertyAccessExpression(node) && propsSymbol && ts.isIdentifier(node.expression) && checker.getSymbolAtLocation(node.expression) === propsSymbol) {
      note(node.name.text, usageOf(node));
    }
    ts.forEachChild(node, visit);
  };
  visit(functionNode.body);
  return usage;
}

/**
 * The literal defaults a component's destructured props parameter declares
 * (`({ tone = "quiet", rows = 3, dense = false }) => ...`), keyed by prop name.
 * A default the compiler cannot reduce to a literal (a call, an identifier) is
 * omitted, never guessed. The text is the bare value (`quiet`, `3`, `false`).
 */
function destructuredDefaults(componentNode) {
  const defaults = new Map();
  const pattern = componentNode?.parameters?.[0]?.name;
  if (!pattern || !ts.isObjectBindingPattern(pattern)) return defaults;
  for (const element of pattern.elements) {
    if (!element.initializer || element.dotDotDotToken) continue;
    const literal = literalText(element.initializer);
    if (literal !== undefined) defaults.set((element.propertyName ?? element.name).getText(), literal);
  }
  return defaults;
}

function literalText(node) {
  if (ts.isStringLiteralLike(node)) return node.text;
  if (ts.isNumericLiteral(node)) return node.text;
  if (node.kind === ts.SyntaxKind.TrueKeyword) return "true";
  if (node.kind === ts.SyntaxKind.FalseKeyword) return "false";
  if (ts.isPrefixUnaryExpression(node) && node.operator === ts.SyntaxKind.MinusToken && ts.isNumericLiteral(node.operand)) return `-${node.operand.text}`;
  if (ts.isAsExpression(node) || ts.isParenthesizedExpression(node)) return literalText(node.expression);
  return undefined;
}

/** The function node whose first parameter is the props object. */
function componentFunction(declaration) {
  if (ts.isFunctionDeclaration(declaration) || ts.isFunctionExpression(declaration) || ts.isArrowFunction(declaration)) return declaration;
  const initializer = ts.isVariableDeclaration(declaration) ? declaration.initializer : undefined;
  if (!initializer) return undefined;
  const unwrap = (node) => {
    if (ts.isFunctionExpression(node) || ts.isArrowFunction(node)) return node;
    if (ts.isCallExpression(node)) {
      for (const argument of node.arguments) {
        const found = unwrap(argument);
        if (found) return found;
      }
    }
    if (ts.isParenthesizedExpression(node) || ts.isAsExpression(node)) return unwrap(node.expression);
    return undefined;
  };
  return unwrap(initializer);
}

// --- one version directory -------------------------------------------------

// A data foundation can have a story without a renderable export. Prove its
// values are literals or earlier constants. Unresolved and callable exports
// still need the compiler-backed component checks.
function exportsOnlyData(file) {
  if (!file || file.parseDiagnostics.length) return false;
  const constants = new Set();
  function data(node) {
    if (ts.isAsExpression(node)) return data(node.expression);
    if (ts.isIdentifier(node)) return constants.has(node.text);
    if (ts.isArrayLiteralExpression(node)) return node.elements.every(data);
    if (ts.isObjectLiteralExpression(node)) return node.properties.every((p) => ts.isPropertyAssignment(p) && data(p.initializer));
    return ts.isStringLiteral(node) || ts.isNumericLiteral(node);
  }
  for (const statement of file.statements) {
    if (ts.isTypeAliasDeclaration(statement)) continue;
    if (!ts.isVariableStatement(statement) || !(statement.declarationList.flags & ts.NodeFlags.Const) ||
        !statement.modifiers?.some((m) => m.kind === ts.SyntaxKind.ExportKeyword)) return false;
    for (const d of statement.declarationList.declarations) {
      if (!ts.isIdentifier(d.name) || !d.initializer || !data(d.initializer)) return false;
      constants.add(d.name.text);
    }
  }
  return constants.size > 0;
}

function surfaceOfVersion({ dir, asset, entry, assetKind, files }, checker, program, memo) {
  const base = { dir, asset };
  const candidates = [];
  for (const file of program.getSourceFiles()) {
    if (dirname(file.fileName) !== dir || basename(file.fileName).startsWith("story")) continue;
    for (const component of exportedComponents(checker, program, file)) candidates.push({ ...component, file });
  }
  const component = primaryComponent(candidates, asset, entry);
  if (!component && !candidates.length && assetKind === "foundation" && files.length === 1 && exportsOnlyData(program.getSourceFile(files[0]))) {
    return { ...base, status: "not-component", reason: "foundation exports only static data", fields: [], underived: [] };
  }
  if (!component && /^use[A-Z]/.test(asset)) {
    // A hook asset is not a component; its stories are specimens and it has no props to derive.
    return { ...base, status: "not-component", reason: "hook asset exports no component named for it", fields: [], underived: [] };
  }
  if (!component) {
    const names = candidates.map((candidate) => candidate.name);
    return { ...base, status: "underived", reason: names.length > 1 ? `no exported component is named for the asset (candidates: ${names.join(", ")})` : "no exported component found", fields: [], underived: [] };
  }
  if (!component.parameter) {
    return { ...base, status: "resolved", component: component.name, file: basename(component.file.fileName), fields: [], underived: [] };
  }
  const propsType = checker.getTypeOfSymbolAtLocation(component.parameter, component.location);
  if (propsType.flags & (ts.TypeFlags.Any | ts.TypeFlags.Unknown)) {
    return { ...base, status: "underived", component: component.name, file: basename(component.file.fileName), reason: "props type resolves to any or unknown", fields: [], underived: [] };
  }
  const { fields, underived } = ownProperties(checker, program, propsType, 0);
  const accepted = acceptedProps(checker, propsType);
  const componentNode = componentFunction(component.declaration);
  const usage = componentNode ? analyzeUsage(checker, program, componentNode, 0, memo) : new PropUsage();
  const defaults = destructuredDefaults(componentNode);
  for (const field of fields) {
    field.usage = [...usage.kindsOf(field.path)].sort();
    // The code's own default outranks a documented one: a `@default` tag can drift, the initializer cannot.
    if (defaults.has(field.path)) field.default = defaults.get(field.path);
    delete field.declaredIn;
  }
  fields.sort((left, right) => left.path.localeCompare(right.path));
  // Props typed as an open record (`Record<string, unknown>`) have no names to
  // derive: that is a surface the compiler could not read, not one with no props.
  if (accepted.open && fields.length === 0 && underived.length === 0) {
    underived.push({ path: "[key: string]", reason: "props are an open record, so which props exist cannot be derived" });
  }
  return { ...base, status: underived.length > 0 ? "partial" : "resolved", component: component.name, file: basename(component.file.fileName), fields, underived, ...accepted };
}

/** Derives the surface of each `{dir, asset}` version directory in one program. */
export async function deriveVersionSurfaces(versions, { libraryRoot = authoredRoot } = {}) {
  libraryRoot = resolve(libraryRoot);
  const planned = [];
  const missing = [];
  for (const version of versions) {
    const dir = resolve(version.dir);
    const asset = version.asset ?? basename(dirname(dirname(dir)));
    // A draft published or deleted while a long batch runs is not a failure.
    if (!existsSync(dir)) {
      missing.push({ dir, asset, status: "missing", reason: "version directory does not exist", fields: [], underived: [] });
      continue;
    }
    const manifest = await assetManifest(dir);
    planned.push({ dir, asset, entry: manifest?.entry, assetKind: manifest?.assetKind, files: await implementationFiles(dir) });
  }
  const rootNames = planned.flatMap((version) => version.files);
  const libraryResolutions = await resolveLibraryImports(rootNames, libraryRoot);
  const program = createProgram(rootNames, libraryResolutions);
  const checker = program.getTypeChecker();
  const memo = new Map();
  const surfaces = [];
  for (const version of planned) {
    const surface = surfaceOfVersion(version, checker, program, memo);
    const dependencies = await dependencyFiles(version.files, libraryResolutions);
    surfaces.push(dependencies.length > 0 ? { ...surface, dependencies } : surface);
  }
  return [...surfaces, ...missing];
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  const dirs = process.argv.flatMap((arg, index) => (arg === "--version-dir" ? [process.argv[index + 1]] : []));
  if (dirs.length === 0 || dirs.some((dir) => !dir)) {
    console.error("usage: derive-props.mjs --version-dir <dir> [--version-dir <dir> ...]");
    process.exit(2);
  }
  const libraryFlag = process.argv.indexOf("--library-root");
  const surfaces = await deriveVersionSurfaces(dirs.map((dir) => ({ dir })), libraryFlag >= 0 ? { libraryRoot: process.argv[libraryFlag + 1] } : {});
  process.stdout.write(`${JSON.stringify(surfaces)}\n`);
}
