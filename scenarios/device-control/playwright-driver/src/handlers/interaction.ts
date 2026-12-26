import { assertInputAllowed } from '../session/guarded-input';
import { setTimeout as pause } from 'node:timers/promises';
import { isSensitiveInputTarget } from '../session/guarded-input';
import type { Locator } from 'playwright-core';
import { BaseHandler, getDocument, type HandlerContext, type HandlerResult } from './base';
import {
  getBlurParams,
  getClickParams,
  getFocusParams,
  getHoverParams,
  getInputParams,
  type HandlerInstruction,
} from '../types';
import { normalizeError } from '../utils';
import { getActionType } from '../proto';
import { clickWithPosition } from '../session/journey-input';
import { captureElementContext } from '../telemetry';
import {
  getBehaviorFromContext,
  applyPreActionDelay,
  applyPostActionPause,
  moveMouseNaturally,
  resolveTimeoutFromContext,
  sleep,
} from './behavior-utils';

export class InteractionHandler extends BaseHandler {
  getSupportedTypes(): string[] {
    return ['click', 'hover', 'type', 'input', 'focus', 'blur'];
  }

  async execute(instruction: HandlerInstruction, context: HandlerContext): Promise<HandlerResult> {
    const kind = getActionType(instruction).toLowerCase();
    try {
      const doc = getDocument(context);
      const action = instruction.action;
      if (kind === 'blur') {
        const selector = action && getBlurParams(action)?.selector;
        if (selector) await doc.locator(selector).blur();
        else
          await doc.evaluate(() => {
            if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
          });
        return { success: true };
      }

      const click = action && getClickParams(action);
      const input = action && getInputParams(action);
      const params =
        click ?? input ?? (action && (getHoverParams(action) ?? getFocusParams(action)));
      if (!params?.selector) {
        return {
          success: false,
          error: {
            message: `${kind} requires a target`,
            code: 'MISSING_PARAM',
            kind: 'orchestration',
            retryable: false,
          },
        };
      }
      const timeout = resolveTimeoutFromContext(params.timeoutMs, context, 'default');
      // One strict locator drives observation and dispatch. Playwright resolves
      // it again after motion so a changed or ambiguous button is never guessed.
      const locator = context.actionTarget ?? doc.locator(params.selector);
      const before = await captureElementContext(doc, params.selector, {
        timeout,
        locator,
        captureText: !input,
      });
      const behavior = getBehaviorFromContext(context);
      if (kind === 'click' || kind === 'hover') {
        await applyPreActionDelay(behavior, (b) => b.getClickDelay());
      }
      const box = before.boundingBox;
      if (
        box &&
        before.matchCount === 1 &&
        behavior &&
        behavior.getMouseMovementStyle() !== 'linear' &&
        kind !== 'focus'
      ) {
        await moveMouseNaturally(
          context.page,
          box.x + box.width / 2,
          box.y + box.height / 2,
          behavior
        );
      }

      assertInputAllowed(context.workspace);
      const result: HandlerResult = { success: true, elementContext: before };
      if (click) {
        const perform = (): Promise<void> =>
          locator.click({
            timeout,
            button: click.button,
            clickCount: click.clickCount,
            delay: click.delayMs,
            modifiers: click.modifiers,
            force: click.force,
          });
        if (instruction.metadata?.observe_contact === 'true') {
          result.clickPosition = await clickWithPosition(context.page, perform);
        } else {
          await perform();
        }
      } else if (kind === 'hover') {
        await locator.hover({ timeout });
        await applyPostActionPause(behavior);
      } else if (input) {
        await enterText(locator, input, context, timeout);
      } else if (kind === 'focus') {
        await locator.focus({ timeout });
      } else {
        throw new Error('Unsupported interaction');
      }
      return result;
    } catch (error) {
      const { code, kind: errorKind, retryable, message } = normalizeError(error);
      context.logger.warn('instruction: interaction failed', {
        type: kind,
        errorCode: code,
        retryable,
      });
      // Locator errors can contain private selectors, accessible names and field text.
      const reason = context.actionTarget
        ? 'Target changed or is not actionable. Observe the page again.'
        : message;
      return { success: false, error: { message: reason, code, kind: errorKind, retryable } };
    }
  }
}

async function enterText(
  locator: Locator,
  input: NonNullable<ReturnType<typeof getInputParams>>,
  context: HandlerContext,
  timeout: number
): Promise<void> {
  const behavior = getBehaviorFromContext(context);
  const clear = input.clearFirst !== false;
  const delay = input.delayMs ?? behavior?.getTypingDelay() ?? 0;
  if (clear && (delay === 0 || (input.value.length > 256 && input.delayMs == null))) {
    await locator.fill(input.value, { timeout });
  } else {
    if (clear) await locator.fill('', { timeout });
    assertInputAllowed(context.workspace);
    await locator.focus({ timeout });
    if (!clear) {
      const positioned = await locator.evaluate((element) => {
        const field = element as HTMLInputElement | HTMLTextAreaElement;
        if (typeof field.selectionStart !== 'number') return false;
        field.setSelectionRange(field.value.length, field.value.length);
        return true;
      });
      if (!positioned) await locator.press('End', { timeout });
    }
    assertInputAllowed(context.workspace);
    if (input.value.length > 256 && input.delayMs == null) {
      await context.page.keyboard.insertText(input.value);
    } else if (context.workspace && (delay > 0 || input.delayMs == null && behavior)) {
      // Playwright's pressSequentially is one indivisible command. Yield
      // between characters on a shared target so a handoff can interrupt it.
      const original = await locator.elementHandle({ timeout });
      const deadline = performance.now() + timeout;
      try {
        for (const char of input.value) {
          if (await isSensitiveInputTarget(locator, false, original)) {
            throw new Error('The input field changed during typing');
          }
          assertInputAllowed(context.workspace);
          if (timeout > 0 && performance.now() >= deadline) throw new Error('Typing timed out');
          await context.page.keyboard.type(char);
          const interval = input.delayMs ?? behavior?.getTypingDelay() ?? delay;
          const extra = input.delayMs == null && behavior?.shouldMicroPause() ? behavior.getMicroPauseDuration() : 0;
          const remaining = timeout > 0 ? Math.max(0, deadline - performance.now()) : Infinity;
          await pause(Math.min(interval + extra, remaining), undefined, { signal: context.workspace.signal });
        }
      } finally {
        await original.dispose();
      }
    } else if (!behavior || input.delayMs != null) {
      await locator.pressSequentially(input.value, { delay, timeout });
    } else {
      for (const char of input.value) {
        await context.page.keyboard.type(char);
        await sleep(behavior.getTypingDelay());
        if (behavior.shouldMicroPause()) await sleep(behavior.getMicroPauseDuration());
      }
    }
  }
  if (input.submit) {
    assertInputAllowed(context.workspace);
    await locator.press('Enter', { timeout });
  }
}
