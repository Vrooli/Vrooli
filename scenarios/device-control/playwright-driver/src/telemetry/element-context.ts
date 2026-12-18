import type { Page, Frame, Locator } from 'playwright-core';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import {
  ElementMetaSchema,
  type ElementMeta,
} from '@vrooli/proto-types/browser-automation-studio/v1/domain/selectors_pb';
import {
  BoundingBoxSchema,
  type BoundingBox,
} from '@vrooli/proto-types/browser-automation-studio/v1/base/geometry_pb';
import { logger } from '../utils';
import { pageEvidence } from './privacy';

export interface ElementContext {
  selector: string;
  /** Pre-action bounds in the main viewport. May change before input. */
  boundingBox?: BoundingBox;
  elementMeta?: ElementMeta;
  confidence: number;
  matchCount: number;
}

interface CaptureOptions {
  locator?: Locator;
  /** Upper bound for resolving a child frame's position. */
  timeout?: number;
  captureText?: boolean;
  maxTextLength?: number;
}

// Playwright evaluates this in the target document. Take one snapshot so
// uniqueness, metadata and geometry describe the same render. Discard private
// information here, before it can reach the driver, its logs or a receipt.
function describe(
  elements: Element[],
  {
    maxText,
    privateRegion,
    privateText,
    attributes: markers,
  }: typeof pageEvidence & { maxText: number }
): {
  count: number;
  childFrame?: boolean;
  box?: MessageInitShape<typeof BoundingBoxSchema>;
  meta?: MessageInitShape<typeof ElementMetaSchema>;
} {
  const count = elements.length;
  const el = elements[0];
  if (count !== 1 || !el) return { count };

  const style = window.getComputedStyle(el);
  const { x, y, width, height } = el.getBoundingClientRect();
  const laidOut = width > 0 && height > 0 && style.visibility === 'visible';
  let protectedContent = false;
  // closest() alone stops at the document fragment of a shadow component.
  let current: Element | null = el;
  while (current && !protectedContent) {
    protectedContent = !!current.closest(privateRegion);
    const root = current.getRootNode();
    current = root instanceof ShadowRoot ? root.host : null;
  }

  const tagName = el.localName;
  const type = el.getAttribute('type')?.toLowerCase();
  const roles: Record<string, string> = {
    button: 'button',
    a: 'link',
    input: type === 'checkbox' || type === 'radio' ? type : 'textbox',
    select: 'combobox',
    textarea: 'textbox',
    img: 'img',
    nav: 'navigation',
    main: 'main',
    header: 'banner',
    footer: 'contentinfo',
    aside: 'complementary',
    article: 'article',
    section: 'region',
  };
  const attributes: Record<string, string> = {};
  // These structural markers are consumed by Experience Manager. Never
  // capture a form value or a URL, even on a normal link or submit button.
  if (!protectedContent) {
    for (const name of markers) {
      const value = el.getAttribute(name);
      if (value && value.length <= 256 && !privateText.test(value)) attributes[name] = value;
    }
  }
  // A form or panel can carry its own lifecycle markers. Its descendants'
  // draft text must never become the panel's accessible evidence.
  protectedContent ||= !!el.querySelector(privateRegion);
  const visible = laidOut && parseFloat(style.opacity) > 0;
  const text =
    !protectedContent && maxText > 0 && visible && el instanceof HTMLElement
      ? el.innerText.trim()
      : '';
  const safe = (value: string): string =>
    protectedContent || privateText.test(value) ? '' : value;
  return {
    count,
    childFrame: window !== window.top,
    box: laidOut ? { x, y, width, height } : undefined,
    meta: {
      tagName,
      isVisible: visible,
      isEnabled: !el.matches(':disabled,[aria-disabled="true"]'),
      role: attributes.role ?? roles[tagName] ?? '',
      id: safe(el.id.slice(0, 256)),
      className: safe((el.getAttribute('class') ?? '').slice(0, 256)),
      ariaLabel: safe((el.getAttribute('aria-label') ?? '').slice(0, 256)),
      innerText: safe(text.length > maxText ? text.slice(0, maxText) + '…' : text),
      attributes,
    },
  };
}

// Observation never waits for a selector to become actionable. A missing or
// ambiguous match has no geometry. Only the action's strict locator may decide
// when it is safe to click.
export async function captureElementContext(
  page: Page | Frame,
  selector: string,
  options: CaptureOptions = {}
): Promise<ElementContext> {
  const result: ElementContext = { selector, confidence: 0, matchCount: 0 };
  if (!selector.trim()) return result;
  try {
    const locator = options.locator ?? page.locator(selector);
    const maxText =
      options.captureText === false ? 0 : Math.min(512, Math.max(0, options.maxTextLength ?? 100));
    const snapshot = await locator.evaluateAll(describe, { ...pageEvidence, maxText });
    result.matchCount = snapshot.count;
    if (!snapshot.count) return result;
    result.confidence = Math.max(0.2, 1 / snapshot.count);
    if (snapshot.meta) result.elementMeta = create(ElementMetaSchema, snapshot.meta);
    if (snapshot.box) {
      // DOM rects in nested frames use the child viewport. Delegate the
      // transform (including parent scaling and scrolling) to Playwright.
      const box = snapshot.childFrame
        ? await locator.boundingBox({ timeout: Math.max(1, Math.min(500, options.timeout ?? 500)) })
        : snapshot.box;
      if (box) result.boundingBox = create(BoundingBoxSchema, box);
    }
  } catch {
    // Playwright diagnostics can contain selectors, accessible names and text.
    logger.debug('Element context unavailable before input');
  }
  return result;
}
