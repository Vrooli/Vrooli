/**
 * Recording Frames
 *
 * Identical preview reads share pending capture and a short-lived result.
 * Source, geometry and fidelity bound reuse; content hashes support HTTP ETags.
 */

import { createHash } from 'crypto';
import type { IncomingMessage, ServerResponse } from 'http';
import type { SessionManager } from '../../session';
import type { Config } from '../../config';
import { parseJsonBody, sendJson } from '../../middleware';
import { MANAGED_TARGET_FRAME_CACHE_TTL_MS, RECORDING_FRAME_CACHE_TTL_MS } from '../../constants';
import { captureFrameSource, sameFrameSource } from '../../frame-streaming/frame';
import type { ScreenshotRequest, ScreenshotResponse, FrameResponse } from './types';
import { getFrameCacheSlot, ownsFrameCacheSlot } from '../../session/frame-cache';
import type { CapturedFrame, FrameCacheSlot } from '../../session/frame-cache';
import { recordingOwner, recordingPermissionDenied, sendRecordingError } from './recording-ownership';
import { workspaceControl, workspaceOperationAllowed } from '../../session/workspace-scope';

const historyMaskSelector = [
  'input', 'textarea', 'select', '[contenteditable]', '[role="textbox"]', '[role="spinbutton"]',
  '[data-sensitive]', '[data-private]', '[data-redact="true"]', '[data-capture="redact"]',
  'iframe', 'frame', 'canvas', 'video', 'object', 'embed',
].join(', ');

// =============================================================================
// Frame Cache Infrastructure
// =============================================================================

/**
 * Frame cache entry for avoiding redundant screenshots.
 * Caches the encoded image and hash within one immutable frame source.
 *
 * NOTE: Playwright only supports 'png' and 'jpeg' screenshot formats.
 * WebP is NOT supported despite better compression. Do not attempt to use
 * type: 'webp' - it will fail at runtime with "expected one of (png|jpeg)".
 */
// =============================================================================
// Frame/Screenshot Handlers
// =============================================================================

/**
 * Capture a screenshot from the current recording page.
 *
 * POST /session/:id/record/screenshot
 */
export async function handleRecordScreenshot(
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
    const page = session.page;
    const control = workspaceControl(req);
    const startURL = page.url();
    const screenshotDenied = (): string | undefined => {
      const current = ownedSession();
      if (control && (current.page !== page || page.url() !== startURL ||
          !workspaceOperationAllowed(current, control, page, 'observe'))) return 'workspace screenshot is outside the active turn or document scope';
      return recordingPermissionDenied(current, 'screenshot');
    };
    const denied = screenshotDenied();
    if (denied) {
      sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: denied, kind: 'auth', retryable: false } });
      return;
    }
    const request = body as unknown as ScreenshotRequest;

    const historyRedaction = request.history_redaction === true;
    if (historyRedaction && (!control || request.test_id !== undefined)) {
      sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: 'history capture requires an active browser target turn', kind: 'auth', retryable: false } });
      return;
    }
    const fullPage = !control && request.full_page !== false;
    const format = request.format ?? 'jpeg';
    if (format !== 'png' && format !== 'jpeg') {
      sendJson(res, 400, { error: { code: 'INVALID_SCREENSHOT_FORMAT', message: 'screenshot format must be png or jpeg' } });
      return;
    }
    const quality = request.quality ?? 70;
    if (request.wait_until !== undefined && request.wait_until !== 'networkidle') {
      sendJson(res, 400, { error: { code: 'INVALID_SCREENSHOT_WAIT', message: 'wait_until must be networkidle' } });
      return;
    }
    if (request.settle_ms !== undefined && (!Number.isInteger(request.settle_ms) || request.settle_ms < 0 || request.settle_ms > 5000)) {
      sendJson(res, 400, { error: { code: 'INVALID_SCREENSHOT_SETTLE', message: 'settle_ms must be an integer between 0 and 5000' } });
      return;
    }
    let buffer: Buffer;
    if (request.test_id !== undefined) {
      if (!/^[A-Za-z0-9_.:-]{1,100}$/.test(request.test_id)) {
        sendJson(res, 400, { error: { code: 'INVALID_SCREENSHOT_TARGET', message: 'test_id must be a bounded stable test identifier' } });
        return;
      }
      if (request.wait_until === 'networkidle') { ownedSession(); await page.waitForLoadState('networkidle'); ownedSession(); }
      const target = page.getByTestId(request.test_id);
      await target.waitFor({ state: 'visible' });
      if ((request.settle_ms ?? 0) > 0) { ownedSession(); await page.waitForTimeout(request.settle_ms!); ownedSession(); }
      const recheck = screenshotDenied();
      if (recheck) { sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: recheck, kind: 'auth', retryable: false } }); return; }
      buffer = await target.screenshot({
        type: format,
        ...(format === 'jpeg' ? { quality } : {}),
      });
    } else {
      const recheck = screenshotDenied();
      if (recheck) { sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: recheck, kind: 'auth', retryable: false } }); return; }
      const candidate = await page.screenshot({
        fullPage,
        type: format,
        ...(format === 'jpeg' ? { quality } : {}),
        ...(historyRedaction ? {
          // Retained pixels exclude form values, marked regions, and opaque
          // surfaces whose contents cannot be checked by the page owner.
          mask: [page.locator(historyMaskSelector)],
          maskColor: '#242424',
          timeout: 750,
        } : {}),
      }).catch((error: unknown) => {
        if (!historyRedaction) throw error;
        // Driver errors may contain the current address or page text.
        return undefined;
      });
      if (!candidate) {
        sendJson(res, 503, { error: { code: 'HISTORY_SCREENSHOT_UNAVAILABLE', message: 'Browser history screenshot is unavailable' } });
        return;
      }
      buffer = candidate;
    }

    const resultDenied = screenshotDenied();
    if (resultDenied) {
      sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: resultDenied, kind: 'auth', retryable: false } });
      return;
    }

    const response: ScreenshotResponse = {
      session_id: sessionId,
      screenshot: `data:image/${format === 'jpeg' ? 'jpeg' : 'png'};base64,${buffer.toString('base64')}`,
      ...(historyRedaction ? { history_redacted: true } : {}),
    };

    sendJson(res, 200, response);
  } catch (error) {
    sendRecordingError(res, error as Error, `/session/${sessionId}/record/screenshot`);
  }
}

/**
 * Get a lightweight frame preview from the active Playwright page.
 *
 * Shares identical in-flight reads and caches completed frames within the TTL.
 *
 * GET /session/:id/record/frame
 */
export async function handleRecordFrame(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  _config: Config
): Promise<void> {
  try {
    const query = Object.fromEntries(new URL(req.url ?? '', 'http://driver').searchParams);
    const ownedSession = recordingOwner(query, sessionId, sessionManager);
    const session = ownedSession();
    const denied = recordingPermissionDenied(session, 'screenshot');
    if (denied) { sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: denied, kind: 'auth', retryable: false } }); return; }
    const page = session.page;
    const source = captureFrameSource(session, page, 'recording');
    const url = new URL(req.url || '', 'http://localhost');
    const requestedPage = url.searchParams.get('page_id');
    const rejectChanged = (): void => sendJson(res, 409, {error:'FRAME_SOURCE_CHANGED', message:'The preview page or session lease changed'});
    if (!source || (requestedPage && requestedPage !== source.page_id)) { rejectChanged(); return; }
    const quality = Number(url.searchParams.get('quality')) || 60;
    const fullPage = url.searchParams.get('full_page') === 'true';
    const scale = session.spec.frame_scale ?? 'css';
    const viewport = page.viewportSize();
    const pageUrl = page.url();
    const slot: FrameCacheSlot = getFrameCacheSlot(sessionId);
    const owns = (): boolean => {
      try { ownedSession(); } catch { return false; }
      const currentViewport = page.viewportSize();
      return ownsFrameCacheSlot(sessionId, slot) && page.url() === pageUrl
        && currentViewport?.width === viewport?.width && currentViewport?.height === viewport?.height
        && sameFrameSource(captureFrameSource(sessionManager.getSession(sessionId), page, 'recording'), source);
    };
    const key = JSON.stringify([source, quality, fullPage, scale, viewport, pageUrl]);
    const managedTarget = session.spec.labels?.purpose === 'managed-browser-target';
    const cacheTTL = managedTarget ? MANAGED_TARGET_FRAME_CACHE_TTL_MS : RECORDING_FRAME_CACHE_TTL_MS;
    const pageTitle = await page.title().catch(() => '');
    if (!owns()) { rejectChanged(); return; }

    let frame = slot.frame;
    if (!frame || frame.key !== key || Date.now() - frame.capturedAt > cacheTTL) {
      let pending = slot.pending;
      if (!pending || pending.key !== key) {
        const options: Parameters<typeof page.screenshot>[0] = { type: 'jpeg', quality, scale };
        if (fullPage) options.fullPage = true;
        else if (viewport) options.clip = { x: 0, y: 0, width: viewport.width, height: viewport.height };
        pending = { key, result: Promise.resolve().then(async () => {
          try {
            const buffer = await page.screenshot(options);
            if (!owns()) return null;
            const captured: CapturedFrame = {
              key, hash: createHash('md5').update(buffer).digest('hex'),
              base64DataUri: `data:image/jpeg;base64,${buffer.toString('base64')}`,
              width: viewport?.width ?? 0, height: viewport?.height ?? 0, capturedAt: Date.now(),
            };
            // An older fidelity request may finish, but cannot replace newer work.
            if (slot.pending === pending) slot.frame = captured;
            return captured;
          } finally {
            if (slot.pending === pending) slot.pending = undefined;
          }
        }) };
        slot.pending = pending;
      }
      frame = await pending.result ?? undefined;
    }
    if (!frame || !owns()) { rejectChanged(); return; }
    if (managedTarget) {
      sessionManager.updateActivity(sessionId);
    }
    const response: FrameResponse = {
      session_id: sessionId,
      source,
      mime: 'image/jpeg',
      image: frame.base64DataUri,
      width: frame.width,
      height: frame.height,
      captured_at: new Date(frame.capturedAt).toISOString(),
      content_hash: frame.hash,
      page_title: pageTitle,
      page_url: pageUrl,
    };
    sendJson(res, 200, response);
  } catch (error) {
    sendRecordingError(res, error as Error, `/session/${sessionId}/record/frame`);
  }
}
