import { useEffect, useMemo, useRef, useState, type MouseEvent } from 'react';
import { useHref, useLocation } from 'react-router-dom';
import { useLandingVariant } from '../../../app/providers/useLandingVariant';
import { useMetrics } from '../../../shared/hooks/useMetricsHook';
import { getAttributionContext } from '../../../shared/lib/attribution';
import { updateMetaTags, updateThemeColor } from '../../../shared/lib/seo';
import { usePageDesign, type PageDesign } from '../presentation';
import type { NightPageProps } from '../night/nightModel';
import { canonicalPresentationHref, publicHref, resolvePublicPresentation } from '../presentation/publicIntegration';
import { PublicPresentationState } from '../presentation/PublicPresentationState';
import { resolvePricing } from '../presentation/commerce';
import { canRecordPresentationExposure, presentationExposureKey, usePresentationExposure, type PresentationExposureCheck } from '../presentation/usePresentationExposure';
import { useSiteLinks } from '../site/useSiteIdentity';
import { socialImageUrl } from '../site/siteMeta';
import type { PresentationDiagnostics } from '@vrooli/proto-types/landing-page-business-suite/v1/shared/product_presentation_pb';

export const PRESENTATION_READY_TIMEOUT_MS = 15000;
const AQUILA_CAMPAIGN_ROUTE = '/apps/aquila';

function isCampaignVisit(path: string, variant: string, visitorId: string): boolean {
  const attribution = getAttributionContext(variant, visitorId);
  if (attribution.landing_path !== path) return false;
  if (attribution.utm_content) return true;
  // Historical owned tutorials retain their original qualification contract.
  return path === AQUILA_CAMPAIGN_ROUTE
    && (attribution.utm_source === 'vrooli-blog' || attribution.utm_source === 'vrooli-video')
    && attribution.utm_medium === 'owned'
    && attribution.utm_campaign === 'aquila-launch-2026-09-17';
}

/** The faces the page actually uses, read from rendered styles. */
function presentationFontRequests(root: HTMLElement | null, families: ReadonlySet<string>) {
  const requests = new Map<string, { family: string; text: string }>();
  for (const node of root?.querySelectorAll<HTMLElement>('*') ?? []) {
    const style = getComputedStyle(node);
    const family = style.fontFamily.split(',')[0]?.trim().replace(/^['"]|['"]$/g, '');
    if (!family || !families.has(family)) continue;
    const request = `${style.fontStyle || 'normal'} ${style.fontWeight || '400'} 16px "${family}"`;
    requests.set(request, { family, text: node.textContent || 'BESbswy' });
  }
  return requests;
}

export function PublicLanding() {
  const { config, loading, notFound, refresh, refreshable, request, canonicalBaseUrl, visitorId } = useLandingVariant();
  const location = useLocation();
  const base = useHref('/');
  const siteLinks = useSiteLinks(base);
  const resolved = useMemo(() => {
    if (!config?.presentation || !request) return undefined;
    try { return resolvePublicPresentation(config.presentation, request, base, config.downloads); }
    catch (error) {
      // Keep the public response generic while exposing contract failures to
      // production browser evidence and operators.
      console.error('[landing-page-business-suite] public presentation binding failed', error);
      return undefined;
    }
  }, [config, request, base]);
  const resolvedPricing = useMemo(() => resolved ? resolvePricing(resolved.presentation, config?.pricing) : undefined, [resolved, config]);
  const design = usePageDesign(resolved?.presentation.page.theme.variant);
  if (location.pathname !== '/' && !/^\/apps\/[a-z0-9][a-z0-9-]*$/.test(location.pathname)) return <PublicPresentationState state="not-found" />;
  if (loading) return <PublicPresentationState state="loading" />;
  if (notFound) return <PublicPresentationState state="not-found" />;
  const diagnostics = config?.presentation.diagnostics;
  if (resolved && design === 'loading') return <PublicPresentationState state="loading" />;
  if (!resolved || !diagnostics || typeof design === 'string') return <PublicPresentationState state="unavailable" retry={refreshable === false ? undefined : () => { void refresh(); }} />;
  const { pathname } = location;
  const campaignScope = canRecordPresentationExposure(diagnostics, visitorId, pathname)
    && isCampaignVisit(pathname, diagnostics.resolvedVariant, visitorId)
    ? presentationExposureKey(diagnostics, visitorId, pathname) : undefined;
  const pageKey = campaignScope ?? JSON.stringify([pathname, diagnostics.resolvedVariant, diagnostics.resolvedRevision, diagnostics.locale]);
  return <ReadyPresentation key={pageKey} {...resolved} authHref={publicHref('/auth/login', base)} siteLinks={siteLinks} resolvedPricing={resolvedPricing} catalog={config.pricing} base={base} design={design} diagnostics={diagnostics} canonicalBaseUrl={canonicalBaseUrl} campaignScope={campaignScope} />;
}

function ReadyPresentation({ design, diagnostics: d, canonicalBaseUrl, campaignScope, ...props }: NightPageProps & { design: PageDesign; diagnostics: PresentationDiagnostics; canonicalBaseUrl?: string; campaignScope?: string }) {
  const root = useRef<HTMLDivElement>(null);
  const [pixels, setPixels] = useState<'loading' | 'ready' | 'unavailable'>('loading');
  const failed = useRef(false);
  const [exposureCheck, setExposureCheck] = useState<PresentationExposureCheck>();
  const { visitorId } = useLandingVariant();
  const { pathname, hash } = useLocation();
  // Cross-page fragments arrive before the asynchronous presentation mounts.
  useEffect(() => {
    if (hash.length > 1) document.getElementById(hash.slice(1))?.scrollIntoView();
  }, [hash]);
  usePresentationExposure(d, visitorId, pixels === 'ready', pathname, campaignScope ? setExposureCheck : undefined);
  const exposureChecked = exposureCheck !== undefined && exposureCheck.scopeKey === campaignScope;
  const exposureVerified = exposureChecked && exposureCheck.verified;
  // Only a known block ID can enter analytics. Never collect an arbitrary hash.
  const [entryBlock] = useState(() => props.presentation.page.blocks.find(block => block.id === hash.slice(1))?.id ?? '');
  const campaignView = useMemo(() => {
    if (!campaignScope) return undefined;
    return {
      scopeKey: campaignScope,
      ready: pixels === 'ready' && exposureChecked,
      data: exposureVerified ? { presentation_ready: true, ...(entryBlock ? { entry_block: entryBlock } : {}), route: d.resolvedRoute, revision: d.resolvedRevision, weight_fingerprint: d.weightFingerprint } : {},
    };
  }, [entryBlock, d.resolvedRoute, d.resolvedRevision, d.weightFingerprint, exposureChecked, exposureVerified, pixels, campaignScope]);
  const { trackCTAClick } = useMetrics(campaignView);
  const page = props.presentation.page;
  useEffect(() => {
    const element = document.documentElement;
    const authority = canonicalBaseUrl ?? document.querySelector<HTMLMetaElement>('meta[name="presentation-canonical-base"]')?.content;
    const canonical = canonicalPresentationHref(authority, d.resolvedRoute);
    if (!canonical) document.querySelector('link[rel="canonical"]')?.remove();
    updateMetaTags({ title: page.title, description: page.description, canonical, noindex: d.noindex || Boolean(d.requestedVariant), ogImage: socialImageUrl(authority), twitterCard: 'summary_large_image' });
    let ogUrl = document.querySelector<HTMLMetaElement>('meta[property="og:url"]');
    if (canonical) {
      if (!ogUrl) { ogUrl = document.createElement('meta'); ogUrl.setAttribute('property', 'og:url'); document.head.append(ogUrl); }
      ogUrl.content = canonical;
    } else ogUrl?.remove();
    updateThemeColor(page.theme.background);
    element.lang = page.locale;
    Object.assign(element.dataset, {
      presentationRevision: d.resolvedRevision, presentationMode: props.presentation.mode,
      presentationDigest: d.blockDigest, variantSlug: d.resolvedVariant,
      presentationRequestedRoute: d.requestedRoute, presentationResolvedRoute: d.resolvedRoute,
      presentationRequestedVariant: d.requestedVariant, presentationLocale: d.locale,
      experienceState: 'loading', captureReady: 'false',
    });
    let live = true;
    let timeout: ReturnType<typeof setTimeout> | undefined;
    const cleanups: (() => void)[] = [];
    const fonts = document.fonts;
    // eslint-disable-next-line @typescript-eslint/no-unnecessary-condition -- Test DOMs may omit the Font Loading API.
    const fontRequests = fonts ? presentationFontRequests(root.current, design.fontFamilies) : new Map<string, { family: string; text: string }>();
    const usedFont = (face: FontFace) => [...fontRequests.values()].some(({ family }) => family === face.family.replace(/^['"]|['"]$/g, ''));
    const requiredFontFailed = () => {
      let failed = false;
      fonts.forEach(face => { if (usedFont(face) && face.status === 'error') failed = true; });
      return failed;
    };
    const unavailable = () => {
      if (!live) return;
      failed.current = true;
      element.dataset.experienceState = 'unavailable'; element.dataset.captureReady = 'false'; setPixels('unavailable');
    };
    // Keep this listener after initial readiness: later font loads can fail too.
    const fontError = () => { if (requiredFontFailed()) unavailable(); };
    // eslint-disable-next-line @typescript-eslint/no-unnecessary-condition -- Test DOMs may omit the Font Loading API.
    fonts?.addEventListener('loadingerror', fontError);
    const images = [...(root.current?.querySelectorAll('img') ?? [])].filter(img => img.loading !== 'lazy');
    // Readiness describes actual pixels/fonts, not merely an accepted response.
    const ready = async () => {
      try {
        // eslint-disable-next-line @typescript-eslint/no-unnecessary-condition -- Test DOMs may omit the Font Loading API.
        const fontReady = fonts ? Promise.all([...fontRequests].map(async ([request, { text }]) => {
          const faces = await fonts.load(request, text);
          if (!faces.length || faces.some(face => face.status !== 'loaded')) throw new Error('Presentation font failed');
        })) : undefined;
        // eslint-disable-next-line @typescript-eslint/no-unnecessary-condition -- Test DOMs may omit the Font Loading API.
        if (fonts && !fontRequests.size) throw new Error('Presentation typography unavailable');
        const imageReady = Promise.all(images.map(img => {
          if (img.complete && img.naturalWidth > 0) return Promise.resolve();
          if (typeof img.decode === 'function') return img.decode();
          return new Promise<void>((resolve, reject) => {
            const loaded = () => { resolve(); }; const error = () => { reject(new Error('Presentation image failed')); };
            img.addEventListener('load', loaded); img.addEventListener('error', error);
            cleanups.push(() => { img.removeEventListener('load', loaded); img.removeEventListener('error', error); });
          });
        }));
        await Promise.race([
          Promise.all([fontReady, imageReady]),
          new Promise<never>((_, reject) => { timeout = setTimeout(() => { reject(new Error('Presentation readiness timed out')); }, PRESENTATION_READY_TIMEOUT_MS); }),
        ]);
        // FontFaceSet.ready fulfills even when individual faces failed to load.
        // eslint-disable-next-line @typescript-eslint/no-unnecessary-condition -- Test DOMs may omit the Font Loading API.
        if (fonts && requiredFontFailed()) throw new Error('Presentation font failed');
        if (live && !failed.current) { element.dataset.experienceState = 'ready'; element.dataset.captureReady = 'true'; performance.mark('app-interactive'); setPixels('ready'); }
      } catch { unavailable(); }
      finally { clearTimeout(timeout); cleanups.forEach(cleanup => { cleanup(); }); }
    };
    void ready();
    return () => {
      live = false;
      // eslint-disable-next-line @typescript-eslint/no-unnecessary-condition -- Test DOMs may omit the Font Loading API.
      fonts?.removeEventListener('loadingerror', fontError);
      clearTimeout(timeout); cleanups.forEach(cleanup => { cleanup(); });
      updateMetaTags({ noindex: true });
      document.querySelector('link[rel="canonical"]')?.remove();
      document.querySelector('meta[property="og:url"]')?.remove();
      for (const key of ['presentationRevision', 'presentationMode', 'presentationDigest', 'variantSlug', 'presentationRequestedRoute', 'presentationResolvedRoute', 'presentationRequestedVariant', 'presentationLocale', 'experienceState', 'captureReady']) Reflect.deleteProperty(element.dataset, key);
    };
  }, [d, page, design, canonicalBaseUrl, props.presentation.mode]);
  const click = (event: MouseEvent<HTMLDivElement>) => {
    if (!(event.target instanceof Element)) return;
    const target = event.target.closest('a,button');
    if (target?.closest('.unavailable-action')) return;
    if (campaignScope && target?.closest('[data-block="artifact-explorer"] button[role="tab"]')) return;
    if (target) trackCTAClick(target.closest('[data-block]')?.id || 'presentation-navigation', { route: d.resolvedRoute, revision: d.resolvedRevision });
  };
  const artifactSelected = (blockId: string, artifactId: string) => {
    if (pixels !== 'ready' || failed.current || !['code', 'browser_handoff', 'tab_decision'].includes(artifactId)) return;
    trackCTAClick(blockId, { element_type: artifactId === 'code' ? 'artifact_preview' : 'sample_action', artifact_id: artifactId, route: d.resolvedRoute, revision: d.resolvedRevision });
  };
  if (pixels === 'unavailable') return <PublicPresentationState state="unavailable" />;
  return <div ref={root} onClick={click} onErrorCapture={event => { if (event.target instanceof HTMLImageElement) { failed.current = true; document.documentElement.dataset.experienceState = 'unavailable'; document.documentElement.dataset.captureReady = 'false'; setPixels('unavailable'); } }} data-testid="landing-experience-surface" data-experience-surface="public-landing" data-experience-state={pixels}
    data-presentation-revision={d.resolvedRevision} data-presentation-mode={props.presentation.mode}
    data-presentation-digest={d.blockDigest} data-variant-slug={d.resolvedVariant}
    data-presentation-route={d.resolvedRoute} data-presentation-locale={d.locale}
    data-capture-landmark={props.presentation.mode === 'app_detail' ? 'app-detail' : undefined}>
    <design.Page {...props} onArtifactSelect={campaignScope ? artifactSelected : undefined} />
  </div>;
}
