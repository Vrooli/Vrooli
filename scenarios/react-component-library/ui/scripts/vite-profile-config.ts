import { configDefaults } from "vitest/config";
import react from "@vitejs/plugin-react";
import { existsSync, readdirSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import stringsCodegen from "./vite-plugin-strings-codegen.mjs";
import assetStamp from "./vite-plugin-asset-stamp.mjs";
import { authoringApiProxy } from "./authoring-preview-proxy.mjs";

const rootDir = resolve(dirname(fileURLToPath(import.meta.url)), ".."), libraryRoot = resolve(rootDir, "../library");
const directoryNames = (path: string): string[] => existsSync(path) ? readdirSync(path, { withFileTypes: true }).filter((entry) => entry.isDirectory()).map((entry) => entry.name) : [];

function coldReleaseTestFolders(): string[] {
  const materialized = new Set<string>();
  for (const kind of directoryNames(libraryRoot)) {
    if (kind === "tests" || kind === ".retired") continue;
    for (const asset of directoryNames(resolve(libraryRoot, kind))) for (const version of directoryNames(resolve(libraryRoot, kind, asset, "versions"))) materialized.add(`${asset}/${version}`);
  }
  const cold: string[] = [];
  for (const kind of directoryNames(resolve(libraryRoot, "tests"))) for (const asset of directoryNames(resolve(libraryRoot, "tests", kind))) for (const version of directoryNames(resolve(libraryRoot, "tests", kind, asset))) {
    if (/^\d+\.\d+\.\d+$/.test(version) && !materialized.has(`${asset}/${version}`)) cold.push(`../library/tests/${kind}/${asset}/${version}/**`);
  }
  return cold;
}

function testDraftOverrides(mode: string): Record<string, string> {
  if (mode !== "test" && mode !== "library") return {};
  const raw = process.env.RCL_TEST_DRAFT_OVERRIDES?.trim();
  if (!raw) return {};
  return Object.fromEntries(raw.split(",").map((entry) => {
    const separator = entry.indexOf("=");
    if (separator < 1 || separator === entry.length - 1) throw new Error(`Invalid RCL_TEST_DRAFT_OVERRIDES entry ${JSON.stringify(entry)}; expected Asset=version`);
    return [entry.slice(0, separator).trim(), entry.slice(separator + 1).trim()];
  }));
}

export function reactComponentLibraryViteProfile() {
  const plugins = [
    ...(process.env.RCL_DISABLE_ASSET_STAMP === "1" ? [] : [assetStamp({ reportFile: resolve(rootDir, "dist", "asset-stamp-report.json") })]),
    react(), stringsCodegen(),
  ];
  return [plugins, ({ mode }: { mode: string }) => {
    const isLibrary = mode === "library";
    const packageAlias = Object.fromEntries(["react", "lucide-react", "clsx", "tailwind-merge", "@testing-library/dom", "@testing-library/react", "@testing-library/user-event"].map((name) => [name, resolve(rootDir, "node_modules", name)]));
    const protoAliases = ["codegenv2", "wkt", ""].map((suffix) => ({ find: new RegExp(`^@bufbuild/protobuf${suffix ? `/${suffix}` : ""}$`), replacement: resolve(rootDir, "node_modules/@bufbuild/protobuf/dist/esm", suffix ? `${suffix}/index.js` : "index.js") }));
    const externalAliases = ["@vrooli/audio-capture-browser", "shiki", "react-markdown", "remark-gfm", "mermaid"].map((name) => ({ find: new RegExp(`^${name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}$`), replacement: name === "@vrooli/audio-capture-browser" ? resolve(rootDir, "../../../packages/audio-capture-browser/src/index.ts") : resolve(rootDir, "node_modules", name) }));
    return {
      sourceLibrary: { libraryRoot, draftOverrides: testDraftOverrides(mode), usageContractsInTests: true },
      server: { fs: { allow: [resolve(rootDir, "..") ] }, proxy: authoringApiProxy(process.env.API_PORT) },
      resolve: { alias: [...protoAliases, ...externalAliases, ...Object.entries(packageAlias).map(([find, replacement]) => ({ find, replacement }))] },
      test: {
        server: { deps: { inline: [/@vrooli\/api-base/] } },
        pool: "threads",
        poolOptions: { threads: { singleThread: true } },
        include: isLibrary ? ["../library/**/*.{test,spec}.{ts,tsx}"] : ["src/**/*.{test,spec}.{ts,tsx}", "server.test.js", "scripts/gen-strings.test.mjs", "scripts/vite-plugin-asset-stamp.test.mjs", "scripts/sync-catalog.test.mjs"],
        exclude: isLibrary ? [...configDefaults.exclude, ...coldReleaseTestFolders()] : configDefaults.exclude,
      },
      coverageExclude: [
        `${libraryRoot}/**/story.json`, `${libraryRoot}/**/*.d.ts`, "src/pages/**", "src/features/**", "src/services/**",
        "src/api/adoptions.ts", "src/api/catalog.ts", "src/api/catalogGraph.ts", "src/api/componentTests.ts", "src/api/components.ts", "src/api/health.ts", "src/api/themes.ts", "src/api/versionLedger.ts", "src/api/workflows.ts",
        "src/components/hooks/**", "src/components/services/**", "src/components/ui/services/**", "src/components/ControlBase.tsx", "src/components/MobileHeader.tsx", "src/components/VoiceInputButtonGlyph.tsx",
      ],
    };
  }] as const;
}
