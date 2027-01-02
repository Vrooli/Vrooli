/** Execute one operation owned by the current session lease. */
import type { IncomingMessage, ServerResponse } from 'http';
import { createHash } from 'node:crypto';
import type { SessionManager } from '../session';
import type { SessionState } from '../types/session';
import { toBinary } from '@bufbuild/protobuf';
import { InstructionReceipts, MAX_OUTCOME_BYTES, type InstructionReceipt } from '../session/instruction-receipts';
import type { HandlerRegistry } from '../handlers';
import type { Config } from '../config';
import type { Metrics } from '../utils/metrics';
import { parseJsonBody, sendJson, sendError } from '../middleware';
import { executeInstruction, validateInstruction, type ExecutionContext } from '../execution';
import { buildStepOutcome } from '../outcome';
import { InvalidInstructionError } from '../utils';
import type { Logger } from '../utils/logger';
import { authorizeInstruction } from '../session/permission-policy';
import { isSensitiveInputTarget } from '../session/guarded-input';
import { runFieldAction } from './field-action';
import { StepOutcomeSchema, type StepOutcome, getKeyboardParams, getShortcutParams, getClickParams, getFocusParams, getFrameSwitchParams, getHoverParams, getInputParams } from '../proto';
import { referenceLocator } from '../tracing/accessibility-observation';
import type { Locator } from 'playwright-core';
import { getDocument } from '../handlers/base';
import { isWorkspaceTarget, workspaceControl, workspaceOperationAllowed, workspaceSignal } from '../session/workspace-scope';
import { NetworkMocks } from '../session/network-mocks';
import { selectActivePage } from '../session/active-page';

const ELEMENT_REFERENCE_SELECTOR = /^@bas-ref:(e[0-9]{1,90})$/;

// Keep capability evidence inside the receipt. Platform and media exceptions
// can contain device identifiers, page URLs and application data.
function recordAudioEvidence(notes: StepOutcome['notes'], session: SessionState): void {
  if (session.audioStrategy) notes.audio_strategy = session.audioStrategy;
  if (session.audioCapability) {
    const { outcome, reason } = session.audioCapability;
    notes.host_audio_outcome = outcome;
    notes.host_audio_reason = outcome === 'detection_failed' ? 'probe_failed'
      : outcome === 'device_available' ? 'clock_advanced'
      : reason.startsWith('host-output probe timed out') ? 'probe_timeout' : 'clock_stalled';
  }
  if (session.audioPlaybackFailure?.()) notes.audio_playback_failure = 'playback_failed';
}

// Bind a transport operation to the whole JSON payload, independent of object
// key ordering. Arrays retain their order; aliases are distinct wire payloads.
function fingerprint(payload: unknown): string {
  const canonical = JSON.stringify(payload, (_key: string, value: unknown): unknown =>
    value && typeof value === 'object' && !Array.isArray(value)
      ? Object.fromEntries(Object.keys(value).sort().map(key => [key, (value as Record<string, unknown>)[key]]))
      : value);
  return createHash('sha256').update(canonical).digest('hex');
}

function sendReceipt(res: ServerResponse, receipt: InstructionReceipt): void {
  res.statusCode = 200;
  res.setHeader('Content-Type', 'application/protobuf');
  res.setHeader('Content-Length', receipt.response.byteLength);
  res.setHeader('Cache-Control', 'no-store');
  res.end(receipt.response);
}

/**
 * One in-flight operation per session. Retained receipts replay identical
 * requests; the lease highwater forbids re-executing evicted/reset operations.
 * This is an in-memory lease guarantee, not a process-restart guarantee.
 */
export async function handleSessionRun(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  handlerRegistry: HandlerRegistry,
  config: Config,
  appLogger: Logger,
  appMetrics: Metrics
): Promise<void> {
  let executingSession: SessionState | undefined;
  let settleInstruction: (() => void) | undefined;
  try {
    // Reading yields: check ownership and phase after the full body arrives.
    const body = await parseJsonBody(req, config);
    const executionId = typeof body.execution_id === 'string' ? body.execution_id : '';
    const leaseId = typeof body.lease_id === 'string' ? body.lease_id : '';
    if (!executionId.trim() || !leaseId.trim()) {
      throw new InvalidInstructionError('execution_id and lease_id are required to run an instruction');
    }
    const validation = validateInstruction(body.instruction);
    if (!validation.valid) {
      sendJson(res, 400, { error: { ...validation.error, kind: 'orchestration', retryable: false } });
      return;
    }
    const session = sessionManager.getSessionForLease(sessionId, executionId, leaseId);
    const workspaceDestination = getNavigateTarget(validation.instruction);
    const workspaceAllowed = (): boolean =>
      workspaceOperationAllowed(session, workspaceControl(req), session.page, 'act', workspaceDestination || undefined);
    const rejectWorkspaceScope = (): void => sendJson(res, 403, { error: {
      code: 'BROWSER_PERMISSION_DENIED', message: 'workspace action is outside the active turn or document scope',
      kind: 'auth', retryable: false,
    } });
    if (!workspaceAllowed()) { rejectWorkspaceScope(); return; }
    if (session.extensionOperationInFlight) {
      sendJson(res, 409, { error: { code: 'SESSION_BUSY', message: 'Session cannot execute an instruction while an extension operation is in flight', kind: 'orchestration', retryable: false } });
      return;
    }
    const action = validation.instruction.action;
    const typedInput = action && getInputParams(action);
    const requestedSelector = action && (typedInput ?? getClickParams(action) ?? getHoverParams(action) ?? getFocusParams(action))?.selector;
    const fieldSelector = typeof requestedSelector === 'string' && requestedSelector.startsWith('@bas-field-');
    const field = fieldSelector && /^@bas-field-(focus|dictate):(e[0-9]{1,90})$/.exec(requestedSelector);
    const scoped = session.spec?.permission_profile || isWorkspaceTarget(session);
    if (fieldSelector && (!field || !scoped || body.attempt !== 1 ||
        (field[1] === 'focus' ? !getFocusParams(validation.instruction.action) :
          !typedInput || typeof typedInput.value !== 'string' || typedInput.isSensitive || typedInput.submit || typedInput.clearFirst))) {
      sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: 'Unsupported field operation', kind: 'auth', retryable: false } });
      return;
    }
    if (scoped && typedInput?.isSensitive) {
      sendJson(res, 403, { error: { code: 'PRIVATE_INPUT_REQUIRED', message: 'raw sensitive input is unsupported; request a private human handoff', kind: 'auth', retryable: false } });
      return;
    }
    const frameSwitch = validation.instruction.action
      ? getFrameSwitchParams(validation.instruction.action)
      : undefined;
    let permissionURL = session.page.url();
    const selectedFrames = session.frameStack ?? [];
    if (selectedFrames.length && !getNavigateTarget(validation.instruction) && frameSwitch?.action !== 'exit') {
      try {
        const selected = getDocument({
          page: session.page,
          frameStack: selectedFrames,
        });
        permissionURL = selected === session.page
          ? session.page.url()
          : (frameSwitch?.action === 'parent'
              ? selectedFrames.at(-2)?.url() ?? session.page.url()
              : selected.url());
      } catch (error) {
        sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: error instanceof Error ? error.message : 'Selected frame is stale', kind: 'auth', retryable: false } });
        return;
      }
    }
    const permission = authorizeInstruction(
      session.spec?.permission_profile,
      validation.instruction,
      permissionURL,
      Date.now(),
      session.createdAt.getTime(),
      session.instructionCount,
    );
    if (!permission.allowed) {
      sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: permission.reason, kind: 'auth', retryable: false } });
      return;
    }
    const sequence = body.operation_sequence;
    if (typeof sequence !== 'number' || !Number.isSafeInteger(sequence) || sequence <= 0 ||
        typeof body.invocation_id !== 'string' || !body.invocation_id.trim() ||
        typeof body.attempt !== 'number' || !Number.isSafeInteger(body.attempt) || body.attempt <= 0 || body.attempt > 0x7fffffff) {
      throw new InvalidInstructionError('positive operation_sequence, invocation_id and positive attempt are required');
    }
    const header = req.headers['x-idempotency-key'];
    if (header !== undefined && header !== `${leaseId}:${sequence}`) {
      throw new InvalidInstructionError('X-Idempotency-Key must match lease_id:operation_sequence');
    }
    if (!workspaceAllowed()) { rejectWorkspaceScope(); return; }
    if (session.extensionOperationInFlight || !sessionManager.canAcceptInstructions(sessionId) || !sessionManager.setSessionPhase(sessionId, 'executing')) {
      sendJson(res, 409, { error: { code: 'SESSION_BUSY', message: `Session cannot execute an instruction while ${session.phase}`, kind: 'orchestration', retryable: false } });
      return;
    }
    session.instructionInFlight = true;
    session.instructionSettlement = new Promise<void>((resolve) => { settleInstruction = resolve; });
    executingSession = session;
    const requestFingerprint = fingerprint({ invocation_id: body.invocation_id, attempt: body.attempt, instruction: body.instruction });
    const receipts = session.instructionReceipts ??= new InstructionReceipts();
    const previous = receipts.get(sequence);
    if (sequence <= (session.lastInstructionSequence ?? 0)) {
      if (previous?.fingerprint === requestFingerprint) sendReceipt(res, previous);
      else sendJson(res, 409, { error: {
        code: previous ? 'INSTRUCTION_OPERATION_CONFLICT' : 'INSTRUCTION_RECEIPT_UNAVAILABLE',
        message: previous ? 'Operation number is already bound to another payload' : 'Operation is older than the retained receipts; its effect must not be repeated',
        kind: 'orchestration', retryable: false,
      } });
      return;
    }
    let actionTarget: Locator | undefined;
    if (requestedSelector?.startsWith('@bas-ref:')) {
      const reference = ELEMENT_REFERENCE_SELECTOR.exec(requestedSelector)?.[1];
      const target = reference ? session.accessibilityReferenceTargets?.get(reference) : undefined;
      if (target && target.expiresAt > Date.now() && target.pageId === session.pageBindings.getId(session.page) &&
          target.url === session.page.url() && !session.frameStack?.length) {
        actionTarget = referenceLocator(session.page, target);
      }
      if (!actionTarget || !target || !reference || await actionTarget.count() !== 1 ||
          session.accessibilityReferenceTargets?.get(reference) !== target || target.url !== session.page.url() || !workspaceAllowed()) {
        sendJson(res, 409, { error: { code: 'ACCESSIBILITY_REFERENCE_STALE', message: 'Observe again to select one current, unambiguous target', kind: 'orchestration', retryable: true } });
        return;
      }
    }
    if (!fieldSelector && scoped && action) {
      const keyboard = getKeyboardParams(action) ?? getShortcutParams(action);
      const doc = getDocument(session);
      const protectedInput = typedInput
        ? !typedInput.selector.trim() || await isSensitiveInputTarget(actionTarget ?? doc.locator(typedInput.selector))
        : keyboard && await isSensitiveInputTarget(doc.locator(':focus'), true);
      if (protectedInput) {
        sendJson(res, 403, { error: { code: 'PRIVATE_INPUT_REQUIRED', message: 'Private field requires human input', kind: 'auth', retryable: false } });
        return;
      }
    }
    if (!workspaceAllowed()) { rejectWorkspaceScope(); return; }
    session.lastInstructionSequence = sequence;
    session.lastUsedAt = new Date();
    const instruction = { ...validation.instruction, executionId, attempt: body.attempt, invocationId: body.invocation_id, operationSequence: sequence };
    const startedAt = new Date();
    let response: Uint8Array;
    let uncertain = false;
    try {
      let outcome: StepOutcome;
      session.journey?.begin(session.page, instruction.nodeId, instruction.attempt);
      if (session.spec?.browser_profile?.simulation && !(await session.beforeSimulatedStep?.(session.page, instruction.nodeId))) {
        outcome = buildStepOutcome({
          instruction, startedAt, completedAt: new Date(), finalUrl: '',
          result: { success: false, error: {
            code: 'SIMULATION_UNAVAILABLE', kind: 'infra', retryable: false,
            message: 'The requested conditions no longer apply to this page. The step did not run.',
          } },
        });
      } else if (field && field[2]) {
        const result = await runFieldAction(session, field[2], typedInput?.value, workspaceAllowed, workspaceControl(req));
        outcome = buildStepOutcome({
          instruction, startedAt, completedAt: new Date(), finalUrl: session.page.url(),
          result,
        });
      } else {
        const signal = workspaceSignal(session);
        const executionContext: ExecutionContext = {
          workspace: signal ? { signal, allowed: workspaceAllowed } : undefined,
          actionTarget,
          get page() { return session.page; },
          set page(page) {
            if (page !== session.page) session.frameStack.length = 0;
            selectActivePage(session, page);
          },
          frameStack: session.frameStack ?? [],
          permissionProfile: session.spec?.permission_profile,
          networkMocks: action?.params.case === 'networkMock' ? NetworkMocks.forSession(session) : undefined,
          tabStack: session.context.pages(),
          browserContext: session.context,
          config,
          logger: appLogger,
          metrics: appMetrics,
          sessionId,
          electronTarget: session.spec?.app_target,
          interactionState: session.spec?.browser_profile?.interaction_state,
        };
        outcome = await executeInstruction(instruction, executionContext, handlerRegistry, sessionManager.getInstrumentation());
      }
      if (outcome.success) await session.journey?.checkpoint(session.page, action?.params?.case==='click');
      if (session.instructionInterrupted) {
        throw new Error('Session close interrupted the browser operation before its outcome was retained');
      }
      sessionManager.incrementInstructionCount(sessionId);
      // Serialize before retaining: a getter/cycle/decoration failure after a
      // browser effect must also become one stable, nonretryable receipt.
      recordAudioEvidence(outcome.notes, session);
      response = toBinary(StepOutcomeSchema, outcome);
      if (response.byteLength > MAX_OUTCOME_BYTES) throw new RangeError('Instruction receipt is too large');
    } catch {
      uncertain = true;
      response = toBinary(StepOutcomeSchema, buildStepOutcome({
        instruction, startedAt, completedAt: new Date(), finalUrl: '',
        result: { success: false, error: {
          code: 'INSTRUCTION_OUTCOME_UNCERTAIN', kind: 'infra', retryable: false,
          message: 'Instruction may have taken effect. Reconcile the page before continuing.',
        } },
      }));
    }
    const receipt = { fingerprint: requestFingerprint, response };
    receipts.retain(sequence, receipt);
    if (uncertain) appMetrics.instructionErrors.inc({ type: 'unknown', error_kind: 'infra' });
    sendReceipt(res, receipt);
  } catch (error) {
    sendError(res, error as Error, `/session/${sessionId}/run`);
    appMetrics.instructionErrors.inc({ type: 'unknown', error_kind: 'engine' });
  } finally {
    // Reset/close may have taken ownership while execution was pending.
    if (executingSession) {
      executingSession.instructionInFlight = false;
      executingSession.instructionSettlement = undefined;
      settleInstruction?.();
      if (executingSession.phase === 'executing') {
        sessionManager.setSessionPhase(sessionId, executingSession.pipelineManager?.isRecording() ? 'recording' : 'ready');
      }
    }
  }
}

function getNavigateTarget(instruction: Parameters<typeof authorizeInstruction>[1]): string | undefined {
  const action = instruction.action;
  if (!action) return undefined;
  const params = action.params;
  if (params?.case !== 'navigate') return undefined;
  return params.value.url;
}
