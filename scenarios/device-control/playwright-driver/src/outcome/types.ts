import { FailureKind } from '@vrooli/proto-types/browser-automation-studio/v1/execution/driver_pb';
import type { ElementContext } from '../telemetry/element-context';

export interface ExecutionError {
  /** Human-readable error message */
  message: string;
  /** Structured error code for programmatic handling */
  code: string;
  /** Failure classification for retry/reporting logic */
  kind?: FailureKind | string;
  /** Whether the operation may succeed on retry */
  retryable?: boolean;
}

export interface BaseExecutionResult {
  /** Whether the execution succeeded */
  success: boolean;
  /** Execution duration in milliseconds (optional - not all contexts track timing) */
  durationMs?: number;
  /** Error details if execution failed */
  error?: ExecutionError;
  /**
   * Element context captured before action execution.
   * Provides recording-quality telemetry for element-targeting actions.
   * @see telemetry/element-context.ts
   */
  elementContext?: ElementContext;
}

const failureKinds = new Map<string, FailureKind>([
  ['engine', FailureKind.ENGINE],
  ['infra', FailureKind.INFRA],
  ['orchestration', FailureKind.ORCHESTRATION],
  ['user', FailureKind.USER],
  ['timeout', FailureKind.TIMEOUT],
  ['cancelled', FailureKind.CANCELLED],
]);

/** Handlers classify failures with generated enums or named driver error kinds. */
export function normalizeFailureKind(kind: FailureKind | string | undefined): FailureKind {
  return typeof kind === 'number' ? kind : failureKinds.get(kind ?? '') ?? FailureKind.ENGINE;
}
