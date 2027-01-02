import manifest from "./selectors.manifest.json";

export { librarySelectors } from "./selectors.library";
export const selectorsManifest = manifest;
export const selectors = Object.fromEntries(
  Object.entries(manifest.selectors).map(([key, binding]) => [key, binding.selector])
);
