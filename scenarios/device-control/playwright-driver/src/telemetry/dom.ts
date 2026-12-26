import { timestampNow } from '@bufbuild/protobuf/wkt';
import type { Page } from 'playwright-core';
import type { DOMSnapshot } from '../types';
import type { Config } from '../config';
import { logger, metrics } from '../utils';
import { pageEvidence } from './privacy';

// Playwright runs this in the page. Skip private subtrees before reading their
// contents, never clone live form values, and stop at the transport budget.
// The Node side applies the exact UTF-8 limit after this character bound.
function structuralHTML({
  privateRegion,
  privateText,
  attributes,
  maxBytes,
}: typeof pageEvidence & { maxBytes: number }): string {
  const exclude = [
    privateRegion,
    '[hidden]',
    '[aria-hidden="true" i]',
    'script',
    'style',
    'noscript',
    'template',
    'meta',
    'link',
    'base',
    'iframe',
    'object',
    'embed',
    'audio',
    'video',
    'source',
    'track',
  ].join(',');
  const walker = document.createTreeWalker(
    document,
    NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT,
    {
      acceptNode(node) {
        if (node instanceof Text) return NodeFilter.FILTER_ACCEPT;
        if (
          !(node instanceof HTMLElement) ||
          node.matches(exclude) ||
          !/^[a-z][a-z0-9-]*$/.test(node.localName)
        ) {
          return NodeFilter.FILTER_REJECT;
        }
        return NodeFilter.FILTER_ACCEPT;
      },
    }
  );
  const names = ['id', 'class', ...attributes];
  let html = '';
  let parent: Element | null = null;
  while (html.length <= maxBytes) {
    const node = walker.nextNode();
    while (parent && parent !== node?.parentElement && html.length <= maxBytes) {
      html += '</' + parent.localName + '>';
      parent = parent.parentElement;
    }
    if (!node || html.length > maxBytes) break;
    if (node instanceof Text) {
      const text = node.data.slice(0, maxBytes - html.length + 1);
      // A hidden ancestor can suppress an otherwise ordinary text node.
      if (
        text.trim() &&
        !(parent instanceof HTMLTitleElement) &&
        !parent?.checkVisibility({ checkVisibilityCSS: true, checkOpacity: true })
      )
        continue;
      html += privateText.test(text)
        ? '[REDACTED]'
        : text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
    } else if (node instanceof HTMLElement) {
      html += '<' + node.localName;
      for (const name of names) {
        const value = node.getAttribute(name);
        if (value && value.length <= 256 && !privateText.test(value) && !/[<>"&]/.test(value)) {
          html += ' ' + name + '="' + value + '"';
        }
      }
      html += '>';
      if (!/^(area|br|col|hr|img|wbr)$/.test(node.localName)) parent = node;
    }
  }
  return html.slice(0, maxBytes + 1);
}

export async function captureDOMSnapshot(
  page: Page,
  config: Config
): Promise<DOMSnapshot | undefined> {
  const { enabled, maxSizeBytes } = config.telemetry.dom;
  if (!enabled) return undefined;
  try {
    const source = await page.evaluate(structuralHTML, { ...pageEvidence, maxBytes: maxSizeBytes });
    const truncated = Buffer.byteLength(source) > maxSizeBytes;
    let html = source;
    if (truncated) {
      // Buffer.write stops at a complete UTF-8 character.
      const bytes = Buffer.allocUnsafe(maxSizeBytes);
      html = bytes.toString('utf8', 0, bytes.write(source));
    }
    const preview = html.slice(0, 512).replace(/[\uD800-\uDBFF]$/, '');
    return { html, preview, truncated, collectedAt: timestampNow() };
  } catch {
    metrics.telemetryFailures.inc({ type: 'dom' });
    logger.warn('telemetry: DOM snapshot capture failed');
    return undefined;
  }
}
