import { setTimeout as pause } from 'node:timers/promises';
import type { Locator } from 'playwright-core';
import { BaseHandler, getDocument, type HandlerContext, type HandlerResult } from './base';
import {
  ActionType,
  GestureType,
  SwipeDirection,
  type DragDropParams,
  type GestureParams,
  type HandlerInstruction,
} from '../proto';
import { DEFAULT_DRAG_ANIMATION_STEPS } from '../constants';
import { normalizeError } from '../utils/errors';
import { captureElementContext } from '../telemetry';
import { assertInputAllowed } from '../session/guarded-input';
import { isMobileViewport } from '../session/phone-emulation';
import { performTouch } from '../session/touch';
import {
  getBehaviorFromContext,
  applyPreActionDelay,
  applyPostActionPause,
  resolveTimeoutFromContext,
} from './behavior-utils';

type Point = { x: number; y: number };
type Box = Point & { width: number; height: number };

function center(box: Box): Point {
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
}

function invalid(code: string, message: string): HandlerResult {
  return { success: false, error: { message, code, kind: 'user', retryable: false } };
}

async function visibleBox(locator: Locator, timeout: number): Promise<Box | null> {
  await locator.scrollIntoViewIfNeeded({ timeout });
  return locator.boundingBox({ timeout });
}

async function anchor(context: HandlerContext, selector?: string): Promise<Point | null> {
  const doc = getDocument(context);
  if (selector) {
    const box = await visibleBox(
      doc.locator(selector),
      resolveTimeoutFromContext(undefined, context)
    );
    return box && center(box);
  }
  if ('frameElement' in doc) {
    const element = await doc.frameElement();
    try {
      const box = await element.boundingBox();
      return box && center(box);
    } finally {
      await element.dispose();
    }
  }
  const viewport = context.page.viewportSize();
  return viewport && { x: viewport.width / 2, y: viewport.height / 2 };
}

async function moveHeld(
  context: HandlerContext,
  from: Point,
  to: Point,
  steps: number,
  delay: number
): Promise<void> {
  const { page, workspace } = context;
  assertInputAllowed(workspace);
  await page.mouse.move(from.x, from.y);
  assertInputAllowed(workspace);
  let released = false;
  try {
    await page.mouse.down();
    if (!delay && !workspace) {
      await page.mouse.move(to.x, to.y, { steps });
    } else {
      for (let i = 1; i <= steps; i++) {
        assertInputAllowed(workspace);
        await page.mouse.move(
          from.x + ((to.x - from.x) * i) / steps,
          from.y + ((to.y - from.y) * i) / steps
        );
        if (delay) await pause(delay, undefined, { signal: workspace?.signal });
      }
    }
    assertInputAllowed(workspace);
    await page.mouse.up();
    released = true;
  } finally {
    if (!released) {
      await page.keyboard.press('Escape').catch(() => undefined);
      await page.mouse.up().catch(() => undefined);
    }
  }
}

async function drag(context: HandlerContext, params: DragDropParams): Promise<HandlerResult> {
  if (!params.targetSelector && params.offsetX == null && params.offsetY == null) {
    return invalid('MISSING_PARAMS', 'A drop target or a displacement is required');
  }
  const doc = getDocument(context);
  const timeout = resolveTimeoutFromContext(params.timeoutMs, context);
  const source = doc.locator(params.sourceSelector);
  const elementContext = await captureElementContext(doc, params.sourceSelector, {
    locator: source,
    timeout,
  });
  const sourceBox = await visibleBox(source, timeout);
  if (!sourceBox) return invalid('NO_BOUNDING_BOX', 'The drag source has no visible area');
  const from = center(sourceBox);
  const steps = params.steps ?? DEFAULT_DRAG_ANIMATION_STEPS;
  let targetBox: Box | null = null;
  let to: Point;
  if (params.targetSelector) {
    const target = doc.locator(params.targetSelector);
    targetBox = await visibleBox(target, timeout);
    if (!targetBox) return invalid('NO_BOUNDING_BOX', 'The drop target has no visible area');
    const dx = params.targetOffsetX ?? 0;
    const dy = params.targetOffsetY ?? 0;
    const middle = center(targetBox);
    to = { x: middle.x + dx, y: middle.y + dy };
    if (Math.abs(dx) * 2 >= targetBox.width || Math.abs(dy) * 2 >= targetBox.height) {
      return invalid('INVALID_TARGET_OFFSET', 'The drop position lies outside the target');
    }
    // The recording measures from the center of the border box. Playwright
    // measures from the padding box, including for targets inside a frame.
    let targetPosition: Point | undefined;
    if (params.targetOffsetX != null || params.targetOffsetY != null) {
      const inset = await target.evaluate(
        (el) => ({ x: el.clientLeft, y: el.clientTop }),
        undefined,
        { timeout }
      );
      targetPosition = {
        x: targetBox.width / 2 + dx - inset.x,
        y: targetBox.height / 2 + dy - inset.y,
      };
    }
    assertInputAllowed(context.workspace);
    if (params.delayMs) {
      await moveHeld(context, from, to, steps, params.delayMs);
    } else {
      await source.dragTo(target, { targetPosition, steps, timeout });
    }
  } else {
    to = { x: from.x + (params.offsetX ?? 0), y: from.y + (params.offsetY ?? 0) };
    await moveHeld(context, from, to, steps, params.delayMs ?? 0);
  }
  return {
    success: true,
    elementContext,
    extracted_data: {
      dragDrop: { source: from, target: to, mode: 'pointer' },
      source: { selector: params.sourceSelector, position: from, boundingBox: sourceBox },
      target: { selector: params.targetSelector, position: to, boundingBox: targetBox },
    },
  };
}

const directions = new Map([
  [SwipeDirection.UP, { x: 0, y: -1, name: 'up' }],
  [SwipeDirection.DOWN, { x: 0, y: 1, name: 'down' }],
  [SwipeDirection.LEFT, { x: -1, y: 0, name: 'left' }],
  [SwipeDirection.RIGHT, { x: 1, y: 0, name: 'right' }],
]);

async function gesture(context: HandlerContext, params: GestureParams): Promise<HandlerResult> {
  const { page, workspace } = context;
  const { selector, gestureType, traceLabel } = params;
  const direction = params.direction != null && directions.get(params.direction);
  if (gestureType === GestureType.SWIPE && !direction) {
    return invalid('INVALID_DIRECTION', 'Choose a direction for the swipe');
  }
  const point = await anchor(context, selector);
  if (!point)
    return invalid(
      selector ? 'ELEMENT_NOT_FOUND' : 'NO_VIEWPORT',
      'The gesture has no visible target'
    );
  const phone = isMobileViewport(page.viewportSize() ?? undefined);
  assertInputAllowed(workspace);
  if (gestureType === GestureType.SWIPE && direction) {
    const distance = params.distance ?? context.config.recording.defaultSwipeDistance;
    const dx = (direction.x * distance) / 2;
    const dy = (direction.y * distance) / 2;
    const from = { x: point.x - dx, y: point.y - dy };
    const to = { x: point.x + dx, y: point.y + dy };
    const steps = params.steps ?? Math.max(5, Math.ceil(distance / 100));
    const stepDelayMs = params.stepDelayMs ?? (params.durationMs ?? 0) / steps;
    if (phone) {
      await performTouch(page, 'swipe', from, {
        end: to,
        steps,
        durationMs: stepDelayMs * steps,
        ...workspace,
      });
    } else {
      await moveHeld(context, from, to, steps, stepDelayMs);
    }
    return {
      success: true,
      extracted_data: {
        swipe: {
          direction: direction.name,
          distance,
          from,
          to,
          steps,
          stepDelayMs,
          selector,
          traceLabel,
        },
      },
    };
  }
  if (gestureType === GestureType.DOUBLE_TAP || gestureType === GestureType.LONG_PRESS) {
    if (!phone)
      return invalid('TOUCH_UNAVAILABLE', 'Choose a touch-enabled browser to replay this gesture');
    const kind = gestureType === GestureType.DOUBLE_TAP ? 'double-tap' : 'long-press';
    await performTouch(page, kind, point, { durationMs: params.durationMs, ...workspace });
    return { success: true, extracted_data: { touch: { kind, point, selector, traceLabel } } };
  }
  if (gestureType !== GestureType.PINCH && gestureType !== GestureType.ZOOM) {
    return invalid('INVALID_GESTURE', 'Choose a supported gesture');
  }
  // Preserve the declared wheel cadence for desktop zoom and performance runs.
  const pinch = gestureType === GestureType.PINCH;
  const scale = params.scale ?? (pinch ? 0.8 : 1.2);
  const wheelDeltaY = params.wheelDeltaY ?? (pinch ? 180 : -180);
  const steps = params.steps ?? 6;
  const stepDelayMs = params.stepDelayMs ?? (params.durationMs ?? 0) / steps;
  const ctrlKey = params.ctrlKey ?? false;
  await page.mouse.move(point.x, point.y);
  assertInputAllowed(workspace);
  try {
    if (ctrlKey) await page.keyboard.down('Control');
    for (let i = 0; i < steps; i++) {
      assertInputAllowed(workspace);
      await page.mouse.wheel(0, wheelDeltaY);
      if (stepDelayMs) await pause(stepDelayMs, undefined, { signal: workspace?.signal });
    }
  } finally {
    if (ctrlKey) await page.keyboard.up('Control');
  }
  const elementContext = selector
    ? await captureElementContext(getDocument(context), selector)
    : undefined;
  return {
    success: true,
    elementContext,
    extracted_data: {
      zoom: {
        applied: 'wheel',
        scale,
        selector,
        steps,
        stepDelayMs,
        wheelDeltaY,
        ctrlKey,
        traceLabel,
      },
    },
  };
}

async function mark(
  context: HandlerContext,
  params: GestureParams,
  phase: 'start' | 'end'
): Promise<void> {
  const raw = params.traceLabel || GestureType[params.gestureType]?.toLowerCase() || 'interaction';
  const label = raw.replace(/[^a-zA-Z0-9_.:-]+/g, '-').replace(/^-+|-+$/g, '') || 'interaction';
  await getDocument(context)
    .evaluate((name) => performance.mark(name), `bas.gesture.${label}.${phase}`)
    .catch(() => undefined);
}

export class GestureHandler extends BaseHandler {
  getSupportedTypes(): string[] {
    return ['drag-drop', 'dragdrop', 'drag', 'swipe', 'pinch', 'zoom', 'gesture'];
  }

  async execute({ action }: HandlerInstruction, context: HandlerContext): Promise<HandlerResult> {
    const { params } = action;
    try {
      assertInputAllowed(context.workspace);
      const behavior = getBehaviorFromContext(context);
      await applyPreActionDelay(behavior, (b) => b.getClickDelay());
      let result: HandlerResult;
      if (action.type === ActionType.DRAG_DROP && params.case === 'dragDrop') {
        result = await drag(context, params.value);
      } else if (action.type === ActionType.GESTURE && params.case === 'gesture') {
        await mark(context, params.value, 'start');
        try {
          result = await gesture(context, params.value);
        } finally {
          await mark(context, params.value, 'end');
        }
        if (result.success && params.value.idleAfterMs) {
          await pause(params.value.idleAfterMs, undefined, { signal: context.workspace?.signal });
        }
      } else {
        return invalid('INVALID_GESTURE', 'A typed drag or gesture is required');
      }
      if (result.success) await applyPostActionPause(behavior);
      return result;
    } catch (error) {
      const { code, kind, message } = normalizeError(error);
      context.logger.warn('Gesture failed', { code });
      // A lost acknowledgement after contact cannot safely be retried.
      return { success: false, error: { code, kind, message, retryable: false } };
    }
  }
}
