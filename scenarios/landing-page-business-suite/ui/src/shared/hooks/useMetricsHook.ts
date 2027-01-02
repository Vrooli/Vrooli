import { useCallback, useContext, useEffect, useLayoutEffect, useRef } from 'react';
import { useLandingVariant } from '../../app/providers/useLandingVariant';
import { MetricsModeContext } from './MetricsModeContext';
import { trackMetric, type MetricEvent as APIMetricEvent } from '../api';
import { metricsAllowed } from '../lib/visitorIdentity';
import { getAttributionContext } from '../lib/attribution';

const activePageViews = new Map<string, number>();
const trackedScrollDepth = new Map<string, Set<number>>();
const activeScrollListeners = new Map<string, { count: number; handler: () => void }>();

function getPageMetricKey(variantSlug: string) {
  const path = typeof window === 'undefined' ? '/' : `${window.location.pathname}${window.location.search}`;
  return `${variantSlug}:${path}`;
}

type MetricEventPayload = APIMetricEvent & {
  event_id?: string;
};

type ArtifactPreviewQueue = {
  scopeKey: string;
  qualifiedViewWrite?: Promise<boolean>;
  pending: (() => Promise<boolean>)[];
};

/**
 * Hook to track analytics events with variant tagging
 * Implements OT-P0-019 (METRIC-TAG): All events include variant_id
 * Implements OT-P0-021 (METRIC-EVENTS): Emits page_view, scroll_depth, click, form_submit, conversion
 */
export function useMetrics(pageView?: { scopeKey: string; ready: boolean; data: Record<string, unknown> }) {
  const { variant, visitorId: assignedVisitor } = useLandingVariant();
  const metricsMode = useContext(MetricsModeContext);
  const previewMode = metricsMode === 'preview' || !metricsAllowed();
  const attributionRef = useRef<ReturnType<typeof getAttributionContext>>();
  const artifactQueue = useRef<ArtifactPreviewQueue>();
  const scopeKey = pageView?.scopeKey;
  if (!previewMode && variant?.slug) attributionRef.current = getAttributionContext(variant.slug, assignedVisitor);

  useLayoutEffect(() => {
    if (previewMode || !scopeKey) return;
    const queue: ArtifactPreviewQueue = { scopeKey, pending: [] };
    artifactQueue.current = queue;
    return () => {
      queue.pending.length = 0;
      if (artifactQueue.current === queue) artifactQueue.current = undefined;
    };
  }, [previewMode, scopeKey]);

  // Track event to API
  const trackEvent = useCallback(async (
    eventType: APIMetricEvent['event_type'],
    eventData?: Record<string, unknown>
  ) => {
    if (previewMode) {
      return false;
    }
    if (!variant?.slug) {
      console.warn('[useMetrics] No variant selected, skipping event tracking');
      return false;
    }

    const attribution = attributionRef.current ?? getAttributionContext(variant.slug, assignedVisitor);
    // Attribution supplies the session, visitor and campaign context; the
    // event's own type, data, current variant and referrer rule follow it.
    const event: MetricEventPayload = {
      ...attribution,
      event_type: eventType,
      variant_slug: variant.slug,
      event_data: eventData,
      referrer: eventType === 'page_view' ? attribution.referrer : '',
    };

    try {
      return (await trackMetric(event)).success;
    } catch (error) {
      console.error('[useMetrics] Error tracking event:', error);
      return false;
    }
  }, [assignedVisitor, previewMode, variant]);

  // Track page view on mount
  useEffect(() => {
    if (previewMode || !variant?.slug || pageView?.ready === false) {
      return;
    }
    const pageKey = scopeKey ? JSON.stringify([getPageMetricKey(variant.slug), scopeKey]) : getPageMetricKey(variant.slug);
    const currentCount = activePageViews.get(pageKey) ?? 0;
    activePageViews.set(pageKey, currentCount + 1);
    if (currentCount === 0) {
      const qualified = pageView?.data.presentation_ready === true;
      const write = trackEvent('page_view', {
        page: window.location.pathname,
        ...(qualified ? {} : { referrer: attributionRef.current?.referrer }),
        ...pageView?.data,
      });
      const queue = artifactQueue.current;
      if (queue && queue.scopeKey === scopeKey) {
        queue.qualifiedViewWrite = write.then(saved => qualified && saved);
        void queue.qualifiedViewWrite.then(verified => {
          if (artifactQueue.current !== queue) return;
          const pending = queue.pending.splice(0);
          if (verified) {
            for (const preview of pending) void preview();
          }
        });
      }
    }
    return () => {
      const nextCount = (activePageViews.get(pageKey) ?? 1) - 1;
      if (nextCount <= 0) {
        activePageViews.delete(pageKey);
      } else {
        activePageViews.set(pageKey, nextCount);
      }
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [variant?.slug, previewMode, pageView, scopeKey]);

  // Track scroll depth (bands: 25%, 50%, 75%, 100%)
  useEffect(() => {
    if (previewMode || !variant?.slug) return;

    const pageKey = getPageMetricKey(variant.slug);
    const existing = activeScrollListeners.get(pageKey);
    if (existing) {
      existing.count += 1;
      return () => {
        const current = activeScrollListeners.get(pageKey);
        if (!current) return;
        current.count -= 1;
        if (current.count <= 0) {
          window.removeEventListener('scroll', current.handler);
          activeScrollListeners.delete(pageKey);
          trackedScrollDepth.delete(pageKey);
        }
      };
    }

    const handleScroll = () => {
      const scrollPercentage = (window.scrollY + window.innerHeight) / document.documentElement.scrollHeight * 100;
      const bands = [25, 50, 75, 100];
      let trackedBands = trackedScrollDepth.get(pageKey);
      if (!trackedBands) {
        trackedBands = new Set();
        trackedScrollDepth.set(pageKey, trackedBands);
      }

      for (const band of bands) {
        if (scrollPercentage >= band && !trackedBands.has(band)) {
          trackedBands.add(band);
          void trackEvent('scroll_depth', { depth: band });
        }
      }
    };

    window.addEventListener('scroll', handleScroll, { passive: true });
    activeScrollListeners.set(pageKey, { count: 1, handler: handleScroll });
    return () => {
      const current = activeScrollListeners.get(pageKey);
      if (!current) return;
      current.count -= 1;
      if (current.count <= 0) {
        window.removeEventListener('scroll', current.handler);
        activeScrollListeners.delete(pageKey);
        trackedScrollDepth.delete(pageKey);
      }
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [variant?.slug, previewMode]);

  // Track CTA clicks
  const trackCTAClick = useCallback((elementId: string, elementData?: Record<string, unknown>) => {
    if (previewMode) return;
    const track = () => trackEvent('click', {
      element_id: elementId,
      element_type: 'cta',
      ...elementData,
    });
    if (elementData?.element_type === 'artifact_preview' || elementData?.element_type === 'sample_action') {
      // The viewer stays interactive, but a preview requires a saved,
      // qualified view for this exact render.
      const queue = artifactQueue.current;
      if (!scopeKey || queue?.scopeKey !== scopeKey) return;
      if (queue.qualifiedViewWrite) {
        void queue.qualifiedViewWrite.then(verified => {
          if (verified && artifactQueue.current === queue) return track();
        });
      } else queue.pending.push(track);
      return;
    }
    void track();
  }, [scopeKey, previewMode, trackEvent]);

  const trackDownload = useCallback((downloadData?: Record<string, unknown>) => {
    if (previewMode) return;
    void trackEvent('download', downloadData);
  }, [previewMode, trackEvent]);

  return {
    trackCTAClick,
    trackDownload,
    trackEvent, // Generic event tracker
  };
}
