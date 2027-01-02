import { createSelectorRegistry, type DynamicSelectorTree, type LiteralSelectorTree } from "@vrooli/ui-selectors";
import { librarySelectors } from "./selectors.library";

/** Where tests and browser flows take hold. Everything else is found by its words, as a person does.
 * Run selector:manifest after editing. Builds do it by themselves.
 */
const literalSelectors = {
  shell: {
    skip: "shell-skip",
    nav: "shell-nav",
    panel: "shell-panel",
    computer: "shell-computer",
    world: "shell-world",
  },
  apps: {
    find: "apps-find",
    more: "apps-more-find",
  },
  first: {
    next: "first-next",
  },
  keys: {
    find: "keys-find",
    paste: "keys-paste",
    pick: "keys-pick-find",
    starts: "keys-starts-find",
    outside: "keys-outside-find",
  },
  computers: {
    answer: "computers-answer",
  },
  rules: {
    find: "rules-find",
  },
  advanced: {
    find: "advanced-find",
  },
  parts: {
    find: "parts-find-tool",
  },
} satisfies LiteralSelectorTree;

const dynamicSelectors = {} satisfies DynamicSelectorTree;

const registry = createSelectorRegistry(literalSelectors, dynamicSelectors, librarySelectors);

export const selectors = registry.selectors;
export type Selectors = typeof selectors;
export const selectorsManifest = registry.manifest;
