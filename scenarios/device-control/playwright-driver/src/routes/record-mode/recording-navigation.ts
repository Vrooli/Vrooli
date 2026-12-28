import { withViewport } from '../../session/viewport';
import { canReopenAddress } from '../../recording/privacy';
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
import type { Page } from 'playwright-core';
import { createCDPSession, detachCDPSession } from '../../session/cdp-session';
import type { Config } from '../../config';
import { parseJsonBody, sendJson, sendError } from '../../middleware';
import { logger, SessionNotFoundError } from '../../utils';
import { recordingOwner, recordingPermissionDenied, sendRecordingError } from './recording-ownership';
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

function reportsHistory(session: ReturnType<SessionManager['getSession']>): boolean {
  return !isWorkspaceTarget(session) && (!session.spec?.permission_profile || !!session.spec.permission_profile.history_read);
}

function navigationAbility(history?: NavigationHistory): { can_go_back: boolean; can_go_forward: boolean } {
  return {
    can_go_back: !!history && history.currentIndex > 0,
    can_go_forward: !!history && history.currentIndex < history.entries.length - 1,
  };
}

type NavigationOperation = 'navigate' | 'reload' | 'go-back' | 'go-forward' | 'traverse';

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
      const selected = operation === 'traverse';
      const before = direction || selected ? await readBrowserHistory(page, ownedPage) : undefined;
      ownedPage();
      const noHistory = (): void => sendJson(res, 400, {
        error: direction < 0 ? 'CANNOT_GO_BACK' : 'CANNOT_GO_FORWARD',
        message: direction < 0 ? 'No history to go back to' : 'No forward history to navigate to',
      });
      const unavailable = (): void => sendJson(res, 409, { error: 'NAVIGATION_UNAVAILABLE', message: 'History entry unavailable' });
      const destination = selected
        ? before?.entries.find(entry => String(entry.id) === request.entry_id)
        : before?.entries[before.currentIndex + direction];
      let normalizedUrl = request.url;
      if (operation === 'navigate') {
        if (!normalizedUrl || typeof normalizedUrl !== 'string') {
          sendJson(res, 400, { error: 'MISSING_URL', message: 'url field is required' });
          return;
        }
        normalizedUrl = normalizedUrl.trim();
        if (normalizedUrl && !normalizedUrl.match(/^[a-zA-Z][a-zA-Z0-9+.-]*:/)) normalizedUrl = `https://${normalizedUrl}`;
      } else if (selected) {
        if (!destination || destination === before?.entries[before.currentIndex]) return unavailable();
        if (recordingPermissionDenied(session, 'history_read', destination.url)) return unavailable();
      } else if (operation === 'reload') {
        // Reload has no preflight browser mutation.
      } else {
        if (!before || before.currentIndex + direction < 0 || before.currentIndex + direction >= before.entries.length) return noHistory();
        // Same-document navigation can succeed with a null Playwright response.
      }
      const targetURL = operation === 'navigate'
        ? normalizedUrl
        : destination?.url ?? page.url();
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
        const finish = targetURL && session.pipelineManager?.isRecording()
          ? session.pipelineManager.beginNavigation(page, targetURL) : undefined;
        try {
          if (operation === 'navigate') {
            await page.goto(normalizedUrl, options);
          } else if (operation === 'reload') {
            await page.reload(options);
          } else if (selected && destination) {
            // Traverse once by Chromium entry ID, including same-document visits.
            const cdp = await createCDPSession(page);
            try {
              ownedPage();
              await Promise.all([
                page.waitForNavigation(options),
                cdp.send('Page.navigateToHistoryEntry', { entryId: destination.id }),
              ]);
            } finally {
              await detachCDPSession(cdp);
            }
          } else {
            await (direction < 0 ? page.goBack(options) : page.goForward(options));
          }
        } finally {
          finish?.();
        }
        ownedPage();
      });
      ownedPage();
      const [title, faviconUrl] = workspaceTarget
        ? ['', undefined]
        : await Promise.all([page.title().catch(() => ''), readFaviconUrl(page)]);
      ownedPage();
      let screenshot: string | undefined;
      if (operation === 'navigate' && request.capture) {
        try {
          const buffer = await withViewport(page, () => page.screenshot({ fullPage: true, type: 'jpeg', quality: 70 }));
          screenshot = `data:image/jpeg;base64,${buffer.toString('base64')}`;
        } catch (error) {
          logger.warn('recording: screenshot capture failed', { sessionId, error: error instanceof Error ? error.message : String(error) });
        }
        ownedPage();
      }
      // While recording, the lifecycle listener observes committed navigations
      // including redirects. A direct route must never emit a second copy.
      const historyUrl = page.url();
      const recordHistory = operation === 'navigate' && !workspaceTarget && !session.pageLifecycleCleanup
        && config.history.callbackUrl && canReopenAddress(historyUrl);
      const thumbnail = recordHistory && config.history.thumbnailEnabled
        ? await captureThumbnail(page, config.history.thumbnailQuality) : undefined;
      ownedPage();

      // Only a history traversal needs to verify its entry. Other
      // navigations report the stack only for an authorized recorder.
      const report = reportsHistory(session);
      const history = before || report ? await readBrowserHistory(page, ownedPage) : undefined;
      ownedPage();
      if (selected && history && history.entries[history.currentIndex]?.id !== destination?.id) return unavailable();
      if (before && history && history.entries[history.currentIndex]?.id === before.entries[before.currentIndex]?.id) return noHistory();
      const url = page.url();
      // Publish cache/callback/response only after all awaited work is current.
      clearFrameCache(sessionId);
      if (recordHistory && historyUrl === url) {
        emitHistoryCallback(config, sessionId, url, title, 'navigate', thumbnail).catch(() => {
          // The callback owner logs delivery failures.
        });
      }
      const response: NavigationResponse = {
        session_id: sessionId, driver_page_id: pageId, url,
        title,
        favicon_url: faviconUrl,
        ...navigationAbility(report ? history : undefined), screenshot,
      };
      sendJson(res, 200, response);
    } catch (error) {
      sendRecordingError(res, error as Error, `/session/${sessionId}/record/${operation}`);
    }
  };
}

export const handleRecordNavigate = navigationHandler('navigate');
export const handleRecordReload = navigationHandler('reload');
export const handleRecordTraverse = navigationHandler('traverse');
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
      // Retained surfaces checkpoint a page, never its back stack. Chromium
      // detaches the history domain while committing a network error page.
      // Querying it here would prevent the owner from reopening the browser
      // to fix the address. Explicit history reads keep their own admission.
      const currentOnly = !stack && (urlOnly || !reportsHistory(session));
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
        const entries = history.entries.map(({ id, url, title }) => ({ entry_id: String(id), url, title }));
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
