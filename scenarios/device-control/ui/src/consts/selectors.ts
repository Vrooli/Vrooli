import { librarySelectors } from "./selectors.library";
export { librarySelectors };
/** Application selector definitions. Shared behavior lives in @vrooli/ui-selectors.
 * Run selector:manifest after editing these maps; UI builds regenerate the manifest.
 */
import { LOCALE_CODES } from "../i18n/locales";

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
    identity: "health-build-identity",
    selectedBuildIdentityValue: "health-selected-build-identity",
    artifactBuildIdentityValue: "health-artifact-build-identity",
    refreshButton: "health-refresh-button",
    refreshCount: "health-refresh-count",
  },
  layout: {
    shell: "layout-shell",
    topBar: "layout-top-bar",
    nav: "layout-nav",
    main: "layout-main",
  },
  theme: {
    select: "theme-select",
  },
  pages: {
    devices: "page-devices",
    live: "page-live",
    ownerAccess: "studio-access",
    explore: "explore-example",
    example: "local-example",
    examplePlay: "example-play",
    exampleReset: "example-reset",
    tour: "welcome-tour",
    tourPlay: "welcome-tour-play",
    tourReset: "welcome-tour-reset",
    welcome: "connect-first-device",
    inventory: "device-inventory",
    connect: "connect-device",
    chooseAndroid: "connect-android",
    chooseBrowser: "connect-browser",
    openBrowser: "open-browser",
    chooseEmulator: "connect-emulator",
    launchGuest: "launch-guest",
    openGuest: "open-guest",
    closeGuest: "close-guest",
    confirmCloseGuest: "confirm-close-guest",
    approveGuest: "approve-guest",
    reprobe: "check-connection",
    onboardingReport: "onboarding-report",
    discovery: "service-discovery",
    discoveryList: "service-discovery-list",
    pairDialog: "pair-form",
    pairPin: "pair-code",
    acquire: "control-toggle",
    wake: "wake-screen",
    unlockMethod: "unlock-method",
    lock: "lock-device",
    unlockSave: "unlock-save",
    record: "record-toggle",
    openActivity: "open-activity",
    stopSession: "stop-session",
    confirmStop: "confirm-stop",
    library: "page-library",
    editor: "program-editor",
    runs: "page-runs",
    schedules: "page-schedules",
    benchmarks: "page-benchmarks",
    sessions: "page-sessions",
    review: "program-review",
    reviewTest: "program-review-test",
    runReport: "run-report",
    repairDraft: "repair-draft",
    audit: "device-activity",
    settings: "page-settings",
    account: "studio-account",
    deviceDetail: "page-device-detail",
    deviceCapabilityMatrix: "device-capability-matrix",
    deviceIdentityClaims: "device-identity-claims",
    deviceTransport: "device-transport",
    deviceSessionHistory: "device-session-history",
    deviceRemotePanel: "device-remote-panel",
    deviceMediaPanel: "device-media-panel",
    devicePropertyPanel: "device-property-panel",
    deviceSensorPanel: "device-sensor-panel",
    deviceLogPanel: "device-log-panel",
    deviceLiveView: "device-live-view",
    deviceNowPlaying: "device-now-playing",
  },
  errorBoundary: {
    root: "error-boundary-root",
    retryButton: "error-boundary-retry",
  },
} satisfies LiteralSelectorTree;

const dynamicSelectorDefinitions = {
  layout: {
    link: defineDynamicSelector({
      description: "Primary destination",
      testIdPattern: "layout-nav-link-${key}",
      params: { key: { type: "enum", values: ["devices", "live", "library", "runs", "schedules", "benchmarks", "sessions", "settings"] as const } },
    }),
  },
  settingsPage: {
    themeOption: defineDynamicSelector({
      description: "Theme option on the settings page",
      testIdPattern: "page-settings-theme-${choice}",
      params: { choice: { type: "enum", values: ["light", "dark", "system"] as const } },
    }),
    localeOption: defineDynamicSelector({
      description: "Language option on the settings page",
      testIdPattern: "page-settings-locale-${code}",
      params: { code: { type: "enum", values: LOCALE_CODES } },
    }),
  },
} satisfies DynamicSelectorTree;

const registry = createSelectorRegistry(literalSelectors, dynamicSelectorDefinitions, librarySelectors);

export const selectors = registry.selectors;
export type Selectors = typeof selectors;
export const selectorsManifest = registry.manifest;
