import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { tmpdir } from "node:os";
import test from "node:test";
import { inspectPageComponentIdentity } from "./page-component-identity.mjs";

const scenarioPrefix = ["scen", "arios"].join("");

function write(root, path, content) {
  const absolute = join(root, path);
  mkdirSync(absolute.slice(0, absolute.lastIndexOf("/")), { recursive: true });
  writeFileSync(absolute, content);
  return absolute;
}

function entry(root, path) {
  const absolute = join(root, path);
  const content = requireFile(absolute);
  return { rel: path, size: Buffer.byteLength(content), sha256: createHash("sha256").update(content).digest("hex") };
}

function requireFile(path) {
  return readFileSync(path, "utf8");
}

test("resolves a page JSX component to the exact build-recorded RCL asset", async () => {
  const root = mkdtempSync(join(tmpdir(), "rcl-page-identity-"));
  const libraryRoot = join(root, scenarioPrefix, "react-component-library/library");
  try {
    const pagePath = `${scenarioPrefix}/demo/ui/src/pages/DashboardPage.tsx`;
    const assetSource = 'export function PageHeader() { return <header data-rcl-page-header="" />; }\n';
    const artifactPath = "packages/react-component-library/dist/components/PageHeader/versions/2.1.0/PageHeader.js";
    write(root, pagePath, `import { PageHeader as Header } from "@vrooli/react-component-library/PageHeader/2";\nexport function DashboardPage() { return <Header title="Home" />; }\n`);
    write(root, `${scenarioPrefix}/react-component-library/library/components/PageHeader/component.json`, JSON.stringify({ libraryId: "react-component-library:PageHeader", latest: "2.1.0", deprecatedVersions: [], evictedVersions: [] }));
    write(root, `${scenarioPrefix}/react-component-library/library/components/PageHeader/versions/2.1.0/PageHeader.tsx`, assetSource);
    write(root, artifactPath, "export function PageHeader(){return null}\n");
    const manifest = {
      version: 1,
      digest: "build-digest",
      written_at_ns: 123,
      files: [entry(root, pagePath), entry(root, artifactPath)],
    };
    write(root, `${scenarioPrefix}/demo/ui/dist/assets/app.js`, "const marker='data-rcl-page-header';\n");
    write(root, `${scenarioPrefix}/demo/ui/dist/index.html.freshness.json`, JSON.stringify(manifest));

    const result = await inspectPageComponentIdentity({
      pageSourcePath: join(root, pagePath),
      buildManifestPath: join(root, scenarioPrefix, "demo/ui/dist/index.html.freshness.json"),
      repoRoot: root,
      libraryRoot,
      pageKind: "dashboard",
      route: "/",
    });

    assert.equal(result.page.state, "known");
    assert.deepEqual(result.totals, { known: 1, partial: 0, stale: 0, unknown: 0 });
    assert.equal(result.components[0].assetId, "react-component-library:PageHeader");
    assert.equal(result.components[0].version, "2.1.0");
    assert.equal(result.components[0].component, "Header");
    assert.equal(result.components[0].sourceAssetPath, `${scenarioPrefix}/react-component-library/library/components/PageHeader/versions/2.1.0/PageHeader.tsx`);
    assert.equal(result.components[0].builtArtifactPath, artifactPath);
    assert.equal(result.components[0].state, "known");
    assert.deepEqual(result.components[0].outputMarkers, ["data-rcl-page-header"]);
    assert.deepEqual(result.components[0].matchingChunks.map((chunk) => chunk.path), ["assets/app.js"]);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("marks changed build inputs stale and ignores imported assets not used in JSX", async () => {
  const root = mkdtempSync(join(tmpdir(), "rcl-page-identity-stale-"));
  const libraryRoot = join(root, scenarioPrefix, "react-component-library/library");
  try {
    const pagePath = `${scenarioPrefix}/demo/ui/src/pages/Page.tsx`;
    const artifactPath = "packages/react-component-library/dist/components/Panel/versions/1.0.0/Panel.js";
    write(root, pagePath, `import { Panel } from "@vrooli/react-component-library/Panel/1";\nexport function Page() { return <main />; }\n`);
    write(root, `${scenarioPrefix}/react-component-library/library/components/Panel/component.json`, JSON.stringify({ libraryId: "react-component-library:Panel", latest: "1.0.0", deprecatedVersions: [], evictedVersions: [] }));
    write(root, `${scenarioPrefix}/react-component-library/library/components/Panel/versions/1.0.0/Panel.tsx`, "export const Panel = () => <aside />;\n");
    write(root, artifactPath, "export const Panel = () => null;\n");
    write(root, `${scenarioPrefix}/demo/ui/dist/assets/app.js`, "const marker='data-rcl-panel';\n");
    const manifest = { version: 1, files: [entry(root, pagePath), entry(root, artifactPath)] };
    const manifestPath = write(root, `${scenarioPrefix}/demo/ui/dist/index.html.freshness.json`, JSON.stringify(manifest));
    const options = { pageSourcePath: join(root, pagePath), buildManifestPath: manifestPath, repoRoot: root, libraryRoot };
    const unused = await inspectPageComponentIdentity(options);
    assert.equal(unused.components.length, 0);
    assert.equal(unused.page.state, "partial");

    write(root, pagePath, `import { Panel } from "@vrooli/react-component-library/Panel/1";\nexport function Page() { return <Panel />; }\n`);
    const stale = await inspectPageComponentIdentity(options);
    assert.equal(stale.components[0].state, "stale");
    assert.equal(stale.page.state, "stale");
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("binds a custom component and its nested RCL dependency, with partial evidence when links are absent", async () => {
  const root = mkdtempSync(join(tmpdir(), "rcl-page-identity-custom-"));
  const libraryRoot = join(root, scenarioPrefix, "react-component-library/library");
  try {
    const pagePath = `${scenarioPrefix}/demo/ui/src/pages/GraphPage.tsx`;
    const componentPath = `${scenarioPrefix}/demo/ui/src/features/graph/GraphCanvas.tsx`;
    const toolbarPath = `${scenarioPrefix}/demo/ui/src/features/graph/GraphToolbar.tsx`;
    const assetSourcePath = `${scenarioPrefix}/react-component-library/library/components/Panel/versions/1.0.0/Panel.tsx`;
    const artifactPath = "packages/react-component-library/dist/components/Panel/versions/1.0.0/Panel.js";
    const pageSource = `import { GraphCanvas } from "../features/graph/GraphCanvas";\nexport function GraphPage() { return <GraphCanvas />; }\n`;
    const componentSource = `import { GraphToolbar } from "./GraphToolbar";\nexport function GraphCanvas() { return <div data-graph-canvas=""><GraphToolbar /></div>; }\n`;
    const toolbarSource = `import { Panel } from "@vrooli/react-component-library/Panel/1";\nexport function GraphToolbar() { return <nav data-ux-graph-toolbar=""><Panel /></nav>; }\n`;
    const assetSource = `export function Panel() { return <aside data-rcl-panel="" />; }\n`;
    write(root, pagePath, pageSource);
    write(root, componentPath, componentSource);
    write(root, toolbarPath, toolbarSource);
    write(root, assetSourcePath, assetSource);
    write(root, `${scenarioPrefix}/react-component-library/library/components/Panel/component.json`, JSON.stringify({ libraryId: "react-component-library:Panel", latest: "1.0.0", deprecatedVersions: [], evictedVersions: [] }));
    write(root, artifactPath, "export function Panel(){return null}\n");
    write(root, `${scenarioPrefix}/demo/ui/dist/assets/graph.js`, "const markers='data-graph-canvas data-ux-graph-toolbar data-rcl-panel';\n");
    const manifestPath = write(root, `${scenarioPrefix}/demo/ui/dist/index.html.freshness.json`, JSON.stringify({
      version: 1,
      files: [entry(root, pagePath), entry(root, componentPath), entry(root, toolbarPath), entry(root, artifactPath)],
    }));
    const result = await inspectPageComponentIdentity({
      pageSourcePath: join(root, pagePath),
      buildManifestPath: manifestPath,
      repoRoot: root,
      libraryRoot,
      pageKind: "workbench",
      route: "/graph",
    });
    assert.equal(result.page.state, "known", JSON.stringify(result.components.map(({ component, state, ownerComponent, depth, reason }) => ({ component, state, ownerComponent, depth, reason }))));
    assert.equal(result.components.length, 3);
    assert.equal(result.components[0].kind, "custom");
    assert.equal(result.components[0].sourceAssetPath, componentPath);
    assert.equal(result.components[0].state, "known");
    assert.equal(result.components[1].component, "GraphToolbar");
    assert.equal(result.components[1].ownerComponent, "GraphCanvas");
    assert.equal(result.components[1].depth, 1);
    assert.equal(result.components[1].state, "known");
    assert.equal(result.components[2].assetId, "react-component-library:Panel");
    assert.equal(result.components[2].ownerComponent, "GraphCanvas / GraphToolbar");
    assert.equal(result.components[2].depth, 2);
    assert.equal(result.components[2].state, "known");

    write(root, `${scenarioPrefix}/demo/ui/dist/assets/graph.js`, "const marker='unrelated';\n");
    const partial = await inspectPageComponentIdentity({
      pageSourcePath: join(root, pagePath),
      buildManifestPath: manifestPath,
      repoRoot: root,
      libraryRoot,
      pageKind: "workbench",
      route: "/graph",
    });
    assert.equal(partial.components[0].state, "partial");
    assert.equal(partial.page.state, "partial");

    write(root, `${scenarioPrefix}/demo/ui/dist/assets/graph.js.map`, JSON.stringify({
      version: 3,
      sources: [join(root, componentPath), join(root, toolbarPath), join(root, assetSourcePath)],
      names: [],
      mappings: "",
    }));
    const mapped = await inspectPageComponentIdentity({
      pageSourcePath: join(root, pagePath),
      buildManifestPath: manifestPath,
      repoRoot: root,
      libraryRoot,
      pageKind: "workbench",
      route: "/graph",
    });
    assert.equal(mapped.components[0].state, "known");
    assert.equal(mapped.components[0].matchingSourceMaps.length, 1);
    assert.equal(mapped.components[1].state, "known");
    assert.equal(mapped.components[1].matchingSourceMaps.length, 1);
    assert.equal(mapped.components[2].state, "known");
    assert.equal(mapped.components[2].matchingSourceMaps.length, 1);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("reports unknown when no build metadata is available", async () => {
  const root = mkdtempSync(join(tmpdir(), "rcl-page-identity-unknown-"));
  try {
    const pagePath = write(root, `${scenarioPrefix}/demo/ui/src/pages/Page.tsx`, "export function Page() { return <main />; }\n");
    const result = await inspectPageComponentIdentity({
      pageSourcePath: pagePath,
      buildManifestPath: join(root, "missing", "index.html.freshness.json"),
      repoRoot: root,
      libraryRoot: join(root, scenarioPrefix, "react-component-library/library"),
      pageKind: "dashboard",
      route: "/",
    });
    assert.equal(result.page.state, "unknown");
    assert.equal(result.build.state, "unknown");
    assert.deepEqual(result.totals, { known: 0, partial: 0, stale: 0, unknown: 0 });
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("resolves a directory import to its index source instead of reading the directory", async () => {
  const root = mkdtempSync(join(tmpdir(), "rcl-page-identity-directory-import-"));
  try {
    const pagePath = `${scenarioPrefix}/demo/ui/src/pages/Page.tsx`;
    const componentPath = `${scenarioPrefix}/demo/ui/src/features/Tile/index.tsx`;
    const pageSource = `import { Tile } from "../features/Tile";\nexport function Page() { return <Tile />; }\n`;
    const componentSource = `export function Tile() { return <section data-ux-tile="identity" />; }\n`;
    write(root, pagePath, pageSource);
    write(root, componentPath, componentSource);
    write(root, `${scenarioPrefix}/demo/ui/dist/assets/app.js`, "data-ux-tile identity\n");
    const manifestPath = write(root, `${scenarioPrefix}/demo/ui/dist/index.html.freshness.json`, JSON.stringify({
      version: 1,
      files: [entry(root, pagePath), entry(root, componentPath)],
    }));

    const result = await inspectPageComponentIdentity({
      pageSourcePath: join(root, pagePath),
      buildManifestPath: manifestPath,
      repoRoot: root,
      libraryRoot: join(root, scenarioPrefix, "react-component-library/library"),
      pageKind: "dashboard",
      route: "/",
    });

    assert.equal(result.components[0].component, "Tile");
    assert.equal(result.components[0].sourceAssetPath, componentPath);
    assert.equal(result.components[0].state, "known");
    assert.equal(result.page.state, "known");
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});
