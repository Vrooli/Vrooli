import { existsSync } from "node:fs";
import path from "node:path";
import { sourceLibraryResolver } from "./resolve-specifier.mjs";

const reactProfileAliases = {
  "react-dom/client": "react-dom/profiling",
  "react-dom$": "react-dom/profiling",
};

const testConfig = {
  globals: true,
  environment: "jsdom",
  setupFiles: ["./src/test-setup.ts"],
  coverage: {
    provider: "v8",
    reporter: ["text", "json-summary", "json"],
    reportOnFailure: true,
    include: ["src/**/*.{ts,tsx}"],
    exclude: [
      "src/**/*.test.{ts,tsx}",
      "src/**/*.spec.{ts,tsx}",
      "src/**/*.d.ts",
      "src/main.tsx",
      "src/test-setup.ts",
      "src/test-utils/**",
      "src/consts/strings.generated.ts",
      "src/i18n/locales/**",
      "src/**/generated/**",
    ],
  },
};

function copy(value) {
  if (Array.isArray(value)) return value.map(copy);
  if (value instanceof RegExp) return new RegExp(value.source, value.flags);
  if (!value || typeof value !== "object") return value;
  return Object.fromEntries(Object.entries(value).map(([key, child]) => [key, copy(child)]));
}

function mergeObjects(base, override) {
  if (!override || typeof override !== "object" || Array.isArray(override)) return copy(override ?? base);
  return Object.fromEntries([...new Set([...Object.keys(base ?? {}), ...Object.keys(override)])].map((key) => {
    const left = base?.[key];
    const right = override[key];
    return [key, left && right && typeof left === "object" && typeof right === "object" && !Array.isArray(left) && !Array.isArray(right)
      ? mergeObjects(left, right)
      : copy(right ?? left)];
  }));
}

function profileAlias(alias) {
  if (Array.isArray(alias)) return [...Object.entries(reactProfileAliases).map(([find, replacement]) => ({ find, replacement })), ...alias];
  return { ...reactProfileAliases, ...(alias ?? {}) };
}

export function scenarioViteConfig(plugins, profileConfig = {}) {
  return ({ mode }) => {
    const isProfile = mode === "profile";
    const overrides = typeof profileConfig === "function" ? profileConfig({ mode }) : profileConfig;
    if (!overrides || typeof overrides !== "object" || Array.isArray(overrides)) {
      throw new TypeError("Vite profile must be an object or a function returning an object");
    }
    const {
      base = "./",
      resolve: resolveOverride,
      esbuild: esbuildOverride,
      test: testOverride,
      sourceLibrary = { devOnly: true },
      sourceLibraryPosition = 0,
      profileAliases: useProfileAliases = true,
      profileKeepNames = true,
      coverageExclude = [],
      ...localConfig
    } = overrides;
    if (!Array.isArray(coverageExclude) || !coverageExclude.every((path) => typeof path === "string")) {
      throw new TypeError("Vite coverageExclude must be an array of glob strings");
    }
    const resolve = mergeObjects(resolveOverride ?? {}, isProfile && useProfileAliases ? { alias: profileAlias(resolveOverride?.alias) } : undefined);
    const pluginList = [...plugins];
    if (sourceLibrary) pluginList.splice(sourceLibraryPosition, 0, sourceLibraryResolver(sourceLibrary));
    const test = mergeObjects(testConfig, testOverride);
    // Shared render helpers and consumer hooks must use the same context.
    // Vite dedupe cannot reach externalized helpers.
    const providers = mode === "test" ? ["react-router-dom", "@tanstack/react-query"].filter(
      name => existsSync(path.resolve(localConfig.root ?? ".", "node_modules", name)),
    ) : [];
    if (providers.length) {
      resolve.dedupe = [...new Set([...(resolve.dedupe ?? []), ...providers])];
      const deps = (test.server ??= {}).deps ??= {};
      if (deps.inline !== true) {
        deps.inline = [...(deps.inline || []), /@vrooli[\\/]api-base[\\/]dist[\\/]testing/];
      }
    }
    if (coverageExclude.length) {
      const excluded = [...new Set([...(test.coverage?.exclude ?? []), ...coverageExclude])];
      test.coverage = { ...test.coverage, exclude: excluded };
    }
    return {
      ...localConfig,
      // Relative assets keep embedded, proxy, and tunnel mounts working.
      base,
      plugins: pluginList,
      resolve: Object.keys(resolve ?? {}).length ? resolve : undefined,
      esbuild: mergeObjects(esbuildOverride, isProfile && profileKeepNames ? { keepNames: true } : undefined),
      test,
    };
  };
}
