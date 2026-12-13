import { readFileSync } from "node:fs";

const baseContent = ["./index.html", "./src/**/*.{ts,tsx}"];
const libraryContent = "./node_modules/@vrooli/react-component-library/dist/**/*.js";
const rclTailwindTheme = JSON.parse(readFileSync(new URL("../../../scenarios/react-component-library/ui/src/theme/tailwind.theme.json", import.meta.url), "utf8"));
const appColors = rclTailwindTheme.colors;

if (!appColors || typeof appColors !== "object" || Array.isArray(appColors)) {
  throw new TypeError("RCL Tailwind theme must define semantic app colors");
}

function withOpacity(value) {
  if (typeof value !== "string" || !value.trim()) {
    throw new TypeError("Tailwind color values must be non-empty strings");
  }
  return ({ opacityValue } = {}) => opacityValue === undefined
    ? value
    : `color-mix(in srgb, ${value} calc(${opacityValue} * 100%), transparent)`;
}

function withProfileOpacity(value) {
  if (typeof value === "string") return value.includes("<alpha-value>") ? value : withOpacity(value);
  if (typeof value === "function") return value;
  if (Array.isArray(value)) return value.map(withProfileOpacity);
  if (value && typeof value === "object") {
    return Object.fromEntries(Object.entries(value).map(([key, child]) => [key, withProfileOpacity(child)]));
  }
  throw new TypeError("Tailwind color values must be strings, functions, arrays, or color maps");
}

export function scenarioTailwindConfig(profile = {}, extensions = {}) {
  if (!profile || typeof profile !== "object" || Array.isArray(profile)) {
    throw new TypeError("Tailwind profile must be an object");
  }
  if (!extensions || typeof extensions !== "object" || Array.isArray(extensions)) {
    throw new TypeError("Tailwind extensions must be an object");
  }
  const {
    extend = {},
    includeLibraryDist = false,
    htmlFile = baseContent[0],
    sourcePattern = baseContent[1],
    contentBeforeLibrary = [],
    contentAfterLibrary = [],
    content,
    colorOpacity = false,
    ...config
  } = profile;
  const resolvedContent = content ?? [
    htmlFile,
    sourcePattern,
    ...contentBeforeLibrary,
    ...(includeLibraryDist ? [libraryContent] : []),
    ...contentAfterLibrary,
  ];
  if (!Array.isArray(resolvedContent) || !resolvedContent.every((path) => typeof path === "string")) {
    throw new TypeError("Tailwind profile content must be an array of glob strings");
  }
  if (![contentBeforeLibrary, contentAfterLibrary].every((paths) =>
    Array.isArray(paths) && paths.every((path) => typeof path === "string"))) {
    throw new TypeError("Tailwind extra content must be arrays of glob strings");
  }
  if (typeof extend !== "object" || extend === null || Array.isArray(extend)) {
    throw new TypeError("Tailwind profile extend must be an object");
  }
  if (config.theme && (typeof config.theme !== "object" || Array.isArray(config.theme))) {
    throw new TypeError("Tailwind profile theme must be an object");
  }
  const profileTheme = config.theme;
  const profileExtend = profileTheme?.extend ?? extend;
  if (profileTheme && (typeof profileExtend !== "object" || profileExtend === null || Array.isArray(profileExtend))) {
    throw new TypeError("Tailwind profile theme.extend must be an object");
  }
  const profileColors = profileExtend.colors ?? {};
  if (extensions.plugins && !Array.isArray(extensions.plugins)) {
    throw new TypeError("Tailwind plugins must be an array");
  }
  if (extensions.presets && !Array.isArray(extensions.presets)) {
    throw new TypeError("Tailwind presets must be an array");
  }

  const callerThemeColors = profileTheme?.colors ?? {};
  if (typeof callerThemeColors !== "object" || callerThemeColors === null || Array.isArray(callerThemeColors)) {
    throw new TypeError("Tailwind profile theme.colors must be an object");
  }
  if (typeof profileColors !== "object" || profileColors === null || Array.isArray(profileColors)) {
    throw new TypeError(profileTheme ? "Tailwind profile theme.extend.colors must be an object" : "Tailwind profile colors must be an object");
  }
  if (colorOpacity && !Object.keys(profileColors).length && !Object.keys(callerThemeColors).length) {
    throw new TypeError("Tailwind opacity profile needs a colors map in extend or theme");
  }
  const defaultAppColors = Object.fromEntries(Object.entries(appColors)
    .filter(([name]) => !(name in callerThemeColors) && !(name in profileColors))
    .map(([name, value]) => [name, withOpacity(value)]));
  const resolvedColors = {
    ...defaultAppColors,
    ...profileColors,
  };
  const resolvedExtend = {
    ...profileExtend,
    ...(Object.keys(resolvedColors).length ? {
      colors: colorOpacity ? withProfileOpacity(resolvedColors) : resolvedColors,
    } : {}),
  };
  const resolvedTheme = profileTheme
    ? { ...profileTheme, extend: resolvedExtend }
    : { extend: resolvedExtend };

  return {
    ...config,
    content: [...resolvedContent],
    theme: resolvedTheme,
    plugins: extensions.plugins ?? config.plugins ?? [],
    ...(config.presets || extensions.presets ? { presets: extensions.presets ?? config.presets } : {}),
  };
}
