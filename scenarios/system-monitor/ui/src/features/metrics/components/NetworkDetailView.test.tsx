import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { fireEvent, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { NetworkDetailView } from './NetworkDetailView';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';

vi.mock('./MetricDetailViews', () => ({
  DetailSection: ({ id, title, children }: { id: string; title: string; children: React.ReactNode }) => <section data-detail-section={id} aria-label={title}>{children}</section>,
  MetricDetailLayout: ({ children }: { children: React.ReactNode }) => <main>{children}</main>,
  MetricLineChart: ({ data, seriesLabel, yDomain, className, status }: { data: { gapBefore?: boolean }[]; seriesLabel?: string; yDomain?: unknown; className?: string; status?: string }) => (
    <div className={className} data-testid="metric-chart" data-status={status} data-gap={data.some(point => point.gapBefore)} data-series-label={seriesLabel} data-y-domain={JSON.stringify(yDomain)} />
  ),
}));

const ChangeWindow = () => {
  const { setRange } = useTimeRange();
  return <button onClick={() => { setRange('6h'); }}>Show 6 hours</button>;
};

describe('NetworkDetailView chart scales', () => {
  it('leads with the inspected connection history and avoids repeating the headline count', () => {
    render(<NetworkDetailView metrics={null} detailedMetrics={null} metricHistory={null} onBack={() => undefined} />);
    expect(document.querySelector('[data-detail-section]')).toHaveAttribute('data-detail-section', 'connection-history');
    expect(screen.getByLabelText('Current network evidence')).toBeInTheDocument();
    expect(screen.queryByText('Active connections', { exact: true })).not.toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Connection history' })).not.toBeInTheDocument();
  });

  it('keeps chart caveats available without crowding the default view', () => {
    render(<NetworkDetailView metrics={null} detailedMetrics={null} metricHistory={null} onBack={() => undefined} />);
    expect(screen.getByText(/Stacked interfaces can double-count traffic/)).not.toBeVisible();
    const chartScope = screen.getAllByText('Chart scope').at(0);
    if (!chartScope) throw new Error('Expected the chart scope control');
    fireEvent.click(chartScope);
    expect(screen.getByText(/Stacked interfaces can double-count traffic/)).toBeVisible();
  });

  it('uses a shared zero baseline for counts and nonnegative rates', () => {
    render(<NetworkDetailView metrics={null} detailedMetrics={{ networkDetails: {
      interfaces: [{ name: 'eth0', up: true }],
    } } as never} metricHistory={{
      windowSeconds: 3600,
      network: [{ timestamp: '2026-12-08T00:00:00Z', value: 12 }, { timestamp: "2026-12-08T00:10:00Z", value: 18, gapBefore: true }],
      networkBandwidthIn: [{ timestamp: '2026-12-08T00:00:00Z', value: 8 }],
      networkBandwidthOut: [{ timestamp: '2026-12-08T00:00:00Z', value: 4 }],
      networkInterfaces: { 'br-idle': {
        receivePackets: [{ timestamp: '2026-12-08T00:00:00Z', value: 0 }],
        transmitPackets: [],
      }, eth0: {
        receivePackets: [{ timestamp: '2026-12-08T00:00:00Z', value: 20 }],
        transmitPackets: [{ timestamp: '2026-12-08T00:00:00Z', value: 10 }],
      } },
    } as never} onBack={() => undefined} />);

    const charts = screen.getAllByTestId('metric-chart');
    expect(charts[0]).toHaveAttribute("data-gap", "true");
    expect(screen.getByRole('combobox', { name: 'Interface' })).toHaveAttribute('data-variant', 'compact');
    expect(screen.getByRole('combobox', { name: 'Interface' })).toHaveValue('eth0');
    for (const label of ['established TCP connection', 'interface traffic rate', 'eth0 packet rate']) {
      const chart = charts.find(candidate => candidate.getAttribute('data-series-label') === label);
      if (!chart) throw new Error(`${label} chart was not rendered`);
      expect(chart).toHaveAttribute('data-y-domain', '[0,"auto"]');
    }
  });

  it('keeps charts reserved and never labels the prior window as the new selection', () => {
    render(<><ChangeWindow /><NetworkDetailView metrics={null} detailedMetrics={null} metricHistory={{
      windowSeconds: 3600,
      network: [{ timestamp: '2026-12-08T00:00:00Z', value: 12 }],
      networkInterfaces: { eth0: { receivePackets: [], transmitPackets: [] } },
    } as never} onBack={() => undefined} /></>);
    expect(screen.getAllByTestId('metric-chart').every(chart => chart.getAttribute('data-status') === 'ready')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: 'Show 6 hours' }));
    expect(screen.getAllByTestId('metric-chart').every(chart => chart.getAttribute('data-status') === 'loading')).toBe(true);
  });

  it('does not repeat the connection-pools section title inside its surface', () => {
    render(<NetworkDetailView metrics={null} detailedMetrics={{ networkDetails: {
      connectionPools: [{ name: 'api', active: 2, idle: 1, waiting: 0, maxSize: 8, leakRisk: 'low' }],
    } } as never} metricHistory={null} onBack={() => undefined} />);
    expect(screen.getByText('api')).toBeInTheDocument();
    expect(screen.getByTestId('connection-pool-api')).toHaveAttribute('data-variant', 'inset');
    expect(document.querySelectorAll('[data-rcl-card] [data-rcl-card]')).toHaveLength(0);
    expect(screen.queryByRole('heading', { name: 'Connection Pools' })).not.toBeInTheDocument();
  });

  it('keeps the per-interface chart inside its one owning surface', () => {
    render(<NetworkDetailView metrics={null} detailedMetrics={null} metricHistory={{
      networkInterfaces: { eth0: { receivePackets: [], transmitPackets: [] } },
    } as never} onBack={() => undefined} />);

    expect(document.querySelector('#network-interface-history-select')).toBeInTheDocument();
    expect(document.querySelectorAll('[data-rcl-card] [data-rcl-card]')).toHaveLength(0);
  });
});
