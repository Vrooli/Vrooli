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
  trust: {
    asks: { panel: "trust-asks" },
    limit: { panel: "trust-limit", level: "trust-limit-level" },
  },
    fleet: {
    panel: "fleet-panel",
    loading: "fleet-loading",
    error: "fleet-error",
    empty: "fleet-empty",
    list: "fleet-list",
    failedOnboardings: "fleet-failed-onboardings",
    bridgeReadiness: "fleet-bridge-readiness",
    machineLifecycle: "machine-lifecycle-panel",
    management: "fleet-node-management",
    managementNameInput: "fleet-node-management-name",
    pairing: {
      disclosure: "fleet-pairing-disclosure",
      form: "fleet-pairing-form",
      nameInput: "fleet-pairing-name",
      profile: "fleet-pairing-profile",
      submit: "fleet-pairing-submit",
      error: "fleet-pairing-error",
      result: "fleet-pairing-result",
      code: "fleet-pairing-code",
      copy: "fleet-pairing-copy",
      unixCommand: "fleet-pairing-unix-command",
      windowsCommand: "fleet-pairing-windows-command",
      copyUnixCommand: "fleet-pairing-copy-unix-command",
      copyWindowsCommand: "fleet-pairing-copy-windows-command",
      nodeCommandEndpointRequired: "fleet-pairing-node-command-endpoint-required",
    },
    pairingRequests: {
      panel: "fleet-pairing-requests",
    },
    addMachine: {
      panel: "fleet-add-machine",
      joinTab: "fleet-add-machine-join-tab",
      sshTab: "fleet-add-machine-ssh-tab",
    },
    firewall: {
      actions: "fleet-firewall-actions",
      observed: "fleet-firewall-observed",
      message: "fleet-firewall-message",
      ipInput: "fleet-firewall-ip-input",
    },
    join: {
      panel: "fleet-join-panel",
      os: "fleet-join-os",
      nodeName: "fleet-join-node-name",
      profile: "fleet-join-profile",
      controlPlaneUrl: "fleet-join-control-plane-url",
      command: "fleet-join-command",
      copy: "fleet-join-copy",
      endpointRequired: "fleet-join-endpoint-required",
      review: "fleet-join-review",
      reviewTitle: "fleet-join-review-title",
      connectionHelpToggle: "fleet-join-connection-help-toggle",
      suggestedAddress: "fleet-join-suggested-address",
      useSuggestedAddress: "fleet-join-use-suggested-address",
    },
    onboard: {
      form: "fleet-onboard-form",
      addNode: "fleet-onboard-add-node",
      stepIndicator: "fleet-onboard-step-indicator",
      next: "fleet-onboard-next",
      back: "fleet-onboard-back",
      moreToggle: "fleet-onboard-more-toggle",
      advancedToggle: "fleet-onboard-advanced-toggle",
      host: "fleet-onboard-host",
      user: "fleet-onboard-user",
      port: "fleet-onboard-port",
      name: "fleet-onboard-name",
      password: "fleet-onboard-password",
      passwordToggle: "fleet-onboard-password-toggle",
      capabilities: "fleet-onboard-capabilities",
      revision: "fleet-onboard-revision",
      provisionSudo: "fleet-onboard-provision-sudo",
      controlPlaneUrl: "fleet-onboard-control-plane-url",
      setupPreset: "fleet-onboard-setup-preset",
      cliCommand: "fleet-onboard-cli-command",
      copyCliCommand: "fleet-onboard-copy-cli-command",
      sourceWorkingTree: "fleet-onboard-source-working-tree",
      sourceWarning: "fleet-onboard-source-warning",
      sourceSummary: "fleet-onboard-source-summary",
      submit: "fleet-onboard-submit",
      error: "fleet-onboard-error",
      progress: "fleet-onboard-progress",
      steps: "fleet-onboard-steps",
      success: "fleet-onboard-success",
      failure: "fleet-onboard-failure",
      failureOutput: "fleet-onboard-failure-output",
      failureOutputToggle: "fleet-onboard-failure-output-toggle",
    },
  },
  runs: {
    panel: "runs-panel",
    loading: "runs-loading",
    error: "runs-error",
    empty: "runs-empty",
    list: "runs-list",
    detail: "runs-detail",
    output: "runs-output",
    artifacts: "runs-artifacts",
  },
  notifications: {
    summary: "notifications-summary",
  },
  locale: {
    switcher: "locale-switcher",
  },
  layout: {
    shell: "layout-shell",
  },
  theme: {
    switcher: "theme-switcher",
    select: "theme-select",
  },
  pages: {
    dashboard: "page-dashboard",
    runs: "page-runs",
    settings: "page-settings",
    sessions: "page-sessions",
    rollouts: "page-rollouts",
    trust: "page-trust",
    setup: "page-setup",
  },
  errorBoundary: {
    root: "error-boundary-root",
    retryButton: "error-boundary-retry",
  },
  session: {
    signInScreen: "session-sign-in-screen",
    firstTimeNote: "session-first-time-note",
    restore: {
      status: "session-restore-status",
      retry: "session-restore-retry",
    },
    owner: {
      panel: "session-owner-panel",
      status: "session-owner-status",
      signOutButton: "session-owner-sign-out",
    },
    topbar: {
      status: "session-topbar-status",
      signOut: "session-topbar-sign-out",
    },
    login: {
      form: "session-login-form",
      tabSignIn: "session-login-tab-signin",
      tabCreate: "session-login-tab-create",
      emailInput: "session-login-email",
      passwordInput: "session-login-password",
      usernameInput: "session-login-username",
      submit: "session-login-submit",
      error: "session-login-error",
      retryEnrollmentSave: "session-login-retry-enrollment-save",
    },
  },
} satisfies LiteralSelectorTree;

// Per-locale toggle test IDs are emitted by `locale.toggle({ code })` below.
// We deliberately do NOT also declare static `toggleEn` / `toggleJa` literals —
// the dynamic form is the single source of truth, and duplicating it here would
// drift the moment a new locale is added to LOCALE_CODES.
//
// `code` is constrained to `LOCALE_CODES` so `selectors.locale.toggle({ code: "fr" })`
// is a TypeScript error when "fr" isn't a supported locale. The runtime enum
// validation in `normalizeParams` provides the same guarantee at call time.
const dynamicSelectorDefinitions = {
  trust: {
    asks: {
      row: defineDynamicSelector({ description: "Question from another computer by id", testIdPattern: "trust-ask-row-${id}", params: { id: { type: "string" } } }),
      allow: defineDynamicSelector({ description: "Say yes to a question by id", testIdPattern: "trust-ask-allow-${id}", params: { id: { type: "string" } } }),
      refuse: defineDynamicSelector({ description: "Say no to a question by id", testIdPattern: "trust-ask-refuse-${id}", params: { id: { type: "string" } } }),
    },
  },
  fleet: {
    row: defineDynamicSelector({ description: "Fleet node row by id", testIdPattern: "fleet-row-${id}", params: { id: { type: "string" } } }),
    jobs: defineDynamicSelector({ description: "Fleet node jobs by id", testIdPattern: "fleet-jobs-${id}", params: { id: { type: "string" } } }),
    revoke: defineDynamicSelector({ description: "Fleet revoke action by id", testIdPattern: "fleet-revoke-${id}", params: { id: { type: "string" } } }),
    onboardRemove: defineDynamicSelector({ description: "Onboarding remove action by id", testIdPattern: "fleet-onboard-remove-${id}", params: { id: { type: "string" } } }),
    onboardRetry: defineDynamicSelector({ description: "Onboarding retry action by id", testIdPattern: "fleet-onboard-retry-${id}", params: { id: { type: "string" } } }),
    onboardViewLogs: defineDynamicSelector({ description: "Onboarding logs action by id", testIdPattern: "fleet-onboard-view-logs-${id}", params: { id: { type: "string" } } }),
    machineLifecycleRow: defineDynamicSelector({ description: "Machine lifecycle row by id", testIdPattern: "machine-lifecycle-row-${id}", params: { id: { type: "string" } } }),
    onboardStep: defineDynamicSelector({ description: "Onboarding step by step id", testIdPattern: "fleet-onboard-step-${step}", params: { step: { type: "string" } } }),
    pairingRequests: {
      row: defineDynamicSelector({ description: "Pairing request row by id", testIdPattern: "fleet-pairing-request-row-${id}", params: { id: { type: "string" } } }),
      id: defineDynamicSelector({ description: "Pairing request id by request id", testIdPattern: "fleet-pairing-request-id-${id}", params: { id: { type: "string" } } }),
      words: defineDynamicSelector({ description: "Pairing request words by id", testIdPattern: "fleet-pairing-request-words-${id}", params: { id: { type: "string" } } }),
      approvalCommand: defineDynamicSelector({ description: "Pairing request owner approval command by id", testIdPattern: "fleet-pairing-request-approval-command-${id}", params: { id: { type: "string" } } }),
      approvalCommandCopy: defineDynamicSelector({ description: "Pairing request owner approval command copy action by id", testIdPattern: "fleet-pairing-request-approval-command-copy-${id}", params: { id: { type: "string" } } }),
      wordsMatch: defineDynamicSelector({ description: "Pairing request word match by id", testIdPattern: "fleet-pairing-request-words-match-${id}", params: { id: { type: "string" } } }),
      sameComputer: defineDynamicSelector({ description: "Pairing request same-computer choice by id", testIdPattern: "fleet-pairing-request-same-computer-${id}", params: { id: { type: "string" } } }),
      preset: defineDynamicSelector({ description: "Pairing request preset by id", testIdPattern: "fleet-pairing-request-preset-${id}", params: { id: { type: "string" } } }),
      approve: defineDynamicSelector({ description: "Pairing request approve action by id", testIdPattern: "fleet-pairing-request-approve-${id}", params: { id: { type: "string" } } }),
      reject: defineDynamicSelector({ description: "Pairing request reject action by id", testIdPattern: "fleet-pairing-request-reject-${id}", params: { id: { type: "string" } } }),
      error: defineDynamicSelector({ description: "Pairing request error by id", testIdPattern: "fleet-pairing-request-error-${id}", params: { id: { type: "string" } } }),
    },
  },
  runs: {
    row: defineDynamicSelector({ description: "Run row by id", testIdPattern: "runs-row-${id}", params: { id: { type: "string" } } }),
    view: defineDynamicSelector({ description: "Run view action by id", testIdPattern: "runs-view-${id}", params: { id: { type: "string" } } }),
    cancel: defineDynamicSelector({ description: "Run cancel action by id", testIdPattern: "runs-cancel-${id}", params: { id: { type: "string" } } }),
    artifact: defineDynamicSelector({ description: "Run artifact by run id and index", testIdPattern: "runs-artifact-${id}-${index}", params: { id: { type: "string" }, index: { type: "number" } } }),
  },
  locale: {
    toggle: defineDynamicSelector({
      description: "Locale toggle button by language code",
      testIdPattern: "locale-toggle-${code}",
      params: { code: { type: "enum", values: LOCALE_CODES } },
    }),
  },
  layout: {
    navLink: defineDynamicSelector({
      description: "App shell navigation link by canonical nav key",
      testIdPattern: "layout-nav-link-${key}",
      params: {
        key: {
          type: "enum",
          values: [
            "dashboard",
            "runs",
            "settings",
            "sessions",
            "rollouts",
            "trust",
            "setup",          ] as const,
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
