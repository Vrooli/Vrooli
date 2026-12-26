import { createSelectorRegistry, defineDynamicSelector } from "@vrooli/ui-selectors";
import { librarySelectors } from "./selectors.library";

const street = {
  heading: "street-heading",
  apps: "app-tray",
  door: "shop-door",
  needs: "needs",
  add: "add-app",
};
const picker = { search: "app-search" };

// The same anonymous observer can run on a public tunnel or a local workspace.
// Keep the signed-in selectors strict for authenticated journeys.
function entry(testId: string, locked: string) {
  return defineDynamicSelector({
    description: `Inspect ${testId} or the workspace access prompt`,
    selectorPattern: `[data-testid="${testId}"], .sky.locked .sh ${locked}`,
  });
}

const registry = createSelectorRegistry(
  { street, picker, shop: { heading: "shop-heading" } },
  {
    entry: {
      heading: entry(street.heading, "h1"),
      apps: entry(street.apps, "p"),
      needs: entry(street.needs, "button"),
      search: entry(picker.search, "button"),
    },
  },
  librarySelectors,
);

export const selectors = registry.selectors;
export type Selectors = typeof selectors;
export const selectorsManifest = registry.manifest;
