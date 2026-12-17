import type { BrowserContext, Disposable, Frame, Page } from 'playwright-core';
import { recordedActionName } from '../action-types';
import {
  DEFAULT_RECORDING_BINDING_NAME,
  generateActivationScript,
  generateRecordingInitScript,
} from '../capture/init-script-generator';
import type { RawBrowserEvent } from '../types';
import { waitForScriptReady } from '../validation/verification';
import { RecordingEventContextCache } from './event-context-cache';
import { frameSelectorPath } from './frame-path';
import {
  createDeliveryStats,
  createInjectionStats,
  recordInjection,
  type DeliveryStats,
  type InjectionStats,
} from './stats';

export type RecordingEventHandler = (event: RawBrowserEvent) => void | Promise<void>;
export interface RecordingContextOptions {
  bindingName?: string;
}

/** One binding and one init script for the duration of an explicit capture. */
export class RecordingContextInitializer {
  private readonly bindingName: string;
  private handler?: RecordingEventHandler;
  private pageId?: (page: Page) => string | undefined;
  private context?: BrowserContext;
  private initializing?: Promise<void>;
  private binding?: Disposable;
  private script?: Disposable;
  private deliveries = createDeliveryStats();
  private injections = createInjectionStats();
  private attribution = new RecordingEventContextCache();
  private admission = Promise.resolve();
  private readonly pending = new Set<Promise<string>>();

  constructor(options: RecordingContextOptions = {}) {
    this.bindingName = options.bindingName ?? DEFAULT_RECORDING_BINDING_NAME;
  }

  getInjectionStats(): InjectionStats {
    return { ...this.injections };
  }
  getDeliveryStats(): DeliveryStats {
    return { ...this.deliveries };
  }
  resetStats(): void {
    this.deliveries = createDeliveryStats();
    this.injections = createInjectionStats();
  }

  hasEventHandler(): boolean {
    return !!this.handler;
  }
  hasBinding(): boolean {
    return !!this.binding;
  }
  isInitialized(): boolean {
    return !!this.script && !!this.binding;
  }

  setEventHandler(
    handler: RecordingEventHandler,
    pageId?: (page: Page) => string | undefined
  ): void {
    this.handler = handler;
    this.pageId = pageId;
  }

  clearEventHandler(): void {
    this.handler = undefined;
    this.pageId = undefined;
  }

  initialize(context: BrowserContext): Promise<void> {
    if (this.context && this.context !== context)
      throw new Error('Recording belongs to another browser context');
    if (this.initializing) return this.initializing;
    if (this.isInitialized()) return Promise.resolve();
    this.initializing = this.install(context).finally(() => {
      this.initializing = undefined;
    });
    return this.initializing;
  }

  private async install(context: BrowserContext): Promise<void> {
    this.context = context;
    const source = generateRecordingInitScript(this.bindingName);
    try {
      this.binding = await context.exposeBinding(
        this.bindingName,
        ({ frame, page }, event: RawBrowserEvent) => {
          const operation = this.accept(frame, page, event);
          this.pending.add(operation);
          return operation.finally(() => this.pending.delete(operation));
        }
      );
      this.script = await context.addInitScript({ content: source });
      // The init script covers future documents only. Prepare already open
      // frames without reloading the user's current form or application.
      await Promise.all(
        context.pages().map(async (page) => {
          const started = performance.now();
          await Promise.all(
            page.frames().map(async (frame) => {
              if (!frame.isDetached()) {
                await frame.evaluate(source).catch((error: unknown) => {
                  if (!frame.isDetached() && !page.isClosed()) throw error;
                });
              }
            })
          );
          if (!page.isClosed()) await this.observe(page, started);
        })
      );
      context.on('page', this.onPage);
    } catch (error) {
      await this.dispose();
      throw error;
    }
  }

  // Future documents must be listening before application code runs. Replace
  // the readiness probe only after the initial timeline entry is accepted.
  async startDocuments(id: string): Promise<void> {
    if (!this.context || !this.handler) throw new Error('Missing recording owner');
    await this.stopDocuments();
    const script = generateRecordingInitScript(this.bindingName);
    this.script = await this.context.addInitScript({
      content: script + '\n;' + generateActivationScript(id),
    });
  }

  async stopDocuments(): Promise<void> {
    await this.script?.dispose();
    this.script = undefined;
  }

  private readonly onPage = (page: Page): void => {
    const started = performance.now();
    void page
      .waitForLoadState('domcontentloaded', { timeout: 5000 })
      .then(() => this.observe(page, started))
      .catch(() => {
        if (!page.isClosed() && this.context === page.context())
          recordInjection(this.injections, false, performance.now() - started);
      });
  };

  private async observe(page: Page, started: number): Promise<void> {
    const status = await waitForScriptReady(page, 1000);
    if (this.context === page.context())
      recordInjection(this.injections, status.ready, performance.now() - started);
  }

  /**
   * Resolve the live frame immediately, but assign timeline positions in the
   * original arrival order. The buffer owns delivery, so a slow receipt must
   * never keep the next observation out of that buffer.
   */
  enqueueObservation<T>(
    identity: T | Promise<T>,
    accept: (value: T) => void | Promise<void>
  ): Promise<void> {
    const accepted = Promise.allSettled([this.admission, identity]).then(([, result]) => {
      if (result.status === 'rejected') throw result.reason;
      return { receipt: accept(result.value) };
    });
    this.admission = accepted.then(
      () => undefined,
      () => undefined
    );
    return accepted.then(({ receipt }) => receipt);
  }

  private async accept(frame: Frame, page: Page, raw: RawBrowserEvent): Promise<string> {
    const counters = this.deliveries;
    counters.eventsReceived++;
    counters.lastEventAt = new Date().toISOString();
    counters.lastEventType = recordedActionName(raw?.actionType);
    const handler = this.handler;
    if (!handler) {
      counters.eventsDroppedNoHandler++;
      throw new Error('Recording has no active consumer');
    }
    try {
      if (counters.lastEventType === 'unknown' || !raw.id || typeof raw.id !== 'string') {
        throw new Error('Unsupported recording event');
      }
      const identity = this.attribution.resolve(raw, async () => ({
        driverPageId: this.pageId?.(page),
        framePath: await frameSelectorPath(frame),
      }));
      await this.enqueueObservation(identity, (context) => {
        if (handler !== this.handler) throw new Error('Recording owner changed');
        // Page-supplied metadata cannot choose a different frame or tab.
        return handler({ ...raw, ...context });
      });
      this.attribution.acknowledge(raw.id);
      counters.eventsProcessed++;
      return raw.id;
    } catch {
      counters.eventsWithErrors++;
      // Never forward a consumer error to a page in another trust domain.
      throw new Error('Recording event was not accepted');
    }
  }

  async drain(): Promise<void> {
    // A page can navigate while its callback is in flight. The driver's
    // ordered buffer retains that receipt even after the document is gone.
    await Promise.allSettled([...this.pending]);
  }

  async dispose(): Promise<void> {
    const context = this.context;
    context?.off('page', this.onPage);
    await this.stopDocuments();
    await Promise.all(
      (context?.pages() ?? []).flatMap((page) =>
        page.frames().map(async (frame) => {
          try {
            await frame.evaluate('window.__vrooli_recording_cleanup?.()');
          } catch (error) {
            if (!frame.isDetached() && !page.isClosed()) throw error;
          }
        })
      )
    );
    await this.binding?.dispose();
    this.binding = undefined;
    this.attribution = new RecordingEventContextCache();
    this.context = undefined;
    this.clearEventHandler();
  }
}

export function createRecordingContextInitializer(
  options?: RecordingContextOptions
): RecordingContextInitializer {
  return new RecordingContextInitializer(options);
}
