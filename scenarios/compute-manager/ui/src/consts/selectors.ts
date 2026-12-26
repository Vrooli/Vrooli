import { librarySelectors } from "./selectors.library";
export { librarySelectors };
/** Application selector definitions. Shared behavior lives in @vrooli/ui-selectors.
 * Run selector:manifest after editing these maps; UI builds regenerate the manifest.
 */

import { createSelectorRegistry, defineDynamicSelector, type LiteralSelectorTree, type DynamicSelectorTree } from "@vrooli/ui-selectors";
export { createSelectorRegistry, defineDynamicSelector } from "@vrooli/ui-selectors";

const literalSelectors = {
  layout: {
    main: "layout-main",
    brand: "layout-brand",
    navigation: "layout-navigation",
    activity: "layout-activity",
    theme: "layout-theme",
  },
  home: {
    attention: "home-attention",
    computers: "home-computers",
    idle: "home-idle",
    search: "home-search",
    loading: "home-loading",
    begin: "home-begin",
  },
  computer: {
    state: "computer-state",
    problems: "computer-problems",
    readings: "computer-readings",
    tasks: "computer-tasks",
    pay: "computer-pay",
    end: "computer-end",
  },
  more: {
    offers: "more-offers",
    alreadyHere: "more-already-here",
  },
  costs: {
    soFar: "costs-so-far",
    chart: "costs-chart",
    savings: "costs-savings",
    rows: "costs-rows",
  },
  accounts: {
    providers: "accounts-providers",
    watcher: "accounts-watcher",
    limit: "accounts-limit",
    agents: "accounts-agents",
    language: "accounts-language",
  },
  account: {
    providers: "account-providers",
  },
  watcher: {
    choices: "watcher-choices",
  },
  errorBoundary: {
    root: "error-boundary-root",
    retryButton: "error-boundary-retry",
  },
} satisfies LiteralSelectorTree;

const dynamicSelectorDefinitions = {
  layout: {
    navLink: defineDynamicSelector({
      description: "A page in the main navigation, at the top on a computer and at the bottom on a phone",
      testIdPattern: "layout-nav-${key}",
      params: {
        key: {
          type: "enum",
          values: ["home", "more", "costs", "accounts"] as const,
        },
      },
    }),
  },
} satisfies DynamicSelectorTree;

const registry = createSelectorRegistry(literalSelectors, dynamicSelectorDefinitions, librarySelectors);

export const selectors = registry.selectors;
export type Selectors = typeof selectors;
export const selectorsManifest = registry.manifest;
