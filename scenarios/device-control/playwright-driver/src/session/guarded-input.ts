import { FIELD_POLICY } from './field-policy';
import type { ElementHandle, Locator } from 'playwright-core';

export interface InputTurn {
  signal?: AbortSignal;
  allowed?: () => boolean;
}

export function assertInputAllowed(turn?: InputTurn): void {
  if (turn?.signal?.aborted || turn?.allowed?.() === false) {
    throw new Error('The browser is no longer under this agent’s control');
  }
}

// A keyboard shortcut can target the same field as fill. Both must stop
// at a private field, including a focused input inside an open shadow root.
export async function isSensitiveInputTarget(
  locator: Locator,
  focused = false,
  original?: ElementHandle<Element>
): Promise<boolean> {
  if (!focused && !original) await locator.first().waitFor({ state: 'attached', timeout: 3000 });
  return locator.evaluateAll(
    (nodes, { checkFocus, field, policy }) => {
      if (!checkFocus && nodes.length !== 1) return true;
      if (field && (nodes[0] !== field || !field.matches(':focus'))) return true;
      return nodes.some((element) => {
        for (let current: Element | undefined = element; current; ) {
          if (current.closest(policy.privateRegion)) return true;
          current = (current.getRootNode() as ShadowRoot).host;
        }
        const type = element instanceof HTMLInputElement ? element.type.toLowerCase() : '';
        if (type === 'password' || type === 'hidden' || type === 'file') return true;
        if (
          !(
            element instanceof HTMLInputElement ||
            element instanceof HTMLTextAreaElement ||
            (element instanceof HTMLElement && element.isContentEditable)
          )
        )
          return false;
        const hints = policy.hints.map((key) => element.getAttribute(key)).join(' ');
        return new RegExp(policy.privateHint, 'i').test(hints);
      });
    },
    { checkFocus: focused, field: original, policy: FIELD_POLICY }
  );
}
