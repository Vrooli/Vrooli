import { librarySelectors } from "./selectors.library";
export { librarySelectors };
/** Application selector definitions. Shared behavior lives in @vrooli/ui-selectors.
 * Run selector:manifest after editing these maps; UI builds regenerate the manifest.
 */
import { LOCALE_CODES } from "../i18n/locales";

import { createSelectorRegistry, defineDynamicSelector, type LiteralSelectorTree, type DynamicSelectorTree } from "@vrooli/ui-selectors";
export { createSelectorRegistry, defineDynamicSelector } from "@vrooli/ui-selectors";

const literalSelectors = {
  studio: {
    dashboardHeading: "dashboard-heading",
    jobsHeading: "jobs-heading",
    stylesHeading: "styles-heading",
    subject: "variation-subject",
    documentTitle: "document-title",
    status: "library-status",
    draft: "intake-draft",
    file: "intake-file",
    panel: "settings-panel",
    section: "settings-section",
    setName: "training-set-name",
    projectRetry: "project-retry",
    reviewRetry: "review-retry",
    editorRetry: "editor-retry",
    settings: "studio-settings",
    training: "studio-training",
    project: "studio-project",
    intake: "studio-intake",
    lookup: "studio-lookup",
    library: "studio-library",
    navigation: "studio-navigation",
    newPiece: "studio-new",
    search: "studio-search",
    menu: "studio-menu",
    theme: "studio-theme",
  },
  app: {
    title: "app-title",
    eyebrow: "app-eyebrow",
    description: "app-description",
  },
  health: {
    card: "health-card",
    loading: "health-loading",
    error: "health-error",
    statusValue: "health-status-value",
    serviceValue: "health-service-value",
    timestampValue: "health-timestamp-value",
    refreshButton: "health-refresh-button",
    refreshCount: "health-refresh-count",
  },
  notifications: {
    summary: "notifications-summary",
  },
  layout: {
    shell: "layout-shell",
  },
  theme: {
    switcher: "theme-switcher",
    select: "theme-select",
  },
  pages: {
    classic: "page-classic",
    dashboard: "page-dashboard",
    settings: "page-settings",
    variation: "page-variation",
    styles: "page-styles",
    document: "page-document",
    declarations: "page-declarations",
    jobs: "page-jobs",
    review: "page-review",
  },
  errorBoundary: {
    root: "error-boundary-root",
    retryButton: "error-boundary-retry",
  },
} satisfies LiteralSelectorTree;

const dynamicSelectorDefinitions = {
  layout: {
    navLink: defineDynamicSelector({
      description: "Navigation link by canonical nav key",
      testIdPattern: "layout-nav-link-${key}",
      params: {
        key: {
          type: "enum",
          values: [
            "dashboard",
            "jobs",
            "review",
            "settings",
          ] as const,
        },
      },
    }),

  },
  settingsPage: {
    themeOption: defineDynamicSelector({
      description: "Theme choice radio button on the settings page",
      testIdPattern: "page-settings-theme-${choice}",
      params: { choice: { type: "enum", values: ["light", "dark", "system"] as const } },
    }),
    localeOption: defineDynamicSelector({
      description: "Locale choice radio button on the settings page",
      testIdPattern: "page-settings-locale-${code}",
      params: { code: { type: "enum", values: LOCALE_CODES } },
    }),
  },
} satisfies DynamicSelectorTree;

const registry = createSelectorRegistry(literalSelectors, dynamicSelectorDefinitions, librarySelectors);

export const selectors = registry.selectors;
export type Selectors = typeof selectors;
export const selectorsManifest = registry.manifest;
