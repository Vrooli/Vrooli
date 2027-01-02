import { create } from '@bufbuild/protobuf';
import { BoundingBoxSchema } from '@vrooli/proto-types/browser-automation-studio/v1/base/geometry_pb';
import type { BaseExecutionResult } from '../outcome';
import type { ElementHandle } from 'playwright-core';
import type { SessionState } from '../types/session';

interface Binding {
  element: ElementHandle;
  lease: string;
  control: string | undefined;
  role: string;
  name: string;
  url: string;
  expires: number;
  timer: NodeJS.Timeout;
}

const unverified: BaseExecutionResult = {
  success: false,
  error: {
    code: 'FIELD_ACTION_UNVERIFIED', kind: 'engine', retryable: false,
    message: 'Field identity, editability or result could not be verified',
  },
};

const focused = new WeakMap<SessionState, Binding>();

// Only the leased session-run route admits operations. Never send keystrokes
// to a page or re-resolve a replacement element for a write.
export async function runFieldAction(
  session: SessionState, reference: string, text: string | undefined, allowed: () => boolean, control?: string
): Promise<BaseExecutionResult> {
  const previous = focused.get(session);
  focused.delete(session);
  if (previous) clearTimeout(previous.timer);
  let element: ElementHandle | undefined;
  try {
    const target = session.accessibilityReferenceTargets?.get(reference);
    const page = session.page;
    const role = target?.role;
    const name = target?.name;
    if (!target || (role !== 'textbox' && role !== 'searchbox') || !name?.trim()) return unverified;
    const current = () => allowed() && session.page === page && !session.frameStack?.length &&
      session.accessibilityReferenceTargets?.get(reference) === target &&
      session.pageBindings.getId(page) === target.pageId && page.url() === target.url && target.expiresAt > Date.now();
    if (!current()) return unverified;
    if (text !== undefined && (!text.trim() || /[\x00-\x1f\x7f]/.test(text) ||
        !previous || previous.control !== control || previous.lease !== session.leaseId || previous.role !== role ||
        previous.name !== name || previous.url !== target.url || previous.expires <= Date.now())) return unverified;

    const fields = page.getByRole(role, { name, exact: true });
    if (await fields.count() !== 1) return unverified;
    element = await fields.elementHandle({ timeout: 500 }) ?? undefined;
    if (!element) return unverified;
    if (!await element.isVisible() || !await element.isEditable()) return unverified;
    if (target.selector && !await page.locator(target.selector).evaluateAll(
      (nodes, field) => nodes.length === 1 && nodes[0] === field, element)) return unverified;
    const sameField = () => fields.evaluateAll((nodes, field) => nodes.length === 1 && nodes[0] === field, element);
    if (!await sameField() || !current()) return unverified;
    const success = await element.evaluate((field, args) => {
      if (!(field instanceof HTMLElement)) return false;
      const native = field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement;
      const rich = () => field.isContentEditable && !field.parentElement?.isContentEditable &&
        ['true', 'plaintext-only'].includes(field.contentEditable) &&
        field.matches('[role="textbox"],[role="searchbox"]');
      const value = () => native ? field.value : field.textContent;
      // A blank line is a typical editor placeholder. An attachment, mention
      // or nested editor may contain no text and must never be overwritten.
      const empty = () => value() === '' && (native || Array.from(field.querySelectorAll('*')).every(node =>
        node.matches('br,p,div,span') && !node.matches('[role],[contenteditable],[data-mention],[aria-label],[tabindex]')));
      const safe = () => field.isConnected && field.getRootNode() === document &&
        location.href === args.url && !field.matches(':disabled') &&
        !field.closest('[data-private],[data-sensitive],[data-redact="true"],[data-capture="redact"],[inert],[aria-disabled="true"],[aria-readonly="true"]') &&
        (native ? !field.readOnly && ['text', 'search', 'textarea'].includes(field.type) : rich()) &&
        !/(password|passwd|passcode|secret|token|otp|one[-_ ]?time|verification|security.code|cvv|cvc|api[-_ ]?key|credit.card|card.number|cc-|\bpin\b|\bssn\b)/i
          .test([args.name, field.getAttribute('autocomplete'), field.getAttribute('name'), field.id, field.getAttribute('placeholder'), field.getAttribute('aria-placeholder')].join(' '));
      if (!safe() || !empty()) return false;
      if (args.text === undefined) {
        field.focus();
        if (!safe() || !empty() || document.activeElement !== field) return false;
        if (!native) document.getSelection()?.collapse(field, 0);
      } else {
        if (field !== args.prior || document.activeElement !== field) return false;
        if (native) {
          if (field.maxLength >= 0 && args.text.length > field.maxLength) return false;
        } else {
          const selection = document.getSelection();
          if (!selection?.isCollapsed || !field.contains(selection.anchorNode) || selection.rangeCount !== 1) return false;
        }
        // Chromium's insertText keeps undo and form input events in one
        // editing transaction with the identity check. A separate keyboard
        // command could type into a different control after a focus change.
        // Unsupported engines must stop here without a second attempt.
        if (!document.execCommand('insertText', false, args.text)) return false;
      }
      return safe() && document.activeElement === field && value() === (args.text ?? '');
    }, { text, name, url: target.url, prior: text === undefined ? null : previous?.element });
    if (!success || !await sameField() || !current()) return unverified;
    // Check the result and measure the same node in a single render. Focus
    // handlers can move or replace the original element. A write carries no
    // geometry, accessible name or typed content into its receipt.
    const verified = await element.evaluate((field, value) => {
      if (!(field instanceof HTMLElement) || !field.isConnected || document.activeElement !== field ||
          (field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement ? field.value : field.textContent) !== (value ?? '') ||
          field.closest('[data-private],[data-sensitive],[data-redact="true"],[data-capture="redact"]')) return null;
      if (value !== undefined) return {};
      const { x, y, width, height } = field.getBoundingClientRect();
      return { box: width > 0 && height > 0 ? { x, y, width, height } : undefined };
    }, text);
    if (!verified || !current()) return unverified;
    if (text === undefined) {
      const retained = element;
      const timer = setTimeout(() => {
        focused.delete(session);
        void retained.dispose().catch(() => {});
      }, 60_000);
      timer.unref();
      focused.set(session, { element, role, name, control, lease: session.leaseId, url: target.url, expires: Date.now() + 60_000, timer });
      element = undefined;
    }
    if (verified.box) {
      return {
        success: true,
        elementContext: { selector: '', matchCount: 1, confidence: 1, boundingBox: create(BoundingBoxSchema, verified.box) },
      };
    }
    return { success: true };
  } catch {
    return unverified;
  } finally {
    await previous?.element.dispose().catch(() => {});
    await element?.dispose().catch(() => {});
  }
}
