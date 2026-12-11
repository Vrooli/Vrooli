/**
 * Recording Input
 *
 * Handles live input forwarding to the browser:
 * - Mouse/pointer events (move, click, down, up)
 * - Keyboard events (key press, text input)
 * - Wheel/scroll events
 * - Viewport size changes
 */

import type { IncomingMessage, ServerResponse } from 'http';
import type { SessionManager } from '../../session';
import type { Config } from '../../config';
import { parseJsonBody, sendJson } from '../../middleware';
import { SessionNotFoundError } from '../../utils';
import {
  enqueueIdempotentInput,
  enqueuePageMutation,
  getHeldPointerModifiers,
  InputIDConflictError,
  isPointerButtonDown,
  isPointerDown,
  releasePointerModifiers,
  setPointerButtonDown,
  synchronizePointerModifiers,
} from '../../session/live-input';
import { updateFrameStreamViewport } from '../../frame-streaming';
import { isFrameViewport, sameFrameViewport } from '../../frame-streaming/frame';
import { activePageInputSource } from '../../session/active-page';
import type { InputRequest, PointerAction, ViewportRequest, ViewportResponse } from './types';
import { recordingOwner, recordingPermissionDenied, sendRecordingError } from './recording-ownership';

// =============================================================================
// Input Handlers
// =============================================================================

type PointerModifier = 'Alt' | 'Control' | 'Meta' | 'Shift';
const pointerModifiers = new Set<PointerModifier>(['Alt', 'Control', 'Meta', 'Shift']);
class InputViewportChangedError extends Error {}
class InputSourceChangedError extends Error {}

/**
 * Forward live input events to the active Playwright page.
 *
 * POST /session/:id/record/input
 */
export async function handleRecordInput(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  try {
    const body = await parseJsonBody(req, config);
    const request = body as unknown as InputRequest;

    if (!request?.type) {
      sendJson(res, 400, {
        error: 'MISSING_TYPE',
        message: 'type field is required',
      });
      return;
    }

    const ownedSession = recordingOwner(body, sessionId, sessionManager);
    const session = ownedSession();
    // Release-only input is owner cleanup after a control receipt is revoked.
    // It may only lift an already-held pointer button; it must never move the
    // pointer or synchronize modifiers, and remains bound to the current lease.
    const cleanupRelease = request.type === 'pointer' && request.action === 'release';
    if (cleanupRelease && (
      (request.modifiers !== undefined && (!Array.isArray(request.modifiers) || request.modifiers.length !== 0))
      || (request.button !== undefined && !['left', 'right', 'middle', 'back', 'forward'].includes(request.button))
    )) {
      sendJson(res, 400, { error: 'INVALID_RELEASE', message: 'Release cleanup accepts only a pointer button and no modifiers' });
      return;
    }
    const permissionDenied = cleanupRelease ? undefined : recordingPermissionDenied(session, 'input');
    if (permissionDenied) {
      sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: permissionDenied, kind: 'auth', retryable: false } });
      return;
    }
    sessionManager.updateActivity(sessionId);
    const page = session.page;
    const modifiers = request.modifiers || [];

    if (request.type === 'pointer' && !['move', 'down', 'up', 'click', 'release'].includes(request.action || 'move')) {
      sendJson(res, 400, { error: 'INVALID_ACTION', message: 'Unsupported pointer action' });
      return;
    }
    if (request.type === 'keyboard' && !request.text && !request.key) {
      sendJson(res, 400, { error: 'MISSING_KEYBOARD_DATA', message: 'Provide key or text for keyboard input' });
      return;
    }
    if (!['pointer', 'keyboard', 'wheel'].includes(request.type)) {
      sendJson(res, 400, { error: 'INVALID_TYPE', message: 'Unsupported input type' });
      return;
    }

    if (request.input_id !== undefined && (typeof request.input_id !== 'string' || request.input_id.length === 0 || request.input_id.length > 128)) {
      sendJson(res, 400, { error: 'INVALID_INPUT_ID', message: 'input_id must be a non-empty string of at most 128 characters' });
      return;
    }
    const expectedViewport = request.expected_viewport_width !== undefined || request.expected_viewport_height !== undefined
      ? { width: request.expected_viewport_width ?? 0, height: request.expected_viewport_height ?? 0 }
      : null;
    if (expectedViewport && (!isFrameViewport(expectedViewport) || request.type === 'keyboard' || cleanupRelease)) {
      sendJson(res, 400, { error: 'INVALID_VIEWPORT', message: 'Positional input requires a complete valid viewport pair when provided' });
      return;
    }
    const expectedSource = request.expected_input_source;
    if (expectedSource !== undefined && (typeof expectedSource !== 'string' || !/^[0-9a-f]{32}$/.test(expectedSource))) {
      sendJson(res, 400, { error: 'INVALID_INPUT_SOURCE', message: 'expected_input_source must be a 32-character lowercase hexadecimal value' });
      return;
    }
    const assertInputSource = (owner: typeof session): void => {
      if (expectedSource !== undefined && (owner.page !== page || page.isClosed() || expectedSource !== activePageInputSource(owner))) {
        throw new InputSourceChangedError();
      }
    };
    assertInputSource(session);

    const action = request.action || 'move';
    const coalesceKey = request.type === 'pointer' && action === 'move'
      ? JSON.stringify([
        expectedViewport,
        expectedSource,
        (request.modifiers ?? []).filter((modifier) => pointerModifiers.has(modifier as PointerModifier)).sort(),
      ])
      : undefined;
    const inputPayload = Object.fromEntries(Object.entries(request).filter(
      ([key]) => key !== 'execution_id' && key !== 'lease_id' && key !== 'input_id',
    ));
    const receipt = await enqueueIdempotentInput(page, request.input_id, JSON.stringify(inputPayload), async () => {
      const current = ownedSession();
      const denied = cleanupRelease ? undefined : recordingPermissionDenied(current, 'input');
      if (denied) throw new Error(`BROWSER_PERMISSION_DENIED: ${denied}`);
      const assertInputOwner = () => {
        const owner = ownedSession();
        assertInputSource(owner);
        if (expectedViewport && (owner.page !== page || !sameFrameViewport(expectedViewport, page.viewportSize()))) {
          throw new InputViewportChangedError();
        }
      };
      assertInputSource(current);
      switch (request.type) {
        case 'pointer': {
          const x = request.x ?? 0;
          const y = request.y ?? 0;
          const button = request.button || 'left';
          const pointerAction: PointerAction = request.action || 'move';
          const held = getHeldPointerModifiers(page);
          const requested = new Set((request.modifiers ?? []).filter(
            (modifier): modifier is PointerModifier => pointerModifiers.has(modifier as PointerModifier),
          ));
          let downAttempted = false;
          let downCompleted = false;
          const releaseButton = async (): Promise<void> => {
            if (!isPointerButtonDown(page, button)) return;
            await page.mouse.up({ button });
            setPointerButtonDown(page, button, false);
          };

          try {
            if (pointerAction !== 'release') {
              assertInputOwner();
              await synchronizePointerModifiers(page, requested, held, assertInputOwner);
              assertInputOwner();
            }
            if (pointerAction === 'move') {
              await page.mouse.move(x, y);
            } else if (pointerAction === 'down') {
              await page.mouse.move(x, y);
              assertInputOwner();
              setPointerButtonDown(page, button, true);
              downAttempted = true;
              await page.mouse.down({ button });
              downCompleted = true;
            } else if (pointerAction === 'up') {
              await page.mouse.move(x, y);
              assertInputOwner();
              await page.mouse.up({ button });
              setPointerButtonDown(page, button, false);
            } else if (pointerAction === 'release') {
              assertInputOwner();
              await releaseButton();
            } else {
              await page.mouse.click(x, y, { button });
            }
          } catch (error) {
            if (pointerAction === 'down' && downAttempted && !downCompleted) {
              await page.mouse.up({ button }).catch(() => undefined);
              setPointerButtonDown(page, button, false);
            }
            if (pointerAction === 'up') {
              if (error instanceof InputViewportChangedError || error instanceof InputSourceChangedError) await releaseButton().catch(() => undefined);
              // The browser may have applied the release before reporting a
              // transport error. Do not retain logical button ownership and
              // thereby suppress modifier recovery or leak it to the next
              // lease; retrying the uncertain button effect would be unsafe.
              setPointerButtonDown(page, button, false);
            }
            throw error;
          } finally {
            const keepModifiersHeld = (pointerAction === 'down' && downCompleted)
              || ((pointerAction === 'move' || pointerAction === 'up') && isPointerDown(page));
            if (!keepModifiersHeld) await releasePointerModifiers(page, held);
          }
          break;
        }
        case 'wheel':
          assertInputOwner();
          if (typeof request.x === 'number' && Number.isFinite(request.x)
              && typeof request.y === 'number' && Number.isFinite(request.y)) {
            await page.mouse.move(request.x, request.y);
            assertInputOwner();
          }
          await page.mouse.wheel(request.delta_x ?? 0, request.delta_y ?? 0);
          break;
        case 'keyboard':
          assertInputOwner();
          if (request.text) await page.keyboard.type(request.text);
          else {
            const key = request.key;
            if (!key) throw new Error('Keyboard key was not supplied after validation');
            const combo = modifiers.length > 0 ? `${modifiers.join('+')}+${key}` : key;
            await page.keyboard.press(combo);
          }
          break;
      }
      ownedSession();
    }, coalesceKey);
    sendJson(res, 200, receipt);
  } catch (error) {
    if (error instanceof InputSourceChangedError) {
      sendJson(res, 409, { error: 'INPUT_SOURCE_CHANGED', message: 'The displayed browser tab changed before input could be applied' });
      return;
    }
    if (error instanceof InputViewportChangedError) {
      sendJson(res, 409, { error: 'VIEWPORT_CHANGED', message: 'The displayed viewport changed before input could be applied' });
      return;
    }
    if (error instanceof InputIDConflictError) {
      sendJson(res, 409, { error: 'INPUT_ID_CONFLICT', message: error.message });
      return;
    }
    sendRecordingError(res, error as Error, `/session/${sessionId}/record/input`);
  }
}

/**
 * Update viewport size for the active recording page.
 * Also updates the frame streaming viewport to restart screencast at new dimensions.
 *
 * POST /session/:id/record/viewport
 */
export async function handleRecordViewport(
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
      const permissionDenied = recordingPermissionDenied(session, 'viewport');
      if (permissionDenied) {
        sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: permissionDenied, kind: 'auth', retryable: false } });
        return;
      }
    const page = session.page;
    const pageId = session.pageBindings.getId(page);
    if (!pageId || body.expected_page_id !== pageId) {
      sendJson(res, 409, {error: 'PAGE_CHANGED', message: 'The selected recording tab changed before resize'});
      return;
    }
    const ownedPage = (): void => {
      if (ownedSession().page !== page || session.pageBindings.getId(page) !== pageId) throw new SessionNotFoundError(sessionId);
    };
    const {width, height} = body as unknown as ViewportRequest;
    if (typeof width !== 'number' || typeof height !== 'number' || !Number.isFinite(width) || !Number.isFinite(height) || Math.round(width) <= 0 || Math.round(height) <= 0) {
      sendJson(res, 400, {error: 'INVALID_VIEWPORT', message: 'width and height must be positive finite numbers'});
      return;
    }
    await enqueuePageMutation(page, async () => {
      ownedPage();
      const denied = recordingPermissionDenied(ownedSession(), 'viewport');
      if (denied) throw new Error(`BROWSER_PERMISSION_DENIED: ${denied}`);
      await page.setViewportSize({width: Math.round(width), height: Math.round(height)});
      ownedPage();
      await updateFrameStreamViewport(sessionId, page);
      ownedPage();
    });
    ownedPage();
    const viewport = page.viewportSize();
    if (!viewport) throw new Error('Applied viewport is unavailable');
    const response: ViewportResponse = {session_id: sessionId, driver_page_id: pageId, ...viewport};

    sendJson(res, 200, response);
  } catch (error) {
    sendRecordingError(res, error as Error, `/session/${sessionId}/record/viewport`);
  }
}
