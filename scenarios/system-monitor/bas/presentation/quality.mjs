const ACCEPTED_REQUEST_RESULTS = new Set(['bundled-font', 'fixture', 'bundle-route', 'bundle']);
export const MAX_STABLE_FRAME_GAP_MS = 100;
export const RECORDED_PRESENTATION_CHECKPOINTS = Object.freeze([
  'overview',
  '01-dashboard-to-cpu',
  '02-cpu-chart',
  '03-attribution',
  '04-gpu',
]);
export function requiredCheckpointsForMode(mode) {
  if (mode === 'preview') return ['overview'];
  if (mode === 'record') return RECORDED_PRESENTATION_CHECKPOINTS;
  throw new Error(`Unsupported presentation capture mode: ${mode}`);
}
const REQUIRED_REQUESTS_BY_CHECKPOINT = {
  overview: ['/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics'],
  '01-dashboard-to-cpu': [
    '/vrooli.system_monitor.v1.metrics.MetricsService/GetDetailedMetrics',
    '/vrooli.system_monitor.v1.metrics.MetricsService/GetProcessMonitor',
    '/vrooli.system_monitor.v1.metrics.MetricsService/GetMetricsTimeline',
  ],
  '04-gpu': [
    '/vrooli.system_monitor.v1.metrics.MetricsService/GetDetailedMetrics',
    '/vrooli.system_monitor.v1.metrics.MetricsService/GetMetricsTimeline',
  ],
};

/** Count rapid A→B→A landmark reversals in compact, ordered UI samples. */
export function countOneFrameSubstitutions(transitions, windowMs = 100) {
  if (!Array.isArray(transitions) || !Number.isFinite(windowMs) || windowMs < 0) return 0;
  let count = 0;
  for (let i = 2; i < transitions.length; i += 1) {
    const before = transitions[i - 2];
    const middle = transitions[i - 1];
    const after = transitions[i];
    if (!before || !middle || !after
      || typeof before.signature !== 'string'
      || typeof middle.signature !== 'string'
      || typeof after.signature !== 'string'
      || !Number.isFinite(before.timeMs)
      || !Number.isFinite(middle.timeMs)
      || !Number.isFinite(after.timeMs)) continue;
    if (before.signature !== middle.signature
      && before.signature === after.signature
      && before.timeMs <= middle.timeMs
      && middle.timeMs <= after.timeMs
      && after.timeMs - before.timeMs <= windowMs) count += 1;
  }
  return count;
}

function requestPath(value) {
  if (typeof value !== 'string') return undefined;
  try {
    const url = new URL(value);
    return `${url.pathname}${url.search}`;
  } catch {
    return undefined;
  }
}

/** Evaluate retained presentation-capture diagnostics without needing a browser. */
export function evaluateCaptureQuality({ audit = [], errors = [], checkpoints = [], requestEvents = [], requiredCheckpoints, duplicateWindowMs = 100 } = {}) {
  const failures = [];
  const validAudit = Array.isArray(audit);
  const validErrors = Array.isArray(errors);
  const validCheckpoints = Array.isArray(checkpoints);
  const validRequestEvents = Array.isArray(requestEvents);
  audit = validAudit ? audit : [];
  errors = validErrors ? errors : [];
  checkpoints = validCheckpoints ? checkpoints : [];
  requestEvents = validRequestEvents ? requestEvents : [];
  const validDuplicateWindow = Number.isFinite(duplicateWindowMs) && duplicateWindowMs > 0;
  const effectiveDuplicateWindowMs = validDuplicateWindow ? duplicateWindowMs : 100;
  if (!validDuplicateWindow) {
    failures.push({ kind: 'invalid_duplicate_window', message: 'Duplicate-request window must be a positive finite duration' });
  }

  if (!validAudit) failures.push({ kind: 'invalid_request_audit', message: 'Request audit evidence is not a list' });
  if (!validErrors) failures.push({ kind: 'invalid_browser_errors', message: 'Browser error evidence is not a list' });
  if (!validCheckpoints) failures.push({ kind: 'invalid_checkpoints', message: 'UI checkpoint evidence is not a list' });
  if (!validRequestEvents) failures.push({ kind: 'invalid_request_events', message: 'Request activity evidence is not a list' });
  if (validAudit && validRequestEvents && audit.length !== requestEvents.length) {
    failures.push({
      kind: 'request_activity_incomplete',
      message: `Request activity retained ${requestEvents.length} events for ${audit.length} observed requests`,
    });
  } else if (validAudit && validRequestEvents) {
    for (let index = 0; index < audit.length; index += 1) {
      const observed = audit[index];
      const activity = requestEvents[index];
      if (!observed || typeof observed !== 'object' || !activity || typeof activity !== 'object') continue;
      const observedPath = requestPath(observed.url) ?? observed.path;
      const activityPath = requestPath(activity.url);
      if (observed.method !== activity.method || observedPath !== activityPath) {
        failures.push({
          kind: 'request_activity_mismatch',
          index,
          message: `Request activity does not match observed request ${observed.method ?? 'GET'} ${observedPath ?? '(unknown URL)'}`,
        });
      }
    }
  }

  if (checkpoints.length === 0) {
    failures.push({ kind: 'checkpoint_evidence_missing', message: 'No UI checkpoints were retained; presentation quality cannot be established' });
  }
  if (requiredCheckpoints === undefined) {
    failures.push({
      kind: 'required_checkpoint_contract_missing',
      message: 'The capture has no declared required journey checkpoints',
    });
  } else {
    const validRequiredCheckpoints = Array.isArray(requiredCheckpoints)
      && requiredCheckpoints.length > 0
      && requiredCheckpoints.every(name => typeof name === 'string' && name.trim().length > 0)
      && new Set(requiredCheckpoints).size === requiredCheckpoints.length;
    if (!validRequiredCheckpoints) {
      failures.push({ kind: 'invalid_required_checkpoints', message: 'Required UI checkpoints must be a non-empty list of unique names' });
    } else {
      const expected = new Set(requiredCheckpoints);
      const observed = new Set();
      const observedInJourney = [];
      for (const [index, checkpoint] of checkpoints.entries()) {
        if (!checkpoint || typeof checkpoint !== 'object' || typeof checkpoint.name !== 'string' || !checkpoint.name.trim()) continue;
        if (observed.has(checkpoint.name)) {
          failures.push({ kind: 'duplicate_checkpoint', index, message: `UI checkpoint ${checkpoint.name} was retained more than once` });
        }
        observed.add(checkpoint.name);
        if (expected.has(checkpoint.name) && !observedInJourney.includes(checkpoint.name)) observedInJourney.push(checkpoint.name);
        if (!expected.has(checkpoint.name)) {
          failures.push({ kind: 'unexpected_checkpoint', index, message: `UI checkpoint ${checkpoint.name} is outside the required capture journey` });
        }
      }
      for (const name of requiredCheckpoints) {
        if (!observed.has(name)) failures.push({ kind: 'required_checkpoint_missing', message: `Required UI checkpoint ${name} was not retained` });
      }
      const journeyComplete = requiredCheckpoints.every(name => observed.has(name));
      const journeyOutOfOrder = observedInJourney.length !== requiredCheckpoints.length
        || observedInJourney.some((name, index) => name !== requiredCheckpoints[index]);
      // Presence alone can accept a reversed journey. The recorded order is
      // part of the task contract (overview → diagnosis → evidence).
      if (journeyComplete && journeyOutOfOrder) {
        failures.push({ kind: 'checkpoint_order', message: `UI checkpoints were captured out of order: ${observedInJourney.join(' → ')}` });
      }
    }
  }

  // Rapid repeated API calls usually indicate duplicate effects or handlers.
  // Polling is allowed: only same-method, same-path requests inside this short
  // burst window are considered duplicate activity.
  const lastRequestByKey = new Map();
  let previousRequestTimeMs = -Infinity;
  for (const [index, request] of requestEvents.entries()) {
    if (!request || typeof request !== 'object' || !Number.isFinite(request.timeMs) || typeof request.method !== 'string' || !request.method.trim() || typeof request.url !== 'string' || !request.url.trim()) {
      failures.push({ kind: 'invalid_request_event', index, message: 'Request activity is missing a finite timestamp, method, or URL' });
      continue;
    }
    if (request.timeMs < 0) {
      failures.push({ kind: 'invalid_request_event', index, message: 'Request activity has a negative capture-relative timestamp' });
      continue;
    }
    if (request.timeMs < previousRequestTimeMs) {
      failures.push({ kind: 'unordered_request_events', index, message: 'Request activity is not in capture-time order' });
    }
    previousRequestTimeMs = request.timeMs;
    let url;
    try { url = new URL(request.url); } catch {
      failures.push({ kind: 'invalid_request_event', index, message: 'Request activity contains an invalid URL' });
      continue;
    }
    if (!url.pathname.startsWith('/vrooli.system_monitor.') && !url.pathname.startsWith('/api/')) continue;
    const key = `${request.method ?? 'GET'} ${url.pathname}${url.search}`;
    const previous = lastRequestByKey.get(key);
    if (previous && request.timeMs - previous.timeMs >= 0 && request.timeMs - previous.timeMs < effectiveDuplicateWindowMs) {
      failures.push({ kind: 'duplicate_activity', index, message: `${key} repeated after ${request.timeMs - previous.timeMs} ms (window ${effectiveDuplicateWindowMs} ms)` });
    }
    lastRequestByKey.set(key, request);
  }

  for (const [index, request] of audit.entries()) {
    if (!request || typeof request !== 'object') {
      failures.push({ kind: 'invalid_audit_event', index, message: 'Request audit contains a malformed event' });
      continue;
    }
    if (!ACCEPTED_REQUEST_RESULTS.has(request.result)) {
      failures.push({ kind: 'request', index, message: `Request was not satisfied: ${request.method ?? 'GET'} ${request.path ?? request.url ?? '(unknown URL)'} (${request.result ?? 'missing result'})` });
    }
    if (ACCEPTED_REQUEST_RESULTS.has(request.result) && request.status === undefined) {
      failures.push({ kind: 'missing_http_status', index, message: `Request has no observed HTTP response: ${request.method ?? 'GET'} ${request.path ?? request.url ?? '(unknown URL)'}` });
    } else if (request.status !== undefined && (!Number.isInteger(request.status) || request.status < 100 || request.status > 599)) {
      failures.push({ kind: 'invalid_http_status', index, message: `Request has an invalid HTTP status (${String(request.status)}): ${request.path ?? request.url ?? '(unknown URL)'}` });
    } else if (typeof request.status === 'number' && (request.status < 200 || request.status >= 300)) {
      failures.push({ kind: 'http_status', index, message: `Request returned HTTP ${request.status}: ${request.path ?? request.url ?? '(unknown URL)'}` });
    }
    if (request.error) {
      failures.push({ kind: 'request_error', index, message: `Request failed: ${request.error}` });
    }
    if (typeof request.applicationError === 'string' && request.applicationError.trim()) {
      failures.push({ kind: 'application_error', index, message: `Request returned an application error (${request.applicationError}): ${request.path ?? request.url ?? '(unknown URL)'}` });
    }
  }

  for (const [index, error] of errors.entries()) {
    failures.push({ kind: 'browser_error', index, message: error instanceof Error ? error.message : String(error) });
  }

  let previousRequiredRangeEnd = 0;
  for (const [index, checkpoint] of checkpoints.entries()) {
    if (!checkpoint || typeof checkpoint !== 'object') {
      failures.push({ kind: 'invalid_checkpoint', index, message: 'UI checkpoint is malformed' });
      continue;
    }
    if (checkpoint.ready !== true) {
      failures.push({ kind: 'not_ready', index, message: `${checkpoint.name ?? 'UI checkpoint'} did not reach its ready condition` });
    }
    if (typeof checkpoint.timedOut !== 'boolean') {
      failures.push({ kind: 'wait_state_missing', index, message: `${checkpoint.name ?? 'UI checkpoint'} has no boolean wait-timeout result` });
    } else if (checkpoint.timedOut) {
      failures.push({ kind: 'wait_timeout', index, message: `${checkpoint.name ?? 'UI checkpoint'} timed out waiting for requests or rendering to settle` });
    }
    if (checkpoint.requireWaitTiming === true && (checkpoint.waitTriggerObserved !== true || !Number.isFinite(checkpoint.waitMs) || !Number.isFinite(checkpoint.waitBudgetMs) || checkpoint.waitMs < 0 || checkpoint.waitBudgetMs <= 0)) {
      failures.push({ kind: 'wait_timing_missing', index, message: `${checkpoint.name ?? 'UI checkpoint'} has no action-triggered useful-state wait measurement and budget` });
    } else if (Number.isFinite(checkpoint.waitMs) && Number.isFinite(checkpoint.waitBudgetMs) && checkpoint.waitMs > checkpoint.waitBudgetMs) {
      failures.push({ kind: 'slow_useful_state', index, message: `${checkpoint.name ?? 'UI checkpoint'} reached useful state in ${checkpoint.waitMs} ms, over its ${checkpoint.waitBudgetMs} ms budget` });
    }
    const validStableRequirement = Number.isFinite(checkpoint.requiredStableMs) && checkpoint.requiredStableMs > 0;
    const validStableDuration = Number.isFinite(checkpoint.stableMs) && checkpoint.stableMs >= 0;
    if (!validStableRequirement || !validStableDuration) {
      failures.push({ kind: 'stable_duration_missing', index, message: `${checkpoint.name ?? 'UI checkpoint'} has no valid measured stable duration and requirement` });
    }
    if (checkpoint.stable !== true || (validStableRequirement && validStableDuration && checkpoint.stableMs < checkpoint.requiredStableMs)) {
      failures.push({ kind: 'visual_instability', index, message: `${checkpoint.name ?? 'UI checkpoint'} did not remain visually stable for ${checkpoint.requiredStableMs ?? 'the required interval'} ms` });
    }
    const shiftScore = checkpoint.layoutShiftScore;
    const shiftBudget = checkpoint.maximumLayoutShiftScore;
    const shiftEntries = checkpoint.layoutShifts;
    const validShiftEntries = Array.isArray(shiftEntries)
      && shiftEntries.every(entry => entry && Number.isFinite(entry.timeMs) && entry.timeMs >= 0 && Number.isFinite(entry.value) && entry.value >= 0);
    const derivedShiftScore = validShiftEntries ? shiftEntries.reduce((sum, entry) => sum + entry.value, 0) : NaN;
    if (checkpoint.layoutShiftObserverAvailable !== true || !Number.isFinite(shiftScore) || shiftScore < 0
      || !Number.isFinite(shiftBudget) || shiftBudget < 0 || !validShiftEntries
      || Math.abs(derivedShiftScore - shiftScore) > 1e-9) {
      failures.push({ kind: 'layout_shift_evidence_missing', index, message: `${checkpoint.name ?? 'UI checkpoint'} has no valid browser layout-shift evidence and budget` });
    } else if (shiftScore > shiftBudget) {
      failures.push({ kind: 'layout_shift_budget_exceeded', index, message: `${checkpoint.name ?? 'UI checkpoint'} accumulated layout shift ${shiftScore} above its ${shiftBudget} budget` });
    }
    const validStableFrameCount = Number.isInteger(checkpoint.stableFrameCount) && checkpoint.stableFrameCount > 0;
    const validStableFrameGap = Number.isFinite(checkpoint.maxStableFrameGapMs) && checkpoint.maxStableFrameGapMs >= 0;
    if (!validStableFrameCount || !validStableFrameGap) {
      failures.push({ kind: 'stable_frame_evidence_missing', index, message: `${checkpoint.name ?? 'UI checkpoint'} has no measured stable-frame count and frame gap` });
    } else if (validStableRequirement) {
      // N samples contain N - 1 gaps, so the first sample is additional to
      // the intervals needed to cover the required stable duration.
      const minimumFrames = Math.ceil(checkpoint.requiredStableMs / MAX_STABLE_FRAME_GAP_MS) + 1;
      if (checkpoint.stableFrameCount < minimumFrames) {
        failures.push({ kind: 'sparse_stable_frame_samples', index, message: `${checkpoint.name ?? 'UI checkpoint'} retained ${checkpoint.stableFrameCount} stable frames; at least ${minimumFrames} are required` });
      }
      if (checkpoint.maxStableFrameGapMs > MAX_STABLE_FRAME_GAP_MS) {
        failures.push({ kind: 'stable_frame_gap', index, message: `${checkpoint.name ?? 'UI checkpoint'} had a ${checkpoint.maxStableFrameGapMs} ms stable-frame gap; maximum is ${MAX_STABLE_FRAME_GAP_MS} ms` });
      }
    }
    const transitions = checkpoint.landmarkTransitions;
    if (checkpoint.sampledEveryRenderedFrame !== true) {
      failures.push({ kind: 'visual_sampling_missing', index, message: `${checkpoint.name ?? 'UI checkpoint'} did not confirm frame-by-frame landmark sampling` });
    }
    if (!Array.isArray(transitions) || transitions.length === 0) {
      failures.push({ kind: 'landmark_evidence_missing', index, message: `${checkpoint.name ?? 'UI checkpoint'} has no rendered landmark samples` });
    } else {
      for (let sampleIndex = 0; sampleIndex < transitions.length; sampleIndex += 1) {
        const sample = transitions[sampleIndex];
        if (!sample || typeof sample.signature !== 'string' || !sample.signature || !Number.isFinite(sample.timeMs)) {
          failures.push({ kind: 'invalid_landmark_sample', index, sampleIndex, message: `${checkpoint.name ?? 'UI checkpoint'} has a malformed rendered landmark sample` });
          continue;
        }
        const previousSample = sampleIndex > 0 ? transitions[sampleIndex - 1] : undefined;
        if (previousSample && Number.isFinite(previousSample.timeMs) && sample.timeMs < previousSample.timeMs) {
          failures.push({ kind: 'unordered_landmark_samples', index, sampleIndex, message: `${checkpoint.name ?? 'UI checkpoint'} landmark samples are not in capture-time order` });
        }
      }
    }
    const flickerWindowMs = checkpoint.flickerWindowMs ?? 100;
    const validFlickerWindow = Number.isFinite(flickerWindowMs) && flickerWindowMs > 0;
    if (!validFlickerWindow) {
      failures.push({ kind: 'invalid_flicker_window', index, message: `${checkpoint.name ?? 'UI checkpoint'} has no valid positive flicker-detection window` });
    }
    const effectiveFlickerWindowMs = validFlickerWindow ? flickerWindowMs : 100;
    const observedFlickerCount = countOneFrameSubstitutions(checkpoint.landmarkTransitions, effectiveFlickerWindowMs);
    if (checkpoint.flickerDetected === true || (Number.isFinite(checkpoint.flickerCount) && checkpoint.flickerCount > 0) || observedFlickerCount > 0) {
      failures.push({ kind: 'one_frame_substitution', index, message: `${checkpoint.name ?? 'UI checkpoint'} showed a landmark change and immediate reversal within ${effectiveFlickerWindowMs} ms` });
    }

    const requiredPaths = REQUIRED_REQUESTS_BY_CHECKPOINT[checkpoint.name] ?? [];
    if (requiredPaths.length > 0) {
      const start = checkpoint.requestAuditStartIndex;
      const end = checkpoint.requestAuditEndIndex;
      if (!Number.isInteger(start) || !Number.isInteger(end) || start < 0 || end < start || end > audit.length) {
        failures.push({ kind: 'request_evidence_missing', index, message: `${checkpoint.name} has no valid request-audit range` });
        continue;
      }
      if (start < previousRequiredRangeEnd) {
        failures.push({ kind: 'overlapping_request_range', index, message: `${checkpoint.name} reuses requests from an earlier task instead of proving its own requests` });
      }
      previousRequiredRangeEnd = Math.max(previousRequiredRangeEnd, end);
      const scopedAudit = audit.slice(start, end);
      for (const path of requiredPaths) {
        const fulfilled = scopedAudit.some(request => request.path === path
          && request.method === 'POST'
          && ACCEPTED_REQUEST_RESULTS.has(request.result)
          && Number.isInteger(request.status)
          && request.status >= 200
          && request.status < 300
          && !request.error
          && !(typeof request.applicationError === 'string' && request.applicationError.trim()));
        if (!fulfilled) {
          failures.push({ kind: 'required_request_missing', index, message: `${checkpoint.name} did not fulfill POST ${path} during its task` });
        }
      }
    }
  }

  return { status: failures.length ? 'fail' : 'pass', failures, counts: { requests: audit.length, browserErrors: errors.length, checkpoints: checkpoints.length, missingHttpStatus: failures.filter(item => item.kind === 'missing_http_status').length, duplicateActivity: failures.filter(item => item.kind === 'duplicate_activity').length, oneFrameSubstitutions: failures.filter(item => item.kind === 'one_frame_substitution').length, requiredRequestsMissing: failures.filter(item => item.kind === 'required_request_missing').length, slowUsefulStates: failures.filter(item => item.kind === 'slow_useful_state').length } };
}
