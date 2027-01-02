import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { test } from "node:test";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { tmpdir } from "node:os";
import { authoredRoot } from "./catalog-source.mjs";
import { ownsExport, projectExports, resolveCatalogExports } from "./export-resolution.mjs";
import { findBrokenVersionImports } from "./version-import-scan.mjs";

const scriptsRoot = dirname(fileURLToPath(import.meta.url));

async function withScannerRepoFixture(writeFixture) {
  const root = mkdtempSync(join(tmpdir(), "rcl-export-scan-"));
  try {
    writeFixture(root);
    return await findBrokenVersionImports(new Set(), root);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

test("sync-exports check rejects no live imports and reports the inverse count", () => {
  const output = execFileSync(process.execPath, [join(scriptsRoot, "sync-exports.mjs"), "--check"], {
    encoding: "utf8",
  });
  const report = JSON.parse(output.trim().split("\n").at(-1));
  assert.equal(report.checked, true);
  assert.equal(report.brokenVersionImports, 0);
  assert.equal(report.versionedExports > 0, true);
});

test("package exports are exactly the root entry plus every current catalog resolution", async () => {
  const packageJSON = JSON.parse(readFileSync(join(scriptsRoot, "..", "package.json"), "utf8"));
  const { assets, resolutions } = await resolveCatalogExports({ libraryRoot: authoredRoot, manifestRoot: authoredRoot });
  assert.deepEqual(
    Object.keys(packageJSON.exports).sort(),
    [".", ...Object.keys(resolutions)].sort(),
    "package.json exports drifted from the catalog; run sync-exports",
  );
  for (const asset of assets) {
    const [major] = asset.latest.split(".");
    assert.ok(packageJSON.exports[`./${asset.name}`], `${asset.name} has no bare export`);
    assert.ok(packageJSON.exports[`./${asset.name}/${asset.latest}`], `${asset.name} latest ${asset.latest} has no exact export`);
    assert.equal(resolutions[`./${asset.name}`].version, asset.latest);
    assert.equal(Boolean(packageJSON.exports[`./${asset.name}/${major}/${asset.latest}`]), false, "an exact release is never nested under its major");
  }
});

test("evicted releases are never advertised as package exports", async () => {
  const packageJSON = JSON.parse(readFileSync(join(scriptsRoot, "..", "package.json"), "utf8"));
  const retired = [];
  for (const kind of readdirSync(authoredRoot, { withFileTypes: true })) {
    if (!kind.isDirectory() || kind.name === ".retired") continue;
    for (const asset of readdirSync(join(authoredRoot, kind.name), { withFileTypes: true })) {
      const manifestPath = join(authoredRoot, kind.name, asset.name, "component.json");
      if (!asset.isDirectory() || !existsSync(manifestPath)) continue;
      const manifest = JSON.parse(readFileSync(manifestPath, "utf8"));
      for (const version of manifest.evictedVersions ?? []) retired.push(`./${asset.name}/${version}`);
    }
  }
  for (const subpath of retired) {
    assert.equal(subpath in packageJSON.exports, false, `${subpath} is evicted but still exported`);
  }
});

test("retained scenario and template documentation is excluded from import scanning", async () => {
  const broken = await withScannerRepoFixture((root) => {
    for (const projectRoot of [join(root, "scenarios", "demo"), join(root, "templates", "demo")]) {
      const snapshot = join(projectRoot, "docs", "internal", "goal", "evidence", "baseline-original", "bytes", "source.tsx");
      mkdirSync(dirname(snapshot), { recursive: true });
      writeFileSync(snapshot, 'import { Missing } from "@vrooli/react-component-library/DefinitelyMissingForScannerTest/9.9.9";\n');
    }
  });

  assert.deepEqual(broken, []);
});

test("active source imports remain checked below nested docs directories", async () => {
  const broken = await withScannerRepoFixture((root) => {
    for (const projectRoot of [join(root, "scenarios", "demo"), join(root, "templates", "demo")]) {
      const activeSource = join(projectRoot, "ui", "src", "docs", "BrokenConsumer.tsx");
      mkdirSync(dirname(activeSource), { recursive: true });
      writeFileSync(activeSource, 'import { Missing } from "@vrooli/react-component-library/DefinitelyMissingForScannerTest/9.9.9";\n');
    }
  });

  assert.equal(broken.length, 2);
  assert.deepEqual(broken.map((entry) => entry.file).sort(), [
    join("scenarios", "demo", "ui", "src", "docs", "BrokenConsumer.tsx"),
    join("templates", "demo", "ui", "src", "docs", "BrokenConsumer.tsx"),
  ]);
  assert.ok(broken.every((entry) => entry.specifier === "@vrooli/react-component-library/DefinitelyMissingForScannerTest/9.9.9"));
  assert.ok(broken.every((entry) => entry.key === "./DefinitelyMissingForScannerTest/9.9.9"));
});

test("a file deleted between listing and reading is skipped, not a scan failure", async () => {
  // Dev servers create and delete transient files (vite.config.ts.timestamp-*.mjs)
  // while the scan runs. A dangling link reproduces "listed, then gone" exactly.
  const broken = await withScannerRepoFixture((root) => {
    const ui = join(root, "scenarios", "demo", "ui");
    mkdirSync(ui, { recursive: true });
    symlinkSync(join(ui, "already-deleted.mjs"), join(ui, "vite.config.ts.timestamp-1-abc.mjs"));
    writeFileSync(join(ui, "BrokenConsumer.tsx"), 'import { Missing } from "@vrooli/react-component-library/DefinitelyMissingForScannerTest/9.9.9";\n');
  });

  assert.deepEqual(broken.map((entry) => entry.file), [join("scenarios", "demo", "ui", "BrokenConsumer.tsx")]);
});

test("every advertised subpath has a declaration in the built artifact", () => {
  const packageRoot = join(scriptsRoot, "..");
  const packageJSON = JSON.parse(readFileSync(join(packageRoot, "package.json"), "utf8"));
  for (const [subpath, target] of Object.entries(packageJSON.exports)) {
    if (subpath === ".") continue;
    assert.equal(
      existsSync(join(packageRoot, target.types)),
      true,
      `${subpath} advertises a missing declaration ${target.types}`,
    );
  }
});

function fixture(manifest, versions) {
  const root = mkdtempSync(join(tmpdir(), "rcl-export-resolution-"));
  const asset = join(root, "components", "Panel");
  mkdirSync(asset, { recursive: true });
  writeFileSync(join(asset, "component.json"), `${JSON.stringify({
    libraryId: "react-component-library:Panel",
    displayName: "Panel",
    draft: "",
    deprecatedVersions: [],
    ...manifest,
  }, null, 2)}\n`);
  for (const version of versions) {
    const versionRoot = join(asset, "versions", version);
    mkdirSync(versionRoot, { recursive: true });
    writeFileSync(join(versionRoot, "Panel.tsx"), `export const Panel = () => null;\n`);
  }
  return root;
}

test("deprecated highest directory does not control bare resolution", async () => {
  const root = fixture({ latest: "1.0.0", deprecatedVersions: ["1.1.0"], latestRationale: "1.1.0 is withdrawn" }, ["1.0.0", "1.1.0"]);
  try {
    const { resolutions } = await resolveCatalogExports({ libraryRoot: root });
    assert.equal(resolutions["./Panel"].version, "1.0.0");
    assert.equal(resolutions["./Panel/1"].version, "1.0.0");
    assert.equal(resolutions["./Panel/1.1.0"].version, "1.1.0", "exact reproduction aliases remain available");
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("incomplete evicted retirement mirrors are ignored during export resolution", async () => {
  const root = fixture(
    { latest: "2.0.0", deprecatedVersions: ["1.0.0"], evictedVersions: ["1.0.0"] },
    ["1.0.0", "2.0.0"],
  );
  try {
    rmSync(join(root, "components", "Panel", "versions", "1.0.0", "Panel.tsx"));
    writeFileSync(join(root, "components", "Panel", "versions", "1.0.0", "retired-source.ts"), "export {};\n");
    const { resolutions } = await resolveCatalogExports({ libraryRoot: root });
    assert.equal(resolutions["./Panel/1.0.0"], undefined);
    assert.equal(resolutions["./Panel/1/1.0.0"], undefined);
    assert.equal(resolutions["./Panel"].version, "2.0.0");
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("complete evicted source is durable history, not a package export", async () => {
  const root = fixture(
    { latest: "2.0.0", deprecatedVersions: ["1.0.0"], evictedVersions: ["1.0.0"] },
    ["1.0.0", "2.0.0"],
  );
  try {
    const { resolutions } = await resolveCatalogExports({ libraryRoot: root });
    assert.equal(resolutions["./Panel/1.0.0"], undefined);
    assert.equal(resolutions["./Panel/1"], undefined);
    assert.equal(resolutions["./Panel"].version, "2.0.0");
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("two supported majors emit an alias for each major", async () => {
  const root = fixture({ latest: "2.1.0" }, ["1.4.0", "2.0.0", "2.1.0"]);
  try {
    const { resolutions } = await resolveCatalogExports({ libraryRoot: root });
    assert.equal(resolutions["./Panel/1"].version, "1.4.0");
    assert.equal(resolutions["./Panel/2"].version, "2.1.0");
    assert.equal(resolutions["./Panel"].version, "2.1.0");
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("a manifest naming a missing latest version fails resolution", async () => {
  const root = fixture({ latest: "2.0.0" }, ["1.0.0"]);
  try {
    await assert.rejects(
      resolveCatalogExports({ libraryRoot: root }),
      /latest "2\.0\.0" does not name a released version on disk/,
    );
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("an asset that exists only as its first draft exports nothing and does not fail resolution", async () => {
  const root = fixture({ latest: "", draft: "1.0.0-draft.1" }, ["1.0.0-draft.1"]);
  try {
    const resolved = await resolveCatalogExports({ libraryRoot: root });
    assert.equal(Object.keys(resolved.resolutions).some((key) => key.startsWith("./Panel")), false);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("an empty latest without a first draft still fails resolution", async () => {
  const root = fixture({ latest: "" }, ["1.0.0"]);
  try {
    await assert.rejects(resolveCatalogExports({ libraryRoot: root }), /latest "" does not name a released version on disk/);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("a legacy single-module release remains resolvable when its filename predates the asset name", async () => {
  const root = mkdtempSync(join(tmpdir(), "rcl-legacy-entry-"));
  const asset = join(root, "components", "AmbientDisplayShell");
  mkdirSync(join(asset, "versions", "0.1.1"), { recursive: true });
  writeFileSync(join(asset, "component.json"), JSON.stringify({
    libraryId: "react-component-library:AmbientDisplayShell",
    latest: "0.1.1",
    deprecatedVersions: [],
    evictedVersions: [],
  }));
  writeFileSync(join(asset, "versions", "0.1.1", "AmbientShell.tsx"), "export const AmbientShell = () => null;\n");
  try {
    const { resolutions } = await resolveCatalogExports({ libraryRoot: root });
    assert.equal(resolutions["./AmbientDisplayShell/0.1.1"].stem, "AmbientShell");
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("explicit major retirement removes alias but preserves exact releases", async () => {
  const root = fixture({ latest: "2.0.0", retiredMajorAliases: ["1"] }, ["1.0.0", "2.0.0"]);
  try {
    const { resolutions } = await resolveCatalogExports({ libraryRoot: root });
    assert.equal(resolutions["./Panel/1"], undefined);
    assert.equal(resolutions["./Panel/1.0.0"].version, "1.0.0");
    assert.equal(resolutions["./Panel/2"].version, "2.0.0");
    assert.equal(resolutions["./Panel"].version, "2.0.0");
  } finally { rmSync(root, { recursive: true, force: true }); }
});

test("major retirement rejects current major and malformed declarations", async () => {
  for (const retiredMajorAliases of [["2"], [1], ["01"], "1"]) {
    const root = fixture({ latest: "2.0.0", retiredMajorAliases }, ["1.0.0", "2.0.0"]);
    try { await assert.rejects(resolveCatalogExports({ libraryRoot: root }), /retiredMajorAliases/); }
    finally { rmSync(root, { recursive: true, force: true }); }
  }
});

test("whole-asset retirement archives never become public exports", async () => {
  const root = mkdtempSync(join(tmpdir(), "rcl-retired-exports-"));
  try {
    const archive = join(root, ".retired", "asset-opaque-id");
    mkdirSync(archive, { recursive: true });
    writeFileSync(join(archive, "component.json"), JSON.stringify({ libraryId: "library:Old", latest: "1.0.0" }));
    const result = await resolveCatalogExports({ libraryRoot: root });
    assert.equal(result.assets.length, 0);
    assert.deepEqual(result.resolutions, {});
  } finally { rmSync(root, { recursive: true, force: true }); }
});

const entry = (name) => ({ types: `./dist/exports/${name}.d.ts`, import: `./dist/exports/${name}.js` });

test("a scoped projection rewrites only the named assets' entries and equals the whole one over a current map", () => {
  const resolutions = { "./Badge": {}, "./Badge/1.0.1": {}, "./Panel": {}, "./Panel/1.0.0": {} };
  const whole = projectExports({}, resolutions);
  assert.deepEqual(Object.keys(whole), [".", "./Badge", "./Badge/1.0.1", "./Panel", "./Panel/1.0.0"]);

  // Panel's entry is missing from the current map; a Badge-scoped projection must
  // neither invent it nor touch the rest.
  const current = { ...whole };
  delete current["./Panel/1.0.0"];
  delete current["./Badge/1.0.1"];
  const scoped = projectExports(current, { "./Badge": {}, "./Badge/1.0.1": {} }, ["Badge"]);
  assert.ok(scoped["./Badge/1.0.1"], "the scoped asset's new entry is derived");
  assert.equal(scoped["./Panel/1.0.0"], undefined, "another asset's missing entry is not this asset's to repair");
  assert.deepEqual(scoped["./Panel"], entry("Panel"));

  // Scoped over an otherwise current map is the whole derivation.
  assert.deepEqual(projectExports(whole, { "./Badge": {}, "./Badge/1.0.1": {} }, ["Badge"]), whole);
});

test("an export belongs to an asset by its first path segment, never by a name prefix", () => {
  assert.equal(ownsExport("./Badge", ["Badge"]), true);
  assert.equal(ownsExport("./Badge/1.0.1", ["Badge"]), true);
  assert.equal(ownsExport("./Badge/1/1.0.1", ["Badge"]), true);
  assert.equal(ownsExport("./BadgeGroup", ["Badge"]), false);
  assert.equal(ownsExport("./BadgeGroup/1.0.0", ["Badge"]), false);
});
