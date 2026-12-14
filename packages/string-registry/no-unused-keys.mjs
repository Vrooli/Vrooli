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

// Match every `strings.feature.key` accessor (and deeper) in source files.
// The captured group is the dotted path *after* the `strings.` prefix.
// Identifier rules: first char `[A-Za-z_$]`, subsequent `[\w$]`. Dots
// separate segments. This is intentionally tight — segments cannot start
// with a digit, so we don't match `strings.123` or other syntactic noise.
const ACCESSOR_RE = /\bstrings\.([A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)*)/g;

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

  // Extract every `strings.X.Y...` accessor and every quoted dotted-string
  // literal from the source tree into Sets. Then `Set.has(base)` answers
  // "is this key referenced?" exactly — no false positives from prefix
  // overlaps (`strings.health.title` would NOT match `strings.health.titleBig`)
  // and no false negatives. O(files+keys) instead of O(files×keys).
  const sourceFiles = collectSourceFiles(SRC_DIR);
  const usedAccessors = new Set();
  const usedDotted = new Set();
  const imports = new Set();
  let hasProvider = false;
  for (const file of sourceFiles) {
    const src = readFileSync(file, "utf-8");
    hasProvider ||= /<LibraryStringsProvider\b/.test(src);
    for (const match of src.matchAll(/\bfrom\s*["']@vrooli\/react-component-library\/([\w-]+(?:\/\d+)?)["']/g)) {
      imports.add(match[1]);
    }
    for (const match of src.matchAll(ACCESSOR_RE)) {
      usedAccessors.add(match[1]);
    }
    for (const match of src.matchAll(DOTTED_RE)) {
      usedDotted.add(match[1]);
    }
  }

  if (hasProvider) collectLibraryKeys(SRC_DIR, imports, usedDotted);

  const orphans = [];
  for (const base of basesNeeded) {
    // Two usage signals:
    //   1. Dotted literal — covers `t("feature.key")`, `getByText("feature.key")`,
    //      and the registry-emitted literal at `strings.feature.key`'s leaf
    //      (the registry produces strings, so any consumer of `strings.x.y`
    //      either reads it as a string or accesses it via the accessor form).
    //   2. Accessor walk — `strings.feature.key` import-time reference, also
    //      covers test files that import `strings` under any alias since the
    //      regex anchors on the literal `strings.` token.
    if (usedDotted.has(base)) continue;
    if (usedAccessors.has(base)) continue;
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
