import { resolve } from "node:path";
import { inspectPageComponentIdentity } from "./page-component-identity.mjs";

const states = ["known", "partial", "stale", "unknown"];

/** Reproduce an identity census from an explicit set of routed source pages. */
export async function inspectPageComponentCensus({ repoRoot, libraryRoot, pages }) {
  const root = resolve(repoRoot);
  if (!Array.isArray(pages) || pages.length === 0) {
    throw new Error("pages must be a non-empty array of page identity inputs");
  }
  const results = [];
  for (const page of pages) {
    if (!page || typeof page.source !== "string" || typeof page.buildManifest !== "string") {
      throw new Error("each page needs source and buildManifest paths relative to repoRoot");
    }
    results.push(await inspectPageComponentIdentity({
      repoRoot: root,
      libraryRoot: resolve(root, libraryRoot),
      pageSourcePath: resolve(root, page.source),
      buildManifestPath: resolve(root, page.buildManifest),
      pageKind: page.kind,
      route: page.route,
    }));
  }
  const byKind = Object.fromEntries([...new Set(results.map((result) => result.page.kind))].sort().map((kind) => {
    const pagesOfKind = results.filter((result) => result.page.kind === kind);
    const componentsOfKind = pagesOfKind.flatMap((result) => result.components);
    const sourceMapLinkedComponents = componentsOfKind.filter((component) => component.state === "known" && component.matchingSourceMaps?.length > 0).length;
    const emittedMarkerLinkedComponents = componentsOfKind.filter((component) => component.state === "known" && component.matchingChunks?.length > 0 && component.outputMarkers?.length > 0).length;
    const sourceBuildOnlyComponents = componentsOfKind.filter((component) => component.state === "partial" && component.kind === "custom" && component.sourceSha256 && component.matchingSourceMaps?.length === 0 && component.matchingChunks?.length === 0).length;
    return [kind, {
      pages: pagesOfKind.length,
      states: Object.fromEntries(states.map((state) => [state, pagesOfKind.filter((result) => result.page.state === state).length])),
      fallbackLadder: [
        { level: "linked-source-map", unit: "components", count: sourceMapLinkedComponents },
        { level: "linked-emitted-marker", unit: "components", count: emittedMarkerLinkedComponents },
        { level: "source-build-only", unit: "components", count: sourceBuildOnlyComponents },
        { level: "stale-input", unit: "pages", count: pagesOfKind.filter((result) => result.page.state === "stale").length },
        { level: "unknown", unit: "pages", count: pagesOfKind.filter((result) => result.page.state === "unknown").length },
      ],
      evidence: {
        sourceMapLinkedComponents,
        emittedMarkerLinkedComponents,
        sourceBuildOnlyComponents,
      },
    }];
  }));
  return {
    schema: "rcl-page-component-identity-census/v1",
    scope: `${results.length} source-routed pages; page kinds are supplied classifications`,
    evidenceLimit: "Source/build metadata only. Runtime, deployment, conditional rendering and visual fidelity are unverified.",
    fallbackLadder: [
      { level: "linked-source-map", meaning: "source and build inputs match, and emitted map names the component source" },
      { level: "linked-emitted-marker", meaning: "source and build inputs match, and emitted JS contains a stable component marker" },
      { level: "source-build-only", meaning: "source is present in matching build inputs but emitted ownership is not linked; report partial" },
      { level: "stale-input", meaning: "a recorded page or component source hash differs from the current source" },
      { level: "unknown", meaning: "page source or build input evidence is missing" },
    ],
    fallbackPolicy: "The same evidence order applies to each supplied page kind; byKind reports the measured coverage for dashboard, collection, detail, settings, and workbench pages without inferring kind-specific rendering.",
    totals: Object.fromEntries(states.map((state) => [state, results.filter((result) => result.page.state === state).length])),
    byKind,
    pages: results,
  };
}
