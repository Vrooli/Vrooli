import type { Frame } from 'playwright-core';
import { createHash } from 'node:crypto';
import type {
  VisionAgent,
  VisionAgentDeps,
  NavigationConfig,
  NavigationStep,
  ActionExecutionResult,
  NavigationResult,
  NavigationStatus,
  LoggerInterface,
} from './types';
import type { BrowserAction, RequestHumanAction } from '../action/types';
import { detectCaptcha } from '../detection/captcha-detector';
import type { VisionAnalysisResponse } from '../vision-client/types';
import { observe } from './observation';
import { logger } from '../../utils';
import {
  createLoopDetector,
  createActionContext,
  createScrollContext,
  createHistoryEntry,
  type LoopDetectionConfig,
  type ActionContext,
} from './loop-detection';

import { recentActions, type ExecutedAction } from './recent-actions';
/**
 * Configuration for VisionAgent behavior.
 */
export interface VisionAgentConfig {
  /** Default max steps if not specified in NavigationConfig */
  defaultMaxSteps?: number;
  /** Delay between steps in ms (for rate limiting) */
  stepDelayMs?: number;
  /** Screenshot quality (1-100) */
  screenshotQuality?: number;
  /** Whether to capture full page screenshots */
  fullPageScreenshot?: boolean;
  /** Maximum number of prior outcomes to include with an observation */
  maxRecentActions?: number;
  /** Maximum element labels to include in context (for token efficiency) */
  maxElementLabels?: number;
  /** Delay after action execution to let page settle (ms) */
  postActionSettleMs?: number;
  /**
   * Loop detection configuration.
   * Controls how the agent detects when it's stuck in a loop.
   * @see LoopDetectionConfig for available options
   */
  loopDetection?: Partial<LoopDetectionConfig>;
}

/**
 * Create a VisionAgent instance.
 *
 * TESTING SEAM: Accepts all dependencies via injection for testability.
 *
 * @param deps - Injected dependencies
 * @param config - Optional configuration
 * @returns VisionAgent instance
 */
export function createVisionAgent(
  deps: VisionAgentDeps,
  config: VisionAgentConfig = {}
): VisionAgent {
  // A caller may request zero pacing or a viewport-only screenshot.
  const cfg = {
    defaultMaxSteps: config.defaultMaxSteps ?? 20,
    stepDelayMs: config.stepDelayMs ?? 0,
    screenshotQuality: config.screenshotQuality ?? 80,
    fullPageScreenshot: config.fullPageScreenshot ?? false,
    maxRecentActions: config.maxRecentActions ?? 10,
    maxElementLabels: config.maxElementLabels ?? 50,
    postActionSettleMs: config.postActionSettleMs ?? 100,
  };
  const loopDetector = createLoopDetector(config.loopDetection);
  let abortController: AbortController | null = null;
  let isNavigating = false;
  let resumeResolver: (() => void) | null = null;

  async function requestHuman(
    nav: NavigationConfig,
    signal: AbortSignal,
    step: NavigationStep & { action: RequestHumanAction },
    trigger: 'programmatic' | 'ai_requested'
  ): Promise<PauseResult> {
    // Install the receiver first. The callback can synchronously resume or
    // abort. Avoid retaining screenshots of an authentication checkpoint.
    const pending = waitForHumanIntervention(signal, resolver => { resumeResolver = resolver; });
    const { reason, instructions, interventionType } = step.action;
    await safeEmit(deps, {
      ...step,
      awaitingHuman: true,
      humanIntervention: { reason, instructions, interventionType, trigger },
    }, nav.callbackUrl, nav.onStep);
    return pending;
  }

  return {
    async navigate(navConfig: NavigationConfig): Promise<NavigationResult> {
      if (isNavigating) {
        return {
          navigationId: navConfig.navigationId,
          status: 'failed',
          totalSteps: 0,
          totalTokens: 0,
          totalDurationMs: 0,
          finalUrl: '',
          error: 'Navigation already in progress',
        };
      }

      isNavigating = true;
      abortController = new AbortController();

      const startTime = Date.now();
      let totalTokens = 0;
      let stepNumber = 0;
      let status: NavigationStatus = 'max_steps_reached';
      let error: string | undefined;
      let summary: string | undefined;

      const signal = navConfig.abortSignal
        ? AbortSignal.any([navConfig.abortSignal, abortController.signal])
        : abortController.signal;
      const actionHistory: ExecutedAction[] = [];
      const maxSteps = navConfig.maxSteps ?? cfg.defaultMaxSteps;

      deps.logger.info('Vision navigation started', {
        navigationId: navConfig.navigationId,
        promptLength: navConfig.prompt.length,
        model: navConfig.model,
        maxSteps,
      });

      // The URL alone misses a refresh, a redirect back to the same path, or
      // history traversal. Decisions only apply to the document we observed.
      let revision = 0;
      const onNavigation = (frame: Frame): void => {
        if (frame === navConfig.page.mainFrame()) revision++;
      };
      let verifiedSuccess = false;
      let extractedData: Record<string, string[]> = {};
      let verificationError: string | undefined;

      const checkAbort = (): boolean => {
        if (signal.aborted) {
          deps.logger.info('Abort signal detected', { navigationId: navConfig.navigationId });
          return true;
        }
        return false;
      };

      try {
        navConfig.page.on('framenavigated', onNavigation);
        while (stepNumber < maxSteps) {
          // Check for abort at start of iteration
          if (checkAbort()) {
            status = 'aborted';
            error = 'Navigation aborted by user';
            break;
          }

          stepNumber++;
          const stepStartTime = Date.now();

          deps.logger.debug('Starting step', {
            navigationId: navConfig.navigationId,
            stepNumber,
          });

          // Step delay (for rate limiting)
          if (cfg.stepDelayMs > 0 && stepNumber > 1) {
            await delay(cfg.stepDelayMs, signal);
            if (checkAbort()) {
              status = 'aborted';
              error = 'Navigation aborted by user';
              break;
            }
          }

          deps.admit(navConfig.page);
          const currentUrl = navConfig.page.url();
          const observedRevision = revision;
          const stale = (): boolean => observedRevision !== revision || navConfig.page.url() !== currentUrl;
          const challenge = await detectCaptcha(navConfig.page);
          if (checkAbort()) {
            status = 'aborted';
            error = 'Navigation aborted by user';
            break;
          }
          if (stale()) continue;
          if (challenge.detected) {
            const outcome = await requestHuman(navConfig, signal, {
              navigationId: navConfig.navigationId,
              stepNumber,
              action: {
                type: 'request_human',
                reason: challenge.reason,
                instructions: challenge.instructions,
                interventionType: 'captcha',
              },
              reasoning: challenge.reason,
              screenshot: Buffer.alloc(0),
              currentUrl,
              tokensUsed: { promptTokens: 0, completionTokens: 0, totalTokens: 0 },
              inferenceAttempted: false,
              durationMs: Date.now() - stepStartTime,
              goalAchieved: false,
              ...observationEvidence(navConfig, 'none', 'captcha_detected_before_model_inference', Date.now() - stepStartTime, 0),
            }, 'programmatic');
            if (outcome === 'aborted') {
              status = 'aborted';
              error = 'Navigation aborted by user';
              break;
            }
            continue;
          }

          const observationStarted = Date.now();
          const observation = await observe(navConfig, deps, cfg, signal);
          const observationMs = Date.now() - observationStarted;
          if (checkAbort()) {
            status = 'aborted';
            error = 'Navigation aborted by user';
            break;
          }
          const { screenshot, elementLabels, selection: observationSelection, reason: observationReason } = observation;
          if (observation.error) {
            status = 'failed';
            error = 'Observation failed: ' + observation.error;
            const failure = createErrorStep(navConfig.navigationId, stepNumber, screenshot,
              currentUrl, error, Date.now() - stepStartTime);
            await safeEmit(deps, {
              ...failure,
              ...observationEvidence(navConfig, observationSelection, observationReason, observationMs, 0),
            }, navConfig.callbackUrl, navConfig.onStep);
            break;
          }

          deps.admit(navConfig.page);
          if (stale()) continue;
          let analysisResult: VisionAnalysisResponse;
          let inferenceMs = 0;
          const inferenceStarted = Date.now();
          try {
            analysisResult = await deps.visionClient.analyze({
              screenshot: screenshot.length ? screenshot : undefined,
              elementLabels,
              goal: navConfig.prompt,
              recentActions: recentActions(actionHistory, cfg.maxRecentActions),
              currentUrl,
              signal,
              operationId: createHash('sha256')
                .update(`${navConfig.rootOperationId}:${stepNumber}`)
                .digest('hex'),
            });
            inferenceMs = Date.now() - inferenceStarted;
          } catch (e) {
            inferenceMs = Date.now() - inferenceStarted;
            if (signal.aborted) {
              status = 'aborted';
              error = 'Navigation aborted by user';
              break;
            }
            const errMsg = e instanceof Error ? e.message : String(e);
            deps.logger.error('Vision model analysis failed', {
              navigationId: navConfig.navigationId,
              stepNumber,
              error: errMsg,
            });

            // Emit error step
            const errorStep = createErrorStep(
              navConfig.navigationId,
              stepNumber,
              screenshot,
              currentUrl,
              errMsg,
              Date.now() - stepStartTime,
              true
            );
            Object.assign(errorStep, observationEvidence(navConfig, observationSelection, observationReason, observationMs, inferenceMs));
            await safeEmit(deps, errorStep, navConfig.callbackUrl, navConfig.onStep);

            status = 'failed';
            error = `Vision model error: ${errMsg}`;
            break;
          }

          const { action, goalAchieved, reasoning, tokensUsed, inferenceReceipt } = analysisResult;
          totalTokens += tokensUsed.totalTokens;
          // Every returned decision has one receipt path, including handoff,
          // stale observations and revoked leases. Suppress private page data
          // whenever it is no longer appropriate to send a preview.
          const step = (message?: string, preview = true): NavigationStep => ({
            navigationId: navConfig.navigationId,
            stepNumber,
            action,
            reasoning,
            screenshot: preview ? screenshot : Buffer.alloc(0),
            elementLabels: preview ? elementLabels : undefined,
            currentUrl,
            tokensUsed,
            inferenceReceipt,
            inferenceAttempted: true,
            ...observationEvidence(navConfig, observationSelection, observationReason, observationMs, inferenceMs),
            durationMs: Date.now() - stepStartTime,
            goalAchieved: !message && action.type === 'done' && goalAchieved,
            error: message,
          });
          const emit = (event: NavigationStep): Promise<void> =>
            safeEmit(deps, event, navConfig.callbackUrl, navConfig.onStep);
          if (checkAbort()) {
            await emit(step('Navigation aborted after inference', false));
            status = 'aborted';
            error = 'Navigation aborted by user';
            break;
          }
          if (stale()) {
            await emit(step('The observed page changed during inference', false));
            continue;
          }

          let executionResult: ActionExecutionResult;
          try {
            if (action.type === 'done') {
              deps.admit(navConfig.page);
              summary = action.result || reasoning;
              if (goalAchieved) {
                try {
                  const observed = await observeTaskResult(navConfig);
                  deps.admit(navConfig.page);
                  if (stale()) throw new Error('Page changed during verification');
                  if (!signal.aborted) {
                    verifiedSuccess = observed.verifiedSuccess;
                    extractedData = observed.extractedData;
                  }
                } catch (e) {
                  verificationError = e instanceof Error ? e.message : String(e);
                }
              }
              if (checkAbort()) {
                status = 'aborted';
                error = 'Navigation aborted by user';
              } else if (!goalAchieved) {
                status = 'failed';
                error = summary || 'The agent could not complete the task';
              } else {
                status = 'completed';
              }
              await emit(step(error, !verificationError && !signal.aborted));
              break;
            }
            if (action.type === 'request_human') {
              deps.admit(navConfig.page);
              const outcome = await requestHuman(navConfig, signal, {
                ...step(undefined, false), action,
              }, 'ai_requested');
              if (outcome === 'aborted') {
                status = 'aborted';
                error = 'Navigation aborted by user';
                break;
              }
              continue;
            }

            if (navConfig.effectPolicy === 'read_only' && action.type !== 'wait') {
              throw new Error(`effect_policy: ${action.type} is not observational`);
            }
            deps.admit(navConfig.page, action);
            executionResult = await deps.actionExecutor.execute(navConfig.page, action, elementLabels);
          } catch (e) {
            status = signal.aborted ? 'aborted' : 'failed';
            error = e instanceof Error ? e.message : String(e);
            await emit(step(error, false));
            break;
          }
          if (checkAbort()) {
            status = 'aborted';
            error = 'Navigation aborted by user';
            await emit(step(error, false));
            break;
          }

          const context = buildActionContext(action, currentUrl, navConfig.page.url(), executionResult.context);
          actionHistory.push({
            ...createHistoryEntry(action, context, stepNumber),
            success: executionResult.success,
          });
          const loop = loopDetector.detect(actionHistory);
          if (loop.isLoop) {
            status = 'loop_detected';
            error = loop.reason;
            await emit({ ...step(error), reasoning: `Loop detected: ${error}` });
            break;
          }
          await emit(step(executionResult.error));

          // Delay after action to let page settle (configurable via postActionSettleMs)
          if (cfg.postActionSettleMs > 0) {
            await delay(cfg.postActionSettleMs, signal);
            if (checkAbort()) {
              status = 'aborted';
              error = 'Navigation aborted by user';
              break;
            }
          }
        }

        // Check if we hit max steps
        if (status === 'max_steps_reached') {
          error = `Maximum steps (${maxSteps}) reached without achieving goal`;
          deps.logger.warn('Max steps reached', {
            navigationId: navConfig.navigationId,
            maxSteps,
          });
        }
      } catch (e) {
        const errMsg = e instanceof Error ? e.message : String(e);
        deps.logger.error('Navigation failed unexpectedly', {
          navigationId: navConfig.navigationId,
          error: errMsg,
        });
        status = 'failed';
        error = errMsg;
      } finally {
        navConfig.page.off('framenavigated', onNavigation);
        isNavigating = false;
        abortController = null;
      }

      const result: NavigationResult = {
        verifiedSuccess,
        extractedData,
        verificationError,
        navigationId: navConfig.navigationId,
        status,
        totalSteps: stepNumber,
        totalTokens,
        totalDurationMs: Date.now() - startTime,
        finalUrl: navConfig.page.url(),
        error,
        summary,
      };

      deps.logger.info('Navigation completed', {
        navigationId: result.navigationId,
        status: result.status,
        totalSteps: result.totalSteps,
        verifiedSuccess: result.verifiedSuccess,
        verificationError: result.verificationError,
      });

      return result;
    },

    abort(): void {
      if (abortController) {
        abortController.abort();
        deps.logger.info('Abort signal sent');
      }
    },

    isNavigating(): boolean {
      return isNavigating;
    },

    resume(): void {
      if (resumeResolver) {
        resumeResolver();
        resumeResolver = null;
        deps.logger.info('Resume signal sent');
      }
    },

    isPaused(): boolean {
      return resumeResolver !== null;
    },
  };
}

function observationEvidence(
  navConfig: NavigationConfig,
  selection: string,
  reason: string,
  observationMs: number,
  inferenceMs: number
): Pick<NavigationStep, 'observationMode' | 'observationSelection' | 'observationReason' | 'observationMs' | 'inferenceMs'> {
  return {
    observationMode: navConfig.observationMode ?? 'hybrid',
    observationSelection: selection,
    observationReason: reason,
    observationMs,
    inferenceMs,
  };
}

/**
 * Create an error step for emission.
 */
function createErrorStep(
  navigationId: string,
  stepNumber: number,
  screenshot: Buffer,
  currentUrl: string,
  error: string,
  durationMs: number,
  inferenceAttempted = false
): NavigationStep {
  return {
    navigationId,
    stepNumber,
    action: { type: 'wait', ms: 0 },
    reasoning: 'Error occurred during analysis',
    screenshot,
    currentUrl,
    tokensUsed: { promptTokens: 0, completionTokens: 0, totalTokens: 0 },
    inferenceAttempted,
    durationMs,
    goalAchieved: false,
    error,
  };
}

/**
 * Safely emit a step, catching any emission errors.
 */
async function safeEmit(
  deps: VisionAgentDeps,
  step: NavigationStep,
  callbackUrl: string,
  onStep: (step: NavigationStep) => Promise<void>
): Promise<void> {
  try {
    // Emit to callback URL
    await deps.stepEmitter.emit(step, callbackUrl);
  } catch (e) {
    deps.logger.warn('Failed to emit step to callback URL', {
      error: e instanceof Error ? e.message : String(e),
      navigationId: step.navigationId,
      stepNumber: step.stepNumber,
    });
  }

  try {
    // Call onStep callback
    await onStep(step);
  } catch (e) {
    deps.logger.warn('onStep callback failed', {
      error: e instanceof Error ? e.message : String(e),
      navigationId: step.navigationId,
      stepNumber: step.stepNumber,
    });
  }
}

/**
 * Simple delay helper.
 */
function delay(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (ms <= 0 || signal?.aborted) {
      resolve();
      return;
    }
    const finish = (): void => {
      clearTimeout(timer);
      signal?.removeEventListener('abort', finish);
      resolve();
    };
    const timer = setTimeout(finish, ms);
    signal?.addEventListener('abort', finish, { once: true });
    if (signal?.aborted) finish();
  });
}

/**
 * Result of waiting for human intervention.
 */
type PauseResult = 'resumed' | 'aborted';

/**
 * Wait for human intervention with abort support.
 * Returns 'resumed' if user completed intervention, 'aborted' if abort was triggered.
 */
function waitForHumanIntervention(
  signal: AbortSignal,
  setResumeResolver: (resolver: (() => void) | null) => void
): Promise<PauseResult> {
  return new Promise((resolve) => {
    // If already aborted, return immediately
    if (signal.aborted) {
      resolve('aborted');
      return;
    }

    // Set up abort handler
    const onAbort = (): void => {
      setResumeResolver(null);
      resolve('aborted');
    };
    signal.addEventListener('abort', onAbort, { once: true });

    // Set up resume resolver
    setResumeResolver(() => {
      signal.removeEventListener('abort', onAbort);
      setResumeResolver(null);
      resolve('resumed');
    });
  });
}

/**
 * Create a console logger for simple use cases.
 */
export function createConsoleLogger(): LoggerInterface {
  return {
    debug(message: string, meta?: Record<string, unknown>): void {
      logger.debug(`[DEBUG] ${message}`, meta ?? {});
    },
    info(message: string, meta?: Record<string, unknown>): void {
      logger.info(`[INFO] ${message}`, meta ?? {});
    },
    warn(message: string, meta?: Record<string, unknown>): void {
      logger.warn(`[WARN] ${message}`, meta ?? {});
    },
    error(message: string, meta?: Record<string, unknown>): void {
      logger.error(`[ERROR] ${message}`, meta ?? {});
    },
  };
}

/**
 * Create a no-op logger for testing.
 */
export function createNoopLogger(): LoggerInterface {
  return {
    debug(): void {},
    info(): void {},
    warn(): void {},
    error(): void {},
  };
}

/**
 * Build action context for loop detection.
 * Combines the base context with execution results (e.g., scroll position changes).
 */
function buildActionContext(
  action: BrowserAction,
  urlBefore: string,
  urlAfter: string,
  executionContext?: {
    scroll?: { positionBefore: { x: number; y: number }; positionAfter: { x: number; y: number } };
  }
): ActionContext {
  // Start with base context
  const context = createActionContext(action, urlBefore, urlAfter);

  // Add scroll context if available from execution
  if (action.type === 'scroll' && executionContext?.scroll) {
    const scrollAction = action;
    const loopConfig = createLoopDetector().getConfig();
    context.scroll = createScrollContext(
      scrollAction.direction,
      executionContext.scroll.positionBefore,
      executionContext.scroll.positionAfter,
      loopConfig.scroll.minScrollDelta
    );
  }

  return context;
}

/** Deterministic final-page observations; never executes the recorded task again. */
export async function observeTaskResult(
  config: Pick<NavigationConfig, 'page' | 'postconditions' | 'extraction'>
): Promise<{ verifiedSuccess: boolean; extractedData: Record<string, string[]> }> {
  const conditions = config.postconditions ?? [];
  const extraction = config.extraction ?? [];
  if (conditions.length > 16 || extraction.length > 16)
    throw new Error('task contract exceeds observation budget');
  for (const condition of conditions) {
    const locator = config.page.locator(condition.selector);
    const count = await locator.count();
    const mode = condition.mode;
    let valid = false;
    if (mode === 'exists' || mode === 'ASSERTION_MODE_EXISTS') valid = count > 0;
    else if (mode === 'count_equals')
      valid = /^\d+$/.test(condition.expected ?? '') && count === Number(condition.expected);
    else if (mode === 'text_equals' || mode === 'text_contains') {
      const text = count > 0 ? ((await locator.first().textContent({ timeout: 1000 })) ?? '') : '';
      valid =
        count > 0 &&
        (mode === 'text_equals'
          ? text === condition.expected
          : text.includes(condition.expected ?? ''));
    }
    if (!valid) throw new Error(`postcondition_failed: ${condition.selector}`);
  }
  const extractedData = Object.create(null) as Record<string, string[]>;
  let bytes = 0;
  for (const spec of extraction) {
    if (!spec.name || Object.hasOwn(extractedData, spec.name))
      throw new Error('invalid extraction name');
    const locator = config.page.locator(spec.selector);
    const limit = Math.min(100, Math.max(1, spec.limit || 10));
    const count = Math.min(await locator.count(), limit);
    const values: string[] = [];
    for (let i = 0; i < count; i++) {
      const item = locator.nth(i);
      const value =
        (spec.attribute
          ? await item.getAttribute(spec.attribute, { timeout: 1000 })
          : await item.textContent({ timeout: 1000 })) ?? '';
      bytes += Buffer.byteLength(value);
      if (bytes > 32768) throw new Error('extraction exceeds 32768 byte budget');
      values.push(value);
    }
    extractedData[spec.name] = values;
  }
  return { verifiedSuccess: conditions.length > 0, extractedData };
}
