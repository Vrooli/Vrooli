import { test } from 'node:test';
import assert from 'node:assert/strict';
import { countOneFrameSubstitutions, evaluateCaptureQuality as evaluateRaw, MAX_STABLE_FRAME_GAP_MS, RECORDED_PRESENTATION_CHECKPOINTS, requiredCheckpointsForMode } from './quality.mjs';

const stable = { name: 'overview', ready: true, timedOut: false, stable: true, stableMs: 800, requiredStableMs: 800, stableFrameCount: 49, maxStableFrameGapMs: 17, maximumStableFrameGapMs: MAX_STABLE_FRAME_GAP_MS, layoutShiftObserverAvailable: true, layoutShiftScore: 0, layoutShifts: [], maximumLayoutShiftScore: 0.1, sampledEveryRenderedFrame: true, landmarkTransitions: [{ signature: 'stable', timeMs: 0 }] };
const evaluate = (options = {}) => evaluateRaw({
  ...options,
  requiredCheckpoints: options.requiredCheckpoints ?? (
    Array.isArray(options.checkpoints)
      ? [...new Set(options.checkpoints.flatMap(checkpoint =>
        checkpoint && typeof checkpoint.name === 'string' && checkpoint.name.trim()
          ? [checkpoint.name]
          : []
      ))]
      : undefined
  ),
});

test('clean fulfilled requests and settled UI checkpoints pass', () => {
  const result = evaluate({
    audit: [
      { path: '/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics', method: 'POST', result: 'fixture', status: 200 },
      { path: '/fonts/regular.woff2', method: 'GET', result: 'bundled-font', status: 200 },
      { path: '/assets/app.js', method: 'GET', result: 'bundle', status: 200 },
    ],
    requestEvents: [
      { timeMs: 0, method: 'POST', url: 'https://vega.presentation.invalid/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics' },
      { timeMs: 1, method: 'GET', url: 'https://vega.presentation.invalid/fonts/regular.woff2' },
      { timeMs: 2, method: 'GET', url: 'https://vega.presentation.invalid/assets/app.js' },
    ],
    checkpoints: [{ ...stable, requestAuditStartIndex: 0, requestAuditEndIndex: 3 }],
  });
  assert.equal(result.status, 'pass');
  assert.deepEqual(result.counts, { requests: 3, browserErrors: 0, checkpoints: 1, missingHttpStatus: 0, duplicateActivity: 0, oneFrameSubstitutions: 0, requiredRequestsMissing: 0, slowUsefulStates: 0 });
});

test('missing or misattributed browser request activity fails against the response audit', () => {
  const audit = [{ path: '/api/metrics', method: 'GET', result: 'fixture', status: 200 }];
  const checkpoints = [{ ...stable, name: 'activity' }];
  const missing = evaluate({ audit, checkpoints, requestEvents: [] });
  const mismatched = evaluate({ audit, checkpoints, requestEvents: [
    { timeMs: 0, method: 'GET', url: 'https://vega.presentation.invalid/api/other' },
  ] });

  assert.ok(missing.failures.some(failure => failure.kind === 'request_activity_incomplete'));
  assert.ok(mismatched.failures.some(failure => failure.kind === 'request_activity_mismatch'));
});

test('recorded presentation cannot pass when a required journey checkpoint is missing', () => {
  const result = evaluate({
    requiredCheckpoints: RECORDED_PRESENTATION_CHECKPOINTS,
    checkpoints: [stable],
  });
  assert.equal(result.status, 'fail');
  assert.deepEqual(
    result.failures.filter(item => item.kind === 'required_checkpoint_missing').map(item => item.message),
    RECORDED_PRESENTATION_CHECKPOINTS.slice(1).map(name => `Required UI checkpoint ${name} was not retained`),
  );
});

test('capture mode defines its exact checkpoint contract and rejects unknown modes', () => {
  assert.deepEqual(requiredCheckpointsForMode('preview'), ['overview']);
  assert.deepEqual(requiredCheckpointsForMode('record'), RECORDED_PRESENTATION_CHECKPOINTS);
  assert.throws(() => requiredCheckpointsForMode('partial'), /Unsupported presentation capture mode/);
});

test('required journey checkpoints must be recorded in task order', () => {
  const result = evaluate({
    requiredCheckpoints: ['overview', 'diagnosis'],
    checkpoints: [{ ...stable, name: 'diagnosis' }, { ...stable, name: 'overview' }],
  });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(item => item.kind === 'checkpoint_order'));
});

test('quality review fails when the caller omits the required journey contract', () => {
  const result = evaluateRaw({ checkpoints: [stable] });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(item => item.kind === 'required_checkpoint_contract_missing'));
});

test('checkpoint contracts reject duplicate, unexpected, or invalid names', () => {
  const duplicate = evaluate({ requiredCheckpoints: ['overview'], checkpoints: [stable, stable] });
  assert.ok(duplicate.failures.some(item => item.kind === 'duplicate_checkpoint'));

  const unexpected = evaluate({ requiredCheckpoints: ['overview'], checkpoints: [stable, { ...stable, name: 'unreviewed-route' }] });
  assert.ok(unexpected.failures.some(item => item.kind === 'unexpected_checkpoint'));

  const invalidContract = evaluate({ requiredCheckpoints: ['overview', 'overview'], checkpoints: [stable] });
  assert.ok(invalidContract.failures.some(item => item.kind === 'invalid_required_checkpoints'));
});

test('a ready but slow useful state fails its declared wait budget', () => {
  const result = evaluate({ checkpoints: [{
    ...stable, name: 'overview', requireWaitTiming: true, waitTriggerObserved: true, waitMs: 6200, waitBudgetMs: 5000,
  }] });
  assert.equal(result.status, 'fail');
  assert.equal(result.failures[0].kind, 'slow_useful_state');
  assert.equal(result.counts.slowUsefulStates, 1);
});

test('a required wait measurement cannot be omitted', () => {
  const result = evaluate({ checkpoints: [{ ...stable, name: 'overview', requireWaitTiming: true }] });
  assert.equal(result.status, 'fail');
  assert.equal(result.failures[0].kind, 'wait_timing_missing');
});

test('an action-triggered useful state inside its wait budget remains eligible', () => {
  const result = evaluate({ checkpoints: [{
    ...stable, name: '02-cpu-chart', requireWaitTiming: true,
    waitTriggerObserved: true, waitMs: 420, waitBudgetMs: 5000,
  }] });
  assert.equal(result.status, 'pass');
});

test('a wait measured only after scripted action delays cannot pass', () => {
  const result = evaluate({ checkpoints: [{
    ...stable, name: 'overview', requireWaitTiming: true,
    waitTriggerObserved: false, waitMs: 20, waitBudgetMs: 5000,
  }] });
  assert.equal(result.status, 'fail');
  assert.equal(result.failures[0].kind, 'wait_timing_missing');
  assert.match(result.failures[0].message, /action-triggered/);
});

test('required task requests must be fulfilled inside that checkpoint audit range', () => {
  const currentPath = '/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics';
  const cpuDetailed = '/vrooli.system_monitor.v1.metrics.MetricsService/GetDetailedMetrics';
  const timeline = '/vrooli.system_monitor.v1.metrics.MetricsService/GetMetricsTimeline';
  const audit = [
    { path: currentPath, method: 'POST', result: 'fixture', status: 200 },
    { path: cpuDetailed, method: 'POST', result: 'fixture', status: 200 },
    { path: timeline, method: 'POST', result: 'fixture', status: 503 },
    { path: '/vrooli.system_monitor.v1.metrics.MetricsService/GetProcessMonitor', method: 'POST', result: 'fixture', status: 200 },
  ];
  const result = evaluate({ audit, checkpoints: [
    { ...stable, name: 'overview', requestAuditStartIndex: 0, requestAuditEndIndex: 1 },
    { ...stable, name: '01-dashboard-to-cpu', requestAuditStartIndex: 1, requestAuditEndIndex: 4 },
  ] });
  assert.equal(result.status, 'fail');
  assert.deepEqual(result.failures.filter(failure => failure.kind === 'required_request_missing').map(failure => failure.message), [
    `01-dashboard-to-cpu did not fulfill POST ${timeline} during its task`,
  ]);
  assert.equal(result.counts.requiredRequestsMissing, 1);
});

test('CPU diagnosis fails when the process snapshot request is missing or unsuccessful', () => {
  const detail = '/vrooli.system_monitor.v1.metrics.MetricsService/GetDetailedMetrics';
  const timeline = '/vrooli.system_monitor.v1.metrics.MetricsService/GetMetricsTimeline';
  const process = '/vrooli.system_monitor.v1.metrics.MetricsService/GetProcessMonitor';
  const result = evaluate({ audit: [
    { path: detail, method: 'POST', result: 'fixture', status: 200 },
    { path: timeline, method: 'POST', result: 'fixture', status: 200 },
    { path: process, method: 'POST', result: 'fixture', status: 503 },
  ], checkpoints: [
    { ...stable, name: '01-dashboard-to-cpu', requestAuditStartIndex: 0, requestAuditEndIndex: 3 },
  ] });
  assert.equal(result.status, 'fail');
  assert.deepEqual(result.failures.filter(item => item.kind === 'required_request_missing').map(item => item.message), [
    `01-dashboard-to-cpu did not fulfill POST ${process} during its task`,
  ]);
});

test('GPU diagnosis cannot reuse successful requests from the CPU task range', () => {
  const detail = '/vrooli.system_monitor.v1.metrics.MetricsService/GetDetailedMetrics';
  const process = '/vrooli.system_monitor.v1.metrics.MetricsService/GetProcessMonitor';
  const timeline = '/vrooli.system_monitor.v1.metrics.MetricsService/GetMetricsTimeline';
  const audit = [detail, process, timeline].map(path => ({ path, method: 'POST', result: 'fixture', status: 200 }));
  const requestEvents = audit.map((request, timeMs) => ({
    timeMs: timeMs * 10_000,
    method: request.method,
    url: `https://vega.presentation.invalid${request.path}`,
  }));
  const result = evaluate({
    audit,
    requestEvents,
    requiredCheckpoints: ['01-dashboard-to-cpu', '04-gpu'],
    checkpoints: [
      { ...stable, name: '01-dashboard-to-cpu', requestAuditStartIndex: 0, requestAuditEndIndex: 3 },
      { ...stable, name: '04-gpu', requestAuditStartIndex: 0, requestAuditEndIndex: 3 },
    ],
  });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(item => item.kind === 'overlapping_request_range'));
});

test('task request evidence cannot claim an audit slice beyond the retained log', () => {
  const path = '/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics';
  const result = evaluate({
    audit: [{ path, method: 'POST', result: 'fixture', status: 200 }],
    checkpoints: [{ ...stable, requestAuditStartIndex: 0, requestAuditEndIndex: 2 }],
  });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(item => item.kind === 'request_evidence_missing'));
});

test('a one-frame landmark substitution fails even after the UI settles', () => {
  const result = evaluate({ checkpoints: [
    { ...stable, name: 'machine identity', stableMs: 800, flickerDetected: true, flickerCount: 1 },
  ] });
  assert.equal(result.status, 'fail');
  assert.deepEqual(result.failures.map(failure => failure.kind), ['one_frame_substitution']);
  assert.equal(result.counts.oneFrameSubstitutions, 1);
});

test('a stable flag cannot override a measured duration below the required interval', () => {
  const result = evaluate({ checkpoints: [{
    ...stable, stable: true, stableMs: 799, requiredStableMs: 800,
  }] });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(item => item.kind === 'visual_instability'));
});

test('missing or invalid stable-duration evidence fails closed', () => {
  for (const checkpoint of [
    { ...stable, stableMs: undefined },
    { ...stable, stableMs: NaN },
    { ...stable, requiredStableMs: 0 },
  ]) {
    const result = evaluate({ checkpoints: [checkpoint] });
    assert.equal(result.status, 'fail');
    assert.ok(result.failures.some(item => item.kind === 'stable_duration_missing'));
  }
});

test('a claimed stable duration cannot pass with sparse or stalled animation frames', () => {
  const oneMissingFrame = evaluate({ checkpoints: [{
    ...stable, stableFrameCount: 8, maxStableFrameGapMs: MAX_STABLE_FRAME_GAP_MS,
  }] });
  assert.ok(oneMissingFrame.failures.some(item => item.kind === 'sparse_stable_frame_samples'));

  const sparse = evaluate({ checkpoints: [{
    ...stable, stableFrameCount: 1, maxStableFrameGapMs: 800,
  }] });
  assert.equal(sparse.status, 'fail');
  assert.ok(sparse.failures.some(item => item.kind === 'sparse_stable_frame_samples'));
  assert.ok(sparse.failures.some(item => item.kind === 'stable_frame_gap'));

  const stalled = evaluate({ checkpoints: [{
    ...stable, maxStableFrameGapMs: MAX_STABLE_FRAME_GAP_MS + 1,
  }] });
  assert.ok(stalled.failures.some(item => item.kind === 'stable_frame_gap'));

  const missing = evaluate({ checkpoints: [{
    ...stable, stableFrameCount: undefined, maxStableFrameGapMs: undefined,
  }] });
  assert.ok(missing.failures.some(item => item.kind === 'stable_frame_evidence_missing'));
});

test('a positive flicker count cannot be hidden by an inconsistent false flag', () => {
  const result = evaluate({ checkpoints: [
    { ...stable, name: 'machine identity', stableMs: 800, flickerDetected: false, flickerCount: 2 },
  ] });
  assert.equal(result.status, 'fail');
  assert.equal(result.failures[0].kind, 'one_frame_substitution');
  assert.equal(result.counts.oneFrameSubstitutions, 1);
});

test('chart landmark A-to-B-to-A reversals are detected from rendered geometry samples', () => {
  const landmarkTransitions = [
    { signature: 'chart-path-a', timeMs: 10 },
    { signature: 'chart-path-b', timeMs: 50 },
    { signature: 'chart-path-a', timeMs: 90 },
  ];
  assert.equal(countOneFrameSubstitutions(landmarkTransitions, 100), 1);
  assert.equal(countOneFrameSubstitutions([
    { signature: 'chart-path-a', timeMs: -100 },
    { signature: 'chart-path-b', timeMs: 0 },
    { signature: 'chart-path-a', timeMs: 99 },
  ], 100), 0, 'the full reversal span must fit inside the window');
  assert.equal(countOneFrameSubstitutions([
    { signature: 'chart-path-a', timeMs: 100 },
    { signature: 'chart-path-b', timeMs: 50 },
    { signature: 'chart-path-a', timeMs: 60 },
  ], 100), 0, 'out-of-order timestamps are not a valid rapid reversal');
  assert.equal(countOneFrameSubstitutions([
    { timeMs: 10 }, { timeMs: 20 }, { timeMs: 30 },
  ], 100), 0, 'missing signatures are not a valid rapid reversal');
  assert.equal(countOneFrameSubstitutions([
    { signature: 'same', timeMs: 10 },
    { signature: 'same', timeMs: 20 },
    { signature: 'same', timeMs: 30 },
  ], 100), 0, 'an unchanged landmark is not a reversal');
  const result = evaluate({ checkpoints: [{
    ...stable, name: 'chart', landmarkTransitions, flickerDetected: false, flickerCount: 0,
  }] });
  assert.equal(result.status, 'fail');
  assert.equal(result.failures[0].kind, 'one_frame_substitution');
});

test('invalid flicker thresholds fail and cannot disable reversal detection', () => {
  const result = evaluate({ checkpoints: [{
    ...stable,
    name: 'chart',
    flickerWindowMs: NaN,
    flickerDetected: false,
    flickerCount: 0,
    landmarkTransitions: [
      { signature: 'a', timeMs: 10 },
      { signature: 'b', timeMs: 50 },
      { signature: 'a', timeMs: 90 },
    ],
  }] });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(item => item.kind === 'invalid_flicker_window'));
  assert.ok(result.failures.some(item => item.kind === 'one_frame_substitution'));
});

test('missing, malformed, or unordered frame samples fail closed', () => {
  const missing = evaluate({ checkpoints: [{ ...stable, landmarkTransitions: undefined }] });
  assert.ok(missing.failures.some(item => item.kind === 'landmark_evidence_missing'));

  const malformed = evaluate({ checkpoints: [{
    ...stable, landmarkTransitions: [{ signature: 'ok', timeMs: 0 }, { signature: '', timeMs: NaN }],
  }] });
  assert.ok(malformed.failures.some(item => item.kind === 'invalid_landmark_sample'));

  const unordered = evaluate({ checkpoints: [{
    ...stable, landmarkTransitions: [
      { signature: 'a', timeMs: 100 },
      { signature: 'b', timeMs: 50 },
      { signature: 'a', timeMs: 60 },
    ],
  }] });
  assert.ok(unordered.failures.some(item => item.kind === 'unordered_landmark_samples'));
});

test('one-way layout shifts fail even when the final frame remains stable', () => {
  const result = evaluate({ checkpoints: [{ ...stable, layoutShiftScore: 0.14, layoutShifts: [{ timeMs: 12, value: 0.14 }] }] });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(item => item.kind === 'layout_shift_budget_exceeded'));
});

test('layout shift evidence must be available and finite', () => {
  for (const patch of [
    { layoutShiftObserverAvailable: false },
    { layoutShiftScore: undefined },
    { layoutShiftScore: NaN },
    { maximumLayoutShiftScore: undefined },
  ]) {
    const result = evaluate({ checkpoints: [{ ...stable, ...patch }] });
    assert.ok(result.failures.some(item => item.kind === 'layout_shift_evidence_missing'));
  }
});

test('null landmark samples produce a failed verdict without crashing timestamp checks', () => {
  const result = evaluate({ checkpoints: [{
    ...stable,
    landmarkTransitions: [null, { signature: 'rendered', timeMs: 20 }],
  }] });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(item => item.kind === 'invalid_landmark_sample'));
});

test('rapid duplicate API activity fails while normal polling remains clear', () => {
  const endpoint = 'https://vega.presentation.invalid/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics';
  const duplicate = evaluate({ checkpoints: [{ ...stable, name: 'activity' }], requestEvents: [
    { timeMs: 100, method: 'POST', url: endpoint },
    { timeMs: 160, method: 'POST', url: endpoint },
  ] });
  assert.equal(duplicate.status, 'fail');
  assert.equal(duplicate.failures.find(item => item.kind === 'duplicate_activity')?.kind, 'duplicate_activity');

  const polling = evaluate({ checkpoints: [{ ...stable, name: 'activity' }], requestEvents: [
    { timeMs: 100, method: 'POST', url: endpoint },
    { timeMs: 5100, method: 'POST', url: endpoint },
  ], audit: [
    { path: '/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics', method: 'POST', result: 'fixture', status: 200 },
    { path: '/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics', method: 'POST', result: 'fixture', status: 200 },
  ] });
  assert.equal(polling.status, 'pass');
  assert.equal(polling.counts.duplicateActivity, 0);
});

test('invalid duplicate thresholds fail and cannot disable duplicate detection', () => {
  const endpoint = 'https://vega.presentation.invalid/api/metrics';
  const result = evaluate({
    duplicateWindowMs: NaN,
    checkpoints: [{ ...stable, name: 'activity' }],
    requestEvents: [
      { timeMs: 100, method: 'GET', url: endpoint },
      { timeMs: 160, method: 'GET', url: endpoint },
    ],
  });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(item => item.kind === 'invalid_duplicate_window'));
  assert.ok(result.failures.some(item => item.kind === 'duplicate_activity'));
});

test('request activity with negative or reordered capture times fails closed', () => {
  const endpoint = 'https://vega.presentation.invalid/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics';
  const negative = evaluate({ checkpoints: [{ ...stable, name: 'activity' }], requestEvents: [
    { timeMs: -1, method: 'POST', url: endpoint },
  ] });
  assert.equal(negative.status, 'fail');
  assert.ok(negative.failures.some(item => item.kind === 'invalid_request_event'));

  const reordered = evaluate({ checkpoints: [{ ...stable, name: 'activity' }], requestEvents: [
    { timeMs: 200, method: 'POST', url: endpoint },
    { timeMs: 100, method: 'POST', url: endpoint },
  ] });
  assert.equal(reordered.status, 'fail');
  assert.ok(reordered.failures.some(item => item.kind === 'unordered_request_events'));
});

test('unfixture requests, denied origins, and failed HTTP responses fail', () => {
  const result = evaluate({ audit: [
    { path: '/api/v1/missing', method: 'GET', result: 'denied-unfixture', status: 501 },
    { url: 'https://unexpected.invalid/image.png', result: 'denied-origin', error: 'blocked by harness' },
    { path: '/broken.js', result: 'bundle', status: 404 },
    { path: '/redirected-procedure', result: 'fixture', status: 302 },
  ] });
  assert.equal(result.status, 'fail');
  assert.equal(result.failures.filter(item => item.kind === 'request').length, 2);
  assert.equal(result.failures.filter(item => item.kind === 'http_status').length, 3);
  assert.equal(result.failures.filter(item => item.kind === 'request_error').length, 1);
});

test('accepted-looking requests fail without an observed valid HTTP response', () => {
  const requests = [
    { path: '/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics', method: 'POST', result: 'fixture' },
    { path: '/assets/app.js', method: 'GET', result: 'bundle', status: '200' },
    { path: '/assets/chunk.js', method: 'GET', result: 'bundle', status: 200.5 },
  ];
  const result = evaluate({ audit: requests, requestEvents: requests.map((request, timeMs) => ({
    timeMs, method: request.method, url: `https://vega.presentation.invalid${request.path}`,
  })) });
  assert.equal(result.status, 'fail');
  assert.deepEqual(result.failures.map(item => item.kind), ['checkpoint_evidence_missing', 'required_checkpoint_contract_missing', 'missing_http_status', 'invalid_http_status', 'invalid_http_status']);
  assert.equal(result.counts.missingHttpStatus, 1);
});

test('HTTP 200 application errors fail and cannot satisfy a required journey request', () => {
  const required = '/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics';
  const result = evaluate({
    audit: [{ path: required, method: 'POST', result: 'fixture', status: 200, applicationError: 'unavailable' }],
    requestEvents: [{ timeMs: 1, method: 'POST', url: `https://vega.presentation.invalid${required}` }],
    checkpoints: [{ ...stable, name: 'overview', requestAuditStartIndex: 0, requestAuditEndIndex: 1 }],
    requiredCheckpoints: ['overview'],
  });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(item => item.kind === 'application_error'));
  assert.ok(result.failures.some(item => item.kind === 'required_request_missing'));
});

test('browser exceptions, missing readiness, timeout, and flicker fail independently', () => {
  const result = evaluate({
    errors: ['Uncaught TypeError: render failed'],
    checkpoints: [
      { ...stable, name: 'detail route', ready: false, timedOut: true, stable: false },
    ],
  });
  assert.deepEqual(result.failures.map(item => item.kind), ['browser_error', 'not_ready', 'wait_timeout', 'visual_instability']);
});

test('truthy strings and missing wait flags cannot impersonate captured booleans', () => {
  const truthyReady = evaluate({ checkpoints: [{ ...stable, ready: 'false' }] });
  assert.equal(truthyReady.status, 'fail');
  assert.ok(truthyReady.failures.some(item => item.kind === 'not_ready'));

  const missingTimeout = evaluate({ checkpoints: [{ ...stable, timedOut: undefined }] });
  assert.equal(missingTimeout.status, 'fail');
  assert.ok(missingTimeout.failures.some(item => item.kind === 'wait_state_missing'));

  const stringTimeout = evaluate({ checkpoints: [{ ...stable, timedOut: 'false' }] });
  assert.equal(stringTimeout.status, 'fail');
  assert.ok(stringTimeout.failures.some(item => item.kind === 'wait_state_missing'));
});

test('missing checkpoints and unusable request activity cannot pass quality review', () => {
  const empty = evaluate();
  assert.equal(empty.status, 'fail');
  assert.deepEqual(empty.failures.map(item => item.kind), ['checkpoint_evidence_missing', 'required_checkpoint_contract_missing']);

  const malformed = evaluate({
    checkpoints: [stable],
    requestEvents: [{ method: 'POST', url: 'https://vega.presentation.invalid/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics' }],
  });
  assert.equal(malformed.status, 'fail');
  assert.ok(malformed.failures.some(failure => failure.kind === 'invalid_request_event'));
});

test('malformed observer collections and null events fail closed without crashing', () => {
  const malformedCollections = evaluate({ audit: null, errors: {}, checkpoints: [stable], requestEvents: null });
  assert.equal(malformedCollections.status, 'fail');
  assert.deepEqual(malformedCollections.failures.map(item => item.kind), [
    'invalid_request_audit', 'invalid_browser_errors', 'invalid_request_events', 'request_evidence_missing',
  ]);

  const malformedEntries = evaluate({
    audit: [null],
    errors: ['page exception'],
    checkpoints: [null],
    requiredCheckpoints: ['overview'],
    requestEvents: [null, { timeMs: 1, method: 'POST', url: 'not a URL' }],
  });
  assert.equal(malformedEntries.status, 'fail');
  assert.deepEqual(malformedEntries.failures.map(item => item.kind), [
    'request_activity_incomplete', 'required_checkpoint_missing', 'invalid_request_event', 'invalid_request_event', 'invalid_audit_event', 'browser_error', 'invalid_checkpoint',
  ]);
});
