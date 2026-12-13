import { librarySelectors } from "./selectors.library";
export { librarySelectors };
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
  layout: {
    // The library AppShell derives every part id from the root id it is given.
    shell: "layout-shell",
    navigation: "layout-shell-navigation",
    tabs: "layout-shell-tabs",
    main: "layout-shell-main",
    brand: "layout-shell-brand",
    skip: "layout-shell-skip",
  },
  settingsPage: {
    themeSelect: "page-settings-theme",
    localeSelect: "page-settings-locale",
  },
  calendarMonth: {
    monthView: "calendar-month-view",
    mobileMore: "calendar-month-mobile-more",
    grid: "calendar-month-grid",
    emptyState: "calendar-empty-state",
    previousMonth: "calendar-month-previous",
    nextMonth: "calendar-month-next",
    addFirstInMonth: "calendar-add-first-in-month",
    event: "calendar-event",
    timedEvent: "calendar-timed-event",
    editor: "calendar-event-editor",
    revisionHeading: "calendar-event-revision",
    message: "calendar-event-message",
    eventTitle: "calendar-event-title",
    eventSubject: "calendar-event-subject",
    exclusiveEndDate: "calendar-event-end-exclusive",
    allDayToggle: "calendar-event-all-day",
    eventStartInstant: "calendar-event-start-instant",
    eventEndInstant: "calendar-event-end-instant",
    createButton: "calendar-event-create",
    saveButton: "calendar-event-save",
    checkStatus: "calendar-event-check-status",
    closeButton: "calendar-event-close",
  },
  pages: {
    dashboard: "page-today",
    today: "page-today",
    plan: "page-plan",
    goals: "page-goals",
    focus: "page-focus",
    review: "page-review",
    settings: "page-settings",
  },
  todayCapture: {
    trigger: "today-capture-trigger",
    title: "today-capture-title",
    minutes: "today-capture-minutes",
    submit: "today-capture-submit",
  },
  planPage: {
    openPlacement: "plan-placement-open",
    previewPlacement: "plan-preview-placement",
    startTime: "plan-start-time-control",
    placementProposal: "plan-placement-proposal",
    placementApply: "plan-placement-apply",
    backlogProposal: "plan-backlog-proposal",
    backlogPreview: "plan-backlog-preview",
    backlogApply: "plan-backlog-apply",
  },
  errorBoundary: {
    root: "error-boundary-root",
    retryButton: "error-boundary-retry",
  },
} satisfies LiteralSelectorTree;

const dynamicSelectorDefinitions = {
  calendarMonth: {
    eventByTitle: defineDynamicSelector({
      description: "Calendar event by its visible title",
      selectorPattern: '[data-testid="calendar-event"][data-event-title="${title}"]',
      params: { title: { type: "string" } },
    }),
  },
  layout: {
    navLink: defineDynamicSelector({
      description: "Primary navigation link by canonical nav key; the phone tab derives `-tab` from the same id",
      testIdPattern: "layout-nav-${key}",
      params: {
        key: {
          type: "enum",
          values: [
            "dashboard",
            "plan",
            "goals",
            "focus",
            "review",
            "search",
            "settings",
          ] as const,
        },
      },
    }),
    navTab: defineDynamicSelector({
      description: "Phone tab-bar item by canonical nav key",
      testIdPattern: "layout-nav-${key}-tab",
      params: {
        key: {
          type: "enum",
        values: [
            "dashboard",
            "plan",
            "goals",
            "focus",
            "review",
            "settings",
          ] as const,
        },
      },
    }),
  },
  settingsPage: {
    themeOption: defineDynamicSelector({
      description: "Appearance choice by canonical theme value",
      testIdPattern: "page-settings-theme-option-${choice}",
      params: {
        choice: { type: "enum", values: ["auto", "day", "night"] as const },
      },
    }),
  },
} satisfies DynamicSelectorTree;

const registry = createSelectorRegistry(literalSelectors, dynamicSelectorDefinitions, librarySelectors);

export const selectors = registry.selectors;
export type Selectors = typeof selectors;
export const selectorsManifest = registry.manifest;
