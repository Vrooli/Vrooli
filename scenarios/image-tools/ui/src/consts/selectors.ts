import { createSelectorRegistry } from "@vrooli/ui-selectors";
import { librarySelectors } from "./selectors.library";

// A route is ready once its main control or content has mounted. The shell
// alone would also match an unloaded chunk or an error boundary.
const surface = {
  make: "tarazed-make",
  toolkit: "tarazed-toolkit",
  collections: "tarazed-collections",
  activity: "tarazed-activity",
  computer: "tarazed-computer",
  settings: "tarazed-settings",
  rules: "tarazed-rules",
} as const;

const registry = createSelectorRegistry({surface}, {}, librarySelectors);
export const selectors = registry.selectors;
export const selectorsManifest = registry.manifest;
