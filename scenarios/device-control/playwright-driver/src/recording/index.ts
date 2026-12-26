/** Public browser recording operations. */
export type {
  TimelineEntry,
  RawBrowserEvent,
  RawSelectorSet,
  RawSelectorCandidate,
  RawElementMeta,
  ConversionContext,
} from './types';

export {
  rawBrowserEventToTimelineEntry,
  timelineEntryToJson,
  createNavigateTimelineEntry,
  TimelineEntrySchema,
  ActionType,
} from './types';

// Domain types from proto
export type {
  BoundingBox,
  Point,
  SelectorCandidate,
  ElementMeta,
} from './types';
export { SelectorType } from './types';

// =============================================================================
// RECORDING-SPECIFIC TYPES
// =============================================================================

export type { SelectorGeneratorOptions } from './types';
export { DEFAULT_SELECTOR_OPTIONS } from './types';

// =============================================================================
// STATE MACHINE (Single Source of Truth)
// =============================================================================

export type {
  RecordingPipelineState,
  RecordingPipelinePhase,
  PipelineVerification,
  PipelineError,
  PipelineErrorCode,
  RecordingData,
  RecordingTransition,
  StateListener,
  RecordingStateMachine,
} from './orchestration/state-machine';

export {
  createRecordingStateMachine,
  recordingReducer,
  createInitialState,
  isValidTransition,
  RECOVERABLE_ERRORS,
} from './orchestration/state-machine';

// =============================================================================
// PIPELINE MANAGER (Orchestration Layer)
// =============================================================================

export {
  RecordingPipelineManager,
} from './orchestration/pipeline-manager';

export type {
  StartRecordingOptions as PipelineStartOptions,
  StopRecordingResult,
  VerifyPipelineOptions,
  PipelineManagerOptions,
} from './orchestration/pipeline-manager';

export { calculateActionConfidence } from './action-types';

// =============================================================================
// SELECTOR CONFIGURATION & SERVICE
// =============================================================================

export * from './validation/selector-config';
export * from './validation/selector-service';

// =============================================================================
// CONTEXT INITIALIZATION (Recording Infrastructure)
// =============================================================================

export {
  RecordingContextInitializer,
  createRecordingContextInitializer,
} from './io/context-initializer';

export type { RecordingEventHandler, RecordingContextOptions } from './io/context-initializer';
export type { DeliveryStats, InjectionStats } from './io/stats';

export {
  generateRecordingInitScript,
  generateActivationScript,
  generateDeactivationScript,
  DEFAULT_RECORDING_BINDING_NAME,
  clearScriptCache,
} from './capture/init-script-generator';

// =============================================================================
// BUFFER (TimelineEntry Storage)
// =============================================================================

export {
  initRecordingBuffer,
  assertRecordingAcknowledged,
  acknowledgeTimelineEntries,
  bufferTimelineEntry,
  getTimelineEntries,
  getTimelineEntryCount,
  removeRecordingBuffer,
  isEntryBuffered,
  getBufferStats,
} from './io/buffer';

// =============================================================================
// DIAGNOSTICS
// =============================================================================

export {
  verifyScriptInjection,
  waitForScriptReady,
} from './validation/verification';

export type {
  InjectionVerification,
} from './validation/verification';

