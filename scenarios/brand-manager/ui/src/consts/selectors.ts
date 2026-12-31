import { createSelectorRegistry } from "@vrooli/ui-selectors";
import { librarySelectors } from "./selectors.library";
export { librarySelectors };
const registry = createSelectorRegistry(
  {
    app: { title: "app-title", main: "manual-page", message: "save-message" },
    brands: { createButton: "brands-create-button", search: "library-search" },
    navigation: {
      desktop: "desktop-nav",
      mobile: "phone-nav",
      settings: "settings-button",
    },
  },
  {},
  librarySelectors,
);
export const selectors = registry.selectors;
export const selectorsManifest = registry.manifest;
