import { fireEvent, screen } from '@testing-library/react';
import { create } from '@bufbuild/protobuf';
import { DetailedMetricsSchema, FragmentationMetricsSchema, MemoryMetricsSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';
import { MetricValueSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it, vi } from 'vitest';
import { MemoryDetailView } from './MemoryDetailView';

const measured = (value: number, units = 'percent') => create(MetricValueSchema, { state: { case: 'measured', value }, units, provenance: 'fixture/native', observedAt: timestampFromDate(new Date()), freshnessSeconds: 0, freshnessBudgetSeconds: 30 });
const pressureAt = timestampFromDate(new Date());
const pressureSignal = (value: number, units: string) => ({ ...measured(value), units, observedAt: pressureAt });

vi.mock('./MetricDetailViews', () => ({
  DetailSection: ({ children, id, title }: { children: React.ReactNode; id: string; title: string }) => <section data-detail-section={id} data-detail-title={title}>{children}</section>,
  MetricDetailLayout: ({ children, onBack, headline }: { children: React.ReactNode; onBack: () => void; headline?: React.ReactNode }) => <div><button onClick={onBack}>back</button><div>{headline}</div>{children}</div>,
  MetricLineChart: ({ data, seriesLabel, yDomain, rightYAxisDomain }: { data?: unknown[]; seriesLabel?: string; yDomain?: unknown; rightYAxisDomain?: unknown }) => <div data-testid="chart" data-series-label={seriesLabel} data-y-domain={JSON.stringify(yDomain)} data-right-y-domain={JSON.stringify(rightYAxisDomain)}>{JSON.stringify(data ?? [])}</div>,
}));
vi.mock('./MetricRenderHelpers', () => ({
  ProcessEvidenceList: ({ processes }: { processes?: unknown[] }) => <div>{processes?.length ? 'processes' : 'no processes'}</div>,
}));

describe('MemoryDetailView', () => {
  it('puts the sourced pressure assessment before history and keeps swap activity distinct', () => {
    const { container } = render(<MemoryDetailView metrics={null} metricHistory={null} onBack={vi.fn()}
      detailedMetrics={{ memoryDetails: {
        memoryPressure: { level: 'elevated', levelReason: 'PSI some is elevated', levelSource: 'linux PSI', platform: 'linux', observedAt: pressureAt, signals: { psi_some_avg60: pressureSignal(12, 'percent') } },
      } } as never} />);
    const sections = Array.from(container.querySelectorAll('section'));
    const summary = screen.getByText('elevated').closest('summary');
    if (!summary || !sections[0]) throw new Error('Missing pressure summary or history');
    expect(summary).toBeVisible();
    expect(sections[0]).toHaveAttribute('data-detail-section', 'memory-history');
    expect(sections[1]).toHaveAttribute('data-detail-section', 'memory-consumers');
    expect(summary.compareDocumentPosition(sections[0]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    fireEvent.click(summary);
    expect(screen.getByText('linux PSI')).toBeVisible();
    const swapActivity = sections.find(section => section.getAttribute('data-detail-section') === 'swap-activity');
    expect(swapActivity).toBeDefined();
    expect(swapActivity).not.toHaveTextContent('Memory Pressure');
  });

  it('shows kernel slab accounting and its retained trend without declaring a leak', () => {
    render(<MemoryDetailView metrics={null} onBack={vi.fn()}
      detailedMetrics={{ memoryDetails: { usage: 48, usageState: measured(48), kernelMemory: {
        slabBytes: measured(18 * 1024 ** 3, 'bytes'),
        reclaimableBytes: measured(5 * 1024 ** 3, 'bytes'),
        unreclaimableBytes: measured(13 * 1024 ** 3, 'bytes'),
        hostTotalBytes: measured(64 * 1024 ** 3, 'bytes')
      } } } as never}
      metricHistory={{ kernelSlab: [{ timestamp: 'now', value: 18 * 1024 ** 3 }], kernelUnreclaimable: [{ timestamp: 'now', value: 13 * 1024 ** 3 }] } as never} />);
    expect(screen.getByText('30.7 / 64.0 GiB')).toBeVisible();
    expect(screen.getByText('Slab total')).toBeInTheDocument();
    expect(screen.getByText('20.3% of physical RAM')).toBeInTheDocument();
    const chart = screen.getAllByTestId('chart').find(node => node.getAttribute('data-series-label') === 'kernel slab bytes');
    expect(chart).toHaveTextContent('13958643712');
    expect(screen.getByText(/Slab growth alone is not a leak/i)).toBeInTheDocument();
  });

  it('omits Linux-only kernel slab accounting on platforms where it does not exist', () => {
    render(<MemoryDetailView metrics={null} onBack={vi.fn()} metricHistory={null}
      detailedMetrics={{ memoryDetails: { usage: 48, usageState: measured(48), kernelMemory: {
        slabBytes: { state: { case: 'unsupportedReason', value: 'Linux slab accounting unavailable on darwin' } }
      } } } as never} />);
    expect(screen.queryByText('Kernel memory')).not.toBeInTheDocument();
    expect(screen.queryByText('Linux slab accounting unavailable on darwin')).not.toBeInTheDocument();
  });

  it('uses the server pressure verdict instead of declaring thrashing from swap traffic', () => {
    render(<MemoryDetailView metrics={null} metricHistory={null} onBack={vi.fn()}
      detailedMetrics={{ memoryDetails: {
        usage: 48, usageState: measured(48), swapUsage: { used: 38n, total: 69n, percent: 55 },
        paging: { swapTrafficPagesPerSecond: measured(5000, 'pages per second') },
        memoryPressure: { level: 'normal', levelReason: 'PSI and swap-in are below elevated boundaries', levelSource: 'linux psi + swap-in rate', platform: 'linux', observedAt: pressureAt,
          signals: { psi_some_avg60: pressureSignal(0, 'percent'), psi_full_avg60: pressureSignal(0, 'percent'), swap_in_bytes_per_second: pressureSignal(0, 'bytes per second'), swap_out_bytes_per_second: pressureSignal(20480000, 'bytes per second') } }
      } } as never} />);
    expect(screen.queryByText(/indicates thrashing/)).not.toBeInTheDocument();
    expect(screen.getByText('normal')).toBeInTheDocument();
    expect(screen.getByText('PSI and swap-in are below elevated boundaries')).toBeInTheDocument();
    expect(screen.getByText('19.5 MiB/s')).toBeInTheDocument();
    const swapChart = screen.getAllByTestId('chart').find(chart => chart.getAttribute('data-series-label') === 'swap level and traffic');
    if (!swapChart) throw new Error('swap flow chart was not rendered');
    expect(swapChart).toHaveAttribute('data-y-domain', '[0,100]');
    expect(swapChart).toHaveAttribute('data-right-y-domain', '[0,"auto"]');
  });

  it('shows critical pressure even when swap traffic is quiet', () => {
    render(<MemoryDetailView metrics={null} metricHistory={null} onBack={vi.fn()}
      detailedMetrics={{ memoryDetails: { usage: 48, usageState: measured(48),
        paging: { swapTrafficPagesPerSecond: measured(0, 'pages per second') },
        memoryPressure: { level: 'critical', levelSource: 'linux PSI', platform: 'linux', observedAt: pressureAt, levelReason: 'memory PSI full avg60 8.00% >= 5.00%', signals: { psi_full_avg60: pressureSignal(8, 'percent') } }
      } } as never} />);
    expect(screen.getByText('critical')).toBeInTheDocument();
    expect(screen.getByText('memory PSI full avg60 8.00% >= 5.00%')).toBeInTheDocument();
    expect(screen.queryByText('Swap residency is quiet.')).not.toBeInTheDocument();
  });

  it('fails closed when a normal pressure verdict lacks a credible observation time', () => {
    render(<MemoryDetailView metrics={null} metricHistory={null} onBack={vi.fn()}
      detailedMetrics={{ memoryDetails: { memoryPressure: {
        level: 'normal', levelSource: 'linux PSI', levelReason: 'all required signals are below their boundaries',
        platform: 'linux', observedAt: timestampFromDate(new Date(Date.now() + 60_000)), signals: {},
      } } } as never} />);
    expect(screen.getByText('unknown')).toBeInTheDocument();
    expect(screen.getByText('Observation time is in the future')).toBeInTheDocument();
    expect(screen.queryByText('normal')).not.toBeInTheDocument();
  });

  it('preserves unavailable paging reasons without reporting a healthy pressure level', () => {
    render(<MemoryDetailView metrics={null} metricHistory={null} onBack={vi.fn()}
      detailedMetrics={{ memoryDetails: { usage: 48, usageState: measured(48),
        paging: { swapTrafficPagesPerSecond: { state: { case: 'failedError', value: 'vmstat read failed' } } },
        memoryPressure: { level: 'unknown', levelReason: 'pressure signals unavailable', signals: {} }
      } } as never} />);
    expect(screen.getByText(/vmstat read failed/)).toBeInTheDocument();
    expect(screen.getByText('unknown')).toBeInTheDocument();
    expect(screen.getByText('pressure signals unavailable')).toBeInTheDocument();
    expect(screen.queryByText('normal')).not.toBeInTheDocument();
  });

  it('shows stale pressure evidence and does not render its old numeric value', () => {
    render(<MemoryDetailView metrics={null} metricHistory={null} onBack={vi.fn()}
      detailedMetrics={{ memoryDetails: { usage: 48, usageState: measured(48), memoryPressure: {
        level: 'unknown', levelReason: 'memory-pressure reading is stale',
        signals: { psi_full_avg60: { state: { case: 'staleReason', value: 'last observation exceeded freshness limit' } } }
      } } } as never} />);
    expect(screen.getByText('unknown')).toBeInTheDocument();
    expect(screen.getByText('memory-pressure reading is stale')).toBeInTheDocument();
    expect(screen.getByText('last observation exceeded freshness limit')).toBeInTheDocument();
    expect(screen.queryByText('0.00%')).not.toBeInTheDocument();
  });

  it('renders measured details and optional sections', () => {
    const onBack = vi.fn();
    render(<MemoryDetailView
      metrics={{ memory: measured(44) } as never}
      detailedMetrics={{ timestamp: { seconds: 0n, nanos: 0 }, memoryDetails: {
        usage: 55, usageState: measured(55), swapUsage: { used: 1024, total: 2048, percent: 50 }, topProcesses: [{}],
      } } as never}
      metricHistory={{ memory: [{ timestamp: 'now', value: 55 }] } as never}
      onBack={onBack}
    />);
    expect(screen.getByText('55.0% used')).toBeInTheDocument();
    expect(screen.getByText('Swap Used')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'back' }));
    expect(onBack).toHaveBeenCalledOnce();
  });

  it('renders honest unavailable states', () => {
    render(<MemoryDetailView metrics={null} detailedMetrics={null} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('Utilization not measured')).toBeInTheDocument();
    expect(screen.getByText('Swap metrics unavailable.')).toBeInTheDocument();
    expect(screen.getAllByText('no processes')).toHaveLength(2);
  });

  it('fails closed on wrong units for memory, kernel bytes, paging, and fragmentation', () => {
    const { rerender } = render(<MemoryDetailView
      metrics={{ memory: measured(88, 'bytes') } as never}
      detailedMetrics={{ memoryDetails: {
        usage: 88,
        usageState: measured(88, 'bytes'),
        kernelMemory: { slabBytes: measured(4096, 'percent'), unreclaimableBytes: measured(2048, 'percent'), hostTotalBytes: measured(8192, 'percent') },
        paging: { swapTrafficPagesPerSecond: measured(80, 'bytes') },
        memoryPressure: { level: 'unknown', levelReason: 'missing pressure evidence', signals: {
          psi_some_avg60: pressureSignal(25, 'bytes'),
          swap_in_bytes_per_second: pressureSignal(4096, 'percent'),
        } },
        fragmentation: { maxFreeOrder: measured(7, 'bytes'), compactionFailureRatio: measured(0.5, 'percent') },
      } } as never}
      metricHistory={null} onBack={vi.fn()}
    />);
    expect(screen.getAllByText('Measurement unit does not match expected percent')).toHaveLength(2);
    expect(screen.getAllByText('Measurement unit does not match expected bytes')).toHaveLength(2);
    expect(screen.getByText(/Measurement unit does not match expected pages per second/)).toBeInTheDocument();
    expect(screen.getByText('Measurement unit does not match expected order')).toBeInTheDocument();
    expect(screen.queryByText('88.0% used')).not.toBeInTheDocument();
    expect(screen.queryByText('4096.0 B')).not.toBeInTheDocument();
    expect(screen.queryByText('80.0 pages/sec')).not.toBeInTheDocument();
    expect(screen.queryByText('Highest free order')).not.toBeInTheDocument();

    rerender(<MemoryDetailView metrics={null} metricHistory={null} onBack={vi.fn()}
      detailedMetrics={{ memoryDetails: {
        usageState: measured(40),
        fragmentation: { maxFreeOrder: measured(6, 'order'), compactionFailureRatio: measured(0.5, 'percent') },
      } } as never} />);
    expect(screen.getByText('Highest free order')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Memory Fragmentation' })).not.toBeInTheDocument();
    expect(screen.getByText('Measurement unit does not match expected ratio')).toBeInTheDocument();
    expect(screen.queryByText('50.0%')).not.toBeInTheDocument();
  });

  it('renders NUMA-aware free-block evidence as a readable order table', () => {
    const base = create(DetailedMetricsSchema, { memoryDetails: create(MemoryMetricsSchema, {
      usage: 55, usageState: measured(55), paging: {}, fragmentation: create(FragmentationMetricsSchema, {
        maxFreeOrder: create(MetricValueSchema, { state: { case: 'unsupportedReason', value: 'Linux buddyinfo unavailable' } }),
      }),
    }) });
    const { rerender } = render(<MemoryDetailView metrics={null} detailedMetrics={base} metricHistory={{ fragmentation: [] } as never} onBack={vi.fn()} />);
    expect(screen.queryByText('Linux buddyinfo unavailable')).not.toBeInTheDocument();
    expect(screen.queryByText('Memory fragmentation')).not.toBeInTheDocument();
    rerender(<MemoryDetailView metrics={null} detailedMetrics={create(DetailedMetricsSchema, { memoryDetails: create(MemoryMetricsSchema, {
      usage: 55,
      usageState: measured(55),
      fragmentation: create(FragmentationMetricsSchema, {
        maxFreeOrder: measured(6, 'order'),
        buddyinfo: { 'Node 0 · Normal': '[0 0 0 0 0 0 1]', 'Node 1 · Normal': '[0 0 1]' },
      }),
    }) })} metricHistory={{ fragmentation: [{ timestamp: 'now', value: 6 }] } as never} onBack={vi.fn()} />);
    expect(screen.getByText('Highest free order')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Memory Fragmentation' })).not.toBeInTheDocument();
    const distribution = screen.getByText('Free blocks by order').closest('details');
    expect(distribution).not.toHaveAttribute('open');
    fireEvent.click(screen.getByText('Free blocks by order'));
    expect(distribution).toHaveAttribute('open');
    const table = screen.getByRole('table', { name: 'Free block counts by NUMA node, memory zone, and allocation order' });
    expect(table).toHaveTextContent('Node 0 · Normal');
    expect(table).toHaveTextContent('Node 1 · Normal');
    expect(table).toHaveTextContent('256 KiB');
    expect(table).toHaveTextContent('16.0 KiB');
    expect(table).not.toHaveTextContent('[0 0 0 0 0 0 1]');
  });

  it('does not render malformed buddyinfo as a measured distribution', () => {
    render(<MemoryDetailView metrics={null} metricHistory={null} onBack={vi.fn()}
      detailedMetrics={{ memoryDetails: { fragmentation: {
        maxFreeOrder: measured(6, 'order'), buddyinfo: { 'Node 0 · Normal': 'not a count vector' },
      } } } as never} />);
    fireEvent.click(screen.getByText('Free blocks by order'));
    expect(screen.getByText('Kernel block data unavailable.')).toHaveAttribute('role', 'status');
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
  });

  it('passes measured major-fault points to the dedicated faults chart', () => {
    render(<MemoryDetailView
      metrics={null}
      detailedMetrics={{ memoryDetails: { usage: 55, usageState: measured(55), fragmentation: {} } } as never}
      metricHistory={{ majorFaults: [{ timestamp: '2026-08-22T15:53:11Z', value: 180.8 }] } as never}
      onBack={vi.fn()}
    />);
    const chart = screen.getAllByTestId('chart').find(node => node.getAttribute('data-series-label') === 'major faults');
    expect(chart).toHaveTextContent('180.8');
  });
});
