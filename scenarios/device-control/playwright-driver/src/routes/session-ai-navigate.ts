/**
 * Session AI Navigate Route Handler
 *
 * POST /session/:id/ai-navigate - Starts AI-driven browser navigation.
 *
 * This handler initiates a vision-based AI agent that navigates the browser
 * to achieve the user's goal. The navigation runs asynchronously, emitting
 * step events to the callback URL as it progresses.
 *
 * REQUEST:
 * {
 *   prompt: string;           // User's goal (e.g., "Order chicken from the menu")
 *   model: string;            // AI Gateway route profile
 *   max_steps?: number;       // Maximum steps (default: 20)
 *   callback_url: string;     // URL to POST step events to
 * }
 *
 * RESPONSE (immediate):
 * {
 *   navigation_id: string;    // Correlation ID for this navigation session
 *   status: "started";        // Always "started" on success
 * }
 *
 * STEP EVENTS (POSTed to callback_url):
 * See NavigationStep type for full schema.
 *
 * ABORT:
 * POST /session/:id/ai-navigate/abort to abort in-progress navigation.
 */

import type { IncomingMessage, ServerResponse } from 'http';
import type { SessionManager } from '../session';
import type { Config } from '../config';
import { parseJsonBody, sendJson, sendError } from '../middleware';
import { logger } from '../utils';
import { v4 as uuidv4 } from 'uuid';

// AI modules
import {
  createVisionAgent,
  type NavigationConfig,
  type NavigationStep,
  type VisionAgentDeps,
} from '../ai/vision-agent';
import {
  createVisionClient,
  isModelSupported,
  getSupportedModelIds,
} from '../ai/vision-client/factory';
import { captureScreenshot } from '../ai/screenshot';
import { createActionExecutor } from '../ai/action';
import {
  createCallbackEmitter,
  emitNavigationComplete,
  type NavigationCompleteEvent,
} from '../ai/emitter';
import { BEHAVIOR_SETTINGS_KEY } from '../browser-profile';
import type { BehaviorSettings } from '../types/browser-profile';
import { requireSessionLease } from './session-lease';
import { authorizeUnreceiptedOperation } from '../session/permission-policy';

/**
 * Request body for AI navigation.
 */
interface AINavigateRequest {
  prompt: string;
  model: string;
  max_steps?: number;
  observation_mode?: NavigationConfig['observationMode'];
  callback_url: string;
  effect_policy?: NavigationConfig['effectPolicy'];
  postconditions?: NavigationConfig['postconditions'];
  extraction?: NavigationConfig['extraction'];
  root_operation_id: string;
  ai_source: 'local' | 'own-key' | 'vrooli-credits';
  privacy_consent_grant?: string;
  max_spend_micros?: number;
  browser_session?: {
    run_id: string;
    session_id: string;
    grant_receipt: string;
    reservation_id?: string;
  };
}

/**
 * Response for AI navigation start.
 */
interface AINavigateResponse {
  navigation_id: string;
  status: 'started';
  model: string;
  max_steps: number;
  observation_mode: NonNullable<NavigationConfig['observationMode']>;
}

/**
 * Track active navigations per session (to support abort).
 */
const activeNavigations = new Map<
  string,
  {
    agent: ReturnType<typeof createVisionAgent>;
    navigationId: string;
    settled: Promise<unknown>;
  }
>();
const AI_GATEWAY_TIMEOUT_MS = 120000;

/**
 * Handle POST /session/:id/ai-navigate
 *
 * Starts AI-driven navigation for the session.
 */
export async function handleSessionAINavigate(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  _config: Config
): Promise<void> {
  const owner = requireSessionLease(req, res, sessionId, sessionManager);
  if (!owner) return;
  const session = owner.session;

  // Check session phase
  if (session.phase !== 'ready' && session.phase !== 'recording') {
    sendError(
      res,
      new Error(
        `Session is in ${session.phase} phase. AI navigation requires 'ready' or 'recording' phase.`
      ),
      '/session/:id/ai-navigate'
    );
    return;
  }

  // Parse request body
  let rawBody: Record<string, unknown>;
  try {
    rawBody = await parseJsonBody(req, _config);
  } catch (err) {
    sendError(res, err as Error, '/session/:id/ai-navigate');
    return;
  }
  const body = rawBody as unknown as AINavigateRequest;

  // Validate required fields
  if (!body.prompt || typeof body.prompt !== 'string') {
    sendJson(res, 400, {
      error: 'bad_request',
      message: 'prompt is required and must be a string',
    });
    return;
  }
  if (!body.model || typeof body.model !== 'string') {
    sendJson(res, 400, { error: 'bad_request', message: 'model is required and must be a string' });
    return;
  }
  if (!body.callback_url || typeof body.callback_url !== 'string') {
    sendJson(res, 400, {
      error: 'bad_request',
      message: 'callback_url is required and must be a string',
    });
    return;
  }
  if (!/^[a-f0-9]{32,128}$/i.test(body.root_operation_id ?? '')) {
    sendJson(res, 400, {
      error: 'bad_request',
      message: 'root_operation_id must be 32-128 hexadecimal characters',
    });
    return;
  }
  if (!['local', 'own-key', 'vrooli-credits'].includes(body.ai_source)) {
    sendJson(res, 400, { error: 'bad_request', message: 'ai_source is unsupported' });
    return;
  }
  const runIdentity = req.headers['x-vrooli-agent-identity-token'];
  const runOperation = req.headers['x-agent-operation-token'];
  const runtimeSession = req.headers['x-vrooli-program-runtime-session-id'];
  const runtimeProgram = req.headers['x-vrooli-program-runtime-program-id'];
  const hasRunIdentity = typeof runIdentity === 'string' && runIdentity.trim() !== '';
  const runProofValid =
    hasRunIdentity &&
    typeof runOperation === 'string' &&
    runOperation.trim() !== '' &&
    runIdentity.length <= 16384 &&
    runOperation.length <= 16384 &&
    typeof runtimeSession === 'string' &&
    /^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$/.test(runtimeSession) &&
    typeof runtimeProgram === 'string' &&
    /^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$/.test(runtimeProgram) &&
    !!body.browser_session &&
    typeof body.browser_session === 'object' &&
    Number.isSafeInteger(body.max_spend_micros) &&
    (body.max_spend_micros ?? 0) > 0;
  if (
    body.ai_source !== 'local' &&
    !req.headers.authorization?.startsWith('Bearer ') &&
    !(body.ai_source === 'own-key' && runProofValid)
  ) {
    sendJson(res, 401, {
      error: 'unauthorized',
      message: 'signed session authorization is required for account-backed AI',
    });
    return;
  }
  if (
    hasRunIdentity &&
    body.ai_source === 'own-key' &&
    (req.headers.authorization || body.privacy_consent_grant)
  ) {
    sendJson(res, 400, {
      error: 'bad_request',
      message:
        'run-bound own-key inference must use admitted run proof without a session bearer or consent receipt',
    });
    return;
  }
  if (body.browser_session) {
    const binding = body.browser_session;
    if (
      typeof binding !== 'object' ||
      !/^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(
        binding.run_id ?? ''
      ) ||
      binding.session_id !== sessionId ||
      !binding.grant_receipt ||
      binding.grant_receipt.length > 512 ||
      /[\r\n]/.test(binding.grant_receipt) ||
      (binding.reservation_id !== undefined &&
        !/^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(
          binding.reservation_id
        ))
    ) {
      sendJson(res, 400, { error: 'bad_request', message: 'browser_session binding is invalid' });
      return;
    }
  }
  if (
    body.privacy_consent_grant &&
    (body.privacy_consent_grant.length > 16384 || /[\r\n]/.test(body.privacy_consent_grant))
  ) {
    sendJson(res, 400, { error: 'bad_request', message: 'privacy_consent_grant is invalid' });
    return;
  }

  // Validate model is supported
  if (!isModelSupported(body.model)) {
    const supported = getSupportedModelIds();
    sendJson(res, 400, {
      error: 'bad_request',
      message: `Model '${body.model}' is not supported`,
      supported_models: supported,
    });
    return;
  }

  // Validate max_steps
  if (body.effect_policy && !['explicit', 'read_only'].includes(body.effect_policy)) {
    sendJson(res, 400, { error: 'bad_request', message: 'Unsupported effect_policy' });
    return;
  }
  if (
    (body.postconditions &&
      (!Array.isArray(body.postconditions) || body.postconditions.length > 16)) ||
    (body.extraction && (!Array.isArray(body.extraction) || body.extraction.length > 16))
  ) {
    sendJson(res, 400, {
      error: 'bad_request',
      message: 'Task contract must contain bounded observation lists',
    });
    return;
  }
  const maxSteps = body.max_steps ?? 20;
  if (!Number.isSafeInteger(maxSteps) || maxSteps < 1 || maxSteps > 100) {
    sendJson(res, 400, { error: 'bad_request', message: 'max_steps must be between 1 and 100' });
    return;
  }
  const observationMode = body.observation_mode ?? 'hybrid';
  if (
    !['hybrid', 'accessibility-first', 'accessibility-only', 'image-only'].includes(observationMode)
  ) {
    sendJson(res, 400, { error: 'bad_request', message: 'observation_mode is unsupported' });
    return;
  }

  // Generate navigation ID
  const navigationId = `nav_${uuidv4().replace(/-/g, '').slice(0, 12)}`;

  // Create logger wrapper for the agent
  const agentLogger = {
    debug: (msg: string, meta?: Record<string, unknown>) => logger.debug(msg, meta),
    info: (msg: string, meta?: Record<string, unknown>) => logger.info(msg, meta),
    warn: (msg: string, meta?: Record<string, unknown>) => logger.warn(msg, meta),
    error: (msg: string, meta?: Record<string, unknown>) => logger.error(msg, meta),
  };

  // Create dependencies
  let visionClient;
  try {
    visionClient = createVisionClient({
      modelId: body.model,
      gatewayUrl: process.env.AI_GATEWAY_URL,
      // Match the gateway's extract.structured role budget. Local vision
      // models may need the full role window while loading a multimodal rung.
      timeoutMs: AI_GATEWAY_TIMEOUT_MS,
      maxRetries: 2,
      authorization: body.ai_source === 'local' ? undefined : req.headers.authorization,
      aiSource: body.ai_source,
      privacyConsentGrant: body.privacy_consent_grant,
      maxSpendMicros: body.max_spend_micros,
      agentManagerIdentityToken: runProofValid ? runIdentity : undefined,
      agentOperationToken: runProofValid ? runOperation : undefined,
      programRuntimeSessionID: runProofValid ? runtimeSession : undefined,
      programRuntimeProgramID: runProofValid ? runtimeProgram : undefined,
      browserSession: body.browser_session
        ? {
            runId: body.browser_session.run_id,
            sessionId: body.browser_session.session_id,
            grantReceipt: body.browser_session.grant_receipt,
            reservationId: body.browser_session.reservation_id,
          }
        : undefined,
    });
  } catch (err) {
    sendJson(res, 400, {
      error: 'bad_request',
      message: `Failed to create vision client: ${err instanceof Error ? err.message : String(err)}`,
    });
    return;
  }

  // Get behavior settings from the session's browser context for human-like typing
  type BehaviorContext = NonNullable<typeof session.context> & {
    [BEHAVIOR_SETTINGS_KEY]?: BehaviorSettings;
  };
  const behaviorSettings = session.context
    ? (session.context as BehaviorContext)[BEHAVIOR_SETTINGS_KEY]
    : undefined;

  // The request body was read asynchronously. Revalidate ownership before
  // starting and on every subsequent visit to the page, including after resume.
  const existing = activeNavigations.get(sessionId);
  if (existing) {
    sendJson(res, 409, {
      error: 'conflict',
      message: 'AI navigation already in progress for this session',
      navigation_id: existing.navigationId,
    });
    return;
  }

  const admit: VisionAgentDeps['admit'] = (page, action) => {
    const active = sessionManager.getSessionForLease(sessionId, owner.executionId, owner.leaseId);
    if (active !== session || page !== session.page) throw new Error('Browser target changed');
    const profile = session.spec?.permission_profile;
    if (profile) {
      const decision = authorizeUnreceiptedOperation(
        profile,
        action?.type ?? 'observe',
        page.url(),
        action?.type === 'navigate' ? action.url : undefined,
        Date.now(),
        session.createdAt.getTime(),
        session.instructionCount
      );
      if (!decision.allowed) throw new Error('BROWSER_PERMISSION_DENIED: ' + decision.reason);
    }
    if (action) sessionManager.incrementInstructionCount(sessionId);
  };
  try {
    admit(session.page);
  } catch {
    sendJson(res, 403, { error: 'forbidden', message: 'This session cannot observe the selected page' });
    return;
  }
  const actionExecutor = createActionExecutor({ behaviorSettings });
  const stepEmitter = createCallbackEmitter();

  const deps: VisionAgentDeps = {
    visionClient,
    captureScreenshot,
    admit,
    actionExecutor,
    stepEmitter,
    logger: agentLogger,
  };

  // Create vision agent
  const agent = createVisionAgent(deps);

  // Navigation config
  const navConfig: NavigationConfig = {
    observationMode,
    effectPolicy: body.effect_policy,
    postconditions: body.postconditions,
    extraction: body.extraction,
    prompt: body.prompt,
    page: session.page,
    maxSteps,
    model: body.model,
    callbackUrl: body.callback_url,
    navigationId,
    rootOperationId: body.root_operation_id,
    onStep: (step: NavigationStep) => {
      // Additional step logging
      logger.debug('Navigation step completed', {
        navigationId,
        stepNumber: step.stepNumber,
        action: step.action.type,
        goalAchieved: step.goalAchieved,
      });
      return Promise.resolve();
    },
  };

  // Start navigation before publishing the lifecycle hook so reset/close can
  // stop and join the exact background owner. The promise is deliberately
  // retained only for this active session, not as a second cancellation path.
  const navigation = agent.navigate(navConfig);
  const lifecycle = { settled: Promise.resolve() };
  const cleanup = async (): Promise<void> => {
    const active = activeNavigations.get(sessionId);
    if (!active || active.navigationId !== navigationId) return;
    active.agent.abort();
    await lifecycle.settled;
  };
  const settled = navigation
    .then((result) => {
      logger.info('AI navigation completed', {
        sessionId,
        navigationId,
        status: result.status,
        totalSteps: result.totalSteps,
        totalTokens: result.totalTokens,
        durationMs: result.totalDurationMs,
      });

      // Emit completion event
      const completeEvent: NavigationCompleteEvent = {
        navigationId: result.navigationId,
        status: result.status,
        totalSteps: result.totalSteps,
        totalTokens: result.totalTokens,
        totalDurationMs: result.totalDurationMs,
        finalUrl: result.finalUrl,
        error: result.error,
        summary: result.summary,
        verifiedSuccess: result.verifiedSuccess,
        extractedData: result.extractedData,
        verificationError: result.verificationError,
      };
      emitNavigationComplete(body.callback_url, completeEvent).catch((err) => {
        logger.warn('Failed to emit navigation complete', {
          navigationId,
          error: err instanceof Error ? err.message : String(err),
        });
      });
    })
    .catch((err) => {
      logger.error('AI navigation failed unexpectedly', {
        sessionId,
        navigationId,
        error: err instanceof Error ? err.message : String(err),
      });

      // Emit failure event
      const failureEvent: NavigationCompleteEvent = {
        navigationId,
        status: 'failed',
        totalSteps: 0,
        totalTokens: 0,
        totalDurationMs: 0,
        finalUrl: session.page.url(),
        error: err instanceof Error ? err.message : String(err),
      };
      emitNavigationComplete(body.callback_url, failureEvent).catch(() => {});
    })
    .finally(() => {
      // Clean up only the registration created by this navigation. A stale
      // completion must not remove a newer owner after a retry or lease handoff.
      const active = activeNavigations.get(sessionId);
      if (active?.navigationId === navigationId) activeNavigations.delete(sessionId);
      if (session.aiNavigationCleanup === cleanup) session.aiNavigationCleanup = undefined;
    });
  lifecycle.settled = settled;

  // Send immediate response (navigation runs in background)
  const response: AINavigateResponse = {
    navigation_id: navigationId,
    status: 'started',
    model: body.model,
    max_steps: maxSteps,
    observation_mode: observationMode,
  };

  sendJson(res, 202, response);

  // Start navigation in background
  logger.info('Starting AI navigation', {
    sessionId,
    navigationId,
    promptLength: body.prompt.length,
    model: body.model,
    maxSteps,
    observationMode,
    callbackUrl: body.callback_url,
  });

  activeNavigations.set(sessionId, { agent, navigationId, settled });
  session.aiNavigationCleanup = cleanup;
}

/**
 * Handle POST /session/:id/ai-navigate/abort
 *
 * Aborts in-progress AI navigation for the session.
 */
export function handleSessionAINavigateAbort(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  _config: Config
): void {
  if (!requireSessionLease(req, res, sessionId, sessionManager)) return;

  // Check for active navigation
  const active = activeNavigations.get(sessionId);
  if (!active) {
    sendJson(res, 404, {
      error: 'not_found',
      message: 'No AI navigation in progress for this session',
    });
    return;
  }

  // Abort navigation
  active.agent.abort();

  logger.info('AI navigation abort requested', {
    sessionId,
    navigationId: active.navigationId,
  });

  sendJson(res, 200, {
    status: 'aborting',
    navigation_id: active.navigationId,
    message: 'Abort signal sent. Navigation will stop after current step completes.',
  });
}

/**
 * Handle POST /session/:id/ai-navigate/resume
 *
 * Resumes AI navigation after human intervention is complete.
 */
export function handleSessionAINavigateResume(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  _config: Config
): void {
  if (!requireSessionLease(req, res, sessionId, sessionManager)) return;

  // Check for active navigation
  const active = activeNavigations.get(sessionId);
  if (!active) {
    sendJson(res, 404, {
      error: 'not_found',
      message: 'No AI navigation in progress for this session',
    });
    return;
  }

  // Check if agent is paused
  if (!active.agent.isPaused()) {
    sendJson(res, 409, {
      error: 'conflict',
      message: 'Navigation is not paused. Cannot resume.',
      navigation_id: active.navigationId,
    });
    return;
  }

  // Resume navigation
  active.agent.resume();

  logger.info('AI navigation resumed after human intervention', {
    sessionId,
    navigationId: active.navigationId,
  });

  sendJson(res, 200, {
    status: 'resumed',
    navigation_id: active.navigationId,
    message: 'Navigation resumed. Will continue from where it paused.',
  });
}

/**
 * Handle GET /session/:id/ai-navigate/status
 *
 * Returns status of AI navigation for the session.
 */
export function handleSessionAINavigateStatus(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  _config: Config
): void {
  const owner = requireSessionLease(req, res, sessionId, sessionManager);
  if (!owner) return;
  // Identity is verified before exposing navigation status.

  // Check for active navigation
  const active = activeNavigations.get(sessionId);
  if (!active) {
    sendJson(res, 200, {
      status: 'idle',
      message: 'No AI navigation in progress',
    });
    return;
  }

  const isPaused = active.agent.isPaused();
  sendJson(res, 200, {
    status: isPaused ? 'awaiting_human' : 'navigating',
    navigation_id: active.navigationId,
    is_navigating: active.agent.isNavigating(),
    is_paused: isPaused,
  });
}

/**
 * Handle GET /ai/models
 *
 * Returns list of supported vision models.
 */
export function handleListAIModels(_req: IncomingMessage, res: ServerResponse): void {
  const models = getSupportedModelIds();
  sendJson(res, 200, {
    models,
    count: models.length,
  });
}
