import type { Frame } from 'playwright-core';

export async function frameSelectorPath(frame: Frame): Promise<string[]> {
  const path: string[] = [];
  let current: Frame | null = frame;

  while (current && current.parentFrame()) {
    const parent = current.parentFrame();
    if (!parent) break;
    const element = await current.frameElement();
    try {
      const selector = await element.evaluate((candidate) => {
        const frameElement = candidate as HTMLIFrameElement;
        const document = frameElement.ownerDocument;
        if (!document) return '';
        if (frameElement.id) {
          const idSelector = `#${CSS.escape(frameElement.id)}`;
          if (document.querySelectorAll(idSelector).length === 1) return idSelector;
        }

        const segments: string[] = [];
        let currentElement: Element | null = frameElement;
        while (currentElement && currentElement !== document.documentElement) {
          const parentElement: Element | null = currentElement.parentElement;
          if (!parentElement) return '';
          let position = 0;
          for (const sibling of parentElement.children) {
            if (sibling.localName !== currentElement.localName) continue;
            position++;
            if (sibling === currentElement) break;
          }
          if (position < 1) return '';
          segments.unshift(`${currentElement.localName}:nth-of-type(${position})`);
          currentElement = parentElement;
        }
        return currentElement === document.documentElement && segments.length > 0
          ? `html > ${segments.join(' > ')}`
          : '';
      });
      if (!selector) return [];
      path.unshift(selector);
    } finally {
      await element.dispose();
    }
    current = parent;
  }

  return path;
}
