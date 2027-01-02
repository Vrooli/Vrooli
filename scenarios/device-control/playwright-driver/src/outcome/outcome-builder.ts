/** Build the one typed receipt used by the driver, its replay cache and Go. */
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { JsonValueSchema, type JsonValue } from '@vrooli/proto-types/common/v1/types_pb';
import type { ConditionOutcome } from '@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb';
import {
  FailureSource,
  StepOutcomeSchema,
  type AssertionOutcome,
  type DOMSnapshotSchema,
  type DriverConsoleLogEntrySchema,
  type DriverNetworkEventSchema,
  type StepOutcome,
} from '@vrooli/proto-types/browser-automation-studio/v1/execution/driver_pb';
import {
  getActionType,
  STEP_OUTCOME_SCHEMA_VERSION,
  PAYLOAD_VERSION,
  type HandlerInstruction,
} from '../proto';
import type { ScreenshotCapture as Screenshot } from '../telemetry/screenshot';
import { diagnosticText, evidenceURL } from '../telemetry/privacy';
import { safeDuration } from '../utils';
import { normalizeFailureKind, type BaseExecutionResult } from './types';

export type { Screenshot };
export type DOMSnapshot = MessageInitShape<typeof DOMSnapshotSchema>;
export type ConsoleLogEntry = MessageInitShape<typeof DriverConsoleLogEntrySchema>;
export type NetworkEvent = Omit<MessageInitShape<typeof DriverNetworkEventSchema>,
  '$typeName' | '$unknown' | 'requestHeaders' | 'responseHeaders' | 'requestBodyPreview' | 'responseBodyPreview'>;

// Handlers use native values. Only this boundary wraps them as JsonValue.
type NativeEvidence<T> = Omit<T, '$typeName' | '$unknown' | 'actual' | 'expected'> & {
  actual?: unknown;
  expected?: unknown;
};
export type HandlerAssertionOutcome = NativeEvidence<Partial<AssertionOutcome>> & Pick<AssertionOutcome, 'success'>;

export interface HandlerResult extends BaseExecutionResult {
  extracted_data?: Record<string, unknown>;
  /** A confirmed page contact in viewport coordinates. */
  clickPosition?: { x: number; y: number };
  screenshot?: Screenshot;
  domSnapshot?: DOMSnapshot;
  consoleLogs?: ConsoleLogEntry[];
  networkEvents?: NetworkEvent[];
  assertion?: HandlerAssertionOutcome;
  condition?: NativeEvidence<ConditionOutcome>;
}

export interface BuildOutcomeParams {
  instruction: HandlerInstruction;
  result: HandlerResult;
  startedAt: Date;
  completedAt: Date;
  finalUrl: string;
  screenshot?: Screenshot;
  domSnapshot?: DOMSnapshot;
  consoleLogs?: ConsoleLogEntry[];
  networkEvents?: NetworkEvent[];
}

export function buildStepOutcome(params: BuildOutcomeParams): StepOutcome {
  const { instruction, result, startedAt, completedAt, finalUrl, screenshot } = params;
  const action = instruction.action?.params;
  const sensitive = action?.case === 'input' && action.value.isSensitive === true;
  const completed = timestampFromDate(completedAt);
  const error = result.error;
  const base = {
    schemaVersion: STEP_OUTCOME_SCHEMA_VERSION,
    payloadVersion: PAYLOAD_VERSION,
    executionId: instruction.executionId,
    stepIndex: instruction.index,
    attempt: instruction.attempt ?? 1,
    nodeId: instruction.nodeId,
    stepType: getActionType(instruction),
    success: result.success,
    startedAt: timestampFromDate(startedAt),
    completedAt: completed,
    durationMs: safeDuration(startedAt, completedAt),
    notes: {
      ...(instruction.invocationId ? { invocation_id: instruction.invocationId } : {}),
      ...(instruction.operationSequence ? { operation_sequence: String(instruction.operationSequence) } : {}),
    },
    failure: result.success ? undefined : {
      kind: normalizeFailureKind(error?.kind),
      code: error?.code ?? (result.assertion ? 'ASSERTION_FAILED' : 'INSTRUCTION_FAILED'),
      message: sensitive
        ? 'Private input failed'
        : diagnosticText(error?.message || result.assertion?.message || 'Instruction failed'),
      retryable: error?.retryable ?? false,
      source: FailureSource.ENGINE,
      occurredAt: completed,
    },
  };
  if (sensitive) return create(StepOutcomeSchema, base);

  const element = result.elementContext;
  return create(StepOutcomeSchema, {
    ...base,
    finalUrl: evidenceURL(finalUrl),
    notes: {
      ...base.notes,
      ...(screenshot && {
        screenshot_requested_extent: screenshot.requested_extent,
        screenshot_actual_extent: screenshot.actual_extent,
        screenshot_media_type: screenshot.mediaType,
        screenshot_degraded: String(screenshot.degraded),
      }),
    },
    screenshot,
    domSnapshot: params.domSnapshot,
    consoleLogs: params.consoleLogs,
    networkEvents: params.networkEvents,
    assertion: result.assertion && {
      ...typedEvidence(result.assertion),
      message: result.assertion.message && diagnosticText(result.assertion.message),
    },
    condition: result.condition && typedEvidence(result.condition),
    extractedData: result.extracted_data && typedFields(result.extracted_data, 0),
    usedSelector: element?.selector,
    selectorConfidence: element?.confidence,
    selectorMatchCount: element?.matchCount,
    elementSnapshot: element?.elementMeta,
    elementBoundingBox: element?.boundingBox,
    focusedElement: element && { selector: element.selector, boundingBox: element.boundingBox },
    clickPosition: result.clickPosition,
  });
}

function typedEvidence<T extends { actual?: unknown; expected?: unknown }>(evidence: T): Omit<T, 'actual' | 'expected'> & { actual?: JsonValue; expected?: JsonValue } {
  const { actual, expected, ...fields } = evidence;
  return {
    ...fields,
    actual: actual === undefined ? undefined : typedValue(actual),
    expected: expected === undefined ? undefined : typedValue(expected),
  };
}

function typedFields(fields: Record<string, unknown>, depth: number): Record<string, JsonValue> {
  return Object.fromEntries(Object.entries(fields)
    .filter(([, value]) => value !== undefined)
    .map(([key, value]) => [key, typedValue(value, depth)]));
}

function typedValue(value: unknown, depth = 0): JsonValue {
  // Each object adds a JsonValue, JsonObject and map entry on the wire.
  // Bound recursive page data below the decoder's 128-message depth limit.
  if (depth > 32) throw new RangeError('Extracted value is too deeply nested');
  if (value == null || (typeof value === 'number' && !Number.isFinite(value))) {
    return create(JsonValueSchema, { kind: { case: 'nullValue', value: 0 } });
  }
  if (typeof value === 'boolean') return create(JsonValueSchema, { kind: { case: 'boolValue', value } });
  if (typeof value === 'number') {
    return create(JsonValueSchema, { kind: Number.isSafeInteger(value)
      ? { case: 'intValue', value: BigInt(value) }
      : { case: 'doubleValue', value } });
  }
  if (Array.isArray(value)) {
    return create(JsonValueSchema, {
      kind: { case: 'listValue', value: { values: value.map(item => typedValue(item, depth + 1)) } },
    });
  }
  if (value instanceof Date) value = value.toISOString();
  if (typeof value === 'object' && value) {
    return create(JsonValueSchema, {
      kind: { case: 'objectValue', value: { fields: typedFields(value as Record<string, unknown>, depth + 1) } },
    });
  }
  return create(JsonValueSchema, { kind: { case: 'stringValue', value: String(value) } });
}
