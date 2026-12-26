import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { StrictMode } from 'react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ReportsPanel } from './ReportsPanel';
import { REQUEST_DEADLINE_MS } from '../../../shared/asyncRequest';

const mocks = vi.hoisted(() => ({ protoFetch: vi.fn() }));
vi.mock('../../../shared/api/apiFetch', () => ({
  protoFetch: mocks.protoFetch,
  extractErrorMessage: (error: unknown, fallback: string) => error instanceof Error ? error.message : fallback,
}));

const report = {
  reportId: 'daily-1', reportType: 'daily', generatedAt: timestampFromDate(new Date('2026-01-01T00:00:00Z')),
  executiveSummary: { overallHealth: 'healthy', keyFindings: [], timeDescription: 'today', metricsAnalyzed: 20 },
  performance: {
    cpu: { status: 'measured', samples: 20, expectedSamples: 20, average: 20, min: 10, max: 40, stdDev: 5, peakValue: 40 },
    memory: { status: 'measured', samples: 20, expectedSamples: 20, average: 30, min: 20, max: 50, stdDev: 6, peakValue: 50 },
    timeRange: 'today',
  },
  alertsCount: 2,
  activeAlertsCount: 0,
  signalCoverage: [],
  alerts: [],
  trends: [],
  highlights: [],
  recommendations: ['Reduce disk churn', 'Review process growth'],
};

describe('ReportsPanel', () => {
  beforeEach(() => mocks.protoFetch.mockReset());
  afterEach(() => vi.useRealTimers());

  it('renders generated reports and supports daily generation and refresh', async () => {
    mocks.protoFetch
      .mockResolvedValueOnce({ reports: [report] })
      .mockResolvedValueOnce({})
      .mockResolvedValueOnce({ reports: [report] })
      .mockResolvedValueOnce({ reports: [report] });
    render(<ReportsPanel />);
    expect(await screen.findByRole('heading', { name: 'Daily report' })).toBeInTheDocument();
    expect(screen.getByRole('searchbox', { name: 'Search reports' })).toHaveAttribute('data-rcl-input', 'true');
    expect(screen.getByRole('searchbox', { name: 'Search reports' })).toHaveAttribute('placeholder', 'Find a report');
    const reportItem = screen.getByRole('heading', { name: 'Daily report' }).closest('article');
    if (!reportItem) throw new Error('Expected the report row');
    expect(reportItem).toHaveClass('report-item');
    expect(reportItem.querySelector('[data-rcl-card]')).toBeNull();
    const reportsPanel = screen.getByRole('region', { name: 'Reports' });
    expect(reportsPanel).toHaveAttribute('data-rcl-card', 'true');
    expect(reportsPanel.querySelectorAll('[data-rcl-card]')).toHaveLength(0);
    expect(reportItem.querySelector('.report-alert-count')).toHaveAttribute('data-has-alerts', 'true');
    expect(screen.getByText('Reduce disk churn')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Generate daily/i }));
    await waitFor(() => { expect(mocks.protoFetch).toHaveBeenCalledWith('/reports/generate', expect.anything(), expect.objectContaining({ method: 'POST' })); });
    await waitFor(() => { expect(mocks.protoFetch).toHaveBeenCalledTimes(3); });
    fireEvent.click(screen.getByRole('button', { name: /^Refresh$/i }));
    await waitFor(() => { expect(mocks.protoFetch).toHaveBeenCalledTimes(4); });
  });

  it('loads reports after StrictMode replays the mount effect', async () => {
    mocks.protoFetch.mockResolvedValue({ reports: [report] });
    render(<StrictMode><ReportsPanel /></StrictMode>);
    expect(await screen.findByRole('heading', { name: 'Daily report' })).toBeInTheDocument();
  });

  it('shows empty and error states with retry behavior', async () => {
    mocks.protoFetch.mockResolvedValueOnce({ reports: [] });
    render(<ReportsPanel />);
    expect(await screen.findByText('No reports available')).toBeInTheDocument();

    mocks.protoFetch.mockRejectedValueOnce(new Error('reports unavailable'));
    fireEvent.click(screen.getByRole('button', { name: /^Refresh$/i }));
    expect(await screen.findByText(/Couldn't refresh reports\. Showing the last saved list\./)).toBeInTheDocument();
    mocks.protoFetch.mockResolvedValueOnce({ reports: [] });
    fireEvent.click(screen.getByRole('button', { name: /^Refresh$/i }));
    await waitFor(() => expect(screen.getByText('No reports available')).toBeInTheDocument());
  });

  it('keeps the saved list visible when a refresh fails', async () => {
    mocks.protoFetch.mockResolvedValueOnce({ reports: [report] }).mockRejectedValueOnce(new Error('temporary network failure'));
    render(<ReportsPanel />);
    expect(await screen.findByRole('heading', { name: 'Daily report' })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /^Refresh$/i }));

    expect(await screen.findByText(/Couldn't refresh reports\. Showing the last saved list\./)).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Daily report' })).toBeInTheDocument();
    expect(screen.queryByText('No reports available')).not.toBeInTheDocument();
    expect(screen.queryByText("Couldn't load reports")).not.toBeInTheDocument();
  });

  it('ends a stalled refresh and keeps the last saved report available', async () => {
    mocks.protoFetch.mockResolvedValueOnce({ reports: [report] }).mockImplementationOnce(() => new Promise(() => {}));
    render(<ReportsPanel />);
    expect(await screen.findByRole('heading', { name: 'Daily report' })).toBeInTheDocument();

    vi.useFakeTimers();
    fireEvent.click(screen.getByRole('button', { name: /^Refresh$/i }));
    await act(async () => { await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS); });

    expect(screen.getByText(/Couldn't refresh reports\. Showing the last saved list\./)).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Daily report' })).toBeInTheDocument();
    expect(screen.getByRole('region', { name: 'Reports' }).querySelector('.reports-list')).not.toHaveAttribute('aria-busy', 'true');
    expect(mocks.protoFetch.mock.calls[1]?.[2]?.signal.aborted).toBe(true);
  });

  it('keeps initial retry pending instead of briefly claiming the list is empty', async () => {
    let resolveRetry: ((value: { reports: never[] }) => void) | undefined;
    mocks.protoFetch
      .mockRejectedValueOnce(new Error('offline'))
      .mockImplementationOnce(() => new Promise(resolve => { resolveRetry = resolve; }));
    render(<ReportsPanel />);
    fireEvent.click(await screen.findByRole('button', { name: /Retry/ }));

    expect(screen.queryByText('No reports available')).not.toBeInTheDocument();
    expect(screen.getByRole('region', { name: 'Reports' }).querySelector('.reports-list')).toHaveAttribute('aria-busy', 'true');
    expect(screen.queryByText("Couldn't load reports")).not.toBeInTheDocument();

    resolveRetry?.({ reports: [] });
    expect(await screen.findByText('No reports available')).toBeInTheDocument();
  });

  it('keeps an ambiguous generation blocked until the operator checks the report list', async () => {
    mocks.protoFetch
      .mockResolvedValueOnce({ reports: [] })
      .mockImplementationOnce(() => new Promise(() => {}))
      .mockResolvedValueOnce({ reports: [] });
    render(<ReportsPanel />);
    await screen.findByText('No reports available');

    vi.useFakeTimers();
    fireEvent.click(screen.getByRole('button', { name: /Generate daily/i }));
    await act(async () => { await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS); });
    const acknowledge = screen.getByRole('button', { name: 'I checked; allow retry' });
    expect(acknowledge).toBeEnabled();
    expect(screen.getByText(/Review the saved list before trying again/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Generate daily/i })).toBeDisabled();
    expect(mocks.protoFetch.mock.calls.filter(([path]) => path === '/reports/generate')).toHaveLength(1);

    fireEvent.click(acknowledge);
    expect(screen.getByRole('button', { name: /Generate daily/i })).toBeEnabled();
    expect(screen.queryByRole('button', { name: 'I checked; allow retry' })).not.toBeInTheDocument();
  });

  it('fails closed on malformed report statistics instead of formatting them as evidence', async () => {
    const invalidReport = {
      ...report,
      performance: {
        ...report.performance,
        cpu: { status: 'measured', samples: 21, expectedSamples: 20, average: Number.NaN, min: 50, max: 10, stdDev: -1, peakValue: Number.POSITIVE_INFINITY },
      },
      trends: [{ name: 'CPU', direction: 'increasing', change: Number.NaN, changePercent: Number.POSITIVE_INFINITY }],
    };
    mocks.protoFetch
      .mockResolvedValueOnce({ reports: [report] })
      .mockResolvedValueOnce({ report: invalidReport });
    render(<ReportsPanel />);
    fireEvent.click(await screen.findByRole('button', { name: /View details for daily report/ }));

    const detailRegion = await screen.findByRole('region', { name: 'Report details' });
    expect(detailRegion.tagName).toBe('SECTION');
    expect(detailRegion).not.toHaveAttribute('data-rcl-card');
    // The list summary comes from the valid list response; the opened detail
    // must independently reject its malformed statistics.
    expect(screen.getByText('Avg CPU Usage:').parentElement).toHaveTextContent('20.0%');
    expect(screen.getAllByRole('status').some(status => status.textContent?.includes('Unavailable · 21 of 20'))).toBe(true);
    expect(screen.getByText(/CPU trend unavailable · stored direction or change is invalid/)).toBeInTheDocument();
    expect(screen.queryByText(/NaN%|Infinity%/)).not.toBeInTheDocument();
  });

  it('shows persisted signal coverage and resolved alert witnesses in report details', async () => {
    const observedAt = timestampFromDate(new Date('2026-01-01T01:02:00Z'));
    const resolvedAt = timestampFromDate(new Date('2026-01-01T01:05:00Z'));
    const detailedReport = {
      ...report,
      warnings: ['Metric history is sampled across the report window.'],
      performance: {
        ...report.performance,
        memory: { status: 'unavailable', samples: 0, expectedSamples: 10, average: 0, min: 0, max: 0, stdDev: 0, peakValue: 0 },
      },
      signalCoverage: [{
        signal: 'cpu_usage', units: 'percent', totalSamples: 10, measuredSamples: 8,
        unavailableSamples: 2, invalidMeasuredSamples: 1,
        stateCounts: { measured: 8, failed: 1, invalid_measured: 1 },
        sources: ['linux/proc-stat'], firstObservedAt: observedAt, lastObservedAt: observedAt,
        timestampFallbackSamples: 0,
      }, {
        signal: 'network_interface.eth0.receive_packets_per_second', units: 'packets/second', totalSamples: 10, measuredSamples: 8,
        unavailableSamples: 2, invalidMeasuredSamples: 0,
        stateCounts: { measured: 8, not_yet_sampled: 2 },
        sources: ['linux /proc/net/dev interface row'], firstObservedAt: observedAt, lastObservedAt: resolvedAt,
        timestampFallbackSamples: 0,
      }, {
        signal: 'cpu_run_queue_depth', units: 'processes', totalSamples: 10, measuredSamples: 8,
        unavailableSamples: 2, invalidMeasuredSamples: 1,
        stateCounts: { measured: 9, failed: 1 },
        sources: ['linux/proc-stat'], firstObservedAt: observedAt, lastObservedAt: resolvedAt,
        timestampFallbackSamples: 0,
      }],
      alerts: [{
        id: 'cpu-alert', type: 'condition', severity: 'warning', message: 'CPU remained high',
        metricName: 'cpu_usage_percent', metricValue: 97, timestamp: observedAt,
        observationSource: 'linux/proc-stat', observationUnits: 'percent', observationCycleId: 'cycle-7',
        observationAt: observedAt, resolvedAt,
        detailsJson: JSON.stringify({ signal_evidence: {
          memory_psi_full_avg60: { status: 'measured', value: 7.5, provenance: 'linux/pressure', units: 'percent', observed_at: '2026-01-01T01:02:00Z' },
          swap_in_bytes_per_second: { status: 'unsupported', reason: 'not available', provenance: 'linux/vmstat', units: 'bytes per second' },
        } }),
      }, {
        id: 'malformed-alert', type: 'condition', severity: 'critical', message: 'Invalid persisted observation',
        metricName: 'memory_pressure', metricValue: Number.POSITIVE_INFINITY, timestamp: observedAt,
      }],
    };
    mocks.protoFetch.mockResolvedValueOnce({ reports: [report] }).mockResolvedValueOnce({ report: detailedReport });
    render(<ReportsPanel />);
    fireEvent.click(await screen.findByRole('button', { name: /View details for daily report/ }));
    expect(await screen.findByRole('note', { name: 'Report limitations' })).toHaveTextContent('Metric history is sampled across the report window.');
    const evidenceDisclosure = await screen.findByText('Evidence · 3 signals · 2 alerts');
    expect(evidenceDisclosure.closest('details')).not.toHaveAttribute('open');
    fireEvent.click(evidenceDisclosure);
    expect(await screen.findByText('Signal coverage and sources')).toBeInTheDocument();
    expect(screen.getByText(/Coverage evidence unavailable · stored counts, states, or observation span are inconsistent/)).toBeInTheDocument();
    expect(screen.queryByText(/9\/10 processes samples measured/)).not.toBeInTheDocument();
    expect(screen.getByText(/8\/10 percent samples measured/)).toBeInTheDocument();
    expect(screen.getByText(/Sources: linux\/proc-stat/)).toBeInTheDocument();
    const interfaceCoverage = screen.getAllByRole('listitem').find(item => item.textContent?.includes('eth0'));
    expect(interfaceCoverage?.textContent).toContain('8/10 packets/second samples measured');
    expect(interfaceCoverage?.textContent).toContain('linux /proc/net/dev interface row');
    expect(screen.getByText('Alerts in this window')).toBeInTheDocument();
    expect(screen.getByText(/cycle cycle-7/)).toBeInTheDocument();
    expect(screen.getByText(/Observation unavailable · value, source, unit, or sample time is missing or invalid/)).toBeInTheDocument();
    expect(screen.queryByText(/Infinity/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByText('Underlying signals (2)'));
    expect(screen.getByText('memory psi full avg60')).toBeInTheDocument();
    expect(screen.getAllByRole('listitem').some(item => item.textContent?.includes('memory psi full avg60 · measured · 7.5 percent'))).toBe(true);
    expect(screen.getByText('Source: linux/pressure')).toBeInTheDocument();
    expect(screen.getByText('swap in bytes per second')).toBeInTheDocument();
    expect(screen.getAllByRole('listitem').some(item => item.textContent?.includes('swap in bytes per second · unsupported'))).toBe(true);
    expect(screen.getByText('Reason: not available')).toBeInTheDocument();
    expect(screen.getByText(/Resolved/)).toBeInTheDocument();
    expect(screen.getByText('Unavailable · 0 of 10 valid observations')).toBeInTheDocument();
    expect(screen.queryByText('0.0%')).not.toBeInTheDocument();
  });
});
