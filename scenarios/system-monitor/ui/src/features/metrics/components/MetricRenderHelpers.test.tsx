import { screen } from '@testing-library/react';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import { DiskInfoSchema, type DiskInfo } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { buildDiskUsageCard, hasMeasuredProcessCpu, ProcessEvidenceList, processCpuPercent, processCpuSeconds } from './MetricRenderHelpers';

describe('process CPU evidence', () => {
  it('withholds first-sample zeroes until a measured delta exists', () => {
    const firstSample = {
      name: 'worker', pid: 42, cpuPercent: 0, cpuSeconds: 0,
      cpuSecondsState: { state: { case: 'notYetSampledReason', value: 'no prior sample' } },
    } as never;
    expect(hasMeasuredProcessCpu(firstSample)).toBe(false);
    expect(processCpuPercent(firstSample)).toBeUndefined();
    expect(processCpuSeconds(firstSample)).toBeUndefined();
    render(<ProcessEvidenceList processes={[firstSample]} valueLabel="CPU seconds" valueAccessor={processCpuSeconds} />);
    expect(screen.getByText('—')).toBeInTheDocument();
    expect(screen.queryByText('0.0')).not.toBeInTheDocument();
  });

  it('keeps a measured idle process at zero', () => {
    const idle = {
      name: 'worker', pid: 42, cpuPercent: 0, cpuSeconds: 0,
      cpuSecondsState: { state: { case: 'measured', value: 0 } },
    } as never;
    expect(processCpuPercent(idle)).toBe(0);
    expect(processCpuSeconds(idle)).toBe(0);
    render(<ProcessEvidenceList processes={[idle]} valueLabel="CPU seconds" valueAccessor={processCpuSeconds} />);
    expect(screen.getByText('0.0')).toBeInTheDocument();
  });

  it('uses one ranked responsive list with a single value heading', () => {
    const processes = [
      { name: 'api', pid: 41, cpuSeconds: 2, cpuSecondsState: { state: { case: 'measured' } } },
      { name: 'worker', pid: 42, cpuSeconds: 1, cpuSecondsState: { state: { case: 'measured' } } },
    ] as never;
    render(<ProcessEvidenceList processes={processes} valueLabel="CPU seconds" valueAccessor={processCpuSeconds} />);
    expect(screen.getByRole('list', { name: 'Top processes by CPU seconds' })).toHaveAttribute('class', 'process-evidence-list');
    expect(screen.getAllByRole('listitem')).toHaveLength(2);
    expect(screen.getAllByText('CPU seconds')).toHaveLength(1);
    expect(screen.getByText('PID 41')).toBeInTheDocument();
  });
});

describe('buildDiskUsageCard', () => {
  const observedAt = timestampFromDate(new Date());
  const diskInfo = (overrides: Partial<Omit<DiskInfo, '$typeName' | '$unknown'>> = {}) => create(DiskInfoSchema, {
    used: 700n,
    total: 1000n,
    percent: 70,
    status: 'measured',
    provenance: 'native statfs',
    observedAt,
    freshnessBudgetSeconds: 60,
    ...overrides,
  });

  it('shows native available bytes instead of deriving free space from capacity', () => {
    render(buildDiskUsageCard(diskInfo({ available: 250n })));
    expect(screen.getByText('250 B')).toBeInTheDocument();
    expect(screen.queryByText('300 B')).not.toBeInTheDocument();
    expect(screen.getByRole('progressbar', { name: 'Disk utilization' })).toHaveAttribute('aria-valuenow', '70');
    expect(screen.getByText('70.0%')).not.toHaveStyle({ color: 'var(--color-warning)' });
  });

  it('does not turn a missing available-space observation into zero', () => {
    render(buildDiskUsageCard(diskInfo()));
    expect(screen.getByText('Unavailable')).toBeInTheDocument();
  });

  it('does not render failed numeric disk values as healthy capacity', () => {
    render(buildDiskUsageCard(diskInfo({ used: 0n, total: 0n, percent: 0, status: 'failed', reason: 'statfs denied', observedAt: undefined })));
    expect(screen.getByText('Disk usage unavailable: statfs denied')).toBeInTheDocument();
    expect(screen.queryByText('0.0%')).not.toBeInTheDocument();
  });

  it.each([
    ['NaN utilization', { used: 700n, total: 1000n, percent: Number.NaN, available: 250n }],
    ['out-of-range utilization', { used: 700n, total: 1000n, percent: 140, available: 250n }],
    ['used space exceeds capacity', { used: 1100n, total: 1000n, percent: 70, available: 250n }],
    ['negative available bytes', { used: 700n, total: 1000n, percent: 70, available: -1n }],
  ])('rejects measured disk snapshots with %s', (_name, values) => {
    render(buildDiskUsageCard(diskInfo(values)));
    expect(screen.getByText(/invalid|valid 0–100% range/)).toBeInTheDocument();
    expect(screen.queryByText(/70\.0%/)).not.toBeInTheDocument();
    expect(screen.queryByText(/140\.0%/)).not.toBeInTheDocument();
    expect(screen.queryByText(/NaN%/)).not.toBeInTheDocument();
  });
});
