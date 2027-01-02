/** Execute one typed instruction and collect its evidence in a generated StepOutcome. */
import { isAllowedRendererNavigation } from '../session/electron-target';
import type { HandlerRegistry } from '../handlers';
import { type HandlerContext } from '../handlers/base';
import type { Metrics } from '../utils/metrics';
import {
  CompiledInstructionSchema,
  toHandlerInstruction,
  getActionType,
  parseProtoLenient,
  type HandlerInstruction,
  type StepOutcome,
} from '../proto';
import { ScreenshotCapturePolicy } from '@vrooli/proto-types/browser-automation-studio/v1/execution/driver_pb';
import { TelemetryOrchestrator, type StepTelemetry } from '../telemetry';
import {
  buildStepOutcome,
  type HandlerResult,
} from '../outcome';
import { logger, scopedLog, LogContext } from '../utils';
import {
  resolveInstrumentation,
  safeInvoke,
  type Instrumentation,
  type InstructionInstrumentationContext,
} from '../instrumentation';

// =============================================================================
// Types
// =============================================================================

// Only full instruction execution records attempts. Replaying an action
// through a handler must not emit another automated workflow result.
type InstructionMetrics = Pick<Metrics, 'instructionErrors' | 'instructionDuration'>;

export interface ExecutionContext extends HandlerContext {
  metrics: InstructionMetrics;
}

export interface ValidationError {
  code: 'INVALID_INSTRUCTION';
  message: string;
}

/**
 * Result of instruction validation.
 */
export type ValidationResult =
  | { valid: true; instruction: HandlerInstruction }
  | { valid: false; error: ValidationError };

// =============================================================================
// Validation
// =============================================================================

/**
 * Validate that a raw instruction object has all required fields.
 * Accepts both wire format (snake_case: node_id) and proto format (camelCase: nodeId).
 *
 * @returns Error message if invalid, null if valid
 */
function validateInstructionStructure(rawInstruction: unknown): string | null {
  if (!rawInstruction || typeof rawInstruction !== 'object') {
    return 'Missing or invalid instruction: must be an object';
  }
  const inst = rawInstruction as Record<string, unknown>;
  if (typeof inst.index !== 'number' || !Number.isInteger(inst.index) || inst.index < 0 || inst.index > 0x7fffffff) return 'Missing or invalid instruction.index: must be a number';
  // Accept both node_id (wire format) and nodeId (proto format)
  const nodeId = inst.node_id ?? inst.nodeId;
  if (!nodeId || typeof nodeId !== 'string') return 'Missing or invalid instruction.node_id: must be a non-empty string';
  const action = inst.action as Record<string, unknown> | undefined;
  const actionType = action?.type;
  const hasTypedAction = typeof actionType === 'string' || typeof actionType === 'number';
  if (!hasTypedAction) return 'Missing or invalid instruction.action.type';
  return null;
}

/**
 * Validate and parse a raw instruction.
 *
 * @param rawInstruction - Raw instruction object from request body
 * @returns Validation result with parsed instruction or error
 */
export function validateInstruction(rawInstruction: unknown): ValidationResult {
  const validationError = validateInstructionStructure(rawInstruction);
  if (validationError) {
    return {
      valid: false,
      error: { code: 'INVALID_INSTRUCTION', message: validationError },
    };
  }

  // Parse with proto schema and convert to handler-friendly format
  const protoInstruction = parseProtoLenient(CompiledInstructionSchema, rawInstruction);
  const instruction = toHandlerInstruction(protoInstruction);

  return { valid: true, instruction };
}

/**
 * Apply the API's per-step screenshot directive.
 *
 * The API decides intent (it knows the execution's artifact profile and the
 * step's action type); the driver only resolves the one case the API cannot,
 * because success is not knowable until the handler has run.
 *
 * An absent or unspecified directive means "capture", so an API build that does
 * not send one behaves exactly as it did before the directive existed.
 *
 * Pure by design so the policy can be tested without a browser.
 */
export function shouldCaptureStepScreenshot(
  policy: ScreenshotCapturePolicy | undefined,
  stepSucceeded: boolean
): boolean {
  switch (policy) {
    case ScreenshotCapturePolicy.NEVER:
      return false;
    case ScreenshotCapturePolicy.ON_FAILURE:
      return !stepSucceeded;
    default:
      return true;
  }
}

export async function executeInstruction(
  instruction: HandlerInstruction,
  context: ExecutionContext,
  handlerRegistry: HandlerRegistry,
  instrumentation?: Instrumentation
): Promise<StepOutcome> {
  const startedAt = new Date();
  const instr = resolveInstrumentation(instrumentation);
  const instrCtx: InstructionInstrumentationContext = {
    sessionId: context.sessionId,
    type: getActionType(instruction),
    index: instruction.index,
    nodeId: instruction.nodeId,
  };

  logger.info(scopedLog(LogContext.INSTRUCTION, 'executing'), {
    sessionId: context.sessionId,
    type: getActionType(instruction),
    stepIndex: instruction.index,
    nodeId: instruction.nodeId,
  });

  // Get handler for this instruction type
  const handler = handlerRegistry.getHandler(instruction);

  // Setup telemetry collection
  const action = instruction.action?.params;
  const sensitive = action?.case === 'input' && action.value.isSensitive === true;
  const webView = context.electronTarget?.target_kind === 'android-webview' ? context.electronTarget : undefined;
  const inScope = (): boolean => {
    if (!webView) return true;
    const pages = context.browserContext.pages();
    return pages.length === 1 && pages[0] === context.page && isAllowedRendererNavigation(webView, context.page.url());
  };
  if (!inScope()) throw new Error('Android WebView is outside the approved app page');
  // A native step only requests a pass/fail result. Do not implicitly start
  // DOM, console, network or screenshot collectors for this private surface.
  const privateStep = sensitive || instruction.telemetry?.receiptOnly || (webView && instruction.telemetry?.screenshot === ScreenshotCapturePolicy.NEVER);
  const telemetryOrchestrator = privateStep ? undefined : new TelemetryOrchestrator(context.page, context.config);
  try {
    await telemetryOrchestrator?.start();
    await safeInvoke(instr.onInstructionStart?.bind(instr), instrCtx);

    const instructionStart = Date.now();
    let handlerResult: HandlerResult;
    try {
      handlerResult = await handler.execute(instruction, context);
    } catch {
      // A thrown handler may already have changed the browser. Preserve that
      // uncertainty while collecting the same diagnostics as a declared failure.
      handlerResult = { success: false, error: {
        code: 'INSTRUCTION_OUTCOME_UNCERTAIN', kind: 'infra', retryable: false,
        message: 'Instruction may have taken effect. Reconcile the page before continuing.',
      } };
    }
    const instructionDuration = Date.now() - instructionStart;
    let telemetry: StepTelemetry = {};
    if (!inScope()) {
      handlerResult = { success: false, error: {
        code: 'WEBVIEW_PAGE_CHANGED', kind: 'auth', retryable: false,
        message: 'The Android app moved outside the approved page. Check the app before continuing.',
      } };
    } else if (telemetryOrchestrator) {
      telemetry = await telemetryOrchestrator.collectForStep(handlerResult, {
        skipScreenshot: !shouldCaptureStepScreenshot(instruction.telemetry?.screenshot, handlerResult.success),
      });
    }
    if (telemetry.captureErrors?.length && handlerResult.success) {
      handlerResult = { ...handlerResult, success: false, error: {
        code: 'INSTRUCTION_EVIDENCE_FAILED', kind: 'infra', retryable: false,
        message: `Instruction completed but evidence collection failed: ${telemetry.captureErrors.join('; ')}`,
      } };
    }
    await safeInvoke(instr.onInstructionEnd?.bind(instr), instrCtx, {
      success: handlerResult.success, durationMs: instructionDuration,
      error: handlerResult.error && { code: handlerResult.error.code, kind: handlerResult.error.kind },
    });
    // Metrics are observers; their failure must not discard completed evidence.
    await safeInvoke(recordMetrics, context.metrics, getActionType(instruction), handlerResult, instructionDuration);

    // Build outcome
    const completedAt = new Date();
    const outcome = buildStepOutcome({
      instruction,
      result: handlerResult,
      startedAt,
      completedAt,
      finalUrl: webView?.renderer_url ?? context.page.url(),
      screenshot: telemetry.screenshot,
      domSnapshot: telemetry.domSnapshot,
      consoleLogs: telemetry.consoleLogs,
      networkEvents: telemetry.networkEvents,
    });

    if (telemetry.captureErrors?.length) {
      outcome.notes.telemetry_errors = JSON.stringify(telemetry.captureErrors);
    }

    logger.info(scopedLog(LogContext.INSTRUCTION, handlerResult.success ? 'completed' : 'failed'), {
      sessionId: context.sessionId,
      type: getActionType(instruction),
      stepIndex: instruction.index,
      success: handlerResult.success,
      durationMs: outcome.durationMs,
      ...(handlerResult.error && {
        errorCode: handlerResult.error.code,
        errorKind: handlerResult.error.kind,
      }),
    });

    return outcome;
  } finally {
    await telemetryOrchestrator?.dispose();
  }
}

// =============================================================================
// Helpers
// =============================================================================

/**
 * Record execution metrics.
 */
function recordMetrics(
  metrics: InstructionMetrics,
  instructionType: string,
  result: HandlerResult,
  durationMs: number
): void {
  metrics.instructionDuration.observe(
    { type: instructionType, success: String(result.success) },
    durationMs
  );
  if (!result.success) {
    metrics.instructionErrors.inc({
      type: instructionType,
      error_kind: result.error?.kind?.toString() || 'unknown',
    });
  }
}
