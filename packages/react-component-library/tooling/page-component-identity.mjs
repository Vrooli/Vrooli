import { createHash } from "node:crypto";
import { readFileSync, existsSync, readdirSync, statSync } from "node:fs";
import { dirname, extname, join, relative, resolve, sep } from "node:path";
import ts from "typescript";
import { resolveLibrarySpecifier } from "./resolve-specifier.mjs";

const packagePrefix = "@vrooli/react-component-library/";
const sourceExtensions = new Set([".ts", ".tsx", ".js", ".jsx"]);
const sourceCandidates = [".ts", ".tsx", ".js", ".jsx", ".mts", ".cts", ".mjs", ".cjs"];

function sha256(path) {
  return createHash("sha256").update(readFileSync(path)).digest("hex");
}

function manifestEntry(manifest, relPath) {
  const normalized = relPath.split(sep).join("/");
  return manifest.files?.find((entry) => entry.rel === normalized);
}

function matchesSelector(version, selector) {
  if (/^\d+\.\d+\.\d+$/.test(selector)) return version === selector;
  if (/^\d+$/.test(selector)) return version.startsWith(`${selector}.`);
  return false;
}

function jsxUses(sourceFile, localName) {
  let used = false;
  const visit = (node) => {
    if (used) return;
    if ((ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) &&
        ts.isIdentifier(node.tagName) && node.tagName.text === localName) {
      used = true;
      return;
    }
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return used;
}

function resolveRelativeSource(importerPath, specifier) {
  if (!specifier.startsWith(".")) return "";
  const target = resolve(dirname(importerPath), specifier);
  const candidates = extname(target)
    ? [target]
    : [target, ...sourceCandidates.map((extension) => `${target}${extension}`), ...sourceCandidates.map((extension) => join(target, `index${extension}`))];
  return candidates.find((candidate) => {
    if (!existsSync(candidate)) return false;
    try {
      return statSync(candidate).isFile();
    } catch {
      return false;
    }
  }) || "";
}

function outputMarkerMatches(source, outputChunks) {
  const markers = new Set();
  const sourceFile = ts.createSourceFile("component.tsx", source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const visit = (node) => {
    const opening = ts.isJsxElement(node) ? node.openingElement : node;
    if (ts.isJsxElement(node) || ts.isJsxSelfClosingElement(node)) {
      for (const attribute of opening.attributes.properties) {
        if (!ts.isJsxAttribute(attribute) || !ts.isIdentifier(attribute.name)) continue;
        const name = attribute.name.text;
        if (name.startsWith("data-rcl-") || name.startsWith("data-ux-") || name === "data-graph-canvas") {
          markers.add(name);
          continue;
        }
        if (name !== "data-testid" && name !== "id") continue;
        const initializer = attribute.initializer;
        if (initializer && ts.isStringLiteral(initializer)) markers.add(initializer.text);
        if (initializer && ts.isJsxExpression(initializer) && initializer.expression && ts.isStringLiteral(initializer.expression)) {
          markers.add(initializer.expression.text);
        }
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  const stableMarkers = [...markers];
  const chunks = outputChunks
    .filter((chunk) => stableMarkers.some((marker) => chunk.source.includes(marker)))
    .map((chunk) => ({ path: chunk.path, sha256: sha256(chunk.absolutePath) }));
  return { markers: stableMarkers.filter((marker) => outputChunks.some((chunk) => chunk.source.includes(marker))), chunks };
}

function sourceMapMatches(targetPath, targetRelative, outputChunks) {
  const matches = [];
  for (const chunk of outputChunks) {
    const mapPath = `${chunk.absolutePath}.map`;
    if (!existsSync(mapPath)) continue;
    let map;
    try {
      map = JSON.parse(readFileSync(mapPath, "utf8"));
    } catch {
      continue;
    }
    const found = (map.sources || []).filter((source) => {
      const normalized = String(source).replaceAll("\\", "/");
      if (normalized.endsWith(targetRelative) || normalized.endsWith(`/${targetRelative}`)) return true;
      const sourceRoot = String(map.sourceRoot || "");
      const resolvedSource = resolve(dirname(mapPath), sourceRoot, source);
      return resolve(resolvedSource) === resolve(targetPath);
    });
    if (found.length > 0) {
      matches.push({
        chunk: chunk.path,
        map: `${chunk.path}.map`,
        mapSha256: sha256(mapPath),
        sources: found,
      });
    }
  }
  return matches;
}

/**
 * Bind JSX-used page components and their local-source dependency trees to the
 * exact source/build evidence available. This does not claim that the page was
 * served or that a conditional branch rendered.
 */
export async function inspectPageComponentIdentity({
  pageSourcePath,
  buildManifestPath,
  repoRoot,
  libraryRoot,
  pageKind,
  route,
  visitedSourcePaths = new Set(),
  depthBase = 0,
}) {
  const pagePath = resolve(pageSourcePath);
  const root = resolve(repoRoot);
  const relativePage = relative(root, pagePath).split(sep).join("/");
  if (relativePage.startsWith("../") || relativePage === "..") {
    throw new Error("page source must be inside repoRoot");
  }
  const extension = extname(pagePath);
  if (!sourceExtensions.has(extension)) throw new Error(`unsupported page source extension: ${extension}`);

  const source = readFileSync(pagePath, "utf8");
  visitedSourcePaths.add(pagePath);
  const sourceFile = ts.createSourceFile(pagePath, source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const manifestRaw = existsSync(buildManifestPath) ? readFileSync(buildManifestPath, "utf8") : "";
  const manifest = manifestRaw ? JSON.parse(manifestRaw) : undefined;
  const writtenAtNs = manifestRaw.match(/"written_at_ns"\s*:\s*([0-9]+)/)?.[1] || null;
  const distRoot = manifest ? dirname(resolve(buildManifestPath)) : "";
  const outputChunks = manifest && existsSync(join(distRoot, "assets"))
    ? readdirSync(join(distRoot, "assets"))
      .filter((name) => name.endsWith(".js"))
      .map((name) => ({
        path: `assets/${name}`,
        absolutePath: join(distRoot, "assets", name),
        source: readFileSync(join(distRoot, "assets", name), "utf8"),
      }))
    : [];
  const pageInput = manifest ? manifestEntry(manifest, relativePage) : undefined;
  const pageInputMatches = Boolean(pageInput && pageInput.size === Buffer.byteLength(source) && pageInput.sha256 === sha256(pagePath));
  const components = [];

  for (const statement of sourceFile.statements) {
    if (!ts.isImportDeclaration(statement) || !ts.isStringLiteral(statement.moduleSpecifier)) continue;
    const specifier = statement.moduleSpecifier.text;
    const namedBindings = statement.importClause?.namedBindings;
    const named = namedBindings && ts.isNamedImports(namedBindings) ? [...namedBindings.elements] : [];
    const defaultName = statement.importClause?.name?.text;
    const jsxBindings = [
      ...named.filter((binding) => jsxUses(sourceFile, binding.name.text)).map((binding) => ({
        localName: binding.name.text,
        importedName: binding.propertyName?.text || binding.name.text,
        sourceNode: binding,
      })),
      ...(defaultName && jsxUses(sourceFile, defaultName) ? [{ localName: defaultName, importedName: "default", sourceNode: statement.importClause.name }] : []),
    ];
    if (jsxBindings.length === 0) continue;

    if (!specifier.startsWith(packagePrefix)) {
      if (!specifier.startsWith(".")) continue;
      const localSource = resolveRelativeSource(pagePath, specifier);
      const localRelative = localSource ? relative(root, localSource).split(sep).join("/") : "";
      const localInput = localRelative && manifest ? manifestEntry(manifest, localRelative) : undefined;
      const localInputMatches = Boolean(localInput && localInput.size === Buffer.byteLength(readFileSync(localSource)) && localInput.sha256 === sha256(localSource));
      const source = localSource ? readFileSync(localSource, "utf8") : "";
      const outputEvidence = localSource ? outputMarkerMatches(source, outputChunks) : { markers: [], chunks: [] };
      const mapEvidence = localSource ? sourceMapMatches(localSource, localRelative, outputChunks) : [];
      for (const binding of jsxBindings) {
        const sourceLine = sourceFile.getLineAndCharacterOfPosition(binding.sourceNode.getStart(sourceFile)).line + 1;
        let state = "partial";
        let reason = "custom source or build evidence is incomplete";
        if (!localSource) {
          state = "unknown";
          reason = "relative component import could not be resolved to a source file";
        } else if (manifest && localInput && !localInputMatches) {
          state = "stale";
          reason = "custom component source does not match the build manifest input hash";
        } else if (localInputMatches && (outputEvidence.chunks.length > 0 || mapEvidence.length > 0) && pageInputMatches) {
          state = "known";
          reason = mapEvidence.length > 0
            ? "JSX import, custom source input hash, and emitted source map agree"
            : "JSX import, custom source input hash, and emitted marker agree";
        } else if (!localInput) {
          reason = "custom component source is absent from the build manifest";
        } else if (localInputMatches && outputEvidence.chunks.length === 0) {
          reason = "source matches the build input stamp but no stable marker was found in emitted JS";
        }
        components.push({
          component: binding.localName,
          importedAs: binding.importedName,
          specifier,
          assetId: null,
          version: null,
          kind: "custom",
          pageSource: relativePage,
          sourceLine,
          sourceAssetPath: localRelative,
          sourceSha256: localInput?.sha256 || null,
          outputMarkers: outputEvidence.markers,
          matchingChunks: outputEvidence.chunks,
          matchingSourceMaps: mapEvidence,
          state,
          reason,
          importerSource: relativePage,
          ownerComponent: null,
          depth: 0,
        });
      }
      continue;
    }

    const [, name, selector] = specifier.match(/^@vrooli\/react-component-library\/([^/]+)\/([^/]+)$/) || [];
    if (!name || !selector) {
      components.push({ specifier, state: "unknown", reason: "import does not carry an explicit asset selector" });
      continue;
    }

    let candidates = [];
    if (manifest?.files) {
      const artifactPrefix = `packages/react-component-library/dist/`;
      const artifactPattern = new RegExp(`^${artifactPrefix.replaceAll("/", "\\/")}[^/]+/${name}/versions/([^/]+)/${name}\\.js$`);
      candidates = manifest.files
        .map((entry) => ({ entry, match: entry.rel.match(artifactPattern) }))
        .filter(({ match }) => match && matchesSelector(match[1], selector));
    }

    let resolved;
    let candidate;
    let resolveError = "";
    if (candidates.length === 1) {
      candidate = candidates[0];
      try {
        resolved = await resolveLibrarySpecifier(`${packagePrefix}${name}/${candidate.match[1]}`, { libraryRoot });
      } catch (error) {
        resolveError = error instanceof Error ? error.message : String(error);
      }
    }

    for (const binding of jsxBindings) {
      const localName = binding.localName;
      const importedName = binding.importedName;
      const line = sourceFile.getLineAndCharacterOfPosition(binding.sourceNode.getStart(sourceFile)).line + 1;
      let state = "partial";
      let reason = "no exact RCL package artifact was recorded in the build manifest";
      let artifactMatches = false;
      let sourceAssetPath = "";
      let builtArtifactPath = candidate?.entry.rel || "";
      let artifactDigest = candidate?.entry.sha256 || "";
      let outputMarkers = [];
      let matchingChunks = [];
      let matchingSourceMaps = [];

      if (candidates.length > 1) {
        state = "unknown";
        reason = "multiple build artifacts match the selected RCL major";
      } else if (candidates.length === 1 && !resolved) {
        state = "stale";
        reason = `the recorded build version cannot be resolved from current RCL source: ${resolveError}`;
      } else if (resolved && candidate) {
        sourceAssetPath = relative(root, resolved.sourcePath).split(sep).join("/");
        const artifactAbsolutePath = resolve(root, builtArtifactPath);
        artifactMatches = existsSync(artifactAbsolutePath) &&
          candidate.entry.size === readFileSync(artifactAbsolutePath).byteLength &&
          candidate.entry.sha256 === sha256(artifactAbsolutePath);
        const assetSource = readFileSync(resolved.sourcePath, "utf8");
        const markers = [...new Set(assetSource.match(/data-rcl-[a-z0-9-]+/g) || [])];
        matchingChunks = outputChunks
          .filter((chunk) => markers.some((marker) => chunk.source.includes(marker)))
          .map((chunk) => ({ path: chunk.path, sha256: sha256(chunk.absolutePath) }));
        outputMarkers = markers.filter((marker) => outputChunks.some((chunk) => chunk.source.includes(marker)));
        const mapEvidence = sourceMapMatches(resolved.sourcePath, sourceAssetPath, outputChunks);
        if (!pageInputMatches || !artifactMatches) {
          state = "stale";
          reason = !pageInputMatches
            ? "page source does not match the build manifest input hash"
            : "RCL package artifact does not match the build manifest input hash";
        } else if (matchingChunks.length === 0 && mapEvidence.length === 0) {
          state = "partial";
          reason = "source and package artifact match build inputs, but no source map or RCL marker links it to emitted JS";
        } else {
          state = "known";
          reason = mapEvidence.length > 0
            ? "JSX import, exact RCL build input, and emitted source map agree"
            : "JSX import, exact RCL build input, and emitted RCL marker agree";
        }
        matchingSourceMaps = mapEvidence;
      }

      components.push({
        component: localName,
        importedAs: importedName,
        specifier,
        assetId: resolved?.libraryId || `react-component-library:${name}`,
        version: resolved?.version || candidate?.match[1] || null,
        pageSource: relativePage,
        sourceLine: line,
        sourceAssetPath,
        builtArtifactPath,
        buildArtifactSha256: artifactDigest,
        outputMarkers,
        matchingChunks,
        matchingSourceMaps,
        state,
        reason,
        importerSource: relativePage,
        ownerComponent: null,
        depth: 0,
      });
    }
  }

  // Follow local source imports to expose the component's own RCL/custom
  // dependencies. This keeps wrappers such as InventoryTable visible as
  // custom source while still identifying the shared assets they compose.
  const directComponents = [...components];
  const collectNestedImports = async (componentPath, ownerComponent, depth) => {
    if (depth > 8 || visitedSourcePaths.has(componentPath)) return;
    const nested = await inspectPageComponentIdentity({
      pageSourcePath: componentPath,
      buildManifestPath,
      repoRoot: root,
      libraryRoot,
      pageKind,
      route,
      visitedSourcePaths,
      depthBase: depth,
    });
    for (const imported of nested.components) {
      components.push({
        ...imported,
        pageSource: relativePage,
        ownerComponent: imported.ownerComponent
          ? `${ownerComponent} / ${imported.ownerComponent}`
          : ownerComponent,
        depth: imported.depth === 0 ? depth : imported.depth,
      });
    }
  };
  for (const component of directComponents) {
    if (component.kind === "custom" && component.sourceAssetPath) {
      await collectNestedImports(resolve(root, component.sourceAssetPath), component.component, depthBase + 1);
    }
  }

  const pageState = !manifest || !pageInput
    ? "unknown"
    : !pageInputMatches || components.some((component) => component.state === "stale")
      ? "stale"
      : components.length > 0 && components.every((component) => component.state === "known")
        ? "known"
        : "partial";
  return {
    schema: "rcl-page-component-identity/v1",
    evidenceKind: "source-and-build-metadata",
    page: { source: relativePage, kind: pageKind || "unclassified", route: route || null, state: pageState },
    build: manifest ? {
      stampPath: relative(root, resolve(buildManifestPath)).split(sep).join("/"),
      digest: manifest.digest || null,
      writtenAtNs,
      pageInputSha256: pageInput?.sha256 || null,
      pageInputMatches,
      emittedChunkCount: outputChunks.length,
      selectedInputsState: pageState,
      claimLimit: "selected source/build inputs only; runtime and deployed release are unverified",
    } : { state: "unknown", claimLimit: "no build freshness manifest was available" },
    components,
    totals: {
      known: components.filter((component) => component.state === "known").length,
      partial: components.filter((component) => component.state === "partial").length,
      stale: components.filter((component) => component.state === "stale").length,
      unknown: components.filter((component) => component.state === "unknown").length,
    },
  };
}
