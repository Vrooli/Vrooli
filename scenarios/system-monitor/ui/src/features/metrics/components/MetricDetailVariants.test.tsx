import { screen, within } from '@testing-library/react';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { describe, expect, it, vi } from 'vitest';
import { CpuDetailView } from './CpuDetailView';
import { MemoryDetailView } from './MemoryDetailView';
import { NetworkDetailView } from './NetworkDetailView';
import { GpuDetailView } from './GpuDetailView';

vi.mock('./MetricDetailViews', () => ({
  DetailSection: ({ children, id, initiallyOpen = false }: { children: React.ReactNode; id: string; initiallyOpen?: boolean }) => <section data-testid={`detail-section-${id}`} data-expanded={initiallyOpen}>{children}</section>,
  MetricDetailLayout: ({ children, headline, subhead }: { children: React.ReactNode; headline: string; subhead?: string }) => <div><div>{headline}</div>{subhead && <div>{subhead}</div>}{children}</div>,
  MetricLineChart: ({ data, lines }: { data: Array<Record<string, unknown>>; lines: Array<{ dataKey: string }> }) => (
    <div data-testid="chart" data-chart-data={JSON.stringify(data)} data-line-keys={lines.map(line => line.dataKey).join(',')} />
  ),
}));
vi.mock('./MetricRenderHelpers', () => ({
  ProcessEvidenceList: ({ processes, emptyMessage }: { processes?: unknown[]; emptyMessage?: string }) => <div>{processes?.length ? 'processes' : emptyMessage ?? 'no processes'}</div>,
  hasMeasuredProcessCpu: (process: { cpuSecondsState?: { state?: { case?: string } } }) => process.cpuSecondsState?.state?.case === 'measured',
  processCpuPercent: (process: { cpuSecondsState?: { state?: { case?: string } }; cpuPercent?: number }) => process.cpuSecondsState?.state?.case === 'measured' ? process.cpuPercent : undefined,
  processCpuSeconds: (process: { cpuSecondsState?: { state?: { case?: string } }; cpuSeconds?: number }) => process.cpuSecondsState?.state?.case === 'measured' ? process.cpuSeconds : undefined,
}));
vi.mock('../../monitoring/components/ProcessMonitor', () => ({ ProcessMonitor: () => <div>process monitor</div> }));
vi.mock('./GpuDeviceCard', () => ({ GpuDeviceCard: ({ device }: { device: { index: number } }) => <div>device {device.index}</div> }));

const measured = (value: number, units = 'fixture-unit') => ({ state: { case: 'measured', value }, units, provenance: 'fixture/native', observedAt: timestampFromDate(new Date()), freshnessSeconds: 0, freshnessBudgetSeconds: 30 });
const gpuMeasured = (value: number, units: string) => ({ ...measured(value, units), observedAt: timestampFromDate(new Date()), freshnessSeconds: 0 });

describe('metric detail variants', () => {
  it('rejects out-of-range CPU detail and overview values in the diagnosis headline', () => {
    render(<CpuDetailView
      metrics={{ cpu: measured(130, 'percent') } as never}
      detailedMetrics={{ cpuDetails: { usageState: measured(140, 'percent') } } as never}
      processMonitorData={null}
      metricHistory={null}
      onBack={vi.fn()}
    />);

    expect(screen.getByText('CPU usage cannot exceed 100%')).toBeInTheDocument();
    expect(screen.queryByText('140.0% utilization')).not.toBeInTheDocument();
  });

  it('rejects out-of-range memory detail and overview values in the headline', () => {
    render(<MemoryDetailView
      metrics={{ memory: measured(130, 'percent') } as never}
      detailedMetrics={{ memoryDetails: { usageState: measured(140, 'percent') } } as never}
      metricHistory={null}
      onBack={vi.fn()}
    />);

    expect(screen.getByText('Memory usage cannot exceed 100%')).toBeInTheDocument();
    expect(screen.queryByText('140.0% used')).not.toBeInTheDocument();
  });

  it('renders CPU measured and unavailable branches', () => {
    render(<CpuDetailView
      metrics={{ cpu: measured(12) } as never}
      detailedMetrics={{ cpuDetails: { usage: 33, usageState: measured(33, 'percent'), loadAverage: [1, 2, 3], contextSwitches: 100, totalGoroutines: 20, topProcesses: [{ cpuPercent: 33, cpuSecondsState: { state: { case: 'measured', value: 1 } } }] }, timestamp: { seconds: 0n, nanos: 0 } } as never}
      processMonitorData={{} as never} metricHistory={{ cpu: [] } as never} onBack={vi.fn()}
    />);
    expect(screen.getByText('33.0% utilization')).toBeInTheDocument();
    expect(screen.getByTestId('cpu-mode-chart')).toBeInTheDocument();
    expect(screen.getByTestId('detail-section-cpu-attribution')).toHaveAttribute('data-expanded', 'true');
    expect(screen.getByText('processes')).toBeInTheDocument();

    render(<CpuDetailView metrics={null} detailedMetrics={null} processMonitorData={null} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('Utilization not measured')).toBeInTheDocument();
    expect(screen.getAllByText('not yet sampled').length).toBeGreaterThan(0);
    expect(screen.getByText('Loading process evidence…')).toBeInTheDocument();
    expect(screen.getAllByText('no processes').length).toBeGreaterThan(0);
  });

  it('keeps CPU mode and stall histories in their own chart series', () => {
    render(<CpuDetailView
      metrics={null}
      detailedMetrics={null}
      processMonitorData={null}
      metricHistory={{
        cpuModeIowait: [{ timestamp: '2026-12-10T10:00:00Z', value: 7 }],
        cpuModeSteal: [{ timestamp: '2026-12-10T10:00:00Z', value: 2 }],
        cpuStallSome: [{ timestamp: '2026-12-10T10:00:00Z', value: 3 }],
        cpuStallFull: [{ timestamp: '2026-12-10T10:00:00Z', value: 1 }],
      } as never}
      onBack={vi.fn()}
    />);

    const modeChart = within(screen.getByTestId('cpu-mode-chart')).getByTestId('chart');
    const modeRows = JSON.parse(modeChart.getAttribute('data-chart-data') ?? '[]') as Array<Record<string, number>>;
    expect(modeRows).toEqual([{ timestamp: '2026-12-10T10:00:00Z', iowait: 7, steal: 2 }]);
    expect(modeChart).toHaveAttribute('data-line-keys', 'iowait,steal');

    const stallChart = within(screen.getByTestId('cpu-stall-chart')).getByTestId('chart');
    const stallRows = JSON.parse(stallChart.getAttribute('data-chart-data') ?? '[]') as Array<Record<string, number>>;
    expect(stallRows).toEqual([{ timestamp: '2026-12-10T10:00:00Z', some: 3, full: 1 }]);
    expect(stallChart).toHaveAttribute('data-line-keys', 'some,full');
  });

  it('renders typed CPU diagnostic states and thermal evidence', () => {
    render(<CpuDetailView
      metrics={null}
      detailedMetrics={{
        cpuDetails: {
          usage: 42,
          usageState: measured(42, 'percent'),
          loadAverage: [2, 1, 0.5],
          loadAverageState: measured(2),
          contextSwitchesPerSecond: measured(12),
          modeBreakdown: { user: measured(40, 'percent by mode'), steal: measured(6, 'percent by mode') },
          cpuPsiSomeAvg10: measured(11, 'percent'),
          cpuPsiFullAvg10: { state: { case: 'unsupportedReason', value: 'PSI is Linux-specific' }, provenance: 'cpu PSI' },
          runQueueDepth: measured(3, 'processes'),
          normalizedLoad1: measured(0.5, 'load/core'),
          normalizedLoad5: measured(0.4, 'load/core'),
          perCoreUtilization: { cpu0: measured(90, 'percent/core') },
          coreImbalanceIndex: measured(35, 'percentage points'),
          quotaThrottling: { state: { case: 'unsupportedReason', value: 'no cgroup CPU limit applies' } },
          frequencyDerateRatio: measured(0.8, 'ratio'),
          thermalTemperatureCelsius: measured(71, 'celsius'),
          thermalThrottleEvidence: { state: { case: 'unsupportedReason', value: 'no native CPU thermal throttle counter backend' }, units: 'count', provenance: 'unsupported backend' },
          thermalTripPointCelsius: measured(85, 'celsius'),
          topProcesses: [],
        },
        timestamp: { seconds: 1n, nanos: 0 },
      } as never}
      processMonitorData={{} as never} metricHistory={{ cpu: [] } as never} onBack={vi.fn()}
    />);
    expect(screen.getByText('42.0% utilization — hypervisor steal detected')).toBeInTheDocument();
    expect(screen.getByText('Hottest host sensor')).toBeInTheDocument();
    expect(screen.getByText('CPU throttle counter')).toBeInTheDocument();
    expect(screen.getByText('71.0 °C')).toBeInTheDocument();
    expect(screen.getByText(/Source · fixture\/native · Observed < 1s ago/)).toBeInTheDocument();
    expect(screen.getByText('85.0 °C')).toBeInTheDocument();
    expect(screen.getAllByText(/unsupportedReason/).length).toBeGreaterThan(0);
  });

  it('orders per-core readings naturally and withholds bars for out-of-range samples', () => {
    const { container } = render(<CpuDetailView
      metrics={null}
      detailedMetrics={{ cpuDetails: { perCoreUtilization: {
        cpu10: measured(50, 'percent/core'),
        cpu2: measured(130, 'percent/core'),
        cpu0: measured(35.6, 'percent/core'),
      } } } as never}
      processMonitorData={null}
      metricHistory={null}
      onBack={vi.fn()}
    />);

    const cells = Array.from(container.querySelectorAll<HTMLElement>('.cpu-core-grid__cell'));
    expect(cells.map(cell => cell.querySelector('.cpu-core-grid__reading span')?.textContent))
      .toEqual(['CPU 0', 'CPU 2', 'CPU 10']);
    expect(screen.getByText('35.6%')).toBeInTheDocument();
    expect(screen.getByText('Invalid range')).toHaveAttribute('title', 'Observed 130%; expected 0–100%.');
    expect(screen.getAllByRole('progressbar')).toHaveLength(2);
  });

  it('does not treat incomplete measured values as current in detail headlines', () => {
    render(<CpuDetailView
      metrics={{ cpu: { state: { case: 'measured', value: 88 } } } as never}
      detailedMetrics={{ cpuDetails: { usage: 88 }, timestamp: { seconds: 1n, nanos: 0 } } as never}
      processMonitorData={null} metricHistory={null} onBack={vi.fn()}
    />);
    expect(screen.getByText('Measurement unit is unavailable')).toBeInTheDocument();

    render(<NetworkDetailView
      metrics={{ connections: { state: { case: 'measured', value: 7 } } } as never}
      detailedMetrics={{ networkDetails: { tcpStates: { total: 7 }, capabilities: { tcpStates: { state: { case: 'measured', value: 1 } } } } } as never}
      metricHistory={null} onBack={vi.fn()}
    />);
    expect(screen.getByText('Established connections not measured')).toBeInTheDocument();
    expect(screen.queryByText('7 active connections')).not.toBeInTheDocument();
  });

  it('fails closed when a CPU diagnostic carries the wrong unit', () => {
    render(<CpuDetailView
      metrics={null}
      detailedMetrics={{ cpuDetails: {
        usage: 88,
        usageState: measured(88, 'megabytes'),
        thermalTripPointCelsius: measured(95, 'percent'),
      }, timestamp: { seconds: 1n, nanos: 0 } } as never}
      processMonitorData={null} metricHistory={null} onBack={vi.fn()}
    />);
    expect(screen.getByText('Measurement unit does not match expected percent')).toBeInTheDocument();
    expect(screen.getByText('Measurement unit does not match expected celsius')).toBeInTheDocument();
    expect(screen.queryByText('88.0%')).not.toBeInTheDocument();
    expect(screen.queryByText('95.0 °C')).not.toBeInTheDocument();
  });

  it('refuses to label CPU utilization or temperature with a unit the observation does not report', () => {
    render(<CpuDetailView
      metrics={null}
      detailedMetrics={{ cpuDetails: {
        usageState: measured(42, 'megabytes'),
        thermalTemperatureCelsius: measured(71, 'fahrenheit'),
      }, timestamp: { seconds: 1n, nanos: 0 } } as never}
      processMonitorData={null} metricHistory={null} onBack={vi.fn()}
    />);

    expect(screen.getByText('Measurement unit does not match expected percent')).toBeInTheDocument();
    expect(screen.getByText('Measurement unit does not match expected celsius')).toBeInTheDocument();
    expect(screen.queryByText('42.0% utilization')).not.toBeInTheDocument();
    expect(screen.queryByText('71.0 °C')).not.toBeInTheDocument();
  });

  it('does not derive CPU diagnoses from threshold values expressed in unrelated units', () => {
    render(<CpuDetailView
      metrics={null}
      detailedMetrics={{ cpuDetails: {
        usageState: measured(42, 'percent'),
        modeBreakdown: { steal: measured(6, 'seconds') },
        cpuPsiSomeAvg10: measured(11, 'megabytes'),
        coreImbalanceIndex: measured(35, 'percent'),
      }, timestamp: { seconds: 1n, nanos: 0 } } as never}
      processMonitorData={null} metricHistory={null} onBack={vi.fn()}
    />);

    expect(screen.getByText('42.0% utilization')).toBeInTheDocument();
    expect(screen.queryByText(/hypervisor steal detected|CPU work is stalled|workload is imbalanced/)).not.toBeInTheDocument();
  });

  it('renders network states, pools, and unavailable details', () => {
    render(<NetworkDetailView
      metrics={{ connections: measured(7, 'count') } as never}
      detailedMetrics={{ timestamp: { seconds: 0n, nanos: 0 }, networkDetails: {
        tcpStates: { total: 7, established: 7, timeWait: 0, closeWait: 0, finWait1: 0, finWait2: 0, synSent: 0, synRecv: 0, closing: 0, lastAck: 0, newSynRecv: 0, listen: 0, '$typeName': 'x' },
        networkStats: { bandwidthInMbps: 1.2, bandwidthOutMbps: 2.3, packetLoss: 0.1, dnsSuccessRate: 99, dnsLatencyMs: 4 },
        bandwidthIn: { state: { case: 'measured', value: 1.2 }, units: 'Mbps', provenance: 'linux procfs', observedAt: timestampFromDate(new Date()), freshnessSeconds: 2, freshnessBudgetSeconds: 30 },
        bandwidthOut: { state: { case: 'notYetSampledReason', value: 'waiting for baseline' } },
        portUsage: { used: 2, total: 10, status: 'measured' },
        capabilities: { tcpStates: measured(1, 'capability') },
        verdict: { state: 'warning', summary: 'Network evidence is partial', reasons: ['transport counters unsupported'] },
        connectionPools: [{ name: 'http', active: 1, idle: 2, waiting: 0, maxSize: 10, leakRisk: 'low' }],
      } } as never}
      metricHistory={{ network: [{ timestamp: 'now', value: 7 }] } as never} onBack={vi.fn()}
    />);
    expect(screen.getByText('7 established TCP connections')).toBeInTheDocument();
    expect(screen.getByText('ESTABLISHED')).toBeInTheDocument();
    expect(screen.getByText('http')).toBeInTheDocument();
    expect(screen.getByText('Network evidence is partial')).toBeInTheDocument();
    expect(screen.getByText('1.2 Mbps')).toBeInTheDocument();
    expect(screen.getByText('Waiting: waiting for baseline')).toBeInTheDocument();
    expect(screen.getByText(/linux procfs · Observed/)).toBeInTheDocument();

    render(<NetworkDetailView metrics={null} detailedMetrics={null} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('Established connections not measured')).toBeInTheDocument();
    expect(screen.getByText('TCP state inventory unavailable.')).toBeInTheDocument();
    expect(screen.getByText('Network statistics unavailable.')).toBeInTheDocument();
    render(<NetworkDetailView metrics={null} detailedMetrics={{ networkDetails: { tcpStates: {}, networkStats: {}, portUsage: {} } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getAllByText(/—/).length).toBeGreaterThan(0);
    render(<NetworkDetailView metrics={null} detailedMetrics={{ networkDetails: { connectionPools: [] } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('Network statistics unavailable.')).toBeInTheDocument();
  });

  it('does not turn an unsupported TCP inventory default into zero active connections', () => {
    render(<NetworkDetailView metrics={null} detailedMetrics={{ networkDetails: {
      tcpStates: { total: 0, established: 0 },
      capabilities: { tcpStates: { state: { case: 'unsupportedReason', value: 'TCP table is unavailable' } } },
      verdict: { state: 'unavailable', summary: 'TCP evidence unavailable', reasons: ['TCP table is unavailable'] },
    } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('Established connections not measured')).toBeInTheDocument();
    expect(screen.queryByText('0 active connections')).not.toBeInTheDocument();
    expect(screen.getByText('TCP state inventory unavailable.')).toBeInTheDocument();
  });

  it('renders GPU summary, errors, devices, and empty state', () => {
    render(<GpuDetailView detailedMetrics={{ gpuDetails: {
      summary: { averageUtilizationPercent: 20, deviceCount: 1, usedMemoryMb: 10, totalMemoryMb: 20, averageTemperatureC: 55 },
      utilizationState: gpuMeasured(20, 'percent'), temperatureState: gpuMeasured(0, 'celsius'), memoryUsedState: gpuMeasured(10, 'megabytes'), memoryTotalState: gpuMeasured(20, 'megabytes'),
      driverVersion: '550', primaryModel: 'A10', errors: ['driver warning'], devices: [{ index: 0, uuid: 'u' }],
    } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('20.0% average across 1 device')).toBeInTheDocument();
    expect(screen.getByText(/Average across 1 detected device · fixture\/native · observed .* · observation age \d+\.\d+s/)).toBeInTheDocument();
    expect(screen.getByText('Driver 550 • A10')).toBeInTheDocument();
    expect(screen.getByText('driver warning')).toBeInTheDocument();
    expect(screen.getByText('device 0')).toBeInTheDocument();
    expect(screen.getByText('0.0°C')).toBeInTheDocument();
    expect(screen.getByText('10 / 20 MB')).toBeInTheDocument();
    expect(screen.getByTestId('gpu-summary-devices')).toHaveAttribute('data-variant', 'inset');

    render(<GpuDetailView detailedMetrics={{ gpuDetails: {
      utilizationState: { state: { case: 'staleReason', value: 'Cached GPU inventory expired' } },
      temperatureState: { state: { case: 'staleReason', value: 'Cached GPU inventory expired' } },
      devices: [],
    } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('GPU telemetry stale')).toBeInTheDocument();
    expect(screen.getAllByText('Cached GPU inventory expired')).toHaveLength(1);
    expect(screen.queryByText('No GPU devices detected.')).not.toBeInTheDocument();
    expect(screen.getByText('No current per-device GPU readings are available.')).toBeInTheDocument();

    render(<GpuDetailView detailedMetrics={{ gpuDetails: { devices: [] } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getAllByText('No current per-device GPU readings are available.')).toHaveLength(2);
    expect(screen.queryByText('No GPU devices detected.')).not.toBeInTheDocument();
    render(<GpuDetailView detailedMetrics={null} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getAllByText('GPU metrics unavailable on this host.')).toHaveLength(2);
  });

  it('withholds a GPU headline when the measured value has the wrong unit', () => {
    render(<GpuDetailView detailedMetrics={{ gpuDetails: {
      utilizationState: measured(88, 'megabytes'), devices: [],
    } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('GPU telemetry invalid')).toBeInTheDocument();
    expect(screen.getByText(/unit does not match expected percent/)).toBeInTheDocument();
    expect(screen.queryByText('88.0%')).not.toBeInTheDocument();
  });

  it('withholds GPU measurements when source or observation metadata is invalid', () => {
    render(<GpuDetailView detailedMetrics={{ gpuDetails: {
      utilizationState: { ...gpuMeasured(88, 'percent'), provenance: '', observedAt: undefined }, devices: [],
    } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('GPU telemetry invalid')).toBeInTheDocument();
    expect(screen.getByText(/Measurement source is unavailable/)).toBeInTheDocument();
    expect(screen.queryByText('88.0%')).not.toBeInTheDocument();
  });

  it('rejects out-of-range and stale GPU measurements even when the wire state says measured', () => {
    const { rerender } = render(<GpuDetailView detailedMetrics={{ gpuDetails: {
      utilizationState: gpuMeasured(150, 'percent'), devices: [],
    } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('GPU telemetry invalid')).toBeInTheDocument();
    expect(screen.getByText(/outside the valid 0–100 percent range/)).toBeInTheDocument();
    expect(screen.queryByText('150.0%')).not.toBeInTheDocument();

    const old = { ...gpuMeasured(80, 'percent'), observedAt: timestampFromDate(new Date(Date.now() - 35_000)), freshnessSeconds: 35 };
    rerender(<GpuDetailView detailedMetrics={{ gpuDetails: { utilizationState: old, devices: [] } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('GPU telemetry stale')).toBeInTheDocument();
    expect(screen.getByText(/older than its 30-second freshness window/)).toBeInTheDocument();
    expect(screen.queryByText('80.0%')).not.toBeInTheDocument();
  });

  it('rejects GPU age metadata that contradicts the source timestamp', () => {
    const inconsistent = { ...gpuMeasured(42, 'percent'), observedAt: timestampFromDate(new Date(Date.now() - 3_000)), freshnessSeconds: 28 };
    render(<GpuDetailView detailedMetrics={{ gpuDetails: { utilizationState: inconsistent, devices: [] } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('GPU telemetry invalid')).toBeInTheDocument();
    expect(screen.getByText(/age conflicts with its timestamp/)).toBeInTheDocument();
    expect(screen.queryByText('42.0%')).not.toBeInTheDocument();
  });

  it('withholds aggregate utilization when the measured device inventory disagrees', () => {
    render(<GpuDetailView detailedMetrics={{ gpuDetails: {
      summary: { deviceCount: 2 }, utilizationState: gpuMeasured(42, 'percent'), devices: [{ index: 0 }],
    } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getByText('GPU telemetry invalid')).toBeInTheDocument();
    expect(screen.getByText(/inventory does not match/)).toBeInTheDocument();
    expect(screen.queryByText('42.0%')).not.toBeInTheDocument();
  });

  it('withholds GPU memory when measured usage exceeds measured capacity', () => {
    render(<GpuDetailView detailedMetrics={{ gpuDetails: {
      summary: { deviceCount: 1 },
      utilizationState: gpuMeasured(42, 'percent'),
      memoryUsedState: gpuMeasured(12_000, 'megabytes'),
      memoryTotalState: gpuMeasured(10_000, 'megabytes'),
      devices: [{ index: 0 }],
    } } as never} metricHistory={null} onBack={vi.fn()} />);
    expect(screen.getAllByText('Unavailable')).toHaveLength(2);
    expect(screen.getAllByRole('status').some((node) => node.textContent?.includes('used exceeds the reported dedicated capacity'))).toBe(true);
    expect(screen.queryByText('12000 / 10000 MB')).not.toBeInTheDocument();
  });
});
