import type { ElementHandle } from 'rebrowser-playwright';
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

const focused = new WeakMap<SessionState, Binding>();

// Only the leased session-run route admits operations. Never send keystrokes
// to a page or re-resolve a replacement element for a write.
export async function runFieldAction(
  session: SessionState, reference: string, text: string | undefined, allowed: () => boolean, control?: string
): Promise<boolean> {
  const previous = focused.get(session);
  focused.delete(session);
  if (previous) clearTimeout(previous.timer);
  let element: ElementHandle | undefined;
  try {
    const target = session.accessibilityReferenceTargets?.get(reference);
    const page = session.page;
    const role = target?.role;
    const name = target?.name;
    if (!target || (role !== 'textbox' && role !== 'searchbox') || !name?.trim()) return false;
    const current = () => allowed() && session.page === page && !session.frameStack?.length &&
      session.accessibilityReferenceTargets?.get(reference) === target &&
      session.pageBindings.getId(page) === target.pageId && page.url() === target.url && target.expiresAt > Date.now();
    if (!current()) return false;
    if (text !== undefined && (!text.trim() || /[\x00-\x1f\x7f]/.test(text) ||
        !previous || previous.control !== control || previous.lease !== session.leaseId || previous.role !== role ||
        previous.name !== name || previous.url !== target.url || previous.expires <= Date.now())) return false;

    const fields = page.getByRole(role, { name, exact: true });
    if (await fields.count() !== 1) return false;
    element = await fields.elementHandle({ timeout: 500 }) ?? undefined;
    if (!element) return false;
    if (!await element.isVisible() || !await element.isEditable()) return false;
    if (target.selector && !await page.locator(target.selector).evaluateAll(
      (nodes, field) => nodes.length === 1 && nodes[0] === field, element)) return false;
    const sameField = () => fields.evaluateAll((nodes, field) => nodes.length === 1 && nodes[0] === field, element);
    if (!await sameField() || !current()) return false;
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
        !field.closest('[inert],[aria-disabled="true"],[aria-readonly="true"]') &&
        (native ? !field.readOnly && ['text', 'search', 'textarea'].includes(field.type) : rich()) &&
        !/(password|passwd|passcode|secret|token|otp|one[-_ ]?time|verification|security.code|cvv|cvc|api[-_ ]?key|credit.card|card.number|cc-|\bpin\b|\bssn\b)/i
          .test([args.name, field.getAttribute('autocomplete'), field.getAttribute('name'), field.id, field.getAttribute('placeholder'), field.getAttribute('aria-placeholder')].join(' '));
      if (!safe() || !empty()) return false;
      if (args.text === undefined) {
        field.focus();
        if (!safe() || !empty() || document.activeElement !== field) return false;
        if (!native) document.getSelection()?.collapse(field, 0);
      } else if (!native) {
        const selection = document.getSelection();
        if (field !== args.prior || document.activeElement !== field || !selection?.isCollapsed ||
            !field.contains(selection.anchorNode) || selection.rangeCount !== 1) return false;
        // Use the browser editing transaction so undo and input listeners
        // work without dispatching keystrokes or interpreting HTML.
        if (!document.execCommand('insertText', false, args.text)) return false;
      } else {
        if (field !== args.prior || document.activeElement !== field ||
            (field.maxLength >= 0 && args.text.length > field.maxLength)) return false;
        const proto = field instanceof HTMLInputElement ? HTMLInputElement.prototype : HTMLTextAreaElement.prototype;
        const setter = Object.getOwnPropertyDescriptor(proto, 'value')?.set;
        if (!setter) return false;
        setter.call(field, args.text);
        field.dispatchEvent(new InputEvent('input', { bubbles: true, composed: true, inputType: 'insertText', data: args.text }));
      }
      return safe() && document.activeElement === field && value() === (args.text ?? '');
    }, { text, name, url: target.url, prior: text === undefined ? null : previous?.element });
    if (!success || !await sameField() || !current() || !await element.evaluate(
      (field, value) => document.activeElement === field &&
        (field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement ? field.value : field.textContent) === value, text ?? '')) return false;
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
    return true;
  } catch {
    return false;
  } finally {
    await previous?.element.dispose().catch(() => {});
    await element?.dispose().catch(() => {});
  }
}
