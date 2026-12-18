import { createHmac, randomBytes } from 'node:crypto';
import type { Page } from 'playwright-core';
import { getCachedCDPSession } from './cdp-session';
import { optionalInputObservation } from './journey-input';
import type { InputTargetHint } from './live-input';

// A recording can compare documents without retaining page addresses, frame
// identifiers or credentials. The key is local to this process.
const scopeKey = randomBytes(32);

// Run in an isolated world. Only inspect bounded structural identifiers,
// geometry and accessible child frames. A missing target stays editable.
const hitTest = `(x, y) => {
  const identify = (doc, element) => {
    const unique = selector => {
      const matches = doc.querySelectorAll(selector);
      return matches.length === 1 && matches[0] === element;
    };
    const stable = /^[a-zA-Z][a-zA-Z_-]{0,47}$/;
    const testId = element.getAttribute("data-testid");
    if (testId && stable.test(testId)) {
      const selector = '[data-testid="' + testId + '"]';
      if (unique(selector)) return selector;
    }
    if (stable.test(element.id) && unique('#' + element.id)) return '#' + element.id;
    let path = '', node = element;
    for (let depth = 0; node && depth < 8; depth++, node = node.parentElement) {
      const tag = node.localName;
      if (!/^[a-z][a-z0-9-]{0,31}$/.test(tag)) return;
      // Count from both ends so a sibling insertion invalidates this step
      // instead of selecting whatever moved into its former position.
      let first = 1, last = 1;
      for (let sib = node.previousElementSibling; sib; sib = sib.previousElementSibling) {
        if (sib.localName === tag && ++first > 9999) return;
      }
      for (let sib = node.nextElementSibling; sib; sib = sib.nextElementSibling) {
        if (sib.localName === tag && ++last > 9999) return;
      }
      const rank = first === 1 && last === 1 ? ':only-of-type'
        : ':nth-of-type(' + first + '):nth-last-of-type(' + last + ')';
      path = tag + rank + (path ? ' > ' + path : '');
      if (path.length > 384) return;
      if (unique(path)) return path;
    }
  };
  const frame_path = [];
  let doc = document;
  while (doc && frame_path.length <= 8) {
    const hit = doc.elementFromPoint(x,y);
    if (!hit) return;
    if (hit.localName === "iframe" || hit.localName === "frame") {
      const frame = identify(doc, hit);
      if (!frame || !hit.contentDocument) return;
      const bounds = hit.getBoundingClientRect();
      if (bounds.width !== hit.offsetWidth || bounds.height !== hit.offsetHeight) return;
      frame_path.push(frame);
      x -= bounds.left + hit.clientLeft;
      y -= bounds.top + hit.clientTop;
      doc = hit.contentDocument;
      continue;
    }
    const element = hit.closest('button, input, select, textarea, a, [role="button"], [draggable="true"]') ?? hit;
    const selector = identify(doc, element);
    if (!selector) return;
    const rect = element.getBoundingClientRect();
    return {selector, frame_path, target_offset_x:Math.round(x - rect.left - rect.width/2),
      target_offset_y:Math.round(y - rect.top - rect.height/2)};
  }
}`;

export async function recordingTarget(
  page: Page,
  x: number,
  y: number
): Promise<InputTargetHint | undefined> {
  const viewport = page.viewportSize();
  if (!viewport || !Number.isFinite(x) || !Number.isFinite(y)) return;
  const observed = await optionalInputObservation(async (signal) => {
    const cdp = await getCachedCDPSession(page);
    const { frameTree } = await cdp.send('Page.getFrameTree');
    const { executionContextId } = await cdp.send('Page.createIsolatedWorld', {
      frameId: frameTree.frame.id,
      worldName: 'vrooli.recording-target',
    });
    if (signal.aborted) return;
    const { result } = await cdp.send('Runtime.evaluate', {
      contextId: executionContextId,
      expression: `(${hitTest})(${x},${y})`,
      returnByValue: true,
    });
    const hit = result.value as
      | Pick<InputTargetHint, 'selector' | 'frame_path' | 'target_offset_x' | 'target_offset_y'>
      | undefined;
    if (!hit?.selector) return;
    const fingerprint = createHmac('sha256', scopeKey);
    const add = ({ frame, childFrames }: typeof frameTree): void => {
      fingerprint.update(JSON.stringify([frame.id, frame.loaderId, frame.url, frame.urlFragment]));
      childFrames?.forEach(add);
    };
    add(frameTree);
    return {
      selector: hit.selector,
      frame_path: hit.frame_path,
      target_offset_x: hit.target_offset_x,
      target_offset_y: hit.target_offset_y,
      document_key: fingerprint.digest('hex'),
    };
  });
  return { ...viewport, ...observed };
}
