import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { describe, expect, it, vi } from 'vitest';
import { create } from '@bufbuild/protobuf';
import { TimestampSchema } from '@bufbuild/protobuf/wkt';
import { ProcessMonitor } from './ProcessMonitor';
import { InfrastructureMonitor } from './InfrastructureMonitor';
import { ProcessAlertItem } from './ProcessAlertItem';
import type { ProcessMonitorData, InfrastructureMonitorData, SystemHealth } from '../../../types';

const timestampAt = (date: Date) => create(TimestampSchema, { seconds: BigInt(Math.floor(date.getTime() / 1000)), nanos: date.getMilliseconds() * 1_000_000 });
const currentTimestamp = () => timestampAt(new Date());
const measuredProcessCount = (value: number, provenance = 'fixture/process-scan') => ({
  state: { case: 'measured', value }, units: 'processes', provenance,
  observedAt: currentTimestamp(), freshnessSeconds: 0, freshnessBudgetSeconds: 120,
});

describe('monitoring panels', () => {
  it.each(['zombie', 'high_thread', 'leak_candidate'] as const)('exposes %s as the process row style variant', variant => {
    const { container } = render(<ProcessAlertItem pid={12} name="worker" variant={variant} />);
    expect(container.firstElementChild).toHaveAttribute('data-variant', variant);
  });

  it('shows process evidence and no longer presents inert termination controls', () => {
    const data = { timestamp: currentTimestamp(), processHealth: {
      totalProcesses: 4,
      totalProcessCount: measuredProcessCount(4, 'system-monitor/process'),
      highThreadProcessCount: measuredProcessCount(1),
      zombieCount: measuredProcessCount(1),
      zombieProcesses: [{ pid: 11, name: 'zombie' }],
      highThreadCount: [{ pid: 12, name: 'worker', threads: 100 }],
      leakCandidates: [],
      leakCandidateCount: { state: { case: 'unsupportedReason', value: 'detector is not implemented' } },
    } } as unknown as ProcessMonitorData;
    render(<ProcessMonitor data={data} />);
    expect(screen.getByText('Total Processes')).toBeInTheDocument();
    expect(screen.getByText(/worker \(PID: 12\)/)).toBeInTheDocument();
    expect(screen.getByText(/Source · system-monitor\/process/)).toBeInTheDocument();
    expect(screen.getByText('Unavailable: detector is not implemented')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Process termination unavailable' })).not.toBeInTheDocument();
    expect(screen.getByText('Process termination controls are not available in this build.')).toBeInTheDocument();
    expect(screen.queryByText('PROCESS MONITOR')).not.toBeInTheDocument();
    cleanup();
    render(<ProcessMonitor data={data} error="permission denied" />);
    const refreshNotice = screen.getByText('Refresh failed').closest('[data-rcl-alert]');
    expect(refreshNotice).toHaveAttribute('data-tone', 'warning');
    expect(refreshNotice).toHaveAttribute('role', 'status');
    expect(refreshNotice).toHaveTextContent('permission denied. The last received scan remains visible.');
    cleanup();
    render(<ProcessMonitor data={null} />);
    expect(screen.getByText('No process scan has been received.')).toBeInTheDocument();
    cleanup();
    render(<ProcessMonitor data={null} unavailableReason="Remote process scans are unavailable." />);
    expect(screen.getByText('Remote process scans are unavailable.')).toBeInTheDocument();
    cleanup();
    render(<ProcessMonitor data={null} isLoading />);
    expect(screen.getByText('Collecting a process scan…')).toBeInTheDocument();
    cleanup();
    const retry = vi.fn();
    render(<ProcessMonitor data={null} error="permission denied" onRetry={retry} />);
    fireEvent.click(screen.getByRole('button', { name: 'Retry process scan' }));
    expect(retry).toHaveBeenCalledOnce();
  });

  it('distinguishes a measured zero zombie count from unavailable health data', () => {
    const renderMonitor = (processHealth?: unknown) => render(
      <ProcessMonitor data={{ timestamp: currentTimestamp(), processHealth } as unknown as ProcessMonitorData} />,
    );

    renderMonitor(undefined);
    expect(screen.getByText('Process health is unavailable; no health summary was returned.')).toBeInTheDocument();
    expect(screen.getByLabelText('Zombie process count')).toHaveTextContent('—');
    cleanup();

    renderMonitor({
      totalProcesses: 2,
      totalProcessCount: measuredProcessCount(2),
      highThreadProcessCount: measuredProcessCount(0),
      zombieProcesses: [],
      highThreadCount: [],
      leakCandidates: [],
      zombieCount: measuredProcessCount(0),
      leakCandidateCount: { state: { case: 'unsupportedReason', value: 'not implemented' } },
    });
    expect(screen.getByLabelText('Zombie process count')).toHaveTextContent('0');
    expect(screen.getByText('No zombie processes in this scan.')).toBeInTheDocument();
    cleanup();

    renderMonitor({
      totalProcesses: 2,
      totalProcessCount: measuredProcessCount(2),
      highThreadProcessCount: measuredProcessCount(0),
      zombieProcesses: [],
      highThreadCount: [],
      leakCandidates: [],
      zombieCount: { state: { case: 'failedError', value: 'permission denied' } },
      leakCandidateCount: { state: { case: 'unsupportedReason', value: 'not implemented' } },
    });
    expect(screen.getByLabelText('Zombie process count')).toHaveTextContent('—');
    expect(screen.getByText('Collection failed: permission denied')).toBeInTheDocument();
    cleanup();

    renderMonitor({
      totalProcesses: 2,
      totalProcessCount: measuredProcessCount(2),
      highThreadProcessCount: measuredProcessCount(0),
      zombieProcesses: [],
      highThreadCount: [],
      leakCandidates: [],
      zombieCount: measuredProcessCount(3),
      leakCandidateCount: { state: { case: 'unsupportedReason', value: 'not implemented' } },
    });
    expect(screen.getByLabelText('Zombie process count')).toHaveTextContent('3');
    expect(screen.getByText('Zombie details were not returned for this count.')).toBeInTheDocument();
    cleanup();

    renderMonitor({
      totalProcessCount: measuredProcessCount(2),
      highThreadProcessCount: measuredProcessCount(0),
      zombieProcesses: [], highThreadCount: [], leakCandidates: [],
      zombieCount: { state: { case: 'unsupportedReason', value: 'Windows does not expose zombie state' } },
      leakCandidateCount: { state: { case: 'unsupportedReason', value: 'not implemented' } },
    });
    expect(screen.getByLabelText('Zombie process count')).toHaveTextContent('—');
    expect(screen.getByText('Unavailable: Windows does not expose zombie state')).toBeInTheDocument();
  });

  it('withholds measured counts from stale or invalid process snapshots', () => {
    const processHealth = {
      totalProcessCount: measuredProcessCount(0),
      highThreadProcessCount: measuredProcessCount(0),
      zombieCount: measuredProcessCount(0),
      zombieProcesses: [], highThreadCount: [], leakCandidates: [],
      leakCandidateCount: { state: { case: 'unsupportedReason', value: 'not implemented' } },
    };
    const old = timestampAt(new Date(Date.now() - 5 * 60_000));
    render(<ProcessMonitor data={{ timestamp: old, processHealth } as unknown as ProcessMonitorData} />);
    expect(screen.getByText(/Process data is stale/)).toBeInTheDocument();
    expect(screen.queryByLabelText('Zombie process count')).not.toBeInTheDocument();
    cleanup();

    const future = timestampAt(new Date(Date.now() + 60_000));
    render(<ProcessMonitor data={{ timestamp: future, processHealth } as unknown as ProcessMonitorData} />);
    expect(screen.getByText(/scan time is missing, invalid, or in the future/)).toBeInTheDocument();
    expect(screen.queryByText('Total Processes')).not.toBeInTheDocument();
  });

  it('distinguishes an empty snapshot from an unavailable scan', () => {
    render(<ProcessMonitor data={{} as ProcessMonitorData} />);

    expect(screen.getByText('No measured process snapshot is available. Counts below retain their collector state and reason.')).toBeInTheDocument();
    expect(screen.queryByText('No process scan has been received.')).not.toBeInTheDocument();
  });

  it('withholds process counts with wrong units or incomplete freshness evidence', () => {
    render(<ProcessMonitor data={{ timestamp: currentTimestamp(), processHealth: {
      totalProcessCount: { ...measuredProcessCount(24), units: 'bytes' },
      highThreadProcessCount: measuredProcessCount(2),
      zombieCount: { ...measuredProcessCount(0), units: 'percent' },
      zombieProcesses: [], highThreadCount: [], leakCandidates: [],
      leakCandidateCount: { state: { case: 'unsupportedReason', value: 'detector unavailable' } },
    } } as unknown as ProcessMonitorData} />);

    expect(screen.getByLabelText('Zombie process count')).toHaveTextContent('—');
    expect(screen.getAllByText('Measurement unit does not match expected processes')).toHaveLength(2);
    expect(screen.queryByText('24')).not.toBeInTheDocument();
    expect(screen.queryByText('0')).not.toBeInTheDocument();
  });

  it('renders infrastructure pools, queues, kernel limits, dependencies, and certificate states', () => {
    const toggle = vi.fn();
    const data = {
      databasePools: [
        { name: 'db', active: 1, idle: 2, maxSize: 4, healthy: true },
        { name: 'unverified-db', active: 0, idle: 0, maxSize: 4 },
      ],
      httpClientPools: [
        { name: 'http', active: 2, waiting: 1, maxSize: 4, healthy: false, leakRisk: 'high' },
        { name: 'unclassified', active: 0, waiting: 0, maxSize: 4, healthy: true, leakRisk: 'unclassified' },
      ],
      messageQueues: {
        redisPubsub: { subscribers: 2, channels: 3 },
        backgroundJobs: { pending: 1 },
      },
    } as unknown as InfrastructureMonitorData;
    const health = {
      fileDescriptors: { used: 10, max: 100, percent: 10 },
      inotifyWatchers: { supported: true, watchesUsed: 2, watchesMax: 10, watchesPercent: 20, instancesUsed: 1, instancesMax: 5, instancesPercent: 20 },
      serviceDependencies: [
        { name: 'api', status: 'healthy', latencyMs: 3 },
        { name: 'worker', status: 'pending', latencyMs: 0 },
      ],
      certificates: [{ domain: 'localhost', status: 'valid', daysToExpiry: 90 }],
    } as unknown as SystemHealth;
    render(<InfrastructureMonitor state={{ kind: 'current', data }} isExpanded onToggle={toggle} onRetry={vi.fn()} systemHealth={health} />);
    expect(screen.getByText('Database pools')).toBeInTheDocument();
    expect(screen.getByText('Active: 1 | Idle: 2 | Max: 4')).toBeInTheDocument();
    expect(screen.getByRole('img', { name: 'unverified-db health: Unknown' })).toHaveAttribute('data-tone', 'unknown');
    expect(screen.getByText('high')).toBeInTheDocument();
    expect(screen.getByText('unclassified', { selector: '.monitoring-tone' })).toHaveAttribute('data-tone', 'unknown');
    const active = screen.getByText('Active:', { exact: true }).parentElement?.querySelector('.stat-value');
    const failed = screen.getByText('Failed:', { exact: true }).parentElement?.querySelector('.stat-value');
    expect(active).toHaveTextContent('—');
    expect(active).toHaveAttribute('data-tone', 'unknown');
    expect(failed).toHaveTextContent('—');
    expect(failed).toHaveAttribute('data-tone', 'unknown');
    expect(screen.getByText('Subscribers:')).toBeInTheDocument();
    expect(screen.getByText('File Descriptors')).toBeInTheDocument();
    expect(screen.getByText('Operational')).toBeInTheDocument();
    expect(screen.getByText('healthy')).toHaveAttribute('data-tone', 'success');
    expect(screen.getByText('Status unknown')).toBeInTheDocument();
    expect(screen.getByText('pending')).toHaveAttribute('data-tone', 'unknown');
    expect(screen.getByText('90 days')).toBeInTheDocument();
    const header = screen.getByRole('button', { name: 'Infrastructure', expanded: true });
    header.focus();
    expect(header).toHaveFocus();
    fireEvent.click(header);
    expect(toggle).toHaveBeenCalledOnce();
    cleanup();
    render(<InfrastructureMonitor state={{ kind: 'loading' }} isExpanded={false} onToggle={toggle} onRetry={vi.fn()} />);
    expect(screen.getByRole('button', { name: 'Infrastructure', expanded: false })).toBeInTheDocument();
    expect(screen.queryByText('Database pools')).not.toBeInTheDocument();
  });

  it('renders empty and unsupported infrastructure branches honestly', () => {
    const data = {
      databasePools: [{ name: 'db-down', active: 0, idle: 0, maxSize: 4, healthy: false }],
      httpClientPools: [{ name: 'http-ok', active: 0, waiting: 0, maxSize: 4, healthy: true, leakRisk: 'low' }],
      messageQueues: {},
    } as unknown as InfrastructureMonitorData;
    const health = {
      fileDescriptors: { used: 1, max: 10, percent: 10 },
      inotifyWatchers: { supported: false, watchesUsed: 0, watchesMax: 0, watchesPercent: 0, instancesUsed: 0, instancesMax: 0, instancesPercent: 0 },
      serviceDependencies: [],
      certificates: [
        { domain: 'urgent', status: 'expiring', daysToExpiry: 10 },
        { domain: 'soon', status: 'valid', daysToExpiry: 30 },
        { domain: 'safe', status: 'valid', daysToExpiry: 60 },
        { domain: 'invalid', status: 'unknown', daysToExpiry: Number.NaN },
        { domain: 'revoked', status: 'revoked', daysToExpiry: 60 },
      ],
    } as unknown as SystemHealth;
    render(<InfrastructureMonitor state={{ kind: 'current', data }} isExpanded onToggle={vi.fn()} onRetry={vi.fn()} systemHealth={health} />);
    expect(screen.getByText('db-down')).toBeInTheDocument();
    expect(screen.getByText('Dependency telemetry unavailable.')).toBeInTheDocument();
    expect(screen.getByText('Inotify metrics unavailable on this host.')).toBeInTheDocument();
    expect(screen.getByText('10 days')).toBeInTheDocument();
    expect(screen.getByText('30 days')).toBeInTheDocument();
    expect(screen.getAllByText('60 days')).toHaveLength(2);
    expect(screen.getByText('invalid').closest('.pool-item')).toHaveAttribute('data-tone', 'unknown');
    expect(screen.getByText('invalid').parentElement?.nextElementSibling).toHaveTextContent('—');
    expect(screen.getByText('revoked').closest('.pool-item')).toHaveAttribute('data-tone', 'danger');
    cleanup();
    render(<InfrastructureMonitor state={{ kind: 'current', data: {} as InfrastructureMonitorData }} isExpanded onToggle={vi.fn()} onRetry={vi.fn()} />);
    expect(screen.getByText('No certificate data reported.')).toBeInTheDocument();
  });

  it('separates infrastructure loading, failure, stale evidence, and retry', async () => {
    const onRetry = vi.fn();
    const { rerender } = render(<InfrastructureMonitor state={{ kind: 'loading' }} isExpanded onToggle={vi.fn()} onRetry={onRetry} />);
    expect(screen.getByRole('status')).toHaveAttribute('aria-busy', 'true');
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();

    rerender(<InfrastructureMonitor state={{ kind: 'unavailable', message: 'collector offline' }} isExpanded onToggle={vi.fn()} onRetry={onRetry} />);
    expect(screen.getByRole('alert')).toHaveTextContent('Infrastructure data');
    expect(screen.getByText(/collector offline/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() => { expect(onRetry).toHaveBeenCalledOnce(); });

    const data = {
      databasePools: [{ name: 'db-last-good', active: 1, idle: 0, maxSize: 2, healthy: true }],
      httpClientPools: [{ name: 'http-last-good', active: 1, waiting: 0, maxSize: 2, healthy: true, leakRisk: 'low' }],
    } as unknown as InfrastructureMonitorData;
    rerender(<InfrastructureMonitor state={{ kind: 'stale', data, message: 'collector offline' }} isExpanded onToggle={vi.fn()} onRetry={onRetry} />);
    expect(screen.getByText('db-last-good')).toBeInTheDocument();
    expect(screen.getByText('Stale', { selector: '.monitoring-tone' })).toHaveAttribute('title', 'Last known risk: low');
    expect(screen.getByText(/Last successful values remain visible/)).toBeInTheDocument();
    expect(screen.getByRole('img', { name: 'db-last-good health: Stale' })).toHaveAttribute('data-tone', 'unknown');

    rerender(<InfrastructureMonitor state={{ kind: 'current', data }} isExpanded onToggle={vi.fn()} onRetry={onRetry} />);
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(screen.getByRole('img', { name: 'db-last-good health: Healthy' })).toHaveAttribute('data-tone', 'success');
  });

  it('withholds infrastructure counts when their unit is wrong or freshness is unproven', () => {
    const count = (value: number, units: string) => ({
      state: { case: 'measured', value }, units, provenance: 'fixture/queue',
      observedAt: currentTimestamp(), freshnessSeconds: 0, freshnessBudgetSeconds: 30,
    });
    render(<InfrastructureMonitor state={{ kind: 'current', data: { messageQueues: {
      redisPubsub: { subscribersState: count(88, 'bytes'), channelsState: count(4, 'count') },
      backgroundJobs: { pendingState: { ...count(12, 'count'), freshnessBudgetSeconds: 0 } },
    } } as unknown as InfrastructureMonitorData }} isExpanded onToggle={vi.fn()} onRetry={vi.fn()} />);

    const subscribers = screen.getByText('Subscribers:').parentElement?.querySelector('.stat-value');
    const channels = screen.getByText('Channels:').parentElement?.querySelector('.stat-value');
    const pending = screen.getByText('Pending:').parentElement?.querySelector('.stat-value');
    expect(subscribers).toHaveTextContent('—');
    expect(channels).toHaveTextContent('4');
    expect(pending).toHaveTextContent('—');
    expect(screen.queryByText('88')).not.toBeInTheDocument();
    expect(screen.queryByText('12')).not.toBeInTheDocument();
  });

  it('keeps out-of-range utilization neutral instead of giving it a healthy tone', () => {
    render(<InfrastructureMonitor
      state={{ kind: 'current', data: {} as InfrastructureMonitorData }}
      isExpanded
      onToggle={vi.fn()}
      onRetry={vi.fn()}
      systemHealth={{ fileDescriptors: { used: 150, max: 100, percent: 150 } } as unknown as SystemHealth}
    />);
    expect(screen.getByText('150.0%')).toHaveAttribute('data-tone', 'unknown');
  });
});
