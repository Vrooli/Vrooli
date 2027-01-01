import { useEffect, useRef } from 'react';
import { PresentationAssignmentSource } from '@vrooli/proto-types/landing-page-business-suite/v1/config_pb';
import type { PresentationDiagnostics } from '@vrooli/proto-types/landing-page-business-suite/v1/shared/product_presentation_pb';
import { recordPresentationExposure } from '../../../shared/api/landing';
import { isValidVisitorId, metricsAllowed } from '../../../shared/lib/visitorIdentity';

export type PresentationExposureCheck = { scopeKey: string; verified: boolean };

export function presentationExposureKey(d: PresentationDiagnostics, visitorId: string, pathname: string): string {
  return JSON.stringify([pathname, d.resolvedRevision, d.resolvedVariant, d.weightFingerprint, visitorId, d.locale, d.blockDigest]);
}

export function canRecordPresentationExposure(d: PresentationDiagnostics, visitorId: string | undefined, pathname: string): visitorId is string {
  return metricsAllowed() && isValidVisitorId(visitorId) && !d.preview && !d.requestedVariant && d.assignmentSource === 'weighted_visitor' &&
    pathname === d.resolvedRoute && (pathname === '/' || /^\/apps\/[a-z0-9][a-z0-9-]*$/.test(pathname)) &&
    Boolean(d.resolvedVariant && d.resolvedRevision && d.locale && d.blockDigest && d.weightFingerprint);
}

/** Public route effect only: the renderer and authorized previews stay pure. */
export function usePresentationExposure(d: PresentationDiagnostics, visitorId: string | undefined, ready: boolean, pathname: string, onChecked?: (check: PresentationExposureCheck) => void) {
  const exposureWrite = useRef<{ scopeKey: string; result?: Promise<boolean> }>();
  useEffect(() => {
    if (!canRecordPresentationExposure(d, visitorId, pathname)) {
      exposureWrite.current = undefined;
      return;
    }
    const scopeKey = presentationExposureKey(d, visitorId, pathname);
    if (exposureWrite.current?.scopeKey !== scopeKey) exposureWrite.current = { scopeKey };
    if (!ready) return;
    const current = exposureWrite.current;
    const proof = {
      visitorId, variantSlug: d.resolvedVariant, revision: d.resolvedRevision, route: d.resolvedRoute,
      locale: d.locale, blockDigest: d.blockDigest, weightFingerprint: d.weightFingerprint,
      source: PresentationAssignmentSource.WEIGHTED_VISITOR,
    };
    let active = true;
    let subscribed = false;
    const record = () => {
      if (document.visibilityState !== 'visible' || subscribed) return;
      subscribed = true;
      // Owner revalidates and deduplicates. Metrics failure never hides the page.
      current.result ??= recordPresentationExposure(proof).then(() => true, () => false);
      void current.result.then(verified => {
        if (active && exposureWrite.current === current) onChecked?.({ scopeKey, verified });
      });
    };
    record();
    document.addEventListener('visibilitychange', record);
    return () => {
      active = false;
      document.removeEventListener('visibilitychange', record);
    };
  }, [d, visitorId, ready, pathname, onChecked]);
}
