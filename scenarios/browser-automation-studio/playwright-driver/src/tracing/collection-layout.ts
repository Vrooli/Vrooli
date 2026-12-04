import type { Page } from 'rebrowser-playwright';

/** Geometry only. Never capture field values or text from the observed page. */
export interface CollectionLayoutObservation {
  componentId?: string;
  componentVersion?: string;
  resultTop?: number;
  resultBottom?: number;
  viewportTop: number;
  viewportBottom: number;
  atScrollStart: boolean;
  trailingForms: number;
  trailingActionSections: number;
}

export interface NavigationDiscovery {
  paths: string[];
  truncated: boolean;
}

/** Discover visible navigation destinations without recording query values. */
export async function captureNavigationPaths(page: Page): Promise<NavigationDiscovery> {
  return page.evaluate(() => {
    const paths = new Set<string>();
    for (const link of document.querySelectorAll<HTMLAnchorElement>('nav a[href], [role="navigation"] a[href]')) {
      const style = getComputedStyle(link);
      if (style.display === 'none' || style.visibility === 'hidden' || link.getClientRects().length === 0 ||
          link.hasAttribute('download') || (link.target && link.target !== '_self')) continue;
      let url: URL;
      try { url = new URL(link.href, document.baseURI); } catch { continue; }
      if (url.origin !== location.origin || url.search || !url.pathname.startsWith('/') || url.pathname.startsWith('//') ||
          url.pathname.length > 512 || /\/(?:api|logout|log-out|signout|sign-out|delete|remove|destroy|reset)(?:\/|$)/i.test(url.pathname)) continue;
      paths.add(url.pathname);
    }
    const sorted = Array.from(paths).sort();
    return { paths: sorted.slice(0, 32), truncated: sorted.length > 32 };
  });
}

export async function captureCollectionLayouts(page: Page): Promise<CollectionLayoutObservation[]> {
  return page.evaluate(() => {
    const visible = (element: Element): boolean => {
      const style = getComputedStyle(element);
      return style.display !== 'none' && style.visibility !== 'hidden' && element.getClientRects().length > 0;
    };
    const observations: Array<{
      componentId?: string;
      componentVersion?: string;
      resultTop?: number;
      resultBottom?: number;
      viewportTop: number;
      viewportBottom: number;
      atScrollStart: boolean;
      trailingForms: number;
      trailingActionSections: number;
    }> = [];
    for (const root of document.querySelectorAll<HTMLElement>('[data-rcl-collection-page]')) {
      if (!visible(root)) continue;
      const primary = root.querySelector('[data-rcl-collection-primary]');
      const resultRegion = primary?.querySelector('[data-rcl-collection-results]');
      const results = resultRegion?.querySelector('ul, ol, table, [role="list"], [role="grid"]') ??
        resultRegion ?? primary?.querySelector('ul, ol, table, [role="list"], [role="grid"]');
      let viewportTop = 0;
      let viewportBottom = window.innerHeight;
      let atScrollStart = window.scrollY <= 1;
      let parent = root.parentElement;
      while (parent) {
        const style = getComputedStyle(parent);
        if (/(auto|scroll|hidden|clip)/.test(style.overflowY)) {
          const rect = parent.getBoundingClientRect();
          viewportTop = Math.max(viewportTop, rect.top);
          viewportBottom = Math.min(viewportBottom, rect.bottom);
          if (/(auto|scroll)/.test(style.overflowY) && parent.scrollTop > 1) atScrollStart = false;
        }
        parent = parent.parentElement;
      }
      const scope = root.closest('main, [role="main"]') ?? root.parentElement;
      const nextCollection = scope && Array.from(scope.querySelectorAll('[data-rcl-collection-page]'))
        .find((candidate) => candidate !== root && !root.contains(candidate) && visible(candidate) &&
          Boolean(root.compareDocumentPosition(candidate) & Node.DOCUMENT_POSITION_FOLLOWING));
      let trailingForms = 0;
      let trailingActionSections = 0;
      if (results && scope) {
        const eligibleTrailing = (element: Element): boolean => {
          if (!visible(element) || results.contains(element) || element.contains(results)) return false;
          if (element.closest('dialog, [role="dialog"], footer, [data-rcl-collection-continuation], [data-rcl-collection-inspector]')) return false;
          for (let ancestor: Element | null = element; ancestor && ancestor !== scope; ancestor = ancestor.parentElement) {
            if (getComputedStyle(ancestor).position === 'fixed') return false;
          }
          if (nextCollection && (nextCollection === element || (nextCollection.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_FOLLOWING))) return false;
          return Boolean(results.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_FOLLOWING);
        };
        for (const form of scope.querySelectorAll('form')) {
          if (eligibleTrailing(form)) trailingForms += 1;
        }
        for (const section of scope.querySelectorAll('section, [role="region"]')) {
          if (!eligibleTrailing(section) || section.querySelector('form')) continue;
          const outerSection = section.parentElement?.closest('section, [role="region"]');
          if (outerSection && eligibleTrailing(outerSection)) continue;
          const heading = section.querySelector('h1, h2, h3, h4, h5, h6, [role="heading"]');
          const controls = Array.from(section.querySelectorAll('button, [role="button"], a[href]')).filter(visible);
          if (heading && visible(heading) && controls.length > 0) trailingActionSections += 1;
        }
      }
      const rect = results && visible(results) ? results.getBoundingClientRect() : undefined;
      observations.push({
        ...(root.getAttribute('data-rcl-library-id') ? { componentId: root.getAttribute('data-rcl-library-id') ?? undefined } : {}),
        ...(root.getAttribute('data-rcl-library-version') ? { componentVersion: root.getAttribute('data-rcl-library-version') ?? undefined } : {}),
        ...(rect ? { resultTop: rect.top, resultBottom: rect.bottom } : {}),
        viewportTop,
        viewportBottom,
        atScrollStart,
        trailingForms,
        trailingActionSections,
      });
    }
    return observations;
  });
}
