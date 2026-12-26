import { redactText } from '../telemetry/privacy';
import type { CDPSession, Page, Locator } from 'playwright-core';
import { randomBytes } from 'node:crypto';
import { createCDPSession, detachCDPSession } from '../session/cdp-session';
import {
  normalizeAccessibilityTree,
  parseDomSnapshot,
  type AccessibilityCDP,
  type AccessibilitySnapshot,
  type DomNodeInfo,
  type NormalizedAXNode,
} from './accessibility-snapshot';

export const ACCESSIBILITY_TREE_OBSERVATION_CONTRACT = 'bas-accessibility-tree-observation/v1';
export const ACCESSIBILITY_TREE_MAX_BYTES = 512 * 1024;
const MAX_RAW_NODES = 5_000;
const MAX_NORMALIZED_NODES = 2_500;
const MAX_TEXT_CHARS = 128 * 1024;
const MAX_FIELD_CHARS = 256;

export interface AccessibilityTreeObservation {
  contract: typeof ACCESSIBILITY_TREE_OBSERVATION_CONTRACT;
  url: string;
  viewport: AccessibilitySnapshot['viewport'];
  /** Minimal, static layout evidence for viewport-fit checks. This contains no
   * DOM text, selectors, styles, or caller-supplied expression. */
  layout: { viewportWidthPx: number; documentWidthPx: number; viewportHeightPx: number; documentHeightPx: number } | null;
  captured_at: string;
  node_count: number;
  truncated: boolean;
  root: NormalizedAXNode;
  /** Private owner-only selector table; stripped before the HTTP response. */
  agentReferenceTargets?: Map<string, { selector: string; role?: string; name?: string }>;
}

/** Build an on-demand tree from the current page. This returns no CDP session,
 * node identifiers, input values, DOM attributes, URLs beyond the origin, or
 * computed styles. The result is bounded before it leaves the driver. */
export async function observeAccessibilityTree(
  page: Page,
  cdpFactory: (page: Page) => Promise<CDPSession> = createCDPSession
): Promise<AccessibilityTreeObservation> {
  let cdp: CDPSession | undefined;
  try {
    cdp = await cdpFactory(page);
    const result = await (cdp as unknown as AccessibilityCDP).send('Accessibility.getFullAXTree');
    const allNodes = Array.isArray(result?.nodes) ? result.nodes : [];
    const rawNodes = allNodes.slice(0, MAX_RAW_NODES);
    const viewport = page.viewportSize() ?? { width: 0, height: 0 };
    let deviceScaleFactor = 1;
    try {
      deviceScaleFactor = await page.evaluate(() => window.devicePixelRatio);
    } catch {
      /* default */
    }
    let layout: AccessibilityTreeObservation['layout'] = null;
    try {
      const observedLayout = await page.evaluate(() => ({
        viewportWidthPx: window.innerWidth,
        documentWidthPx: document.documentElement.scrollWidth,
        viewportHeightPx: window.innerHeight,
        documentHeightPx: document.documentElement.scrollHeight,
      }));
      if (
        observedLayout &&
        Number.isSafeInteger(observedLayout.viewportWidthPx) && observedLayout.viewportWidthPx > 0 &&
        Number.isSafeInteger(observedLayout.documentWidthPx) && observedLayout.documentWidthPx > 0 &&
        Number.isSafeInteger(observedLayout.viewportHeightPx) && observedLayout.viewportHeightPx > 0 &&
        Number.isSafeInteger(observedLayout.documentHeightPx) && observedLayout.documentHeightPx > 0
      ) layout = observedLayout;
    } catch {
      /* Layout evidence is optional for general AX reads; consumers requiring
       * it fail closed when it is unavailable. */
    }
    const url = safeOrigin(page.url());
    let domInfo = new Map<number, DomNodeInfo>();
    try {
      const snapshot = await (cdp as unknown as AccessibilityCDP).send('DOMSnapshot.captureSnapshot', { computedStyles: [] });
      domInfo = parseDomSnapshot(snapshot as never);
    } catch {
      // The AX tree remains useful for reading when DOM metadata is unavailable.
    }
    const normalized = normalizeAccessibilityTree(rawNodes, domInfo, {
      url,
      viewport: { width: viewport.width, height: viewport.height, deviceScaleFactor },
      capturedAt: new Date().toISOString(),
    });
    const referenceTargets = indexReferences(normalized.root, domInfo);
    const budget = { nodes: 0, text: 0, truncated: false };
    const root = boundNode(normalized.root, budget);
    const output: AccessibilityTreeObservation = {
      contract: ACCESSIBILITY_TREE_OBSERVATION_CONTRACT,
      url,
      viewport: normalized.viewport,
      layout,
      captured_at: normalized.captured_at,
      node_count: budget.nodes,
      truncated:
        normalized.truncated ||
        allNodes.length > rawNodes.length ||
        budget.truncated,
      root,
    };
    Object.defineProperty(output, 'agentReferenceTargets', { value: referenceTargets, enumerable: false });
    // Structural overhead is bounded by MAX_NORMALIZED_NODES and text by
    // MAX_TEXT_CHARS. Keep a hard serialized-size assertion as a final guard.
    if (Buffer.byteLength(JSON.stringify(output), 'utf8') > ACCESSIBILITY_TREE_MAX_BYTES) {
      throw new Error('accessibility tree exceeded the response size limit');
    }
    return output;
  } finally {
    if (cdp) await detachCDPSession(cdp);
  }
}

function safeOrigin(raw: string): string {
  try {
    const url = new URL(raw);
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password) return '';
    return url.origin;
  } catch {
    return '';
  }
}

function boundNode(
  source: NormalizedAXNode,
  budget: { nodes: number; text: number; truncated: boolean }
): NormalizedAXNode {
  if (budget.nodes >= MAX_NORMALIZED_NODES) return { children: [] };
  budget.nodes += 1;
  const result: NormalizedAXNode = { children: [] };
  if (source.ref) result.ref = source.ref;
  if (source.backendDOMNodeId != null) {
    Object.defineProperty(result, 'backendDOMNodeId', { value: source.backendDOMNodeId, enumerable: false });
  }
  const text = (value: string | undefined): string | undefined => {
    if (!value || budget.text >= MAX_TEXT_CHARS) return undefined;
    const remaining = MAX_TEXT_CHARS - budget.text;
    const clipped = redactText(value).slice(0, Math.min(MAX_FIELD_CHARS, remaining));
    budget.text += clipped.length;
    return clipped || undefined;
  };
  if (source.role) result.role = source.role.slice(0, 80);
  result.name = text(source.name);
  result.description = text(source.description);
  // Values, DOM metadata, bounds and style are intentionally excluded from
  // this first live contract. They are not needed for role/name navigation.
  const safeStates = (source.states ?? []).filter(
    (state) => !/(value|text|url|href|token|secret|password|email|phone)/i.test(state)
  );
  const states = safeStates
    .slice(0, 8)
    .map((state) => text(state))
    .filter((state): state is string => !!state);
  if (states.length) result.states = states;
  // Chromium also exposes a field's current value as anonymous StaticText
  // descendants. Only the label and state belong in an agent observation.
  if (source.role && editableRoles.has(source.role.toLowerCase())) return result;
  for (const child of source.children) {
    // Chromium emits a second copy of each text run split at visual line
    // breaks. Spend the budget on semantic nodes and unique status text.
    if (child.role === 'InlineTextBox' && source.role === 'StaticText') continue;
    if (child.role === 'StaticText' && child.name && child.name === source.name &&
        child.children.every(part => part.role === 'InlineTextBox')) continue;
    if (budget.nodes >= MAX_NORMALIZED_NODES || budget.text >= MAX_TEXT_CHARS) { budget.truncated = true; break; }
    result.children.push(boundNode(child, budget));
  }
  return result;
}

const editableRoles = new Set(['textbox', 'searchbox', 'combobox', 'spinbutton']);
type Role = Parameters<Page['getByRole']>[0];
const actionableRoles = new Set<Role>([
  'button', 'link', 'textbox', 'searchbox', 'combobox', 'checkbox', 'radio', 'switch',
  'tab', 'menuitem', 'menuitemcheckbox', 'menuitemradio', 'option', 'slider', 'spinbutton', 'treeitem',
]);

// Role and accessible name are checked again at dispatch. An optional stable
// attribute disambiguates repeated labels without ever selecting by index.
export function referenceLocator(
  page: Page,
  target: { role?: string; name?: string; selector: string },
): Locator | undefined {
  const role = target.role?.toLowerCase() as Role;
  if (!actionableRoles.has(role)) return undefined;
  const byRole = page.getByRole(role, { name: target.name ?? '', exact: true });
  return target.selector ? byRole.and(page.locator(target.selector)) : byRole;
}

// Count stable handles in one pass over the captured DOM. Observing a long
// list must not incur a separate round trip to the page for every control.
function indexReferences(root: NormalizedAXNode, dom: Map<number, DomNodeInfo>): Map<string, { selector: string; role: Role; name?: string }> {
  const counts = new Map<string, number>();
  const hints = new Map<number, string[]>();
  for (const [id, info] of dom) {
    if (!info.attributes) continue;
    const tag = info.tag && /^[a-z][a-z0-9-]*$/i.test(info.tag) ? info.tag : '';
    for (const key of ['data-testid', 'id', 'name']) {
      const attr = info.attributes[key];
      if (!attr || attr.length > 160 || Array.from(attr).some(ch => ch.charCodeAt(0) < 32)) continue;
      const selector = `${tag}[${key}=${JSON.stringify(attr)}]`;
      counts.set(selector, (counts.get(selector) ?? 0) + 1);
      const selectors = hints.get(id) ?? [];
      selectors.push(selector);
      hints.set(id, selectors);
    }
  }
  const targets = new Map<string, { selector: string; role: Role; name?: string }>();
  const visit = (node: NormalizedAXNode): void => {
    const role = node.role?.toLowerCase() as Role;
    const id = node.backendDOMNodeId;
    if (id != null && actionableRoles.has(role)) {
      const selector = hints.get(id)?.find(key => counts.get(key) === 1) ?? '';
      if (node.name || selector) {
        const ref = `e${randomBytes(8).readBigUInt64BE()}`;
        node.ref = ref;
        targets.set(ref, { selector, role, name: node.name });
      }
    }
    if (!editableRoles.has(role)) node.children.forEach(visit);
  };
  visit(root);
  return targets;
}
