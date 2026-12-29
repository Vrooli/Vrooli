import { librarySelectors } from "./selectors.library";
/** Application selector definitions. Shared behavior lives in @vrooli/ui-selectors.
 * Run selector:manifest after editing these maps; UI builds regenerate the manifest.
 */

import { createSelectorRegistry, defineDynamicSelector, type LiteralSelectorTree, type DynamicSelectorTree } from "@vrooli/ui-selectors";
export { createSelectorRegistry, defineDynamicSelector } from "@vrooli/ui-selectors";

const literalSelectors = {
  app: {
    title: "app-title",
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
  // EXAMPLE-DOMAIN:notes START
  notes: {
    surface: "notes-surface",
    card: "notes-card",
    list: "notes-list",
    loading: "notes-loading",
    empty: "notes-empty",
    error: "notes-error",
    createButton: "notes-create-button",
    createdAt: "notes-created-at",
    attachmentCount: "notes-attachment-count",
    attachmentUpload: "notes-attachment-upload",
    attachmentFile: "notes-attachment-file",
    attachmentButton: "notes-attachment-button",
    attachmentStatus: "notes-attachment-status",
    measure: {
      card: "notes-measure-card",
      value: "notes-measure-value",
      loading: "notes-measure-loading",
      error: "notes-measure-error",
    },
  },
  // EXAMPLE-DOMAIN:notes END
  studio: {
    shell: "studio-shell",
    skip: "studio-skip",
    sidebar: "studio-sidebar",
    main: "studio-main",
    settingsLink: "studio-settings-link",
  },
  settingsPage: {
    themeSelect: "page-settings-theme",
    localeSelect: "page-settings-locale",
    motionSelect: "page-settings-motion",
  },
  pages: {
    concepts: "page-concepts",
    review: "page-review",
    bookshelf: "page-bookshelf",
    revisions: "page-revisions",
    notes: "page-notes", // EXAMPLE-DOMAIN:notes
    settings: "page-settings",
  },
  concepts: {
    list: "concepts-list",
    row: "concepts-row",
    wall: "concepts-wall",
    detail: "concepts-detail",
    versions: "concepts-versions",
    covers: "concepts-covers",
    cover: "concepts-cover",
    coverPrefer: "concepts-cover-prefer",
    reader: "concepts-reader",
    coverMark: "concepts-cover-mark",
    completeButton: "concepts-complete-button",
    completeConfirm: "concepts-complete-confirm",
  },
  feedback: {
    section: "feedback-section",
    sheet: "feedback-sheet",
    tabs: "feedback-tabs",
    dock: "feedback-dock",
    dockMark: "feedback-dock-mark",
    dockOpen: "feedback-dock-open",
    facets: "feedback-facets",
    composer: "feedback-composer",
    text: "feedback-text",
    tray: "feedback-tray",
    trayMark: "feedback-tray-mark",
    composerMark: "feedback-composer-mark",
    filePicker: "feedback-file-picker",
    verdict: "feedback-verdict",
    ratingsToggle: "feedback-ratings-toggle",
    ratingsPanel: "feedback-ratings-panel",
    send: "feedback-send",
    status: "feedback-status",
    markToggle: "feedback-mark-toggle",
    attachLeaf: "feedback-attach-leaf",
    thread: "feedback-thread",
    finding: "feedback-finding",
    flag: "feedback-flag",
    flags: "feedback-flags",
    related: "feedback-related",
  },
  production: {
    record: "production-record",
    check: "production-check",
  },
  ledger: {
    surface: "ledger-surface",
    flags: "ledger-flags",
    causes: "ledger-causes",
    cause: "ledger-cause",
    trust: "ledger-trust",
  },
  shelf: {
    surface: "shelf-surface",
    index: "shelf-index",
    shelf: "shelf-shelf",
    group: "shelf-group",
    book: "shelf-book",
  },
  book: {
    detail: "book-detail",
    listings: "book-listings",
    analytics: "book-analytics",
    events: "book-events",
    reopen: "book-reopen",
  },
  errorBoundary: {
    root: "error-boundary-root",
    retryButton: "error-boundary-retry",
  },
} satisfies LiteralSelectorTree;

const dynamicSelectorDefinitions = {
  studio: {
    sectionTab: defineDynamicSelector({
      description: "Sidebar section link by section id",
      testIdPattern: "studio-section-${section}",
      params: { section: { type: "enum", values: ["concepts", "review", "library", "request", "bookshelf"] as const } },
    }),
    phoneTab: defineDynamicSelector({
      description: "Phone tab-bar item by destination",
      testIdPattern: "studio-phone-${section}",
      params: { section: { type: "enum", values: ["concepts", "review", "library", "request", "bookshelf"] as const } },
    }),
  },
  feedback: {
    tab: defineDynamicSelector({
      description: "Review panel tab by id",
      testIdPattern: "feedback-tab-${tab}",
      params: { tab: { type: "string" } },
    }),
    ratingSlider: defineDynamicSelector({
      description: "Rating slider by aspect id (overall or a facet id from config/quality.json)",
      testIdPattern: "feedback-rating-${aspect}",
      params: { aspect: { type: "string" } },
    }),
    ratingReference: defineDynamicSelector({
      description: "What an aspect scored on the earlier version, shown under its rating slider",
      testIdPattern: "feedback-rating-reference-${aspect}",
      params: { aspect: { type: "string" } },
    }),
  },
  shelf: {
    grouping: defineDynamicSelector({
      description: "Bookshelf arrangement choice by grouping id from config/portfolio.json",
      testIdPattern: "shelf-grouping-${id}",
      params: { id: { type: "string" } },
    }),
  },
  book: {
    lifecycle: defineDynamicSelector({
      description: "Book lifecycle choice by lifecycle id from config/portfolio.json",
      testIdPattern: "book-lifecycle-${id}",
      params: { id: { type: "string" } },
    }),
  },
} satisfies DynamicSelectorTree;

const registry = createSelectorRegistry(literalSelectors, dynamicSelectorDefinitions, librarySelectors);

export const selectors = registry.selectors;
export type Selectors = typeof selectors;
export const selectorsManifest = registry.manifest;
