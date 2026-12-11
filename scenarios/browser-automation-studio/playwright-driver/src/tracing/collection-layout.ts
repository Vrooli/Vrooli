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
  resultsOccluded?: boolean;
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
    const visibility = new Map<Element, boolean>();
    const visible = (element: Element): boolean => {
      for (let ancestor: Element | null = element; ancestor; ancestor = ancestor.parentElement) {
        const cached = visibility.get(ancestor);
        if (cached === false) return false;
        if (cached === true) break;
        const style = getComputedStyle(ancestor);
        const isVisible = style.display !== 'none' && style.visibility !== 'hidden' && Number(style.opacity) !== 0;
        visibility.set(ancestor, isVisible);
        if (!isVisible) return false;
      }
      return element.getClientRects().length > 0;
    };
    const observations: CollectionLayoutObservation[] = [];
    for (const root of document.querySelectorAll<HTMLElement>('[data-rcl-collection-page]')) {
      if (!visible(root)) continue;
      // A nested collection owns its own regions; never attribute its results
      // to an outer collection that is empty or has different content.
      const owned = (within: Element, selector: string): Element | undefined =>
        Array.from(within.querySelectorAll(selector)).find((element) => element.closest('[data-rcl-collection-page]') === root);
      const primary = owned(root, '[data-rcl-collection-primary]');
      const resultRegion = primary && owned(primary, '[data-rcl-collection-results]');
      const listSelector = 'ul, ol, table, [role="list"], [role="grid"]';
      const results = (resultRegion && owned(resultRegion, listSelector)) ?? resultRegion ??
        (primary && owned(primary, listSelector));
      let viewportTop = 0;
      let viewportBottom = window.innerHeight;
      let hasElementScrollRegion = false;
      let atScrollStart = true;
      // Results may scroll inside the component itself. Walk from the result
      // through every ancestor so internal scroll/clipping regions count too.
      let parent: Element | null = results ?? root.parentElement;
      while (parent) {
        const style = getComputedStyle(parent);
        if (/(auto|scroll|hidden|clip)/.test(style.overflowY)) {
          const rect = parent.getBoundingClientRect();
          viewportTop = Math.max(viewportTop, rect.top);
          viewportBottom = Math.min(viewportBottom, rect.bottom);
          if (/(auto|scroll)/.test(style.overflowY)) {
            hasElementScrollRegion = true;
            if (parent.scrollTop > 1) atScrollStart = false;
          }
        }
        parent = parent.parentElement;
      }
      // The document scroll position is relevant only when the collection
      // has no independently scrolling ancestor. A scrolled page can still
      // show the first items of a collection's own scroll region.
      if (!hasElementScrollRegion) atScrollStart = window.scrollY <= 1;
      const scope = root.closest('main, [role="main"]') ?? root.parentElement;
      const nextCollection = scope && Array.from(scope.querySelectorAll('[data-rcl-collection-page]'))
        .find((candidate) => candidate !== root && !root.contains(candidate) && visible(candidate) &&
          Boolean(root.compareDocumentPosition(candidate) & Node.DOCUMENT_POSITION_FOLLOWING));
      let trailingForms = 0;
      let trailingActionSections = 0;
      if (results && scope) {
        const eligibility = new Map<Element, boolean>();
        const eligibleTrailing = (element: Element): boolean => {
          const cached = eligibility.get(element);
          if (cached !== undefined) return cached;
          const eligible = (): boolean => {
            if (!visible(element) || results.contains(element) || element.contains(results)) return false;
            const owner = element.closest('[data-rcl-collection-page]');
            if (owner && owner !== root) return false;
            if (element.closest('dialog, [role="dialog"], footer, [data-rcl-collection-continuation], [data-rcl-collection-inspector]')) return false;
            for (let ancestor: Element | null = element; ancestor && ancestor !== scope; ancestor = ancestor.parentElement) {
              if (getComputedStyle(ancestor).position === 'fixed') return false;
            }
            if (nextCollection && (nextCollection === element || (nextCollection.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_FOLLOWING))) return false;
            return Boolean(results.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_FOLLOWING);
          };
          const result = eligible();
          eligibility.set(element, result);
          return result;
        };
        for (const form of scope.querySelectorAll('form')) {
          if (eligibleTrailing(form)) trailingForms += 1;
        }
        const countedSections = new Set<Element>();
        for (const section of scope.querySelectorAll('section, [role="region"]')) {
          if (!eligibleTrailing(section) || Array.from(section.querySelectorAll('form')).some(eligibleTrailing)) continue;
          const outerSection = section.parentElement?.closest('section, [role="region"]');
          if (outerSection && eligibleTrailing(outerSection)) continue;
          const heading = section.querySelector('h1, h2, h3, h4, h5, h6, [role="heading"]');
          const controls = Array.from(section.querySelectorAll('button, [role="button"], a[href]')).filter(eligibleTrailing);
          if (heading && visible(heading) && controls.length > 0) countedSections.add(section);
        }
        trailingActionSections += countedSections.size;
        // Controls directly after results can be just as easy to lose as a
        // headed action section. Group sibling controls to avoid duplicate
        // findings, and leave continuation/footer/inspector exemptions intact.
        const standaloneGroups = new Set<Element>();
        for (const control of scope.querySelectorAll('button, [role="button"], a[href]')) {
          if (!eligibleTrailing(control) || control.closest('form')) continue;
          let ancestor = control.parentElement;
          while (ancestor && ancestor !== scope && !countedSections.has(ancestor)) ancestor = ancestor.parentElement;
          if (ancestor && countedSections.has(ancestor)) continue;
          // Count one independent area per scope-level region. Counting the
          // immediate parent inflated the signal when controls were wrapped
          // in several layout divs.
          let area = control.parentElement;
          while (area?.parentElement && area.parentElement !== scope) area = area.parentElement;
          if (area) standaloneGroups.add(area);
        }
        trailingActionSections += standaloneGroups.size;
      }
      const rect = results && visible(results) ? results.getBoundingClientRect() : undefined;
      let resultsOccluded: boolean | undefined;
      if (results && rect) {
        const left = Math.max(0, rect.left);
        const right = Math.min(window.innerWidth, rect.right);
        const top = Math.max(viewportTop, rect.top);
        const bottom = Math.min(viewportBottom, rect.bottom);
        if (right > left && bottom > top) {
          const samples = [0.2, 0.5, 0.8].flatMap((y) => [0.2, 0.5, 0.8].map((x) =>
            document.elementFromPoint(left + (right - left) * x, top + (bottom - top) * y),
          ));
          // A substantial partial obstruction matters too. Isolated samples
          // can hit intentional decoration, so keep this advisory.
          const covered = samples.filter((element) => element && !results.contains(element) && !element.contains(results)).length >= 2;
          const modalOpen = samples.some((element) => element?.closest('dialog[open], [role="dialog"][aria-modal="true"]'));
          if (!modalOpen) resultsOccluded = covered;
        }
      }
      observations.push({
        ...(root.getAttribute('data-rcl-library-id') ? { componentId: root.getAttribute('data-rcl-library-id') ?? undefined } : {}),
        ...(root.getAttribute('data-rcl-library-version') ? { componentVersion: root.getAttribute('data-rcl-library-version') ?? undefined } : {}),
        ...(rect ? { resultTop: rect.top, resultBottom: rect.bottom } : {}),
        viewportTop,
        viewportBottom,
        atScrollStart,
        trailingForms,
        trailingActionSections,
        ...(resultsOccluded !== undefined ? { resultsOccluded } : {}),
      });
    }
    return observations;
  });
}
