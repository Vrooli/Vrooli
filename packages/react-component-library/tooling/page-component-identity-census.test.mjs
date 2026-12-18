import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { tmpdir } from "node:os";
import test from "node:test";
import { inspectPageComponentCensus } from "./page-component-identity-census.mjs";

const scenarioPrefix = ["scen", "arios"].join("");

function write(root, path, content) {
  const absolute = join(root, path);
  mkdirSync(absolute.slice(0, absolute.lastIndexOf("/")), { recursive: true });
  writeFileSync(absolute, content);
  return absolute;
}

function entry(root, path) {
  const content = readFileSync(join(root, path));
  return { rel: path, size: content.byteLength, sha256: createHash("sha256").update(content).digest("hex") };
}

test("reproduces an explicit routed page census with aggregate fallback states", async () => {
  const root = mkdtempSync(join(tmpdir(), "rcl-page-census-"));
  try {
    const page = `${scenarioPrefix}/demo/ui/src/pages/Home.tsx`;
    const artifact = "packages/react-component-library/dist/components/Panel/versions/1.0.0/Panel.js";
    const pageSource = `import { Panel } from "@vrooli/react-component-library/Panel/1";\nexport function Home() { return <Panel />; }\n`;
    write(root, page, pageSource);
    write(root, `${scenarioPrefix}/react-component-library/library/components/Panel/component.json`, JSON.stringify({ libraryId: "react-component-library:Panel", latest: "1.0.0", deprecatedVersions: [], evictedVersions: [] }));
    write(root, `${scenarioPrefix}/react-component-library/library/components/Panel/versions/1.0.0/Panel.tsx`, 'export const Panel = () => <aside data-rcl-panel="" />;\n');
    write(root, artifact, "export const Panel = () => null;\n");
    write(root, `${scenarioPrefix}/demo/ui/dist/assets/app.js`, "data-rcl-panel\n");
    write(root, `${scenarioPrefix}/demo/ui/dist/index.html.freshness.json`, JSON.stringify({ files: [entry(root, page), entry(root, artifact)] }));
    const census = await inspectPageComponentCensus({
      repoRoot: root,
      libraryRoot: `${scenarioPrefix}/react-component-library/library`,
      pages: [
        { source: page, buildManifest: `${scenarioPrefix}/demo/ui/dist/index.html.freshness.json`, kind: "dashboard", route: "/" },
        { source: page, buildManifest: `${scenarioPrefix}/demo/ui/no-build.json`, kind: "detail", route: "/item/:id" },
      ],
    });
    assert.equal(census.totals.known, 1);
    assert.equal(census.totals.unknown, 1);
    assert.deepEqual(census.byKind.dashboard.states, { known: 1, partial: 0, stale: 0, unknown: 0 });
    assert.deepEqual(census.byKind.detail.states, { known: 0, partial: 0, stale: 0, unknown: 1 });
    assert.deepEqual(census.byKind.dashboard.fallbackLadder, [
      { level: "linked-source-map", unit: "components", count: 0 },
      { level: "linked-emitted-marker", unit: "components", count: 1 },
      { level: "source-build-only", unit: "components", count: 0 },
      { level: "stale-input", unit: "pages", count: 0 },
      { level: "unknown", unit: "pages", count: 0 },
    ]);
    assert.deepEqual(census.byKind.detail.fallbackLadder[4], { level: "unknown", unit: "pages", count: 1 });
    assert.equal(census.fallbackLadder[0].level, "linked-source-map");
    assert.equal(census.pages[0].components[0].assetId, "react-component-library:Panel");
    assert.equal(census.pages[1].page.state, "unknown");
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});
