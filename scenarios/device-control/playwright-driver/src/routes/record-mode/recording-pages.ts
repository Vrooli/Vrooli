import { withViewport } from '../../session/viewport';
import { canReopenAddress, historyImageOptions } from '../../recording/privacy';
import { callbackHeaders } from '../../owner-channel';
/**
 * Recording Pages
 *
 * Handles multi-tab page management and history callbacks for recording sessions.
 * Includes:
 * - Creating new pages/tabs
 * - Switching active page for frame streaming and input forwarding
 * - History callback support for navigation tracking
 */

import { randomUUID } from 'crypto';
import type { IncomingMessage, ServerResponse } from 'http';
import type { Page } from 'playwright-core';
import type { SessionManager } from '../../session';
import type { Config } from '../../config';
import { parseJsonBody, sendJson, sendError } from '../../middleware';
import { logger, SessionNotFoundError } from '../../utils';
import { recordingOwner } from './recording-ownership';
import type { ActivePageRequest, ActivePageResponse, HistoryEntryCallback } from './types';
import { clearFrameCache } from '../../session/frame-cache';
import { selectActivePage } from '../../session/active-page';

/** Read the existing document; tab chrome must never refetch its HTML. */
export async function readFaviconUrl(page: Page): Promise<string> {
  try {
    return await page.evaluate(() => {
      const icon = document.querySelector<HTMLLinkElement>('link[rel~="icon" i][href]');
      const url = new URL(icon?.href || '/favicon.ico', document.baseURI);
      return ['http:', 'https:'].includes(url.protocol) || url.href.startsWith('data:image/') ? url.href : '';
    });
  } catch {
    return '';
  }
}

// =============================================================================
// History Callback Support
// =============================================================================

/** Timeout for history callback requests */
const HISTORY_CALLBACK_TIMEOUT_MS = 5000;

/**
 * Capture a small thumbnail of the current page for history entries.
 * Returns base64-encoded JPEG or undefined on failure.
 */
export async function captureThumbnail(page: Page, quality: number): Promise<string | undefined> {
  try {
    const buffer = await withViewport(page, () => page.screenshot({
      type: 'jpeg',
      quality,
      fullPage: false,
      ...historyImageOptions(page),
    }));
    return buffer.toString('base64');
  } catch {
    logger.warn('recording: masked thumbnail unavailable');
    return undefined;
  }
}

/**
 * Emit a history entry callback to the configured URL.
 * Fire-and-forget - failures are logged but don't affect navigation.
 * Exported for use by page-events.ts and recording-navigation.ts for framenavigated events.
 */
export async function emitHistoryCallback(
  config: Config,
  sessionId: string,
  url: string,
  title: string,
  navigationType: 'navigate' | 'back' | 'forward',
  thumbnail?: string
): Promise<void> {
  const callbackUrl = config.history.callbackUrl;
  if (!callbackUrl || !canReopenAddress(url)) return;

  const payload: HistoryEntryCallback = {
    session_id: sessionId,
    entry: {
      id: randomUUID(),
      url,
      title,
      timestamp: new Date().toISOString(),
      thumbnail,
    },
    navigation_type: navigationType,
  };

  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), HISTORY_CALLBACK_TIMEOUT_MS);

  try {
    const response = await fetch(callbackUrl, {
      method: 'POST',
      redirect: 'error', headers: { ...callbackHeaders(callbackUrl), 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
      signal: controller.signal,
    });

    if (!response.ok) {
      logger.warn('recording: history callback returned error', {
        sessionId,
        status: response.status,
        statusText: response.statusText,
      });
    }
  } catch (err) {
    logger.warn('recording: history callback failed', {
      sessionId,
      error: err instanceof Error ? err.message : String(err),
    });
  } finally {
    clearTimeout(timeoutId);
  }
}

// =============================================================================
// Multi-Tab Page Handlers
// =============================================================================

/** Register a recording page once, including pages discovered by the context event. */
export function registerRecordingPage(
  session: ReturnType<SessionManager['getSession']>,
  page: Page
): string {
  const existing = session.pageBindings.getId(page);
  return existing ?? session.pageBindings.register(page, randomUUID());
}

// Explicit rollback and recording close callbacks converge on the same registry cleanup.
export function unregisterRecordingPage(session: ReturnType<SessionManager['getSession']>, page: Page): void {
  session.pageBindings.remove(page);
  if (session.page === page) {
    session.frameStack.length = 0;
    const next = session.context.pages().find(candidate => !candidate.isClosed());
    if (next) selectActivePage(session, next);
    clearFrameCache(session.id);
  }
}

function selectRecordingPage(session: ReturnType<SessionManager['getSession']>, page: Page): void {
  if (session.page !== page) session.frameStack.length = 0;
  selectActivePage(session, page);
  clearFrameCache(session.id);
}

/** Close the admitted browser page and return the resulting browser selection. */
export async function handleRecordClosePage(
  req: IncomingMessage, res: ServerResponse, sessionId: string,
  sessionManager: SessionManager, config: Config
): Promise<void> {
  try {
    const body = await parseJsonBody(req, config);
    const ownedSession = recordingOwner(body, sessionId, sessionManager);
    const session = ownedSession();
    const { page_id: pageId } = body as unknown as ActivePageRequest;
    if (!pageId) {
      sendJson(res, 400, { error: 'MISSING_PAGE_ID', message: 'page_id field is required' });
      return;
    }
    const page = session.pageBindings.getPage(pageId);
    if (!page) {
      sendJson(res, 404, { error: 'PAGE_NOT_FOUND', message: `Page ${pageId} not found` });
      return;
    }
    sessionManager.updateActivity(sessionId);
    await page.close();
    ownedSession();
    unregisterRecordingPage(session, page);
    sendJson(res, 200, { closed_page_id: pageId, active_page_id: session.pageBindings.getId(session.page) ?? '' });
  } catch (error) {
    sendError(res, error as Error, `/session/${sessionId}/record/close-page`);
  }
}

/**
 * Create a new page (tab) in the recording session.
 *
 * POST /session/:id/record/new-page
 *
 * Creates a new browser tab and switches to it. The new page will trigger
 * the page_created event callback to notify the API.
 */
export async function handleRecordNewPage(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  try {
    const body = await parseJsonBody(req, config);
    const ownedSession = recordingOwner(body, sessionId, sessionManager);
    const session = ownedSession();
    sessionManager.updateActivity(sessionId);
    const request = body as { url?: string; opener_driver_page_id?: string };

    // Default to about:blank if no URL provided
    const url = request.url || 'about:blank';

    // When restoring a popup, create it through the exact owned opener so
    // Playwright and BAS retain the same page.opener relationship.
    let newPage: Page;
    const openerPageID = request.opener_driver_page_id?.trim();
    if (openerPageID) {
      const opener = session.pageBindings.getPage(openerPageID);
      if (!opener || opener.isClosed()) throw new Error('opener page is not available in this owned session');
      const popupName = `vrooli-profile-restore-${randomUUID()}`;
      const pagesBefore = new Set(session.context.pages());
      const popupReady = opener.waitForEvent('popup', { timeout: config.execution.navigationTimeoutMs });
      try {
        const opened = await opener.evaluate((name: string) => window.open('about:blank', name) !== null, popupName);
        if (!opened) throw new Error(`browser blocked popup from opener page ${openerPageID}`);
        newPage = await popupReady;
        await newPage.evaluate(() => { window.name = ''; });
      } catch (error) {
        // A browser may create the page and then lose the popup event/route
        // handoff. Identify cleanup by this request's unique transient name.
        void popupReady.catch(() => undefined);
        for (const candidate of session.context.pages()) {
          if (pagesBefore.has(candidate)) continue;
          const belongsToRequest = await candidate.evaluate((name: string) => window.name === name, popupName).catch(() => false);
          if (!belongsToRequest) continue;
          try {
            await candidate.close();
            unregisterRecordingPage(session, candidate);
          } catch (cleanupError) {
            throw new Error(`Popup creation failed: ${String(error)}; owned popup cleanup failed: ${String(cleanupError)}`);
          }
          break;
        }
        throw error;
      }
    } else {
      newPage = await session.context.newPage();
    }

    let pageId: string;
    let title: string;
    let faviconUrl: string;
    try {
      ownedSession();
      pageId = registerRecordingPage(session, newPage);
      await newPage.goto(url, { waitUntil: 'domcontentloaded', timeout: config.execution.navigationTimeoutMs });
      ownedSession();
      [title, faviconUrl] = await Promise.all([newPage.title().catch(() => ''), readFaviconUrl(newPage)]);
      ownedSession();
      if (newPage.isClosed() || session.pageBindings.getPage(pageId) !== newPage) throw new SessionNotFoundError(sessionId);
    } catch (error) {
      try {
        await newPage.close();
        unregisterRecordingPage(session, newPage);
      } catch (cleanupError) {
        throw new Error(`New tab command failed: ${String(error)}; page cleanup failed: ${String(cleanupError)}`);
      }
      throw error;
    }

    // Switch to the new page
    selectRecordingPage(session, newPage);

    logger.info('recording: new page created by user request', {
      sessionId,
      pageId,
      url,
      title,
      totalPages: session.context.pages().length,
    });

    sendJson(res, 201, {
      driver_page_id: pageId,
      url: newPage.url(),
      title,
      favicon_url: faviconUrl,
    });
  } catch (error) {
    sendError(res, error as Error, `/session/${sessionId}/record/new-page`);
  }
}

/**
 * Switch the active page for frame streaming and input forwarding.
 *
 * POST /session/:id/record/active-page
 *
 * This endpoint enables multi-tab recording by allowing the client to switch
 * which page receives frame streaming and input forwarding.
 *
 * The page_id is a UUID assigned by the driver when pages are created.
 * This ID is sent to the API in page_created events and stored for reference.
 */
export async function handleRecordActivePage(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  try {
    const body = await parseJsonBody(req, config);
    const ownedSession = recordingOwner(body, sessionId, sessionManager);
    const session = ownedSession();
    const request = body as unknown as ActivePageRequest;

    if (!request.page_id) {
      sendJson(res, 400, {
        error: 'MISSING_PAGE_ID',
        message: 'page_id field is required',
      });
      return;
    }

    // Find the page by ID using the page ID map
    const targetPage = session.pageBindings.getPage(request.page_id);

    if (!targetPage) {
      // List available page IDs for debugging
      const availableIds = Array.from(session.pageBindings.ids());
      sendJson(res, 404, {
        error: 'PAGE_NOT_FOUND',
        message: `Page with ID ${request.page_id} not found.`,
        available_page_ids: availableIds,
      });
      return;
    }

    // Check if the page is still open
    if (targetPage.isClosed()) {
      sendJson(res, 410, {
        error: 'PAGE_CLOSED',
        message: `Page ${request.page_id} has been closed`,
      });
      return;
    }

    sessionManager.updateActivity(sessionId);
    const title = await targetPage.title().catch(() => '');
    ownedSession();
    if (targetPage.isClosed() || session.pageBindings.getPage(request.page_id) !== targetPage) throw new SessionNotFoundError(sessionId);

    // Get the previous page ID for logging
    const previousPageId = session.pageBindings.getId(session.page) || 'unknown';

    selectRecordingPage(session, targetPage);

    // Get page info for response
    const url = targetPage.url();

    logger.info('recording: active page switched', {
      sessionId,
      previousPageId,
      newPageId: request.page_id,
      pageIndex: session.context.pages().indexOf(session.page),
      url,
      title,
    });

    const response: ActivePageResponse = {
      session_id: sessionId,
      active_page_id: request.page_id,
      url,
      title,
    };

    sendJson(res, 200, response);
  } catch (error) {
    sendError(res, error as Error, `/session/${sessionId}/record/active-page`);
  }
}
