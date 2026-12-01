import { isValidatedLoadDataset, isValidatedReleaseManifest } from './manifest.mjs';

export function quantile(values, q) {
  if (!values.length) return null;
  const ordered = [...values].sort((a, b) => a - b);
  const at = (ordered.length - 1) * q;
  const low = Math.floor(at);
  const high = Math.ceil(at);
  if (low === high) return ordered[low];
  return Number((ordered[low] + (ordered[high] - ordered[low]) * (at - low)).toFixed(3));
}

export function summarizeFrames(intervals) {
  if (!Array.isArray(intervals) || intervals.some((n) => !Number.isFinite(n) || n <= 0)) {
    throw new Error('frame intervals must be finite positive numbers');
  }
  const count = intervals.length;
  return {
    sampleCount: count,
    p50Ms: quantile(intervals, 0.5),
    p95Ms: quantile(intervals, 0.95),
    p99Ms: quantile(intervals, 0.99),
    over16_7msShare: count ? intervals.filter((n) => n > 16.7).length / count : null,
    over33_3msShare: count ? intervals.filter((n) => n > 33.3).length / count : null,
    maxMs: count ? Math.max(...intervals) : null,
  };
}

export function percentileSummary(samples) {
  const usable = samples.filter((sample) => sample && Number.isFinite(sample.p95Ms));
  if (!usable.length) return { samples: 0, medianP95Ms: null, maxP95Ms: null };
  const p95s = usable.map((sample) => sample.p95Ms);
  return { samples: usable.length, medianP95Ms: quantile(p95s, 0.5), maxP95Ms: Math.max(...p95s) };
}

export function summarizeMemory(heaps) {
  if (!Array.isArray(heaps)) throw new Error('heap samples must be an array');
  const values = heaps.map((sample) => sample?.usedBytes).filter(Number.isFinite);
  if (!values.length) return { available: false, api: 'performance.memory.usedJSHeapSize', baselineBytes: null, peakBytes: null, deltaBytes: null };
  return {
    available: true,
    api: 'performance.memory.usedJSHeapSize',
    baselineBytes: values[0],
    peakBytes: Math.max(...values),
    deltaBytes: Math.max(...values) - values[0],
    scopeLimit: 'JavaScript heap only; excludes GPU, renderer native allocations, browser process, and other tabs.',
  };
}

export function hasViewportChanges(raw) {
  const initial = raw?.initial ?? {};
  const initialLayout = initial.layoutViewport ?? { width: initial.width, height: initial.height };
  return (initial.resizes ?? []).some((event) => {
    const eventLayout = event.layoutViewport ?? { width: event.width, height: event.height };
    return event.width !== initial.width || event.height !== initial.height ||
      eventLayout.width !== initialLayout.width || eventLayout.height !== initialLayout.height ||
      event.dpr !== initial.devicePixelRatio ||
      event.visualViewport?.scale !== initial.visualViewport?.scale;
  });
}

export function createRunReceipt({ runId, buildSha256, manifestValidation, loadDataset, presentation, baseline, environment, raw, taskResults = [] }) {
  if (!/^[a-f0-9]{64}$/.test(buildSha256 ?? '')) throw new Error('buildSha256 must be a full SHA-256');
  if (!isValidatedReleaseManifest(manifestValidation)) {
    throw new Error('runtime receipt requires a validated NB7 release manifest; metadata fixtures cannot be used for runtime evidence');
  }
  if (loadDataset && !isValidatedLoadDataset(loadDataset)) throw new Error('load dataset must be derived from a validated NB7 release manifest');
  if (!presentation || typeof presentation !== 'string') throw new Error('presentation is required');
  if (!raw?.intervals) throw new Error('raw browser sample is required');
  const sampleIssues = [];
  if (raw.initial.visibilityState !== 'visible') sampleIssues.push('document-not-visible-at-start');
  if ((raw.initial.visibilityChanges ?? []).some((event) => event.state !== 'visible')) sampleIssues.push('document-hidden-during-sample');
  if (hasViewportChanges(raw)) sampleIssues.push('viewport-changed-during-sample');
  if (!raw.intervals.length) sampleIssues.push('no-animation-frame-samples');
  return {
    schema: 'vrooli.book-collection-bench-receipt/v1',
    runId,
    buildSha256,
    releaseIndexSha256: manifestValidation.releaseIndex.sha256,
    coverHashes: manifestValidation.assets.map((asset) => ({ id: asset.id, sha256: asset.sha256 })),
    itemCount: loadDataset?.itemCount ?? manifestValidation.bookCount,
    realBookCount: manifestValidation.bookCount,
    candidateCoverCount: manifestValidation.count,
    uniqueCoverAssetCount: manifestValidation.assets.length,
    mechanicalLoad: loadDataset ? { schema: loadDataset.schema, itemCount: loadDataset.itemCount, operatorReviewEligible: false, intendedUse: loadDataset.intendedUse } : null,
    presentation,
    baseline: Boolean(baseline),
    environment,
    performanceSampleStatus: sampleIssues.length ? 'invalid-for-controlled-comparison' : 'valid-for-controlled-comparison',
    performanceSampleIssues: sampleIssues,
    actualSampleDurationMs: raw.actualDurationMs,
    frameIntervalsMs: summarizeFrames(raw.intervals),
    memory: summarizeMemory(raw.heaps),
    taskResults,
    visibility: raw.initial.visibilityState,
    visibilityChanges: raw.initial.visibilityChanges ?? [],
    viewportChanges: raw.initial.resizes ?? [],
  };
}
