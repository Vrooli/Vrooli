import { canReopenAddress } from '../../recording/privacy';
import { callbackHeaders } from '../../owner-channel';
/**
 * Page Events
 *
 * Handles page lifecycle events for multi-tab recording sessions.
 * Tracks new tabs, navigation events, and page closes, sending events
 * to the configured callback URL.
 *
 * Uses a separate circuit breaker from callback streaming to allow
 * independent failure handling for page events vs action events.
 */

import type { Page, Frame } from 'playwright-core';
import type { SessionManager } from '../../session';
import type { Config } from '../../config';
import { createCircuitBreaker, type CircuitBreaker } from '../../infra';
import { logger, scopedLog, LogContext } from '../../utils';
import type { DriverPageEvent } from './types';
import { captureThumbnail, emitHistoryCallback, readFaviconUrl, registerRecordingPage, unregisterRecordingPage } from './recording-pages';

// =============================================================================
// Circuit Breaker for Page Events
// =============================================================================

/**
 * Circuit breaker for page event streaming.
 * Separate from action callback to allow independent failure handling.
 */
export const pageEventCircuitBreaker: CircuitBreaker<string> = createCircuitBreaker({
  maxFailures: 5,
  resetTimeoutMs: 30_000, // 30 seconds
  name: 'pageEvent',
});

/** Timeout for page event callbacks (5 seconds) */
const PAGE_EVENT_TIMEOUT_MS = 5_000;
const PAGE_EVENT_RETRY_MS = 1_000;
const MAX_PENDING_PAGE_EVENTS = 256;

// =============================================================================
// Page Event Functions
// =============================================================================

/**
 * Send a page event to the callback URL with circuit breaker protection.
 */
export async function sendPageEvent(
  sessionId: string,
  callbackUrl: string,
  event: DriverPageEvent,
  routedTestMode = false
): Promise<boolean> {
  // Check if we should attempt half-open (atomically claims the attempt)
  const attemptHalfOpen = pageEventCircuitBreaker.tryEnterHalfOpen(sessionId);

  // Skip if circuit is open and we're not the half-open attempt
  if (pageEventCircuitBreaker.isOpen(sessionId) && !attemptHalfOpen) {
    logger.debug(scopedLog(LogContext.RECORDING, 'skipping page event (circuit open)'), {
      sessionId,
      eventType: event.eventType,
      driverPageId: event.driverPageId,
    });
    return false;
  }

  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), PAGE_EVENT_TIMEOUT_MS);

  try {
    const response = await fetch(callbackUrl, {
      method: 'POST',
      redirect: 'error', headers: { ...callbackHeaders(callbackUrl),
        'Content-Type': 'application/json',
        ...(routedTestMode ? { 'X-Vrooli-Test-Mode': '1' } : {}),
      },
      body: JSON.stringify(event),
      signal: controller.signal,
    });

    if (!response.ok) {
      throw new Error(`Page event callback returned ${response.status}: ${response.statusText}`);
    }

    pageEventCircuitBreaker.recordSuccess(sessionId);

    logger.debug(scopedLog(LogContext.RECORDING, 'page event sent'), {
      sessionId,
      eventType: event.eventType,
      driverPageId: event.driverPageId,
      url: event.url,
    });
    return true;
  } catch (err) {
    const circuitOpened = pageEventCircuitBreaker.recordFailure(sessionId);
    const errorMessage = err instanceof Error ? err.message : String(err);

    logger.warn(scopedLog(LogContext.RECORDING, 'page event send failed'), {
      sessionId,
      callbackUrl,
      eventType: event.eventType,
      error: errorMessage,
      circuitOpen: circuitOpened,
    });
    return false;
  } finally {
    clearTimeout(timeoutId);
  }
}

/**
 * Set up page lifecycle listeners for a recording session.
 * Tracks new tabs, navigation events, and page closes.
 *
 * @returns Immediate cleanup ownership and initial-page delivery readiness
 */
export function setupPageLifecycleListeners(
  sessionId: string,
  session: ReturnType<SessionManager['getSession']>,
  pageCallbackUrl: string,
  config: Config,
  routedTestMode = false
): { cleanup: () => void; ready: Promise<void> } {
  const context = session.context;
  type PendingPageEvent = { event: DriverPageEvent; resolve: () => void; reject: (error: Error) => void; attempting: boolean };
  const pending: PendingPageEvent[] = [];
  let deliveryActive = true;
  let deliveryRunning = false;
  let retryTimer: NodeJS.Timeout | undefined;
  const drain = async (): Promise<void> => {
    if (deliveryRunning || !deliveryActive) return;
    deliveryRunning = true;
    try {
      while (deliveryActive && pending.length > 0) {
        const item = pending[0];
        if (!item) break;
        item.attempting = true;
        const acknowledged = await sendPageEvent(sessionId, pageCallbackUrl, item.event, routedTestMode);
        item.attempting = false;
        if (acknowledged) {
          if (pending[0] === item) pending.shift();
          item.resolve();
          continue;
        }
        if (deliveryActive) {
          // Retry the same serialized observation and timestamp. The BAS server
          // journal's stable page-event ID makes a lost-response replay idempotent.
          retryTimer = setTimeout(() => {
            retryTimer = undefined;
            void drain();
          }, PAGE_EVENT_RETRY_MS);
        } else {
          if (pending[0] === item) pending.shift();
          item.reject(new Error('recording stopped before page event acknowledgement'));
        }
        break;
      }
    } finally {
      deliveryRunning = false;
    }
  };
  const send = (event: DriverPageEvent): Promise<void> => new Promise((resolve, reject) => {
    if (!deliveryActive) {
      reject(new Error('recording page event delivery is closed'));
      return;
    }
    if (pending.length >= MAX_PENDING_PAGE_EVENTS) {
      reject(new Error(`recording page event queue exceeded ${MAX_PENDING_PAGE_EVENTS} pending events`));
      return;
    }
    pending.push({ event: { ...event }, resolve, reject, attempting: false });
    void drain();
  });
  const listeners = new Map<Page, () => void>();
  let active = true;
  const reportError = (error: unknown): void => {
    logger.warn(scopedLog(LogContext.RECORDING, 'page event listener failed'), {
      sessionId, error: error instanceof Error ? error.message : String(error),
    });
  };
  const event = (pageId: string, eventType: DriverPageEvent['eventType'], url = '', title = '', faviconUrl?: string, timestamp = new Date().toISOString()): DriverPageEvent => ({
    sessionId, driverPageId: pageId, vrooliPageId: '', eventType, url, title, faviconUrl,
    timestamp,
  });

  const attach = (page: Page, pageId: string, admitted = Promise.resolve(true)): (() => void) | undefined => {
    if (!active || page.isClosed() || listeners.has(page)) return;
    const owns = (): boolean => active && listeners.get(page) === detach;
    const navigate = async (frame: Frame): Promise<void> => {
      if (!owns() || frame !== page.mainFrame()) return;
      const url = page.url();
      if (!await admitted || !owns()) return;
      await page.waitForLoadState('domcontentloaded', { timeout: 5000 }).catch(() => {});
      if (!owns() || page.url() !== url) return;
      const [title, faviconUrl] = await Promise.all([page.title().catch(() => ''), readFaviconUrl(page)]);
      if (!owns() || page.url() !== url) return;
      await send(event(pageId, 'navigated', url, title, faviconUrl));
      if (!owns() || page.url() !== url || !config.history.callbackUrl || !canReopenAddress(url)) return;
      const thumbnail = config.history.thumbnailEnabled
        ? await captureThumbnail(page, config.history.thumbnailQuality)
        : undefined;
      if (owns() && page.url() === url) await emitHistoryCallback(config, sessionId, url, title, 'navigate', thumbnail);
    };
    const close = async (): Promise<void> => {
      if (!owns()) return;
      detach();
      unregisterRecordingPage(session, page);
      if (!await admitted || !active) return;
      await send(event(pageId, 'closed'));
    };
    const onNavigate = (frame: Frame): Promise<void> => navigate(frame).catch(reportError);
    const onClose = (): Promise<void> => close().catch(reportError);
    const detach = (): void => {
      page.off('framenavigated', onNavigate);
      page.off('close', onClose);
      listeners.delete(page);
    };
    listeners.set(page, detach);
    page.on('framenavigated', onNavigate);
    page.on('close', onClose);
    return detach;
  };

  const newPage = async (page: Page): Promise<void> => {
    if (!active) return;
    const createdAt = new Date().toISOString();
    const alreadyRegistered = session.pageBindings.has(page);
    const pageId = registerRecordingPage(session, page);
    let settle!: (published: boolean) => void;
    const admitted = new Promise<boolean>((resolve) => { settle = resolve; });
    // Observe immediately, but publish later events only after creation.
    const detach = attach(page, pageId, admitted);
    let published = false;
    try {
      const opener = await page.opener();
      if (!active) return;
      if (!active || page.isClosed()) return;
      const url = page.url();
      await send({
        ...event(pageId, 'created', url, '', undefined, createdAt),
        openerDriverPageId: opener ? session.pageBindings.getId(opener) : undefined,
      });
      published = true;
    } finally {
      if (!published) {
        detach?.();
        if (!alreadyRegistered) unregisterRecordingPage(session, page);
      }
      settle(published);
    }
  };
  const onNewPage = (page: Page): Promise<void> => newPage(page).catch(reportError);
  context.on('page', onNewPage);
  for (const page of session.context.pages()) attach(page, registerRecordingPage(session, page));

  const initialPage = session.page;
  const initialId = session.pageBindings.getId(initialPage);
  const ready = (async (): Promise<void> => {
    if (!initialId) return;
    const url = initialPage.url();
    const [title, faviconUrl] = await Promise.all([initialPage.title().catch(() => ''), readFaviconUrl(initialPage)]);
    if (active && listeners.has(initialPage) && initialPage.url() === url) {
      await send(event(initialId, 'initial', url, title, faviconUrl));
    }
  })();
  void ready.catch(reportError);
  const cleanup = (): void => {
    active = false;
    deliveryActive = false;
    if (retryTimer) clearTimeout(retryTimer);
    retryTimer = undefined;
    const inFlight = pending.find((item) => item.attempting);
    for (const item of [...pending]) {
      if (item !== inFlight) {
        const index = pending.indexOf(item);
        if (index >= 0) pending.splice(index, 1);
        item.reject(new Error('recording stopped before page event acknowledgement'));
      }
    }
    context.off('page', onNewPage);
    for (const detach of listeners.values()) detach();
    pageEventCircuitBreaker.cleanup(sessionId);
  };
  return { cleanup, ready };
}
