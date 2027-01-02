import { readFileSync, readdirSync, statSync, existsSync } from "node:fs";
import { join, relative, extname } from "node:path";

const PLURAL_SUFFIX = /_(zero|one|two|few|many|other)$/;
const SOURCE_EXTS = new Set([".ts", ".tsx"]);
// Files we skip during the source-tree scan. The generated registry trivially
// "uses" every key (each leaf is the dotted path), so including it would
// always report zero orphans. The locale JSONs are themselves the catalog.
const SKIP_FILES = new Set([
  "strings.generated.ts",
]);
const SKIP_DIRS = new Set(["node_modules", "dist", "build", "coverage", ".vite"]);

const flattenKeys = (catalog, isSentinelKey, prefix = []) => {
  const out = [];
  for (const [key, value] of Object.entries(catalog)) {
    if (isSentinelKey(key)) continue;
    const path = [...prefix, key];
    if (typeof value === "string") {
      out.push(path.join("."));
    } else if (value && typeof value === "object" && !Array.isArray(value)) {
      out.push(...flattenKeys(value, isSentinelKey, path));
    }
  }
  return out;
};

const collectSourceFiles = (root) => {
  const out = [];
  const walk = (dir) => {
    let entries;
    try {
      entries = readdirSync(dir);
    } catch {
      return;
    }
    for (const entry of entries) {
      const full = join(dir, entry);
      let stat;
      try {
        stat = statSync(full);
      } catch {
        continue;
      }
      if (stat.isDirectory()) {
        if (SKIP_DIRS.has(entry)) continue;
        walk(full);
        continue;
      }
      if (SKIP_FILES.has(entry)) continue;
      if (SOURCE_EXTS.has(extname(entry))) out.push(full);
    }
  };
  walk(root);
  return out;
};

// Usage signals beyond literal keys. A UI may reach a key through the
// registry directly (`strings.feature.key`), through an alias
// (`const copy = strings.feature; t(copy.key)`, also across files when the
// alias is exported), or dynamically (`strings.feature[kind]`, `copy[kind]`).
// Dynamic indexing marks the indexed subtree used, and so does a subtree that
// escapes whole (passed to a function or stored), because its readers can no
// longer be followed. Identifiers are matched only in code: comments and
// literal text are blanked first, and imports, hook dependency lists and
// object keys do not count as uses.
const ID = "[A-Za-z_$][\\w$]*";
const ALIAS_RE = new RegExp(`(export\\s+)?(?:const|let)\\s+(${ID})\\s*=\\s*(${ID})((?:\\.${ID})*)\\s*(?:as const\\s*)?;`, "g");
const ACCESSOR_RE = /\bstrings((?:\.[A-Za-z_$][\w$]*)+)\s*(\[)?/g;
const escapeId = (name) => name.replace(/\$/g, "\\$");

// Source with comments and string/template text replaced by spaces (template
// `${…}` code is kept), so identifier scans never match prose or paths.
function codeOnly(src) {
  let out = "";
  let i = 0;
  const stack = [];
  while (i < src.length) {
    const c = src[i];
    const n = src[i + 1];
    const top = stack[stack.length - 1];
    if (top === "`") {
      if (c === "\\") { out += "  "; i += 2; continue; }
      if (c === "`") { stack.pop(); out += c; i++; continue; }
      if (c === "$" && n === "{") { stack.push("${"); out += "${"; i += 2; continue; }
      out += c === "\n" ? c : " ";
      i++;
      continue;
    }
    if (c === "/" && n === "/") {
      while (i < src.length && src[i] !== "\n") { out += " "; i++; }
      continue;
    }
    if (c === "/" && n === "*") {
      const end = src.indexOf("*/", i + 2);
      const stop = end < 0 ? src.length : end + 2;
      out += src.slice(i, stop).replace(/[^\n]/g, " ");
      i = stop;
      continue;
    }
    if (c === "'" || c === '"') {
      let j = i + 1;
      while (j < src.length && src[j] !== c && src[j] !== "\n") j += src[j] === "\\" ? 2 : 1;
      out += c + " ".repeat(Math.max(0, j - i - 1)) + (j < src.length ? c : "");
      i = j + 1;
      continue;
    }
    if (c === "`") stack.push("`");
    else if (c === "{") stack.push("{");
    else if (c === "}") stack.pop();
    out += c;
    i++;
  }
  return out;
}

// Returns the base keys and subtrees the sources reach. `bases` is the set of
// catalog keys without plural suffixes; `sources` are [path, text] pairs.
function collectUsage(sources, bases) {
  const used = new Set();
  const subtrees = new Set();
  const prefixes = new Set();
  for (const base of bases) {
    const parts = base.split(".");
    for (let i = 1; i < parts.length; i++) prefixes.add(parts.slice(0, i).join("."));
  }
  const mark = (path, indexed) => {
    if (indexed && (bases.has(path) || prefixes.has(path))) subtrees.add(path);
    else if (bases.has(path)) used.add(path);
    else if (prefixes.has(path)) subtrees.add(path);
  };
  const files = sources.map(([file, text]) => ({ file, text, code: codeOnly(text), aliases: new Map() }));
  const exported = new Map();
  const add = (map, name, path) => map.set(name, new Set([...(map.get(name) ?? []), path]));
  // Aliases of aliases resolve over a few passes.
  for (let pass = 0; pass < 3; pass++) {
    for (const entry of files) {
      for (const [, isExported, name, head, rest] of entry.code.matchAll(ALIAS_RE)) {
        const heads = head === "strings" ? [""] : [...(entry.aliases.get(head) ?? exported.get(head) ?? [])];
        for (const root of heads) {
          const path = head === "strings" ? rest.slice(1) : root + rest;
          if (!prefixes.has(path)) continue;
          add(entry.aliases, name, path);
          if (isExported) add(exported, name, path);
        }
      }
    }
  }
  for (const entry of files) {
    const names = new Map(exported);
    for (const [name, paths] of entry.aliases) for (const path of paths) add(names, name, path);
    const code = entry.code
      .replace(ALIAS_RE, (all, _exported, name) => (names.has(name) ? " ".repeat(all.length) : all))
      .replace(/,\s*\[[^[\]]*\]\s*\)/g, (all) => " ".repeat(all.length))
      .replace(/^\s*(?:import|export)\s[^;]*?\bfrom\s*["'][^"']*["'];?/gm, (all) => all.replace(/[^\n]/g, " "));
    // A literal accessor anywhere (even in a comment or string) names its key,
    // as it always has; only code can mark a whole subtree.
    for (const match of entry.text.matchAll(ACCESSOR_RE)) if (bases.has(match[1].slice(1))) used.add(match[1].slice(1));
    for (const match of code.matchAll(ACCESSOR_RE)) mark(match[1].slice(1), match[2]);
    for (const [name, paths] of names) {
      const use = new RegExp(`(?<![\\w$.])${escapeId(name)}(?![\\w$])((?:\\.${ID})*)\\s*(\\[)?`, "g");
      for (const match of code.matchAll(use)) {
        const [, rest, indexed] = match;
        if (!rest && !indexed && /^\s*(=(?!=)|:)/.test(code.slice(match.index + match[0].length))) continue;
        for (const path of paths) {
          if (!rest && !indexed) subtrees.add(path);
          else mark(path + rest, indexed);
        }
      }
    }
  }
  return { used, subtrees };
}

// Match every quoted dotted-string literal (single or double quotes) that
// looks like an i18next key (`"feature.key"`, `"a.b.c"`). The string must
// contain at least one `.` so we don't match every plain identifier string.
const DOTTED_RE = /["']([A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)+)["']/g;

// RCL calls translate outside src/. Follow only the component exports used
// by this UI, reading their published string declarations without executing JS.
function collectLibraryKeys(srcDir, imports, used) {
  const root = join(srcDir, "../node_modules/@vrooli/react-component-library");
  const manifest = join(root, "package.json");
  if (!existsSync(manifest)) return;
  const { exports } = JSON.parse(readFileSync(manifest, "utf8"));
  for (const name of imports) {
    const entry = exports?.["./" + name]?.import;
    if (!entry?.startsWith("./dist/exports/")) continue;
    const file = join(root, entry);
    if (!existsSync(file)) continue;
    const target = readFileSync(file, "utf8").match(
      /export \* from ["'](?:\.\.\/)+(components\/[\w-]+\/versions\/[\w.-]+\/[\w-]+)\.js["']/,
    );
    if (!target) continue;
    const declarations = join(root, "dist", target[1] + ".strings.js");
    if (!existsSync(declarations)) continue;
    for (const match of readFileSync(declarations, "utf8").matchAll(/["']([\w.-]+)["']\s*:/g)) {
      used.add(match[1].replace(PLURAL_SUFFIX, ""));
    }
  }
}

const computeOrphans = (CATALOG_PATH, SRC_DIR, isSentinelKey) => {
  if (!existsSync(CATALOG_PATH)) {
    return { orphans: [], catalogMissing: true };
  }
  const catalog = JSON.parse(readFileSync(CATALOG_PATH, "utf-8"));
  const allKeys = flattenKeys(catalog, isSentinelKey);
  // Strip plural suffix to a base key — usage is reported iff the base form
  // is referenced anywhere. i18next resolves variants from the base call.
  const basesNeeded = new Set(allKeys.map((k) => k.replace(PLURAL_SUFFIX, "")));

  // Collect usage over the whole source tree in one pass: Set lookups keep
  // this O(files+keys) and free of prefix false positives
  // (`strings.health.title` does not use `strings.health.titleBig`).
  const sourceFiles = collectSourceFiles(SRC_DIR);
  const usedDotted = new Set();
  const imports = new Set();
  const sources = [];
  let hasProvider = false;
  for (const file of sourceFiles) {
    const src = readFileSync(file, "utf-8");
    sources.push([file, src]);
    hasProvider ||= /<LibraryStringsProvider\b/.test(src);
    for (const match of src.matchAll(/\bfrom\s*["']@vrooli\/react-component-library\/([\w-]+(?:\/\d+)?)["']/g)) {
      imports.add(match[1]);
    }
    for (const match of src.matchAll(DOTTED_RE)) {
      usedDotted.add(match[1]);
    }
  }
  const { used: usedAccessors, subtrees } = collectUsage(sources, basesNeeded);
  const inSubtree = (base) => {
    for (let path = base; path; path = path.slice(0, Math.max(0, path.lastIndexOf(".")))) {
      if (subtrees.has(path)) return true;
    }
    return false;
  };

  if (hasProvider) collectLibraryKeys(SRC_DIR, imports, usedDotted);

  const orphans = [];
  for (const base of basesNeeded) {
    // Two usage signals:
    //   1. Dotted literal — covers `t("feature.key")`, `getByText("feature.key")`,
    //      and the registry-emitted literal at `strings.feature.key`'s leaf
    //      (the registry produces strings, so any consumer of `strings.x.y`
    //      either reads it as a string or accesses it via the accessor form).
    //   2. Code reach — `strings.feature.key`, an alias of a registry
    //      subtree, or a subtree indexed dynamically or passed whole
    //      (see collectUsage).
    if (usedDotted.has(base)) continue;
    if (usedAccessors.has(base)) continue;
    if (inSubtree(base)) continue;
    orphans.push(base);
  }
  return { orphans, catalogMissing: false };
};

export default function noUnusedKeys(UI_ROOT, CATALOG_PATH, TARGET_PATH, isSentinelKey) {
  return {
    meta: {
      type: "problem",
      docs: {
        description:
          "Catalog keys in en.json must be referenced from at least one src/ file. Prevents accumulating dead translations.",
      },
      schema: [],
      messages: {
        orphan:
          "Catalog key '{{key}}' has no callsite in src/. Either reference it (via `t(strings.{{key}})`) or remove it from src/i18n/locales/en.json.",
        catalogMissing:
          "Could not read catalog at {{path}} — the no-unused-keys audit cannot run.",
      },
    },
    create(context) {
      const filename = context.filename;
      if (filename !== TARGET_PATH) {
        return {};
      }

      return {
        Program(node) {
          const result = computeOrphans(CATALOG_PATH, join(UI_ROOT, "src"), isSentinelKey);
          if (result.catalogMissing) {
            context.report({
              node,
              messageId: "catalogMissing",
              data: { path: relative(UI_ROOT, CATALOG_PATH) },
            });
            return;
          }
          for (const orphan of result.orphans) {
            context.report({
              node,
              messageId: "orphan",
              data: { key: orphan },
            });
          }
        },
      };
    },
  };
}
