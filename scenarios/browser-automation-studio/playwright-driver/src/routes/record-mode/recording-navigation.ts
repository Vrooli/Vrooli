/**
 * Recording Navigation
 *
 * Handles navigation operations for recording sessions:
 * - Navigate to URLs
 * - Reload page
 * - Go back/forward in history
 * - Get navigation state
 * - Get navigation stack (for back/forward popup)
 *
 * The active browser page owns navigation history.
 */

import type { IncomingMessage, ServerResponse } from 'http';
import type { SessionManager } from '../../session';
import type { Page } from 'rebrowser-playwright';
import { createCDPSession, detachCDPSession } from '../../session/cdp-session';
import type { Config } from '../../config';
import { parseJsonBody, sendJson, sendError } from '../../middleware';
import { logger, SessionNotFoundError } from '../../utils';
import { recordingOwner, recordingPermissionDenied, sendRecordingError } from './recording-ownership';
import { verifyScriptInjection } from '../../recording';
import { clearFrameCache } from '../../session/frame-cache';
import { enqueuePageMutation } from '../../session/live-input';
import { isWorkspaceTarget } from '../../session/workspace-scope';
import { captureThumbnail, emitHistoryCallback, readFaviconUrl } from './recording-pages';
import type { NavigateRequest, NavigationResponse, NavigationStateResponse } from './types';

type NavigationHistory = { currentIndex: number; entries: Array<{ id: number; url: string; title: string }> };

export type BrowserDocumentBinding = {
  document_id: string;
  frame_id: string;
  origin: string;
};

export type BrowserDocumentObservation = BrowserDocumentBinding & {
  document_id_status: 'observed' | 'unavailable';
};

/**
 * Observe only the active top-level document identity and origin. Chromium's
 * loader ID stays stable for same-document history changes and changes when a
 * new document loads, so protected operations can reject stale bindings
 * without reading page content or exposing a full URL.
 */
export async function readBrowserDocumentObservation(page: Page): Promise<BrowserDocumentObservation> {
  const unavailable: BrowserDocumentObservation = {
    document_id_status: 'unavailable',
    document_id: '',
    frame_id: '',
    origin: '',
  };
  let cdp: Awaited<ReturnType<typeof createCDPSession>> | undefined;
  try {
    cdp = await createCDPSession(page);
    const response = (await cdp.send('Page.getFrameTree')) as {
      frameTree?: { frame?: { id?: unknown; loaderId?: unknown; url?: unknown } };
    };
    const frame = response.frameTree?.frame;
    if (
      typeof frame?.id !== 'string' ||
      frame.id.length === 0 ||
      typeof frame.loaderId !== 'string' ||
      frame.loaderId.length === 0 ||
      typeof frame.url !== 'string'
    ) {
      return unavailable;
    }
    let documentURL: URL;
    try {
      documentURL = new URL(frame.url);
    } catch {
      return unavailable;
    }
    if (
      (documentURL.protocol !== 'http:' && documentURL.protocol !== 'https:') ||
      documentURL.origin === 'null'
    ) {
      return unavailable;
    }
    return {
      document_id_status: 'observed',
      document_id: frame.loaderId,
      frame_id: frame.id,
      origin: documentURL.origin,
    };
  } catch {
    return unavailable;
  } finally {
    if (cdp) await detachCDPSession(cdp).catch(() => undefined);
  }
}

export async function readBrowserDocumentBinding(page: Page): Promise<BrowserDocumentBinding | undefined> {
  const observation = await readBrowserDocumentObservation(page);
  if (observation.document_id_status !== 'observed') return undefined;
  return {
    document_id: observation.document_id,
    frame_id: observation.frame_id,
    origin: observation.origin,
  };
}

// Every history observation owns a short-lived attachment to the original page.
async function readBrowserHistory(page: Page, assertCurrent: () => void): Promise<NavigationHistory> {
  const cdp = await createCDPSession(page);
  let history;
  try {
    assertCurrent();
    history = await cdp.send('Page.getNavigationHistory');
  } finally {
    await detachCDPSession(cdp);
  }
  assertCurrent();
  return history;
}

function navigationAbility(history: Awaited<ReturnType<typeof readBrowserHistory>>): { can_go_back: boolean; can_go_forward: boolean } {
  return {
    can_go_back: history.currentIndex > 0,
    can_go_forward: history.currentIndex < history.entries.length - 1,
  };
}

type NavigationOperation = 'navigate' | 'reload' | 'go-back' | 'go-forward';

// All recording navigation uses the same lease/page admission and completion.
function navigationHandler(operation: NavigationOperation): (
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config,
) => Promise<void> {
  return async (
    req: IncomingMessage,
    res: ServerResponse,
    sessionId: string,
    sessionManager: SessionManager,
    config: Config
  ): Promise<void> => {
    try {
      const body = await parseJsonBody(req, config);
      const ownedSession = recordingOwner(body, sessionId, sessionManager);
      const session = ownedSession();
      const workspaceTarget = isWorkspaceTarget(session);
      const page = session.page;
      const pageId = session.pageBindings.getId(page);
      if (!pageId) throw new Error('Active recording page is not registered');
      const request = body as unknown as NavigateRequest;
      if (request.expected_page_id !== undefined && request.expected_page_id !== pageId) {
        sendJson(res, 409, { error: 'PAGE_CHANGED', message: 'The selected recording tab changed before navigation started' });
        return;
      }
      const ownedPage = (): void => {
        if (ownedSession().page !== page || session.pageBindings.getId(page) !== pageId) throw new SessionNotFoundError(sessionId);
      };
      sessionManager.updateActivity(sessionId);
      const options = { waitUntil: request.wait_until || 'load', timeout: request.timeout_ms ?? config.execution.navigationTimeoutMs };
      const direction = operation === 'go-back' ? -1 : operation === 'go-forward' ? 1 : 0;
      const before = direction ? await readBrowserHistory(page, ownedPage) : undefined;
      ownedPage();
      const noHistory = (): void => sendJson(res, 400, {
        error: direction < 0 ? 'CANNOT_GO_BACK' : 'CANNOT_GO_FORWARD',
        message: direction < 0 ? 'No history to go back to' : 'No forward history to navigate to',
      });
      let normalizedUrl = request.url;
      if (operation === 'navigate') {
        if (!normalizedUrl || typeof normalizedUrl !== 'string') {
          sendJson(res, 400, { error: 'MISSING_URL', message: 'url field is required' });
          return;
        }
        normalizedUrl = normalizedUrl.trim();
        if (normalizedUrl && !normalizedUrl.match(/^[a-zA-Z][a-zA-Z0-9+.-]*:/)) normalizedUrl = `https://${normalizedUrl}`;
      } else if (operation === 'reload') {
        // Reload has no preflight browser mutation.
      } else {
        if (!before || before.currentIndex + direction < 0 || before.currentIndex + direction >= before.entries.length) return noHistory();
        // Same-document navigation can succeed with a null Playwright response.
      }
      const targetURL = operation === 'navigate'
        ? normalizedUrl
        : direction !== 0 && before
          ? before.entries[before.currentIndex + direction]?.url
          : page.url();
      const permissionDenied = recordingPermissionDenied(session, 'navigate', targetURL);
      if (permissionDenied) {
        sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: permissionDenied, kind: 'auth', retryable: false } });
        return;
      }
      await enqueuePageMutation(page, async () => {
        ownedPage();
        const denied = recordingPermissionDenied(ownedSession(), 'navigate', targetURL);
        if (denied) throw new Error(`BROWSER_PERMISSION_DENIED: ${denied}`);
        // Retire the prior frame epoch before the browser mutation. A reload
        // can keep URL and viewport stable, so completion-time invalidation is late.
        clearFrameCache(sessionId);
        if (operation === 'navigate') {
          await page.goto(normalizedUrl, options);
        } else if (operation === 'reload') {
          await page.reload(options);
        } else {
          await (direction < 0 ? page.goBack(options) : page.goForward(options));
        }
        ownedPage();
      });
      ownedPage();
      if (operation === 'navigate' && !workspaceTarget) {
        // Verify recording script loaded after navigation
        // This is critical for detecting injection failures on external URLs
        try {
          const verification = await verifyScriptInjection(page);
          if (!verification.loaded) {
            logger.warn('recording: script not loaded after navigation', {
              sessionId,
              url: normalizedUrl,
              verification: {
                loaded: verification.loaded,
                ready: verification.ready,
                inMainContext: verification.inMainContext,
                handlersCount: verification.handlersCount,
                error: verification.error,
              },
            });
          } else if (!verification.ready) {
            logger.warn('recording: script loaded but not ready after navigation', {
              sessionId,
              url: normalizedUrl,
              verification: {
                loaded: verification.loaded,
                ready: verification.ready,
                inMainContext: verification.inMainContext,
                handlersCount: verification.handlersCount,
              },
            });
          } else if (!verification.inMainContext) {
            logger.warn('recording: script running in ISOLATED context (should be MAIN)', {
              sessionId,
              url: normalizedUrl,
              verification,
            });
          } else {
            logger.info('recording: script verified after navigation', {
              sessionId,
              url: normalizedUrl,
              handlersCount: verification.handlersCount,
              version: verification.version,
            });
          }
        } catch (verifyError) {
          logger.warn('recording: verification failed after navigation', {
            sessionId,
            url: normalizedUrl,
            error: verifyError instanceof Error ? verifyError.message : String(verifyError),
          });
        }

        ownedPage();
      }
      const [title, faviconUrl] = workspaceTarget
        ? ['', undefined]
        : await Promise.all([page.title().catch(() => ''), readFaviconUrl(page)]);
      ownedPage();
      let screenshot: string | undefined;
      if (operation === 'navigate' && request.capture) {
        try {
          const buffer = await page.screenshot({ fullPage: true, type: 'jpeg', quality: 70 });
          screenshot = `data:image/jpeg;base64,${buffer.toString('base64')}`;
        } catch (error) {
          logger.warn('recording: screenshot capture failed', { sessionId, error: error instanceof Error ? error.message : String(error) });
        }
        ownedPage();
      }
      const recordHistory = operation === 'navigate' && !workspaceTarget && config.history.callbackUrl;
      const thumbnail = recordHistory && config.history.thumbnailEnabled
        ? await captureThumbnail(page, config.history.thumbnailQuality) : undefined;
      ownedPage();

      const history = await readBrowserHistory(page, ownedPage);
      ownedPage();
      if (before && history.entries[history.currentIndex]?.id === before.entries[before.currentIndex]?.id) return noHistory();
      const url = page.url();
      // Publish cache/callback/response only after all awaited work is current.
      clearFrameCache(sessionId);
      if (recordHistory) {
        emitHistoryCallback(config, sessionId, url, title, 'navigate', thumbnail).catch(() => {
          // The callback owner logs delivery failures.
        });
      }
      const response: NavigationResponse = {
        session_id: sessionId, driver_page_id: pageId, url,
        title: workspaceTarget ? history.entries[history.currentIndex]?.title ?? '' : title,
        favicon_url: faviconUrl,
        ...navigationAbility(history), screenshot,
      };
      sendJson(res, 200, response);
    } catch (error) {
      sendRecordingError(res, error as Error, `/session/${sessionId}/record/${operation}`);
    }
  };
}

export const handleRecordNavigate = navigationHandler('navigate');
export const handleRecordReload = navigationHandler('reload');
export const handleRecordGoBack = navigationHandler('go-back');
export const handleRecordGoForward = navigationHandler('go-forward');

// History observations retain the admitted lease and selected page across CDP work.
function navigationReadHandler(stack: boolean) {
  return async (
    req: IncomingMessage, res: ServerResponse, sessionId: string,
    sessionManager: SessionManager, _config: Config
  ): Promise<void> => {
    try {
      const query = Object.fromEntries(new URL(req.url ?? '', 'http://driver').searchParams);
      const ownedSession = recordingOwner(query, sessionId, sessionManager);
      const session = ownedSession();
      const urlOnly = !stack && query.url_only === 'true';
      const currentOnly = urlOnly || (!stack && session.spec?.permission_profile && !session.spec.permission_profile.history_read);
      const permissionDenied = recordingPermissionDenied(session, currentOnly ? 'observe' : 'history_read');
      if (permissionDenied) {
        sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: permissionDenied, kind: 'auth', retryable: false } });
        return;
      }
      const page = session.page;
      const pageId = session.pageBindings.getId(page);
      if (!pageId || query.expected_page_id !== pageId) {
        sendJson(res, 409, {error: 'PAGE_CHANGED', message: 'The selected recording tab changed before history was read'});
        return;
      }
      const assertCurrent = (): void => {
        if (ownedSession().page !== page || session.pageBindings.getId(page) !== pageId) {
          throw new SessionNotFoundError(sessionId);
        }
      };
      assertCurrent();
      if (currentOnly) {
        // Current-page authorization needs the URL, never another history entry.
        const url = page.url();
        const title = urlOnly ? '' : await page.title().catch(() => '');
        assertCurrent();
        if (page.url() !== url || recordingPermissionDenied(ownedSession(), 'observe')) {
          sendJson(res, 409, { error: 'PAGE_CHANGED', message: 'The current page changed during observation' });
          return;
        }
        const response: NavigationStateResponse = {
          session_id: sessionId, url, title, can_go_back: false, can_go_forward: false,
        };
        sendJson(res, 200, response);
        return;
      }
      const title = stack ? '' : await page.title().catch(() => '');
      assertCurrent();
      const history = await readBrowserHistory(page, assertCurrent);
      assertCurrent();
      const outOfScope = history.entries.some(entry => recordingPermissionDenied(ownedSession(), 'history_read', entry.url));
      if (outOfScope) {
        sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: 'history contains a URL outside the admitted scope', kind: 'auth', retryable: false } });
        return;
      }
      if (stack) {
        const entries = history.entries.map(({ url, title }) => ({ url, title }));
        sendJson(res, 200, {
          session_id: sessionId,
          back_stack: entries.slice(0, history.currentIndex).reverse(),
          current: entries[history.currentIndex] ?? null,
          forward_stack: entries.slice(history.currentIndex + 1),
        });
      } else {
        const response: NavigationStateResponse = {
          session_id: sessionId, url: page.url(), title, ...navigationAbility(history),
        };
        sendJson(res, 200, response);
      }
    } catch (error) {
      sendError(res, error as Error, `/session/${sessionId}/record/navigation-${stack ? 'stack' : 'state'}`);
    }
  };
}

export const handleRecordNavigationState = navigationReadHandler(false);
export const handleRecordNavigationStack = navigationReadHandler(true);
