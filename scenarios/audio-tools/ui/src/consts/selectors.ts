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
  locale: {
    switcher: "locale-switcher",
  },
  errorBoundary: {
    root: "error-boundary-root",
    retryButton: "error-boundary-retry",
  },
  diagnostics: {
    suiteRun: "suite-run",
    suiteLastRun: "suite-last-run",
  },
  streamConfig: {
    enginePicker: "stream-config-engine-picker",
    switchPrompt: "stream-config-switch-prompt",
    confirmSwitch: "stream-config-confirm-switch",
    cancelSwitch: "stream-config-cancel-switch",
    stallRejectsInput: "stream-config-stall-rejects-input",
    saveOverlap: "stream-config-save-overlap",
    denoiseEnabled: "stream-config-denoise-enabled",
    saveDenoise: "stream-config-save-denoise",
  },
  dictationStudio: {
    reviewAudio: "dictation-review-audio",
    modeFree: "dictation-mode-free",
    modeScripted: "dictation-mode-scripted",
    recordStart: "dictation-record-start",
    recordCancel: "dictation-record-cancel",
    recordState: "dictation-record-state",
		streamStatus: "dictation-stream-status",
		recordError: "dictation-record-error",
    audioMeter: "dictation-audio-meter",
    turnDetails: "dictation-turn-details",
    turnCaptureStatus: "dictation-turn-capture-status",
    turnSentStatus: "dictation-turn-sent-status",
    turnDoneStatus: "dictation-turn-done-status",
    turnDoneReady: "dictation-turn-done-ready",
    turnProcessedStatus: "dictation-turn-processed-status",
    turnProcessedReady: "dictation-turn-processed-ready",
    exportDiagnostic: "dictation-export-diagnostic",
    interimTranscript: "dictation-interim-transcript",
    finalTranscript: "dictation-final-transcript",
    transcriptEditor: "dictation-transcript-editor",
    tagInput: "dictation-tag-input",
    saveClip: "dictation-save-clip",
    corpusList: "dictation-corpus-list",
    routeEvidence: "dictation-route-evidence",
    promptInput: "dictation-prompt-input",
    scriptPicker: "dictation-script-picker",
    scriptDetails: "dictation-script-details",
    startExperiment: "dictation-start-experiment",
    compareResults: "dictation-compare-results",
  },
  wakeWord: {
    label: "wake-word-label",
    threshold: "wake-word-threshold",
    record: "wake-word-record",
    save: "wake-word-save",
    delete: "wake-word-delete",
    sampleCount: "wake-word-sample-count",
    test: "wake-word-test",
    testSimilar: "wake-word-test-similar",
    testStatus: "wake-word-test-status",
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
  locale: {
    toggle: defineDynamicSelector({
      description: "Locale toggle button by language code",
      testIdPattern: "locale-toggle-${code}",
      params: { code: { type: "enum", values: LOCALE_CODES } },
    }),
  },
  speakerAdmin: {
    profileName: defineDynamicSelector({
      description: "Speaker profile display-name cell by profile id",
      testIdPattern: "speaker-profile-name-${id}",
      params: { id: { type: "string" } },
    }),
    profileModel: defineDynamicSelector({
      description: "Speaker profile model cell by profile id",
      testIdPattern: "speaker-profile-model-${id}",
      params: { id: { type: "string" } },
    }),
    clipRow: defineDynamicSelector({
      description: "Enrollment clip row by clip id",
      testIdPattern: "speaker-clip-row-${id}",
      params: { id: { type: "string" } },
    }),
  },
  streamConfig: {
    engineRow: defineDynamicSelector({
      description: "Selectable STT engine row by engine id",
      testIdPattern: "engine-row-${id}",
      params: { id: { type: "string" } },
    }),
    engineSelect: defineDynamicSelector({
      description: "Select-engine button by engine id",
      testIdPattern: "engine-select-${id}",
      params: { id: { type: "string" } },
    }),
  },
  wakeWord: {
    sampleRow: defineDynamicSelector({
      description: "Recorded wake-word sample row by index",
      testIdPattern: "wake-word-sample-${index}",
      params: { index: { type: "string" } },
    }),
  },
  dictationStudio: {
    clipRow: defineDynamicSelector({
      description: "Corpus clip row by clip id",
      testIdPattern: "dictation-clip-row-${id}",
      params: { id: { type: "string" } },
    }),
    clipDelete: defineDynamicSelector({
      description: "Delete-clip button by clip id",
      testIdPattern: "dictation-clip-delete-${id}",
      params: { id: { type: "string" } },
    }),
  },
} satisfies DynamicSelectorTree;

const registry = createSelectorRegistry(literalSelectors, dynamicSelectorDefinitions, librarySelectors);

export const selectors = registry.selectors;
export type Selectors = typeof selectors;
export const selectorsManifest = registry.manifest;
