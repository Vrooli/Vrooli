import { RecordingSource } from '@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb';
import type { Page, Frame, BrowserContext } from 'playwright-core';
import type { Logger } from '../../utils/logger';
import {
  createRecordingStateMachine,
  type RecordingStateMachine,
  type RecordingPipelineState,
  type RecordingPipelinePhase,
  type PipelineVerification,
  type PipelineError,
  type RecordingData,
} from './state-machine';
import type { RecordingContextInitializer } from '../io/context-initializer';
import {
  initRecordingBuffer,
  bufferTimelineEntry,
  getBufferedTimelineEntry,
  deliverTimelineEntry,
  flushRecordingDeliveries,
  assertRecordingAcknowledged,
} from '../io/buffer';
import { waitForScriptReady } from '../validation/verification';
import {
  rawBrowserEventToTimelineEntry,
  createNavigateTimelineEntry,
  type RawBrowserEvent,
  type TimelineEntry,
} from '../../proto/recording';
import {
  generateActivationScript,
  generateDeactivationScript,
} from '../capture/init-script-generator';
import { safeInvoke } from '../../instrumentation';
import { logger as defaultLogger, LogContext, scopedLog, metrics } from '../../utils';
import { validateSelectorOnPage, type SelectorValidation } from '../validation/selector-service';

// =============================================================================
// Types
// =============================================================================

/** Callback invoked for each recorded TimelineEntry */
export type RecordEntryCallback = (entry: TimelineEntry) => void | Promise<void>;

/** Callback invoked for errors during recording */
export type RecordErrorCallback = (error: Error) => void;

/** Options for starting a recording session */
export interface StartRecordingOptions {
  sessionId: string;
  recordingId?: string;
  onEntry: RecordEntryCallback;
  onError?: RecordErrorCallback;
  /** False for pull mode: the consumer must explicitly acknowledge stored entries. */
  acknowledgeOnDelivery?: boolean;
  /**
   * Whether to auto-verify the pipeline if not already ready.
   * Default: true (RECOMMENDED - prevents "starts but doesn't work" failures)
   */
  autoVerify?: boolean;
  /**
   * Timeout for auto-verification in milliseconds.
   * Default: 5000
   */
  verifyTimeoutMs?: number;
  /**
   * Number of retries for auto-verification.
   * Default: 2
   */
  verifyRetries?: number;
}

/** Result of stopping a recording */
export interface StopRecordingResult {
  recordingId: string;
  actionCount: number;
}

/** Options for verifying the pipeline */
export interface VerifyPipelineOptions {
  /** Timeout for verification in milliseconds */
  timeoutMs?: number;
  /** Number of retries on failure */
  retries?: number;
}

/** Manager configuration */
export interface PipelineManagerOptions {
  /** Logger instance */
  logger?: Logger;
  /** Session ID (for logging) */
  sessionId: string;
  /** Resolves the stable ID already assigned to a page by the session manager. */
  getDriverPageId?: (page: Page) => string | undefined;
}

// Re-export types for convenience
export type { SelectorValidation } from '../validation/selector-service';

export class RecordingPipelineManager {
  private readonly stateMachine: RecordingStateMachine;
  private readonly activePage: () => Page;
  private readonly context: BrowserContext;
  private readonly contextInitializer: RecordingContextInitializer;
  private readonly logger: Logger;
  private readonly sessionId: string;
  private readonly getDriverPageId?: (page: Page) => string | undefined;

  // Callbacks (set during startRecording)
  private entryCallback: RecordEntryCallback | null = null;
  private acknowledgeOnDelivery = true;
  private startPromise: Promise<string> | null = null;
  private stopPromise: Promise<StopRecordingResult> | null = null;
  private errorCallback: RecordErrorCallback | null = null;

  // Per-capture timeline order. Generation belongs to the session state machine.
  private sequenceNum = 0;

  private newPageHandler: ((page: Page) => void) | null = null;
  private readonly requests = new Map<Page, { requestedUrl: string }>();
  private pageHandlers = new Map<Page, { navigated: (frame: Frame) => void; closed: () => void }>();
  private pendingNavigations = new Set<Promise<void>>();

  constructor(
    activePage: () => Page,
    context: BrowserContext,
    contextInitializer: RecordingContextInitializer,
    options: PipelineManagerOptions
  ) {
    this.activePage = activePage;
    this.context = context;
    this.contextInitializer = contextInitializer;
    this.sessionId = options.sessionId;
    this.getDriverPageId = options.getDriverPageId;
    this.logger = options.logger ?? defaultLogger;

    // Create state machine
    this.stateMachine = createRecordingStateMachine();

    // Subscribe to state changes for logging
    this.stateMachine.subscribe((state, transition, prevState) => {
      this.logger.debug(scopedLog(LogContext.RECORDING, 'pipeline state transition'), {
        sessionId: this.sessionId,
        from: prevState.phase,
        to: state.phase,
        transition: transition.type,
        recordingId: state.recording?.recordingId,
        actionCount: state.recording?.actionCount,
      });
    });
  }

  // ===========================================================================
  // State Access
  // ===========================================================================

  /** Get current pipeline state */
  getState(): RecordingPipelineState {
    return this.stateMachine.getState();
  }

  /** Get current phase */
  getPhase(): RecordingPipelinePhase {
    return this.stateMachine.getPhase();
  }

  /** Check if currently recording */
  isRecording(): boolean {
    return (
      this.startPromise !== null ||
      (this.entryCallback !== null && !!this.stateMachine.getState().recording)
    );
  }

  /** Check if ready to start recording */
  isReady(): boolean {
    return this.stateMachine.isReady();
  }

  /** Check if in error state */
  isError(): boolean {
    return this.stateMachine.isError();
  }

  /** Get current recording ID (if recording) */
  getRecordingId(): string | undefined {
    return this.stateMachine.getRecordingId();
  }

  snapshot(): {
    hasHandler: boolean;
    delivery: ReturnType<RecordingContextInitializer['getDeliveryStats']>;
    injection: ReturnType<RecordingContextInitializer['getInjectionStats']>;
  } {
    return {
      hasHandler: this.contextInitializer.hasEventHandler(),
      delivery: this.contextInitializer.getDeliveryStats(),
      injection: this.contextInitializer.getInjectionStats(),
    };
  }

  /** Get current generation (for stale operation detection) */
  getGeneration(): number {
    return this.stateMachine.getGeneration();
  }

  /** Get current error (if in error state) */
  getError(): PipelineError | undefined {
    return this.stateMachine.getError();
  }

  /** Get verification result (if verified) */
  getVerification(): PipelineVerification | undefined {
    return this.stateMachine.getVerification();
  }

  /** Get recording data */
  getRecordingData(): RecordingData | undefined {
    return this.stateMachine.getState().recording;
  }

  // ===========================================================================
  // Selector validation
  // ===========================================================================

  /**
   * Validate a selector on the current page.
   *
   * @param selector - The selector to validate
   * @returns Validation result with match count
   */
  async validateSelector(selector: string): Promise<SelectorValidation> {
    return validateSelectorOnPage(this.activePage(), selector);
  }

  // ===========================================================================
  // Initialization
  // ===========================================================================

  /**
   * Initialize the recording pipeline.
   *
   * Install on explicit recording demand. Opening a session alone must not touch a document.
   * Sets up injection and transitions to 'verifying' phase.
   */
  async initialize(): Promise<void> {
    const phase = this.stateMachine.getPhase();

    if (phase !== 'uninitialized') {
      this.logger.debug(scopedLog(LogContext.RECORDING, 'pipeline already initialized'), {
        sessionId: this.sessionId,
        phase,
      });
      return;
    }

    const contextId = crypto.randomUUID();
    this.stateMachine.dispatch({ type: 'INITIALIZE', contextId });

    this.logger.info(scopedLog(LogContext.RECORDING, 'initializing pipeline'), {
      sessionId: this.sessionId,
      contextId,
    });

    try {
      // Context initializer handles the actual injection
      // It's already initialized when passed to us
      if (!this.contextInitializer.isInitialized()) {
        await this.contextInitializer.initialize(this.context);
      }

      // Signal injection complete
      this.stateMachine.dispatch({ type: 'INJECTION_COMPLETE', success: true });

      this.logger.info(scopedLog(LogContext.RECORDING, 'injection complete'), {
        sessionId: this.sessionId,
      });
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      this.stateMachine.dispatch({
        type: 'INJECTION_COMPLETE',
        success: false,
        error: message,
      });
      throw error;
    }
  }

  /**
   * Verify the recording pipeline is ready.
   *
   * Checks that the script is loaded, initialized, and in the correct context.
   * Transitions to 'ready' or 'error' phase.
   *
   * @param options - Verification options
   * @returns Verification result
   */
  async verifyPipeline(options: VerifyPipelineOptions = {}): Promise<PipelineVerification> {
    const { timeoutMs = 5000, retries = 1 } = options;
    const phase = this.stateMachine.getPhase();

    if (phase !== 'verifying' && phase !== 'error') {
      // Allow re-verification from error state
      if (phase === 'ready') {
        // Already verified
        const verification = this.stateMachine.getVerification();
        if (!verification) {
          throw new Error('Pipeline is ready but verification data is missing');
        }
        return verification;
      }
      throw new Error(`Cannot verify from phase '${phase}', expected 'verifying' or 'error'`);
    }

    this.logger.debug(scopedLog(LogContext.RECORDING, 'verifying pipeline'), {
      sessionId: this.sessionId,
      timeoutMs,
      retries,
    });

    let lastVerification: PipelineVerification | null = null;
    let attempts = 0;

    while (attempts <= retries) {
      attempts++;

      // Wait for script to be ready
      const injectionResult = await waitForScriptReady(this.activePage(), timeoutMs);

      // Check if browser binding is active
      const bindingActive = this.contextInitializer.hasBinding();

      const verification: PipelineVerification = {
        scriptLoaded: injectionResult.loaded,
        scriptReady: injectionResult.ready,
        inMainContext: injectionResult.inMainContext,
        handlersCount: injectionResult.handlersCount,
        bindingActive,
        verifiedAt: new Date().toISOString(),
        version: injectionResult.version,
      };

      lastVerification = verification;

      // Dispatch verification result
      this.stateMachine.dispatch({ type: 'VERIFICATION_COMPLETE', verification });

      // Check if we're now ready
      if (this.stateMachine.isReady()) {
        this.logger.info(scopedLog(LogContext.RECORDING, 'pipeline verified and ready'), {
          sessionId: this.sessionId,
          verification,
        });
        return verification;
      }

      // If error is not recoverable, don't retry
      const error = this.stateMachine.getError();
      if (error && !error.recoverable) {
        break;
      }

      // Log retry attempt
      if (attempts <= retries) {
        this.logger.warn(scopedLog(LogContext.RECORDING, 'verification failed, retrying'), {
          sessionId: this.sessionId,
          attempt: attempts,
          maxRetries: retries,
          verification,
        });

        // Wait before retry
        await new Promise((resolve) => setTimeout(resolve, 500));
      }
    }

    // Verification failed after all retries
    this.logger.error(scopedLog(LogContext.RECORDING, 'pipeline verification failed'), {
      sessionId: this.sessionId,
      verification: lastVerification,
      error: this.stateMachine.getError(),
    });

    if (!lastVerification) {
      return {
        scriptLoaded: false,
        scriptReady: false,
        inMainContext: false,
        handlersCount: 0,
        bindingActive: false,
        verifiedAt: new Date().toISOString(),
        version: null,
      };
    }
    return lastVerification;
  }

  // ===========================================================================
  // Recording Lifecycle
  // ===========================================================================

  /**
   * Start recording user actions.
   *
   * VERIFICATION GATE: Recording can only start from 'ready' phase.
   * By default, auto-verifies if not ready (prevents "starts but doesn't work" failures).
   *
   * @param options - Recording configuration
   * @returns The recording ID
   * @throws If pipeline cannot reach 'ready' phase after verification
   */
  startRecording(options: StartRecordingOptions): Promise<string> {
    if (this.startPromise || this.stopPromise || this.isRecording())
      return Promise.reject(
        new Error('Recording transition is already owned; stop it before starting another')
      );
    this.startPromise = this.performStartRecording(options)
      .catch(async (error) => {
        // No observations exist before START_RECORDING. Release this attempt's
        // binding immediately so a retry starts with a fresh installation.
        if (!this.entryCallback && this.stateMachine.getPhase() !== 'uninitialized') {
          await this.contextInitializer.dispose();
          this.stateMachine.dispatch({ type: 'RESET' });
        }
        throw error;
      })
      .finally(() => {
        this.startPromise = null;
      });
    return this.startPromise;
  }

  private async performStartRecording(options: StartRecordingOptions): Promise<string> {
    const phase = this.stateMachine.getPhase();
    const { autoVerify = true, verifyTimeoutMs = 5000, verifyRetries = 2 } = options;

    // Auto-verify if not ready (default behavior - RECOMMENDED)
    if (phase !== 'ready') {
      if (!autoVerify) {
        // Explicit opt-out - throw immediately with diagnostic info
        throw new Error(
          `Cannot start recording from phase '${phase}'. ` +
            `Pipeline must be verified and in 'ready' phase first. ` +
            `(autoVerify=false, set autoVerify=true to auto-verify)`
        );
      }

      this.logger.info(
        scopedLog(LogContext.RECORDING, 'auto-verifying pipeline before recording'),
        {
          sessionId: this.sessionId,
          currentPhase: phase,
          timeoutMs: verifyTimeoutMs,
          retries: verifyRetries,
        }
      );

      // Initialize if needed
      if (phase === 'uninitialized') {
        await this.initialize();
      }

      // Verify pipeline
      const verification = await this.verifyPipeline({
        timeoutMs: verifyTimeoutMs,
        retries: verifyRetries,
      });

      // Check if we're now ready
      const newPhase = this.stateMachine.getPhase();
      if (newPhase !== 'ready') {
        const error = this.stateMachine.getError();
        throw new Error(
          `Pipeline verification failed. Phase: '${newPhase}'. ` +
            `Script loaded: ${verification.scriptLoaded}, ready: ${verification.scriptReady}, ` +
            `MAIN context: ${verification.inMainContext}, handlers: ${verification.handlersCount}. ` +
            (error ? `Error: ${error.code} - ${error.message}` : '') +
            ` Inspect driver diagnostics and event-flow telemetry for details.`
        );
      }

      this.logger.info(scopedLog(LogContext.RECORDING, 'auto-verification succeeded'), {
        sessionId: this.sessionId,
        verification,
      });
    }

    initRecordingBuffer(this.sessionId);
    this.acknowledgeOnDelivery = options.acknowledgeOnDelivery ?? true;
    const recordingId = options.recordingId || crypto.randomUUID();

    this.logger.info(scopedLog(LogContext.RECORDING, 'starting recording'), {
      sessionId: this.sessionId,
      recordingId,
    });

    // Transition to 'starting'
    this.stateMachine.dispatch({
      type: 'START_RECORDING',
      sessionId: options.sessionId,
      recordingId,
    });

    // Set callbacks
    this.entryCallback = options.onEntry;
    this.errorCallback = options.onError || null;
    this.sequenceNum = 0;

    const generation = this.stateMachine.getGeneration();

    try {
      // Starting owns observations until activation and its initial delivery finish.
      this.contextInitializer.setEventHandler(
        (rawEvent: RawBrowserEvent) => this.handleRawEvent(rawEvent),
        this.getDriverPageId
      );

      // Capture initial navigation
      await this.captureNavigation(this.activePage(), RecordingSource.AUTO);

      await this.contextInitializer.startDocuments(recordingId);
      this.newPageHandler = (page): void => {
        this.watchPage(page, generation);
        this.trackNavigation(this.captureNavigation(page, RecordingSource.OBSERVATION));
      };
      this.context.on('page', this.newPageHandler);
      for (const page of this.context.pages()) this.watchPage(page, generation);
      await Promise.all(
        this.context.pages().map(async (page) => {
          await this.activateRecordingOnPage(page, recordingId);
        })
      );

      this.stateMachine.dispatch({
        type: 'RECORDING_STARTED',
        startedAt: new Date().toISOString(),
      });

      this.logger.info(scopedLog(LogContext.RECORDING, 'recording started'), {
        sessionId: this.sessionId,
        recordingId,
        generation,
      });

      return recordingId;
    } catch (error) {
      // A failed start retains the delivery owner so stopRecording() can retry
      // buffered observations, but it must not keep observing new pages after
      // the recording has entered terminal error.
      this.detachRecordingTopology();
      const message = error instanceof Error ? error.message : String(error);
      this.stateMachine.dispatch({
        type: 'ERROR',
        code: 'ACTIVATION_FAILED',
        message,
      });
      throw error;
    }
  }

  /**
   * Stop recording and cleanup.
   *
   * @returns Recording result with action count
   * @throws If not currently recording
   */
  stopRecording(): Promise<StopRecordingResult> {
    if (this.stopPromise) return this.stopPromise;
    this.stopPromise = (async (): Promise<StopRecordingResult> => {
      // Join an admitted start before deactivation so it cannot reactivate a
      // frame after the terminal flush. A failed start still owns its entries.
      await this.startPromise?.catch(() => undefined);
      const state = this.stateMachine.getState();
      if (!state.recording || !this.entryCallback)
        throw new Error(`Cannot stop recording from phase '${state.phase}'`);
      const recordingId = state.recording.recordingId;
      this.stateMachine.dispatch({ type: 'STOP_RECORDING' });
      if (this.newPageHandler) {
        this.context.off('page', this.newPageHandler);
        this.newPageHandler = null;
      }
      this.cleanupPageHandlers();
      await this.contextInitializer.stopDocuments();
      await Promise.all(this.pendingNavigations);
      this.requests.clear();
      // Keep the consumer installed while current frames flush input and wait
      // for their final accepted observations. Failed stops retain this owner.
      await this.deactivateRecordingOnAllPages();
      await this.contextInitializer.drain();
      await flushRecordingDeliveries(this.sessionId);
      if (this.acknowledgeOnDelivery) assertRecordingAcknowledged(this.sessionId);
      const actionCount = this.stateMachine.getState().recording?.actionCount ?? 0;
      await this.contextInitializer.dispose();
      this.entryCallback = null;
      this.errorCallback = null;
      this.stateMachine.dispatch({ type: 'RECORDING_STOPPED', actionCount });
      return { recordingId, actionCount };
    })().finally(() => {
      this.stopPromise = null;
    });
    return this.stopPromise;
  }

  // ===========================================================================
  // Event Handling
  // ===========================================================================

  /**
   * Handle a raw event from the browser.
   *
   * Invoked by the per-context browser binding.
   * Converts to TimelineEntry and calls the entry callback.
   *
   * @param raw - Raw browser event
   */
  async handleRawEvent(raw: RawBrowserEvent): Promise<void> {
    try {
      const state = this.stateMachine.getState();
      if (
        (state.phase !== 'starting' && state.phase !== 'capturing' && state.phase !== 'stopping') ||
        !state.recording ||
        !this.entryCallback
      ) {
        throw new Error('Recording is not accepting observations');
      }
      if (!raw.id || raw.recordingId !== state.recording.recordingId)
        throw new Error('Recording observation identity or owner is invalid');
      const previous = getBufferedTimelineEntry(this.sessionId, raw.id);
      const entry = rawBrowserEventToTimelineEntry(raw, {
        sessionId: this.sessionId,
        sequenceNum: previous?.sequenceNum ?? this.sequenceNum++,
      });
      const inserted = bufferTimelineEntry(this.sessionId, entry);
      if (inserted) {
        this.stateMachine.dispatch({ type: 'ACTION_CAPTURED', actionType: raw.actionType });
        metrics.recordingActionsTotal.inc();
      }
      const callback = this.entryCallback;
      await deliverTimelineEntry(
        this.sessionId,
        entry,
        async () => {
          await callback(entry);
        },
        this.acknowledgeOnDelivery
      );
    } catch (error) {
      await safeInvoke(
        this.handleError.bind(this),
        error instanceof Error ? error : new Error(String(error))
      );
      throw error;
    }
  }

  // ===========================================================================
  // Recovery
  // ===========================================================================

  /**
   * Attempt to recover from an error state.
   *
   * @returns true if recovery succeeded
   */
  async attemptRecovery(): Promise<boolean> {
    const error = this.stateMachine.getError();

    if (!error?.recoverable) {
      this.logger.warn(scopedLog(LogContext.RECORDING, 'cannot recover from error'), {
        sessionId: this.sessionId,
        error,
      });
      return false;
    }

    this.logger.info(scopedLog(LogContext.RECORDING, 'attempting recovery'), {
      sessionId: this.sessionId,
      errorCode: error.code,
    });

    try {
      switch (error.code) {
        case 'SCRIPT_NOT_READY':
        case 'VERIFICATION_TIMEOUT': {
          // Re-verify
          await this.verifyPipeline({ timeoutMs: 5000, retries: 2 });
          break;
        }

        case 'BINDING_MISSING': {
          await this.contextInitializer.initialize(this.context);
          await this.verifyPipeline({ timeoutMs: 5000, retries: 0 });
          break;
        }

        default:
          return false;
      }

      const recovered = this.stateMachine.isReady();
      this.logger.info(scopedLog(LogContext.RECORDING, 'recovery result'), {
        sessionId: this.sessionId,
        recovered,
        newPhase: this.stateMachine.getPhase(),
      });

      return recovered;
    } catch (err) {
      this.logger.error(scopedLog(LogContext.RECORDING, 'recovery failed'), {
        sessionId: this.sessionId,
        error: err instanceof Error ? err.message : String(err),
      });
      return false;
    }
  }

  /**
   * Reset the pipeline to uninitialized state.
   */
  reset(): void {
    if (this.isRecording()) throw new Error('Stop recording before resetting its pipeline');
    assertRecordingAcknowledged(this.sessionId);
    this.cleanup();
    this.stateMachine.dispatch({ type: 'RESET' });

    this.logger.info(scopedLog(LogContext.RECORDING, 'pipeline reset'), {
      sessionId: this.sessionId,
    });
  }

  // ===========================================================================
  // Private: Activation/Deactivation
  // ===========================================================================

  /**
   * Activate recording on a page.
   */
  private async activateRecordingOnPage(page: Page, recordingId: string): Promise<void> {
    await Promise.all(
      page.frames().map(async (frame) => {
        try {
          if (!frame.isDetached()) {
            // A page can be created between the installation and admission.
            await frame.evaluate(generateActivationScript(recordingId));
          }
        } catch (error) {
          if (!frame.isDetached() && !page.isClosed()) throw error;
        }
      })
    );
  }

  private async deactivateRecordingOnAllPages(): Promise<void> {
    const results = await Promise.allSettled(
      this.context.pages().flatMap((page) =>
        page.frames().map(async (frame) => {
          try {
            await frame.evaluate(generateDeactivationScript());
          } catch (error) {
            if (!frame.isDetached() && !page.isClosed()) throw error;
          }
        })
      )
    );
    for (const result of results) if (result.status === 'rejected') throw result.reason;
  }

  private watchPage(page: Page, generation: number): void {
    if (this.pageHandlers.has(page)) return;
    const navigated = (frame: Frame): void => {
      const state = this.stateMachine.getState();
      if (
        (state.phase !== 'starting' && state.phase !== 'capturing') ||
        state.recording?.generation !== generation ||
        frame !== page.mainFrame()
      )
        return;
      const request = this.requests.get(page);
      this.requests.delete(page);
      // Snapshot each committed destination before another history update.
      const source = request ? RecordingSource.MANUAL : RecordingSource.OBSERVATION;
      this.trackNavigation(this.captureNavigation(page, source, request?.requestedUrl));
    };
    const closed = (): void => {
      this.unwatchPage(page);
    };
    this.pageHandlers.set(page, { navigated, closed });
    page.on('framenavigated', navigated);
    page.on('close', closed);
  }

  private trackNavigation(operation: Promise<void>): void {
    const tracked = operation
      .catch(async (error: unknown) => {
        await safeInvoke(
          this.handleError.bind(this),
          error instanceof Error ? error : new Error(String(error))
        );
      })
      .finally(() => {
        this.pendingNavigations.delete(tracked);
      });
    this.pendingNavigations.add(tracked);
  }

  private unwatchPage(page: Page): void {
    const handlers = this.pageHandlers.get(page);
    if (!handlers) return;
    page.off('framenavigated', handlers.navigated);
    page.off('close', handlers.closed);
    this.pageHandlers.delete(page);
    this.requests.delete(page);
  }

  /**
   * Associate one explicit address-bar action with its first committed main
   * frame. A cancellation leaves no phantom step, and subsequent page-driven
   * navigations are observations. The caller holds the page mutation queue.
   */
  beginNavigation(page: Page, requestedUrl: string): () => void {
    if (this.stateMachine.getPhase() !== 'capturing') return () => {};
    const request = { requestedUrl };
    this.requests.set(page, request);
    return () => {
      if (this.requests.get(page) === request) this.requests.delete(page);
    };
  }

  private async captureNavigation(
    page: Page,
    source: RecordingSource,
    requestedUrl?: string
  ): Promise<void> {
    const url = page.url();
    const callback = this.entryCallback;
    if (!url || url === 'about:blank' || !callback) return;
    const tab = this.getDriverPageId?.(page);
    return this.contextInitializer.enqueueObservation(tab, (driverPageId) => {
      const entry = createNavigateTimelineEntry(url, {
        sessionId: this.sessionId,
        sequenceNum: this.sequenceNum++,
        source,
        driverPageId,
        requestedUrl,
      });
      bufferTimelineEntry(this.sessionId, entry);
      this.stateMachine.dispatch({ type: 'ACTION_CAPTURED', actionType: 'navigate' });
      return deliverTimelineEntry(
        this.sessionId,
        entry,
        async () => {
          await callback(entry);
        },
        this.acknowledgeOnDelivery
      );
    });
  }

  /**
   * Handle errors during recording.
   */
  private handleError(error: Error): void {
    if (this.errorCallback) {
      this.errorCallback(error);
    } else {
      this.logger.error(scopedLog(LogContext.RECORDING, 'recording error'), {
        sessionId: this.sessionId,
        error: error.message,
      });
    }
  }

  private cleanupPageHandlers(): void {
    for (const page of this.pageHandlers.keys()) this.unwatchPage(page);
  }

  private detachRecordingTopology(): void {
    if (this.newPageHandler) {
      this.context.off('page', this.newPageHandler);
      this.newPageHandler = null;
    }
    this.cleanupPageHandlers();
    this.requests.clear();
  }

  /**
   * Cleanup resources.
   */
  private cleanup(): void {
    this.detachRecordingTopology();
    this.contextInitializer.clearEventHandler();
    this.entryCallback = null;
    this.errorCallback = null;
  }
}
