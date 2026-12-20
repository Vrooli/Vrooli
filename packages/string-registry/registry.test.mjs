import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { createRegistry, isSentinelKey } from "./index.mjs";

function fixture(t, key) {
  const root = mkdtempSync(join(tmpdir(), "ui registry "));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const registry = createRegistry(pathToFileURL(join(root, "scripts/gen-strings.mjs")));
  mkdirSync(join(root, "src/i18n/locales"), { recursive: true });
  mkdirSync(join(root, "src/consts"));
  writeFileSync(registry.SOURCE_PATH, JSON.stringify({ page: { [key]: "Title", _note: "skip" } }));
  registry.writeIfChanged();
  const edit = text => writeFileSync(join(root, "src/App.tsx"), text);
  const lint = (filename = registry.TARGET_PATH) => {
    const reports = [];
    for (const rule of Object.values(registry.plugin.rules)) {
      rule.create({ filename, report: r => reports.push(r) }).Program?.({});
    }
    return reports;
  };
  return { ...registry, edit, lint };
}

test("rechecks edits without cross-project or nested registry diagnostics", t => {
  const a = fixture(t, "first");
  const b = fixture(t, "second");
  assert.equal(a.lint()[0].data.key, "page.first");
  a.edit("t(strings.page.first)");
  assert.deepEqual(a.lint(), []);
  assert.equal(b.lint()[0].data.key, "page.second");
  assert.deepEqual(b.lint(a.TARGET_PATH), []);
  a.edit("");
  assert.equal(a.lint()[0].data.key, "page.first");
});

test("checks current catalog, plural base, sentinel exclusion and byte-stable regeneration", t => {
  const a = fixture(t, "items_one");
  assert.match(a.generateContents(), /\nexport const strings = [\s\S]*\nexport type Strings = typeof strings;\n$/);
  a.edit('t("page.items")');
  assert.deepEqual(a.lint(), []);
  assert.equal(a.writeIfChanged(), false);
  writeFileSync(a.SOURCE_PATH, '{"page":{"items_other":"items"}}');
  assert.equal(a.lint()[0].messageId, "stale");
  assert.equal(a.writeIfChanged(), true);
  assert.deepEqual(a.lint(), []);
});

test("RCL translations count only with an imported component and provider", t => {
  const a = fixture(t, "heading");
  const root = join(a.SOURCE_PATH, "../../../..", "node_modules/@vrooli/react-component-library");
  mkdirSync(join(root, "dist/exports/AppShell"), { recursive: true });
  mkdirSync(join(root, "dist/components/AppShell/versions/2.1.0"), { recursive: true });
  writeFileSync(join(root, "package.json"), JSON.stringify({
    exports: { "./AppShell/2": { import: "./dist/exports/AppShell/2.js" } },
  }));
  writeFileSync(join(root, "dist/exports/AppShell/2.js"),
    'export * from "../../components/AppShell/versions/2.1.0/AppShell.js";');
  writeFileSync(join(root, "dist/components/AppShell/versions/2.1.0/AppShell.strings.js"),
    'export const AppShellStrings = defineStrings("react-component-library:AppShell", {"page.heading":"Hello"});');
  const component = 'import { AppShell } from "@vrooli/react-component-library/AppShell/2";';
  const provider = '<LibraryStringsProvider translate={translate}><AppShell /></LibraryStringsProvider>';
  a.edit(component);
  assert.equal(a.lint().length, 1);
  a.edit(component + provider);
  assert.deepEqual(a.lint(), []);
  a.edit(provider);
  assert.equal(a.lint().length, 1);
});

test("sentinels at every depth are excluded from generation and lint", t => {
  for (const key of ["_comment", "_meta", "_"]) assert.equal(isSentinelKey(key), true);
  for (const key of ["title", "app", "refreshCount_one", "a_b"]) assert.equal(isSentinelKey(key), false);
  const registry = fixture(t, "title");
  writeFileSync(registry.SOURCE_PATH, JSON.stringify({
    _comment: "hidden",
    app: { _meta: { private: "hidden" }, title: "Title" },
    health: { refreshCount: "many", refreshCount_one: "once" },
  }));
  const output = registry.generateContents();
  assert.doesNotMatch(output, /_comment|_meta|private/);
  for (const key of ["app.title", "health.refreshCount", "health.refreshCount_one"]) {
    assert.ok(output.includes(JSON.stringify(key)));
  }
  registry.edit("t(strings.app.title); t(strings.health.refreshCount)");
  registry.writeIfChanged();
  assert.deepEqual(registry.lint(), []);
});

test("aliases, dynamic indexing and escaping subtrees count as uses; prose does not", t => {
  const registry = fixture(t, "title");
  writeFileSync(registry.SOURCE_PATH, JSON.stringify({
    page: { title: "Title", hint: "Hint", unused: "Unused" },
    kinds: { a: "A", b: "B" },
    nav: { home: "Home" },
    shared: { label: "Label" },
  }));
  registry.writeIfChanged();
  const orphans = () => registry.lint().map(report => report.data.key).sort();
  const page = "const copy = strings.page;\nt(copy.title); t(copy.hint);\n";
  registry.edit(page);
  assert.deepEqual(orphans(), ["kinds.a", "kinds.b", "nav.home", "page.unused", "shared.label"]);
  registry.edit(page + "t(strings.kinds[kind]);\nrender(strings.nav);\n");
  assert.deepEqual(orphans(), ["page.unused", "shared.label"]);
  // Prose and imports never mark a subtree; an exported alias is followed into importers.
  registry.edit(page + '// see strings.kinds\nconst note = "copy[kind] kinds";\nexport const shared = strings.shared;\n');
  writeFileSync(join(registry.SOURCE_PATH, "../../Other.tsx"), 'import { shared } from "./App";\nt(shared.label);\nconst deps = useMemo(f, [copy]);\n');
  assert.deepEqual(orphans(), ["kinds.a", "kinds.b", "nav.home", "page.unused"]);
});
