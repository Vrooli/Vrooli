import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { describe, expect, it, vi } from 'vitest';
import { MetricValueSchema, MetricsResponseSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';
import type { Alert } from '../../../types';
import type { AlertFeed } from '../serverAlerts';
import { AlertPanel } from '../../../shared/components/AlertPanel';
import { OverviewAssessment } from './OverviewAssessment';
import { deriveOverviewAssessment } from './overviewAssessmentModel';

const measured = (value: number, nowMs = Date.now()) => create(MetricValueSchema, {
  state: { case: 'measured', value },
  units: 'percent',
  provenance: 'fixture/native-source',
  observedAt: timestampFromDate(new Date(nowMs - 2_000)),
  freshnessSeconds: 2,
  freshnessBudgetSeconds: 20,
});

const metrics = create(MetricsResponseSchema, { cpu: measured(24), memory: measured(53) });
const readyFeed = (nowMs = Date.now()): AlertFeed => ({ status: 'ready', evaluatedAt: new Date(nowMs - 2_000).toISOString(), evaluationIntervalSeconds: 20, ruleIssues: [] });
const activeAlert = (id = 'cpu-high', severity: Alert['severity'] = 'critical'): Alert => ({
  id, timestamp: new Date().toISOString(), severity, category: 'cpu_usage', message: 'CPU is high', resolved: false,
});
const input = (overrides: Partial<Parameters<typeof deriveOverviewAssessment>[0]> = {}) => ({
  metrics,
  alerts: [] as Alert[],
  feed: readyFeed(),
  processorActive: true,
  remoteSubject: false,
  viewPaused: false,
  ...overrides,
});

type AssessmentOverrides = Partial<Parameters<typeof deriveOverviewAssessment>[0]>;
type StartupCase = [string, AssessmentOverrides, 'loading' | 'attention' | 'unknown', string, string?];
const startupCases: StartupCase[] = [
  ['first readings with an active health check', {
    metrics: null, feed: { status: 'loading', ruleIssues: [] }, processorActive: undefined,
    processorStatusLoading: true, currentReadingsLoading: true,
  }, 'loading', 'Collecting readings'],
  ['known alerts during first-readings loading', {
    metrics: null, alerts: [activeAlert()], feed: { status: 'loading', ruleIssues: [] },
    processorActive: undefined, currentReadingsLoading: true,
  }, 'attention', 'System needs attention'],
  ...(['error', 'paused'] as const).map(status => [`${status} alert evaluation during loading`, {
    metrics: null, feed: { status, error: status === 'error' ? 'offline' : undefined, ruleIssues: [] },
    processorActive: undefined, currentReadingsLoading: true,
  }, 'unknown', 'Checks incomplete'] as StartupCase),
  ['confirmed inactive processor during loading', {
    metrics: null, feed: { status: 'loading', ruleIssues: [] }, processorActive: false, currentReadingsLoading: true,
  }, 'unknown', 'Checks incomplete', 'processor is inactive'],
  ['confirmed active processor while first readings are pending', {
    metrics: null, feed: { status: 'loading', ruleIssues: [] }, processorActive: true, currentReadingsLoading: true,
  }, 'loading', 'Collecting readings'],
  ['stale evaluation while first readings are pending', {
    metrics: null, feed: { ...readyFeed(), evaluatedAt: new Date(Date.now() - 120_000).toISOString() },
    processorActive: true, currentReadingsLoading: true,
  }, 'unknown', 'Checks incomplete', 'alert evaluation is stale'],
  ['settled but unavailable processor status', {
    metrics: null, feed: { status: 'loading', ruleIssues: [] }, processorActive: undefined,
    processorStatusLoading: false, currentReadingsLoading: true,
  }, 'unknown', 'Checks incomplete', 'processor status is unavailable'],
  ['alert evaluation loading after current readings arrive', {
    feed: { status: 'loading', ruleIssues: [] }, processorActive: true, currentReadingsLoading: true,
  }, 'loading', 'Checking alerts'],
  ['current metrics pending after alert evaluation settles', {
    metrics: null, currentReadingsLoading: true,
  }, 'loading', 'Collecting readings'],
];

describe('deriveOverviewAssessment', () => {
  it.each(startupCases)('classifies startup correctly: %s', (_name, overrides, state, title, detail) => {
    const result = deriveOverviewAssessment(input(overrides));
    expect(result.state).toBe(state);
    expect(result.title).toBe(title);
    if (detail) expect(result.detail).toContain(detail);
  });

  it('returns clear exactly when every local health-evidence gate is current and satisfied', () => {
    const flags = [false, true] as const;
    const alert = activeAlert();

    for (const cpuMeasured of flags)
      for (const memoryMeasured of flags)
        for (const processorActive of flags)
          for (const processorStatusFresh of flags)
            for (const evaluatorReady of flags)
              for (const evaluationFresh of flags)
                for (const rulesComplete of flags)
                  for (const noActiveAlert of flags)
                    for (const localSubject of flags)
                      for (const viewLive of flags) {
                        const result = deriveOverviewAssessment(input({
                          metrics: create(MetricsResponseSchema, {
                            cpu: cpuMeasured ? measured(24) : undefined,
                            memory: memoryMeasured ? measured(53) : undefined,
                          }),
                          processorActive,
                          processorStatusStale: !processorStatusFresh,
                          feed: {
                            ...readyFeed(),
                            status: evaluatorReady ? 'ready' : 'error',
                            evaluatedAt: evaluationFresh
                              ? new Date(Date.now() - 2_000).toISOString()
                              : new Date(Date.now() - 61_000).toISOString(),
                            ruleIssues: rulesComplete ? [] : [{ ruleId: 'cpu_usage', status: 'failed', reason: 'sample unavailable' }],
                          },
                          alerts: noActiveAlert ? [] : [alert],
                          remoteSubject: !localSubject,
                          viewPaused: !viewLive,
                        }));
                        const allEvidenceCurrent = cpuMeasured && memoryMeasured && processorActive
                          && processorStatusFresh && evaluatorReady && evaluationFresh && rulesComplete && noActiveAlert
                          && localSubject && viewLive;

                        expect(result.state === 'clear', JSON.stringify({
                          cpuMeasured,
                          memoryMeasured,
                          processorActive,
                          processorStatusFresh,
                          evaluatorReady,
                          evaluationFresh,
                          rulesComplete,
                          noActiveAlert,
                          localSubject,
                          viewLive,
                        })).toBe(allEvidenceCurrent);
                      }
  });

  it('reports current alert status only with measured core signals and current evaluation evidence', () => {
    const result = deriveOverviewAssessment(input());
    expect(result.state).toBe('clear');
    expect(result.title).toBe('No active alerts');
    expect(result.summary).toMatch(/^Checked \d+s ago$/);
    expect(result.detail).toBe('');
  });

  it.each([
    ['clear checks', input(), 'clear', undefined, 'No active alerts'],
    ['critical alerts', input({ alerts: [activeAlert()] }), 'attention', 'critical', 'System needs attention'],
    ['warning alerts', input({ alerts: [activeAlert('disk-warn', 'warning')] }), 'attention', 'warning', 'System needs attention'],
    ['incomplete checks', input({ currentReadingsStale: true }), 'unknown', undefined, 'Checks incomplete'],
    ['paused snapshots', input({ viewPaused: true }), 'snapshot', undefined, 'Paused view · no active alerts'],
    ['remote subjects', input({ remoteSubject: true }), 'remote', undefined, "Remote alerts aren't evaluated"],
    ['startup loading', input({ metrics: null, feed: { status: 'loading', ruleIssues: [] }, processorActive: undefined, processorStatusLoading: true, currentReadingsLoading: true }), 'loading', undefined, 'Collecting readings'],
  ] as const)('exposes %s in one assessment region and headline', (_name, props, state, severity, headline) => {
    render(<OverviewAssessment {...props} />);

    const assessment = screen.getByRole('region', { name: 'Current system assessment' });
    expect(assessment).toHaveAttribute('data-state', state);
    if (severity) expect(assessment).toHaveAttribute('data-severity', severity);
    expect(assessment.querySelector('[data-rcl-status-badge]')).toBeNull();
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(headline);
  });

  it.each([
    ['missing CPU', create(MetricsResponseSchema, { memory: measured(53) }), 'CPU has not been measured'],
    ['stale CPU', create(MetricsResponseSchema, {
      cpu: create(MetricValueSchema, { state: { case: 'staleReason', value: 'sample is too old' } }),
      memory: measured(53),
    }), 'CPU: sample is too old'],
    ['invalid CPU value', create(MetricsResponseSchema, { cpu: measured(104), memory: measured(53) }), 'CPU is outside the valid 0–100% range'],
    ['missing memory', create(MetricsResponseSchema, { cpu: measured(24) }), 'Memory has not been measured'],
  ])('never reports no active conditions when core evidence is %s', (_name, currentMetrics, expectedReason) => {
    const result = deriveOverviewAssessment(input({ metrics: currentMetrics }));
    expect(result.state).toBe('unknown');
    expect(result.title).toBe('Checks incomplete');
    expect(result.detail).toContain(expectedReason);
  });

  it('does not report clear health from an expired processor observation', () => {
    const result = deriveOverviewAssessment(input({ processorStatusStale: true }));

    expect(result.state).toBe('unknown');
    expect(result.title).toBe('Checks incomplete');
    expect(result.detail).toContain('monitoring processor status is stale');
  });

  it('withdraws the clear assessment and offers retry when the current snapshot is stale', () => {
    const result = deriveOverviewAssessment(input({ currentReadingsStale: true }));

    expect(result.state).toBe('unknown');
    expect(result.title).toBe('Checks incomplete');
    expect(result.summary).toBe('');
    expect(result.detail).toContain('current readings are stale');
    expect(result.action).toEqual({ kind: 'refresh', label: 'Retry readings' });
  });

  it('keeps known alerts prominent when current readings are stale', () => {
    const result = deriveOverviewAssessment(input({ alerts: [activeAlert()], currentReadingsStale: true }));

    expect(result.state).toBe('attention');
    expect(result.title).toBe('System needs attention');
    expect(result.severity).toBe('critical');
    expect(result.summary).toBe('');
    expect(result.detail).toContain('current readings are stale');
    expect(result.action).toEqual({ kind: 'refresh', label: 'Retry readings' });
  });

  it('keeps stale detail available without repeating the global stale banner', () => {
    render(<OverviewAssessment {...input({ currentReadingsStale: true })} onRefresh={() => undefined} />);

    expect(screen.getByRole('heading', { name: 'Checks incomplete' })).toBeInTheDocument();
    expect(screen.queryByText('Current readings are stale')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Retry readings' })).toBeInTheDocument();
    fireEvent.click(screen.getByText('Why?'));
    expect(screen.getByText(/current readings are stale/)).toBeInTheDocument();
  });

  it('fails closed when an evaluation is missing or a core observation time is in the future', () => {
    const noEvaluationTime = deriveOverviewAssessment(input({ feed: { status: 'ready', ruleIssues: [] } }));
    const futureCpu = create(MetricsResponseSchema, {
      cpu: create(MetricValueSchema, {
        ...measured(24),
        observedAt: timestampFromDate(new Date(Date.now() + 60_000)),
      }),
      memory: measured(53),
    });
    const futureObservation = deriveOverviewAssessment(input({ metrics: futureCpu }));

    expect(noEvaluationTime.state).toBe('unknown');
    expect(futureObservation.state).toBe('unknown');
  });

  it('fails closed when the last successful evaluation exceeds three configured intervals', () => {
    const staleFeed = { ...readyFeed(), evaluatedAt: new Date(Date.now() - 61_000).toISOString() };
    const result = deriveOverviewAssessment(input({ feed: staleFeed }));
    expect(result.state).toBe('unknown');
    expect(result.title).toBe('Checks incomplete');
    expect(result.detail).toContain('alert evaluation is stale');
  });

  it('marks an active condition last-known when its ready evaluation is stale', () => {
    const alert = activeAlert();
    const result = deriveOverviewAssessment(input({
      alerts: [alert],
      feed: { ...readyFeed(), evaluatedAt: new Date(Date.now() - 61_000).toISOString() },
    }));

    expect(result.state).toBe('attention');
    expect(result.title).toBe('System needs attention');
    expect(result.severity).toBe('critical');
    expect(result.summary).toBe('Some checks are incomplete');
    expect(result.detail).toContain('alert evaluation is stale');
    expect(result.action).toBeUndefined();
  });

  it('uses one instant for the exact freshness boundary and its displayed age', () => {
    const nowMs = Date.parse('2026-12-09T17:00:00.000Z');
    const currentMetrics = create(MetricsResponseSchema, {
      cpu: measured(24, nowMs),
      memory: measured(53, nowMs),
    });
    const atLimit = deriveOverviewAssessment(input({
      metrics: currentMetrics,
      feed: { ...readyFeed(nowMs), evaluatedAt: new Date(nowMs - 60_000).toISOString() },
    }), nowMs);
    const beyondLimit = deriveOverviewAssessment(input({
      metrics: currentMetrics,
      feed: { ...readyFeed(nowMs), evaluatedAt: new Date(nowMs - 60_001).toISOString() },
    }), nowMs);

    expect(atLimit.state).toBe('clear');
    expect(atLimit.summary).toBe('Checked 1m ago');
    expect(atLimit.detail).toBe('');
    expect(beyondLimit.state).toBe('unknown');
    expect(beyondLimit.detail).toContain('alert evaluation is stale (60s old');
  });

  it('fails closed when a successful response omits the configured evaluation cadence', () => {
    const missingCadence = { ...readyFeed(), evaluationIntervalSeconds: undefined };
    const result = deriveOverviewAssessment(input({ feed: missingCadence }));
    expect(result.state).toBe('unknown');
    expect(result.detail).toContain('alert evaluation interval is unavailable');
  });

  it('does not convert an alert fetch failure into an all-clear', () => {
    const result = deriveOverviewAssessment(input({ feed: { ...readyFeed(), status: 'error', error: 'offline' } }));
    expect(result.state).toBe('unknown');
    expect(result.detail).toContain('alert state could not be refreshed: offline');
  });

  it('keeps known active conditions visible while disclosing incomplete evaluation', () => {
    const alert = activeAlert();
    const result = deriveOverviewAssessment(input({ alerts: [alert], feed: { ...readyFeed(), status: 'error', error: 'offline' } }));
    expect(result.state).toBe('attention');
    expect(result.title).toBe('System needs attention');
    expect(result.detail).toContain('alert state could not be refreshed: offline');
    expect(result.action).toBeUndefined();
  });

  it('labels a paused view and preserves its last clear evaluation', () => {
    const result = deriveOverviewAssessment(input({ viewPaused: true }));
    expect(result.state).toBe('snapshot');
    expect(result.title).toContain('Paused view');
    expect(result.summary).toContain('Collection continues');
    expect(result.summary).toContain('readings may be stale');
    expect(result.detail).not.toContain('Collection continues');
  });

  it('keeps an incomplete assessment explicit in a paused snapshot', () => {
    const result = deriveOverviewAssessment(input({
      metrics: create(MetricsResponseSchema, { memory: measured(53) }),
      viewPaused: true,
    }));

    expect(result.state).toBe('snapshot');
    expect(result.title).toBe('Paused view · checks incomplete');
    expect(result.detail).toContain('CPU has not been measured');
    expect(result.summary).toContain('readings may be stale');
  });

  it.each([
    ['alert evaluation', { feed: { status: 'loading' as const, ruleIssues: [] } }, 'Checking alerts'],
    ['first readings', {
      metrics: null,
      feed: { status: 'loading' as const, ruleIssues: [] },
      currentReadingsLoading: true,
    }, 'Collecting readings'],
  ])('does not call paused %s loading a healthy state', (_label, overrides, detail) => {
    const result = deriveOverviewAssessment(input({ ...overrides, viewPaused: true }));
    expect(result.state).toBe('snapshot');
    expect(result.title).toBe('Paused view · checks incomplete');
    expect(result.title).not.toContain('no active alerts');
    expect(result.detail).toBe(detail);
  });

  it('never applies the local alert evaluator to a selected remote machine', () => {
    const result = deriveOverviewAssessment(input({ remoteSubject: true }));
    expect(result.state).toBe('remote');
    expect(result.title).toBe("Remote alerts aren't evaluated");
    expect(result.summary).toBe('');
    expect(result.detail).toBe('');
    expect(result.detail).not.toContain('No active alerts');
  });

  it('does not count resolved alerts as active conditions', () => {
    const resolved: Alert = { id: 'old-cpu', timestamp: new Date().toISOString(), severity: 'warning', category: 'cpu_usage', message: 'resolved', resolved: true };
    expect(deriveOverviewAssessment(input({ alerts: [resolved] })).title).toBe('No active alerts');
  });

  it('summarizes attention without duplicating the alert count or message', () => {
    const active: Alert[] = [
      { id: 'cpu', timestamp: new Date().toISOString(), severity: 'warning', category: 'cpu_usage', message: 'CPU elevated', resolved: false },
      { id: 'memory', timestamp: new Date().toISOString(), severity: 'critical', category: 'memory_pressure', message: 'Memory critical', resolved: false },
      { id: 'old', timestamp: new Date().toISOString(), severity: 'warning', category: 'cpu_usage', message: 'Resolved CPU', resolved: true },
    ];
    const result = deriveOverviewAssessment(input({ alerts: active }));

    expect(result.title).toBe('System needs attention');
    expect(result.summary).toMatch(/^Checked \d+s ago$/);
    expect(result.summary).not.toContain('Memory critical');
    expect(result.detail).toBe('');
    expect(result.detail).not.toContain('Review the active conditions below');
  });
});

describe('OverviewAssessment presentation', () => {
  it('shows one calm loading state without a redundant action or detail disclosure', () => {
    render(<OverviewAssessment {...input({
      metrics: null,
      feed: { status: 'loading', ruleIssues: [] },
      processorActive: true,
      currentReadingsLoading: true,
    })} />);

    const assessment = screen.getByRole('region', { name: 'Current system assessment' });
    expect(assessment).toHaveAttribute('data-state', 'loading');
    expect(screen.getByText('Collecting readings')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Collecting readings' }).querySelector('[aria-live="polite"]')).not.toBeNull();
    expect(screen.queryByText('First samples are arriving')).not.toBeInTheDocument();
    expect(screen.queryByText('Why?')).not.toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('binds the overview severity cue to the highest-ranked active alert', () => {
    const warning = { ...activeAlert(), severity: 'warning' as const };
    render(<OverviewAssessment {...input({ alerts: [warning] })} />);
    expect(screen.getByRole('region', { name: 'Current system assessment' })).toHaveAttribute('data-severity', 'warning');
  });

  it('keeps the summary slot mounted from first load through the settled assessment', () => {
    const { container, rerender } = render(<OverviewAssessment {...input({
      metrics: null,
      feed: { status: 'loading', ruleIssues: [] },
      processorActive: true,
      currentReadingsLoading: true,
    })} />);
    const summary = container.querySelector('.overview-assessment__summary');
    expect(summary).not.toBeNull();
    expect(summary).toHaveAttribute('aria-hidden', 'true');
    expect(summary).toBeEmptyDOMElement();

    rerender(<OverviewAssessment {...input()} />);
    expect(container.querySelector('.overview-assessment__summary')).toBe(summary);
    expect(summary).not.toHaveAttribute('aria-hidden');
    expect(summary).toHaveTextContent(/^Checked /);
  });

  it('keeps the current assessment in one named semantic region', () => {
    render(<OverviewAssessment {...input()} />);
    const assessment = screen.getByRole('region', { name: 'Current system assessment' });
    expect(assessment.tagName).toBe('SECTION');
    expect(assessment).not.toHaveAttribute('data-rcl-card');
    expect(screen.getByRole('heading', { name: 'No active alerts' })).toBeInTheDocument();
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
  });

  it('keeps the headline compact and leaves the alert count to the alert list', () => {
    const cpu: Alert = { id: 'cpu-critical', timestamp: '2026-12-09T16:00:00Z', severity: 'critical', category: 'cpu_usage', message: 'CPU is high', resolved: false };
    const memory: Alert = { id: 'memory-warning', timestamp: '2026-12-09T16:01:00Z', severity: 'warning', category: 'memory_pressure', message: 'Memory is high', resolved: false };
    const { container } = render(<OverviewAssessment {...input({ alerts: [memory, cpu] })} />);

    expect(screen.getByText('System needs attention')).toBeInTheDocument();
    expect(container.querySelector('.overview-assessment')).toHaveAttribute('data-state', 'attention');
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('System needs attention');
    expect(screen.getByText(/^Checked \d+s ago$/)).toBeInTheDocument();
    expect(screen.queryByText(/2 active alerts/)).not.toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('keeps alert evidence inside the current assessment region', () => {
    render(<OverviewAssessment {...input({ alerts: [activeAlert()] })}>
      <section aria-label="Active alert details">CPU is high</section>
    </OverviewAssessment>);

    const assessment = screen.getByRole('region', { name: 'Current system assessment' });
    expect(assessment).toContainElement(screen.getByRole('region', { name: 'Active alert details' }));
  });

  it('uses one render timestamp for the assessment and its alert revalidation', () => {
    const nowMs = Date.parse('2026-12-09T12:00:00.000Z');
    const alert = { ...activeAlert(), timestamp: new Date(nowMs - 30_000).toISOString() };
    const currentFeed = { ...readyFeed(nowMs), evaluatedAt: new Date(nowMs - 60_000).toISOString() };
    const staleFeed = { ...currentFeed, evaluatedAt: new Date(nowMs - 60_001).toISOString() };
    const inspect = vi.fn();
    const currentMetrics = create(MetricsResponseSchema, { cpu: measured(24, nowMs), memory: measured(53, nowMs) });
    const renderAttention = (feed: AlertFeed) => <OverviewAssessment {...input({ alerts: [alert], feed, metrics: currentMetrics })} nowMs={nowMs}>
      <AlertPanel alerts={[alert]} feed={feed} nowMs={nowMs} onInspect={inspect} />
    </OverviewAssessment>;
    const { rerender } = render(renderAttention(currentFeed));

    expect(screen.getByText('Checked 1m ago')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Inspect CPU' })).toBeInTheDocument();
    expect(screen.queryByText(/Evaluation is stale/)).not.toBeInTheDocument();

    rerender(renderAttention(staleFeed));
    expect(screen.getByText('Some checks are incomplete')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Inspect last known CPU' })).toBeInTheDocument();
    expect(screen.getByText(/Evaluation is stale/)).toBeInTheDocument();
  });

  it('leaves stale alert inspection to the alert list', () => {
    const alert = activeAlert();
    render(<OverviewAssessment {...input({ alerts: [alert], feed: { ...readyFeed(), status: 'error', error: 'offline' } })} />);
    expect(screen.getByText('System needs attention')).toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('prioritizes recovery when telemetry failed while preserving alert-row inspection', () => {
    const alert = activeAlert();
    const result = deriveOverviewAssessment(input({ alerts: [alert], metricsError: 'collector unavailable' }));

    expect(result.action).toEqual({ kind: 'refresh', label: 'Retry readings' });
  });

  it('does not duplicate alert inspection in a paused assessment', () => {
    const alert = activeAlert();
    const result = deriveOverviewAssessment(input({ alerts: [alert], viewPaused: true }));
    expect(result.action).toBeUndefined();
  });

  it('leaves alert-feed recovery to the alert panel', () => {
    render(<OverviewAssessment {...input({ feed: { ...readyFeed(), status: 'error', error: 'offline' } })} onRefresh={vi.fn()} />);
    expect(screen.getByRole('heading', { name: 'Checks incomplete' })).toBeInTheDocument();
    expect(screen.queryByText('Current evidence cannot confirm health')).not.toBeInTheDocument();
    expect(document.querySelector('.overview-assessment__summary')).toHaveAttribute('aria-hidden', 'true');
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('keeps reading retry separate from alert-feed recovery and suppresses it when paused', async () => {
    const onRefresh = vi.fn();
    const failed = { ...readyFeed(), status: 'error' as const, error: 'offline' };
    render(<OverviewAssessment {...input({ metricsError: 'collector unavailable', feed: failed })} onRefresh={onRefresh} />);
    fireEvent.click(screen.getByText('Why?'));
    expect(screen.getByText(/readings could not be refreshed: collector unavailable/)).toBeInTheDocument();
    expect(screen.getByText(/alert state could not be refreshed: offline/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Retry readings' }));
    await waitFor(() => { expect(onRefresh).toHaveBeenCalledOnce(); });

    const paused = deriveOverviewAssessment(input({ metricsError: 'collector unavailable', feed: failed, viewPaused: true }));
    expect(paused.state).toBe('snapshot');
    expect(paused.action).toBeUndefined();
  });

  it('locks retries immediately, delays the spinner, and resets on a machine switch', async () => {
    let resolveRetry!: () => void;
    const pendingRetry = new Promise<void>(resolve => { resolveRetry = resolve; });
    const onRefresh = vi.fn(() => pendingRetry);
    const failed = input({ metricsError: 'collector unavailable' });
    const { rerender } = render(<OverviewAssessment key="machine-a" {...failed} onRefresh={onRefresh} />);

    vi.useFakeTimers();
    fireEvent.click(screen.getByRole('button', { name: 'Retry readings' }));
    expect(screen.getByRole('button', { name: 'Retry readings' })).toBeDisabled();
    expect(onRefresh).toHaveBeenCalledOnce();
    await act(async () => { await vi.advanceTimersByTimeAsync(300); });
    expect(screen.getByRole('button', { name: 'Retrying…' })).toBeDisabled();

    rerender(<OverviewAssessment key="machine-b" {...failed} onRefresh={onRefresh} />);
    expect(screen.getByRole('button', { name: 'Retry readings' })).toBeEnabled();
    await act(async () => { resolveRetry(); await pendingRetry; });
    vi.useRealTimers();
  });

  it('keeps unclassified alert routing with the alert list', () => {
    const alert: Alert = { id: 'orphan', timestamp: new Date().toISOString(), severity: 'critical', category: 'orphaned_agents', message: 'Agent state is unknown', resolved: false };
    render(<OverviewAssessment {...input({ alerts: [alert] })} />);
    expect(screen.getByText('System needs attention')).toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('keeps a fully verified clear assessment free of a redundant action', () => {
    render(<OverviewAssessment {...input()} onRefresh={vi.fn()} />);
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('keeps the overview status concise while retaining exact diagnostic reasons on demand', () => {
    render(<OverviewAssessment {...input({ metrics: create(MetricsResponseSchema, { memory: measured(53) }) })} />);

    expect(screen.getByRole('heading', { name: 'Checks incomplete' })).toBeInTheDocument();
    expect(document.querySelector('.overview-assessment__summary')).toHaveAttribute('aria-hidden', 'true');
    const detail = screen.getByText('Why?');
    expect(detail).toBeInTheDocument();
    expect(detail.closest('details')).not.toHaveAttribute('open');
    expect(screen.queryByText(/Cannot confirm/)).not.toBeInTheDocument();
    expect(screen.getByText('CPU has not been measured')).not.toBeVisible();
    fireEvent.click(screen.getByText('Why?'));
    expect(detail.closest('details')).toHaveAttribute('open');
    expect(screen.getByText(/CPU has not been measured/)).toBeVisible();
  });

  it('does not offer local alert actions for remote subjects', () => {
    render(<OverviewAssessment {...input({ remoteSubject: true })} onRefresh={vi.fn()} />);
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });
});
